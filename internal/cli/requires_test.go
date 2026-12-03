package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func TestCheckRequires(t *testing.T) {
	t.Parallel()
	const path = "/work/repertoire.yaml"
	for _, test := range []struct {
		name     string
		version  string
		required string
		wantErr  bool
		contains []string
	}{
		{name: "older requirement", version: "v1.3.0 (abc123, built)", required: "1.2.0"},
		{name: "newer requirement", version: "v1.2.3 (abc123, built)", required: "1.3.0", wantErr: true, contains: []string{path, "1.3.0 or newer", "v1.2.3", "repertoire self-update", installDocsURL}},
		{name: "dev build", version: "dev", required: "99.0.0"},
		{name: "source build", version: "dev-abc123 (built at now)", required: "99.0.0"},
		{name: "absent key", version: "v0.0.1", required: ""},
		{name: "prerelease is older than the release", version: "v2.0.0-rc.1", required: "2.0.0", wantErr: true, contains: []string{"2.0.0 or newer", "v2.0.0-rc.1"}},
		{name: "release satisfies its prerelease", version: "v2.0.0", required: "2.0.0-rc.1"},
		{name: "invalid requirement", version: "v9.0.0", required: "latest", wantErr: true, contains: []string{path, "requires.repertoire"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			manifest := state.NewManifest()
			if test.required != "" {
				manifest.Requires = &state.Requires{Repertoire: test.required}
			}
			err := checkRequires(test.version, path, manifest)
			if !test.wantErr {
				if err != nil {
					t.Fatalf("checkRequires: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected the requirement to refuse the build")
			}
			for _, want := range test.contains {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

func TestLoadManifestVersionGatesOnRequires(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "repertoire.yaml")
	content := `schema: 1
requires:
  repertoire: 2.0.0
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadManifestVersion("v1.9.0", path); err == nil {
		t.Fatal("older release loaded a manifest that requires a newer one")
	}
	if _, err := loadManifestVersion("v2.0.0", path); err != nil {
		t.Fatalf("required release was refused: %v", err)
	}
	if _, err := loadManifestVersion("dev", path); err != nil {
		t.Fatalf("dev build was refused: %v", err)
	}
}
