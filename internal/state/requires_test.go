package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestRequiresRoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "repertoire.yaml")
	content := `# yaml-language-server: $schema=https://phillarmonic.github.io/repertoire-ai/schema/repertoire.v1.json
schema: 1
tool: https://github.com/phillarmonic/repertoire-ai
requires:
  repertoire: v1.4.0
  future-requirement: keep
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.Requires == nil || loaded.Requires.Repertoire != "v1.4.0" {
		t.Fatalf("requires = %#v", loaded.Requires)
	}
	if saveErr := SaveManifest(path, loaded); saveErr != nil {
		t.Fatalf("save: %v", saveErr)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "requires:\n  repertoire: v1.4.0\n  future-requirement: keep\n") {
		t.Fatalf("requires block changed:\n%s", saved)
	}
	if !strings.Contains(string(saved), "tool: https://github.com/phillarmonic/repertoire-ai\nrequires:") {
		t.Fatalf("requires is not emitted after tool:\n%s", saved)
	}
}

func TestManifestRejectsNonSemverRequires(t *testing.T) {
	t.Parallel()
	manifest := NewManifest()
	manifest.Requires = &Requires{Repertoire: "latest"}
	if _, err := manifest.Marshal(); err == nil || !strings.Contains(err.Error(), "requires.repertoire") {
		t.Fatalf("marshal error = %v, want requires.repertoire", err)
	}
}
