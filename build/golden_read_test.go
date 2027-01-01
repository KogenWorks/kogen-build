package build

import (
	"embed"
	"os"
	"testing"
)

//go:embed testdata/*.json testdata/review testdata/reviewretry testdata/state
var embeddedGoldens embed.FS

func readGolden(t *testing.T, path string) ([]byte, error) {
	t.Helper()
	if *update {
		return os.ReadFile(path)
	}
	return embeddedGoldens.ReadFile(path)
}
