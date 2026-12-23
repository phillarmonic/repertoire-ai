package catalog

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func TestGitEnvironmentDisablesTerminalPrompts(t *testing.T) {
	t.Setenv("GIT_TERMINAL_PROMPT", "")
	_ = os.Unsetenv("GIT_TERMINAL_PROMPT")
	found := false
	for _, pair := range gitEnvironment() {
		if pair == "GIT_TERMINAL_PROMPT=0" {
			found = true
		}
	}
	if !found {
		t.Fatal("gitEnvironment did not disable terminal prompts")
	}
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	for _, pair := range gitEnvironment() {
		if pair == "GIT_TERMINAL_PROMPT=0" {
			t.Fatal("gitEnvironment overrode an explicit GIT_TERMINAL_PROMPT")
		}
	}
}

func TestSourceUtilitiesAndBuiltinOverride(t *testing.T) {
	t.Parallel()
	if got := NormalizeSource("github.com/example/skills"); got != "https://github.com/example/skills.git" {
		t.Fatalf("unexpected normalized source %q", got)
	}
	if got := RedactSource("https://token@example.test/org/repo.git"); strings.Contains(got, "token") {
		t.Fatalf("credential was not redacted: %q", got)
	}
	manifest := state.NewManifest()
	if sources := Sources(manifest); len(sources) != 1 || !sources[0].Builtin {
		t.Fatalf("expected builtin source: %+v", sources)
	}
	manifest.Catalogs[BuiltinName] = state.CatalogRegistration{Source: "/local"}
	if sources := Sources(manifest); len(sources) != 1 || sources[0].Builtin {
		t.Fatalf("expected explicit override: %+v", sources)
	}
}

func TestMaterializeLocalAndTrackingGitCatalog(t *testing.T) {
	t.Parallel()
	repository := t.TempDir()
	run(t, repository, "init", "-q", "-b", "main")
	run(t, repository, "config", "user.email", "test@example.test")
	run(t, repository, "config", "user.name", "Test")
	writeCatalog(t, repository)
	run(t, repository, "add", ".")
	run(t, repository, "commit", "-qm", "initial")
	run(t, repository, "tag", "v1")

	manager, err := NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	local, err := manager.Materialize(Source{
		Name: "local", Registration: state.CatalogRegistration{Source: repository},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if local.Manifest.Catalog.Name != "example" || local.Commit == "" {
		t.Fatalf("unexpected local materialization: %+v", local)
	}

	remote, err := manager.Materialize(Source{
		Name: "remote", Registration: state.CatalogRegistration{Source: "file://" + repository, Ref: "v1"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if remote.Tracking {
		t.Fatal("tag should be immutable")
	}

	tracking, err := manager.Materialize(Source{
		Name: "tracking", Registration: state.CatalogRegistration{Source: "file://" + repository, Ref: "main"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	firstCommit := tracking.Commit
	if writeErr := os.WriteFile(filepath.Join(repository, "change.txt"), []byte("next"), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	run(t, repository, "add", "change.txt")
	run(t, repository, "commit", "-qm", "next")
	tracking, err = manager.Materialize(Source{
		Name: "tracking", Registration: state.CatalogRegistration{Source: "file://" + repository, Ref: "main"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !tracking.Tracking || tracking.Commit == firstCommit {
		t.Fatalf("tracking branch did not advance: %+v", tracking)
	}
}

func TestDashPrefixedCatalogSourceAndRefAreRefusedBeforeGitStarts(t *testing.T) {
	tests := []struct {
		name         string
		registration state.CatalogRegistration
	}{
		{
			name:         "source",
			registration: state.CatalogRegistration{Source: "--upload-pack=touch /tmp/repertoire-pwned"},
		},
		{
			name:         "ref",
			registration: state.CatalogRegistration{Source: "https://example.test/team/skills.git", Ref: "--upload-pack=touch /tmp/repertoire-pwned"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			marker := installRecordingGit(t)
			manager, err := NewManager(filepath.Join(t.TempDir(), "cache"))
			if err != nil {
				t.Fatal(err)
			}
			_, materializeErr := manager.Materialize(Source{Name: "danger", Registration: test.registration}, false)
			if materializeErr == nil || !strings.Contains(materializeErr.Error(), "danger") {
				t.Fatalf("Materialize error = %v, want an error naming catalog danger", materializeErr)
			}
			if invoked, readErr := os.ReadFile(marker); readErr == nil {
				t.Fatalf("git was started with:\n%s", invoked)
			}
		})
	}
}

func TestManifestRejectsDashPrefixedCatalogSourceAndRef(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{
			name: "source",
			body: "schema: 1\ncatalogs:\n  danger:\n    source: --upload-pack=touch /tmp/repertoire-pwned\n",
		},
		{
			name: "ref",
			body: "schema: 1\ncatalogs:\n  danger:\n    source: https://example.test/team/skills.git\n    ref: --upload-pack=touch /tmp/repertoire-pwned\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "repertoire.yaml")
			if err := os.WriteFile(path, []byte(test.body), 0o644); err != nil {
				t.Fatal(err)
			}
			_, loadErr := state.LoadManifest(path)
			if loadErr == nil || !strings.Contains(loadErr.Error(), "danger") {
				t.Fatalf("LoadManifest error = %v, want an error naming catalog danger", loadErr)
			}
		})
	}
}

func TestCatalogSourceVariantsStillValidateAndClone(t *testing.T) {
	t.Parallel()
	for _, source := range []string{
		"https://example.test/team/skills.git",
		"git@github.com:acme/skills.git",
		"user@example.test:acme/skills.git",
		filepath.Join(t.TempDir(), "local"),
	} {
		manifest := state.NewManifest()
		manifest.Catalogs["team"] = state.CatalogRegistration{Source: source, Ref: "main"}
		if err := manifest.Validate(); err != nil {
			t.Fatalf("Validate source %q: %v", source, err)
		}
	}

	repository := createCacheTestRepository(t, "still-clones")
	manager, err := NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	cloned, err := manager.Materialize(Source{
		Name:         "team",
		Registration: state.CatalogRegistration{Source: "file://" + repository, Ref: "main"},
	}, false)
	if err != nil {
		t.Fatalf("clone file catalog: %v", err)
	}
	if cloned.Manifest.Catalog == nil || cloned.Manifest.Catalog.Name != "example" {
		t.Fatalf("unexpected cloned catalog: %+v", cloned.Manifest)
	}

	localRoot := t.TempDir()
	writeCatalog(t, localRoot)
	local, err := manager.Materialize(Source{
		Name:         "local",
		Registration: state.CatalogRegistration{Source: localRoot},
	}, false)
	if err != nil {
		t.Fatalf("materialize local catalog: %v", err)
	}
	if local.Manifest.Catalog == nil || local.Manifest.Catalog.Name != "example" {
		t.Fatalf("unexpected local catalog: %+v", local.Manifest)
	}
}

func installRecordingGit(t *testing.T) string {
	t.Helper()
	fakeBin := t.TempDir()
	marker := filepath.Join(fakeBin, "git-invoked")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> " + marker + "\nexit 1\n"
	if err := os.WriteFile(filepath.Join(fakeBin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return marker
}

func writeCatalog(t *testing.T, root string) {
	t.Helper()
	content := "schema: 1\ncatalog:\n  name: example\n  skills:\n    demo:\n      path: skills/demo\n"
	if err := os.WriteFile(filepath.Join(root, "repertoire.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, root string, arguments ...string) {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, arguments...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", arguments, err, output)
	}
}
