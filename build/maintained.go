package build

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

const livingModelsDir = "spec/quint"

// promoteModel publishes the approved specification directly under spec/quint/.
func (b *Attempt) promoteModel() error {
	m := b.intent.Model
	if m == nil || m.None {
		return nil
	}
	if handled, err := b.promoteOwner(); handled || err != nil {
		return err
	}
	dir := filepath.Join(b.Root, livingModelsDir)
	refuse := func(err error) error {
		return sys.Fail("candidate", "model_promotion_refused", fmt.Sprintf("model directory %s: %v", dir, err), 1)
	}
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() {
			return refuse(fmt.Errorf("not a directory"))
		}
	} else if !os.IsNotExist(err) {
		return refuse(err)
	}
	data, err := b.approvedModel()
	if err != nil {
		return refuse(err)
	}
	name := b.Slug
	if match := moduleDecl.FindSubmatch(data); match != nil {
		name = string(match[1])
	}
	target := filepath.Join(dir, name+".qnt")
	if info, err := os.Lstat(target); err == nil {
		if !info.Mode().IsRegular() {
			return refuse(fmt.Errorf("not a regular file"))
		}
		if have, err := os.ReadFile(target); err == nil && bytes.Equal(have, data) {
			return nil
		}
	} else if !os.IsNotExist(err) {
		return refuse(err)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return refuse(err)
	}
	if err := os.WriteFile(target, data, 0644); err != nil {
		return refuse(err)
	}
	return nil
}

func maintainedModels(root string) ([]project.ModelSpec, error) {
	dir := filepath.Join(root, livingModelsDir)
	refuse := func(path string, err error) error {
		return sys.Fail("candidate", "maintained_model_refused", fmt.Sprintf("maintained model %s: %v", path, err), 1)
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, refuse(dir, err)
	}
	var models []project.ModelSpec
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".qnt") {
			continue
		}
		source := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(source)
		if err != nil {
			return nil, refuse(source, err)
		}
		if !info.Mode().IsRegular() {
			return nil, refuse(source, fmt.Errorf("not a regular file"))
		}
		models = append(models, project.ModelSpec{Path: filepath.ToSlash(filepath.Join(livingModelsDir, entry.Name()))})
	}
	return models, nil
}

var moduleDecl = regexp.MustCompile(`(?m)^[ \t]*module[ \t]+([A-Za-z_][A-Za-z0-9_]*)`)

// approvedModel is the approved model source of the Intent, checked against its approved digest.
func (b *Attempt) approvedModel() ([]byte, error) {
	m := b.intent.Model
	if err := b.approvalIntact(); err != nil {
		return nil, err
	}
	if err := b.BaselineIntact(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(b.Root, m.Path))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	digest, ok := b.BaselineDigests[m.Path]
	if !ok || len(data) == 0 || digest != hex.EncodeToString(sum[:]) {
		return nil, fmt.Errorf("approved model source is missing, empty or changed")
	}
	return data, nil
}

// owner is the existing living model the approved model describes: the Quint module it
// declares names a `spec/quint/<owner>.qnt` regular file.
func (b *Attempt) owner() (string, bool) {
	if b.intent == nil {
		return "", false
	}
	m := b.intent.Model
	if m == nil || m.None {
		return "", false
	}
	data, err := os.ReadFile(filepath.Join(b.Root, m.Path))
	if err != nil {
		return "", false
	}
	match := moduleDecl.FindSubmatch(data)
	if match == nil {
		return "", false
	}
	name := string(match[1])
	info, err := os.Lstat(filepath.Join(b.Root, livingModelsDir, name+".qnt"))
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return name, true
}

func (b *Attempt) livingModelPath() string {
	if name, ok := b.owner(); ok {
		return filepath.ToSlash(filepath.Join(livingModelsDir, name+".qnt"))
	}
	rel := filepath.ToSlash(filepath.Join(livingModelsDir, b.Slug+".qnt"))
	if info, err := os.Lstat(filepath.Join(b.Root, rel)); err == nil && info.Mode().IsRegular() {
		return rel
	}
	return ""
}

// promoteOwner updates the existing living model in place with the approved model bytes.
// No slug-named copy or model.json is made. It reports whether the model described an owner.
func (b *Attempt) promoteOwner() (bool, error) {
	name, ok := b.owner()
	if !ok {
		return false, nil
	}
	target := filepath.Join(b.Root, livingModelsDir, name+".qnt")
	refuse := func(err error) error {
		return sys.Fail("candidate", "model_promotion_refused", fmt.Sprintf("maintained owner %s: %v", target, err), 1)
	}
	data, err := b.approvedModel()
	if err != nil {
		return true, refuse(err)
	}
	if have, err := os.ReadFile(target); err == nil && bytes.Equal(have, data) {
		return true, nil
	}
	if err := os.WriteFile(target, data, 0644); err != nil {
		return true, refuse(err)
	}
	return true, nil
}
