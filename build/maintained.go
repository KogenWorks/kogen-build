package build

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"syscall"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
)

// promoteModel publishes the approved specification as a complete directory.
func (b *Attempt) promoteModel() error {
	m := b.intent.Model
	if m == nil || m.None {
		return nil
	}
	if handled, err := b.promoteOwner(); handled || err != nil {
		return err
	}
	dir := filepath.Join(b.Root, ".kogen/models", b.Slug)
	refuse := func(err error) error {
		return sys.Fail("candidate", "model_promotion_refused", fmt.Sprintf("model directory %s: %v", dir, err), 1)
	}
	info, err := os.Lstat(dir)
	if err == nil {
		if !info.IsDir() {
			return refuse(fmt.Errorf("not a directory"))
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return refuse(err)
		}
		if len(entries) != 0 {
			if len(entries) != 2 || entries[0].Name() != "model.json" || entries[1].Name() != "model.qnt" || !entries[0].Type().IsRegular() || !entries[1].Type().IsRegular() {
				return refuse(fmt.Errorf("expected exactly model.json and model.qnt regular files"))
			}
			data, err := os.ReadFile(filepath.Join(dir, "model.json"))
			if err != nil {
				return refuse(err)
			}
			var spec project.ModelSpec
			if err := json.Unmarshal(data, &spec); err != nil {
				return refuse(err)
			}
			if spec.Path != filepath.ToSlash(filepath.Join(".kogen/models", b.Slug, "model.qnt")) {
				return refuse(fmt.Errorf("model.json names a different model"))
			}
			return nil
		}
	} else if !os.IsNotExist(err) {
		return refuse(err)
	}
	if err := b.approvalIntact(); err != nil {
		return refuse(err)
	}
	if err := b.BaselineIntact(); err != nil {
		return refuse(err)
	}
	data, err := os.ReadFile(filepath.Join(b.Root, m.Path))
	if err != nil {
		return refuse(err)
	}
	sum := sha256.Sum256(data)
	digest, ok := b.BaselineDigests[m.Path]
	if !ok || len(data) == 0 || digest != hex.EncodeToString(sum[:]) {
		return refuse(fmt.Errorf("approved model source is missing, empty or changed"))
	}
	spec := *m
	spec.Path = filepath.ToSlash(filepath.Join(".kogen/models", b.Slug, "model.qnt"))
	record, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return refuse(err)
	}
	local := filepath.Join(b.Root, ".kogen/local")
	if err := os.MkdirAll(local, 0755); err != nil {
		return refuse(err)
	}
	stage, err := os.MkdirTemp(local, "model-promotion-")
	if err != nil {
		return refuse(err)
	}
	defer os.RemoveAll(stage)
	if err := os.Chmod(stage, 0755); err != nil {
		return refuse(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "model.qnt"), data, 0644); err != nil {
		return refuse(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "model.json"), append(record, '\n'), 0644); err != nil {
		return refuse(err)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0755); err != nil {
		return refuse(err)
	}
	if err := syscall.Rename(stage, dir); err != nil {
		return refuse(err)
	}
	return nil
}

func maintainedModels(root string) ([]project.ModelSpec, error) {
	dir := filepath.Join(root, ".kogen/models")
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
		if !entry.IsDir() {
			continue
		}
		child := filepath.Join(dir, entry.Name())
		contents, err := os.ReadDir(child)
		if err != nil {
			return nil, refuse(child, err)
		}
		if len(contents) == 0 {
			continue
		}
		manifest := filepath.Join(child, "model.json")
		data, err := os.ReadFile(manifest)
		if err != nil {
			return nil, refuse(manifest, err)
		}
		var spec project.ModelSpec
		if err := json.Unmarshal(data, &spec); err != nil {
			return nil, refuse(manifest, err)
		}
		if spec.Path == "" {
			return nil, refuse(manifest, fmt.Errorf("model path is missing"))
		}
		source := filepath.Join(root, spec.Path)
		info, err := os.Stat(source)
		if err != nil {
			return nil, refuse(source, err)
		}
		if !info.Mode().IsRegular() {
			return nil, refuse(source, fmt.Errorf("not a regular file"))
		}
		models = append(models, spec)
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

// owner is the existing maintained owner the approved model describes: the Quint module it
// declares names a `.kogen/models/<owner>/` directory, other than the slug's own, that holds
// model.json and model.qnt as regular files.
func (b *Attempt) owner() (string, bool) {
	m := b.intent.Model
	if m == nil || m.None {
		return "", false
	}
	data, err := os.ReadFile(filepath.Join(b.Root, m.Path))
	if err != nil {
		return "", false
	}
	match := moduleDecl.FindSubmatch(data)
	if match == nil || string(match[1]) == b.Slug {
		return "", false
	}
	name := string(match[1])
	for _, file := range []string{"model.json", "model.qnt"} {
		info, err := os.Lstat(filepath.Join(b.Root, ".kogen/models", name, file))
		if err != nil || !info.Mode().IsRegular() {
			return "", false
		}
	}
	return name, true
}

// promoteOwner updates the existing maintained owner in place: its model.qnt becomes the approved
// model bytes and its model.json the Intent's Model values with the owner's own model path. No
// slug-named copy is made. It reports whether the model described an owner.
func (b *Attempt) promoteOwner() (bool, error) {
	name, ok := b.owner()
	if !ok {
		return false, nil
	}
	dir := filepath.Join(b.Root, ".kogen/models", name)
	refuse := func(err error) error {
		return sys.Fail("candidate", "model_promotion_refused", fmt.Sprintf("maintained owner %s: %v", dir, err), 1)
	}
	data, err := b.approvedModel()
	if err != nil {
		return true, refuse(err)
	}
	spec := *b.intent.Model
	spec.Path = filepath.ToSlash(filepath.Join(".kogen/models", name, "model.qnt"))
	record, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return true, refuse(err)
	}
	for file, want := range map[string][]byte{"model.qnt": data, "model.json": append(record, '\n')} {
		path := filepath.Join(dir, file)
		if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, want) {
			continue
		}
		if err := os.WriteFile(path, want, 0644); err != nil {
			return true, refuse(err)
		}
	}
	return true, nil
}
