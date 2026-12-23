package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func TestCachePathKeysBySourceAndName(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "cache")
	one := cachePath(root, Source{Name: "team", Registration: state.CatalogRegistration{Source: "https://example.test/acme/one.git"}})
	two := cachePath(root, Source{Name: "team", Registration: state.CatalogRegistration{Source: "https://example.test/acme/two.git"}})
	if one == two {
		t.Fatalf("distinct sources share cache path %q", one)
	}
	if filepath.Dir(one) != root || filepath.Dir(two) != root {
		t.Fatalf("cache paths escaped root: %q %q", one, two)
	}

	// Spellings SameSource equates share one cache directory.
	shorthand := Source{Name: "skills", Registration: state.CatalogRegistration{Source: "github.com/acme/skills"}}
	full := Source{Name: "skills", Registration: state.CatalogRegistration{Source: "https://github.com/acme/skills.git"}}
	if !SameSource(shorthand.Registration.Source, full.Registration.Source) {
		t.Fatal("expected github shorthand and clone URL to match")
	}
	if cachePath(root, shorthand) != cachePath(root, full) {
		t.Fatalf("matching sources used different cache paths: %q vs %q", cachePath(root, shorthand), cachePath(root, full))
	}

	// SSH and HTTPS are distinct under SameSource, so they keep separate clones.
	ssh := "git@github.com:acme/skills.git"
	https := "https://github.com/acme/skills.git"
	if SameSource(ssh, " "+ssh+" ") != true {
		t.Fatal("expected surrounding whitespace to be ignored for ssh sources")
	}
	if SameSource(ssh, https) {
		t.Fatal("ssh and https sources are expected to stay distinct")
	}
	if cachePath(root, Source{Name: "skills", Registration: state.CatalogRegistration{Source: ssh}}) ==
		cachePath(root, Source{Name: "skills", Registration: state.CatalogRegistration{Source: https}}) {
		t.Fatal("ssh and https sources shared a cache path")
	}
}

func TestCacheDirNameKeepsCredentialsOut(t *testing.T) {
	t.Parallel()
	source := "https://user:secret-token@example.test/acme/skills.git"
	dir := filepath.Base(cachePath("/cache", Source{Name: "team", Registration: state.CatalogRegistration{Source: source}}))
	for _, leaked := range []string{"secret-token", "user", "example.test", "acme"} {
		if strings.Contains(dir, leaked) {
			t.Fatalf("cache directory %q leaked %q", dir, leaked)
		}
	}
	if !strings.HasPrefix(dir, "team-") {
		t.Fatalf("cache directory %q does not start with catalog name", dir)
	}
}

func TestMaterializeDisablesLineEndingConversion(t *testing.T) {
	repository := createCacheTestRepository(t, "alpha")
	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[core]\n\tautocrlf = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)

	cacheRoot := filepath.Join(t.TempDir(), "cache")
	manager, err := NewManager(cacheRoot)
	if err != nil {
		t.Fatal(err)
	}
	source := Source{Name: "team", Registration: state.CatalogRegistration{Source: "file://" + repository, Ref: "main"}}
	materialized, err := manager.Materialize(source, false)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(materialized.Root, "skills", "demo", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), "\r") {
		t.Fatalf("catalog checkout converted line endings: %q", content)
	}
}

func TestMaterializeReusesMatchingLegacyClone(t *testing.T) {
	t.Parallel()
	repository := createCacheTestRepository(t, "alpha")
	cacheRoot := filepath.Join(t.TempDir(), "cache")
	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, cacheRoot, "clone", "-q", "file://"+repository, "team")
	legacy := filepath.Join(cacheRoot, "team")
	if err := os.RemoveAll(repository); err != nil {
		t.Fatal(err)
	}

	manager, err := NewManager(cacheRoot)
	if err != nil {
		t.Fatal(err)
	}
	source := Source{Name: "team", Registration: state.CatalogRegistration{Source: "file://" + repository, Ref: "main"}}
	if !manager.HasCachedClone(source) {
		t.Fatal("matching legacy clone was not reported as cached")
	}
	if _, inspectErr := manager.InspectCached(source); inspectErr != nil {
		t.Fatalf("InspectCached matching legacy clone: %v", inspectErr)
	}
	materialized, err := manager.Materialize(source, false)
	if err != nil {
		t.Fatalf("Materialize matching legacy clone tried to clone again: %v", err)
	}
	if materialized.Root != legacy {
		t.Fatalf("Materialize root = %q, want legacy %q", materialized.Root, legacy)
	}
}

func TestMaterializeLeavesMismatchedLegacyCloneAlone(t *testing.T) {
	t.Parallel()
	repositoryA := createCacheTestRepository(t, "alpha")
	repositoryB := createCacheTestRepository(t, "beta")
	cacheRoot := filepath.Join(t.TempDir(), "cache")
	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, cacheRoot, "clone", "-q", "file://"+repositoryA, "team")
	legacy := filepath.Join(cacheRoot, "team")

	manager, err := NewManager(cacheRoot)
	if err != nil {
		t.Fatal(err)
	}
	sourceA := Source{Name: "team", Registration: state.CatalogRegistration{Source: "file://" + repositoryA, Ref: "main"}}
	sourceB := Source{Name: "team", Registration: state.CatalogRegistration{Source: "file://" + repositoryB, Ref: "main"}}
	if manager.HasCachedClone(sourceB) {
		t.Fatal("mismatched legacy clone was reported as cached")
	}
	if _, inspectErr := manager.InspectCached(sourceB); inspectErr == nil {
		t.Fatal("InspectCached accepted a mismatched legacy clone")
	}

	materialized, err := manager.Materialize(sourceB, false)
	if err != nil {
		t.Fatal(err)
	}
	if materialized.Root == legacy {
		t.Fatalf("Materialize reused mismatched legacy clone at %q", legacy)
	}
	content, err := os.ReadFile(filepath.Join(materialized.Root, "skills", "demo", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "beta") {
		t.Fatalf("materialized content = %q, want beta", content)
	}
	origin, err := gitOutput(legacy, "remote", "get-url", "origin")
	if err != nil {
		t.Fatal(err)
	}
	if !SameSource(origin, sourceA.Registration.Source) {
		t.Fatalf("mismatched legacy clone was modified: origin = %q", origin)
	}
}

func createCacheTestRepository(t *testing.T, marker string) string {
	t.Helper()
	repository := t.TempDir()
	run(t, repository, "init", "-q", "-b", "main")
	run(t, repository, "config", "user.email", "test@example.test")
	run(t, repository, "config", "user.name", "Test")
	skills := filepath.Join(repository, "skills", "demo")
	if err := os.MkdirAll(skills, 0o755); err != nil {
		t.Fatal(err)
	}
	skill := "---\nname: demo\ndescription: Test\n---\n\n" + marker + "\n"
	if err := os.WriteFile(filepath.Join(skills, "SKILL.md"), []byte(skill), 0o644); err != nil {
		t.Fatal(err)
	}
	writeCatalog(t, repository)
	run(t, repository, "add", ".")
	run(t, repository, "commit", "-qm", "seed")
	return repository
}
