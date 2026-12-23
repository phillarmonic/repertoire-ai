package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/catalog"
	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func installGitOutput(t *testing.T, root string, arguments ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, arguments...)...)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", arguments, err, output)
	}
	return strings.TrimSpace(string(output))
}

func writeLockedCatalogSkill(t *testing.T, root, version string) {
	t.Helper()
	skillDir := filepath.Join(root, "skills", "demo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: demo\ndescription: Test skill\n---\n\n" + version + "\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := state.NewManifest()
	manifest.Catalog = &state.CatalogDefinition{
		Name:   "company",
		Skills: map[string]state.SkillEntry{"demo": {Path: "skills/demo"}},
	}
	if err := state.SaveManifest(filepath.Join(root, "repertoire.yaml"), manifest); err != nil {
		t.Fatal(err)
	}
}

func initLockedCatalogRepo(t *testing.T, version string) string {
	t.Helper()
	repository := t.TempDir()
	installGitOutput(t, repository, "init", "-q", "-b", "main")
	installGitOutput(t, repository, "config", "user.email", "test@example.test")
	installGitOutput(t, repository, "config", "user.name", "Test")
	writeLockedCatalogSkill(t, repository, version)
	installGitOutput(t, repository, "add", ".")
	installGitOutput(t, repository, "commit", "-qm", "initial")
	return repository
}

func commitLockedCatalogSkill(t *testing.T, repository, version string) string {
	t.Helper()
	writeLockedCatalogSkill(t, repository, version)
	installGitOutput(t, repository, "add", ".")
	installGitOutput(t, repository, "commit", "-qm", version)
	return installGitOutput(t, repository, "rev-parse", "HEAD")
}

func TestResolveLockedPinsRecordedCommitAfterBranchMoved(t *testing.T) {
	t.Parallel()
	repository := initLockedCatalogRepo(t, "v1")
	first := installGitOutput(t, repository, "rev-parse", "HEAD")
	source := "file://" + repository
	manifest := state.NewManifest()
	manifest.Catalogs["company"] = state.CatalogRegistration{Source: source, Ref: "main"}
	manager, err := catalog.NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}

	original, err := Resolve(manager, manifest, "demo", "company", true)
	if err != nil {
		t.Fatal(err)
	}
	if original.Catalog.Commit != first {
		t.Fatalf("original commit = %s, want %s", original.Catalog.Commit, first)
	}
	second := commitLockedCatalogSkill(t, repository, "v2")
	latest, err := Resolve(manager, manifest, "demo", "company", true)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Catalog.Commit != second || latest.Digest == original.Digest {
		t.Fatalf("latest resolution = commit %s digest %s, want new commit and digest", latest.Catalog.Commit, latest.Digest)
	}

	entry := state.LockSkill{
		Catalog: "company",
		Source:  catalog.RedactSource(catalog.NormalizeSource(source)),
		Ref:     "main",
		Commit:  first,
		Digest:  original.Digest,
	}
	pinned, applied, err := ResolveLocked(manager, manifest, "demo", "company", false, entry)
	if err != nil {
		t.Fatal(err)
	}
	if !applied {
		t.Fatal("ResolveLocked did not report the pin as applied")
	}
	if pinned.Catalog.Commit != first || pinned.Digest != original.Digest {
		t.Fatalf("pinned resolution = commit %s digest %s, want old commit %s digest %s", pinned.Catalog.Commit, pinned.Digest, first, original.Digest)
	}
	content, err := os.ReadFile(filepath.Join(pinned.Root, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "v1") || strings.Contains(string(content), "v2") {
		t.Fatalf("pinned content = %q, want older v1", content)
	}

	mismatches := []struct {
		name   string
		mutate func(*state.LockSkill)
	}{
		{name: "catalog", mutate: func(entry *state.LockSkill) { entry.Catalog = "other" }},
		{name: "source", mutate: func(entry *state.LockSkill) { entry.Source = "https://example.invalid/skills.git" }},
		{name: "ref", mutate: func(entry *state.LockSkill) { entry.Ref = "release" }},
	}
	for _, testCase := range mismatches {
		t.Run(testCase.name, func(t *testing.T) {
			mismatched := entry
			testCase.mutate(&mismatched)
			resolved, applied, resolveErr := ResolveLocked(manager, manifest, "demo", "company", false, mismatched)
			if resolveErr != nil {
				t.Fatal(resolveErr)
			}
			if applied {
				t.Fatalf("mismatched %s pin was reported applied", testCase.name)
			}
			if resolved.Catalog.Commit != second || resolved.Digest != latest.Digest {
				t.Fatalf("mismatched %s resolution = commit %s digest %s, want current %s %s", testCase.name, resolved.Catalog.Commit, resolved.Digest, second, latest.Digest)
			}
		})
	}
}

func TestResolveLockedMatchesOmittedRefWithDefaultBranch(t *testing.T) {
	t.Parallel()
	repository := initLockedCatalogRepo(t, "v1")
	first := installGitOutput(t, repository, "rev-parse", "HEAD")
	source := "file://" + repository
	manifest := state.NewManifest()
	manifest.Catalogs["company"] = state.CatalogRegistration{Source: source, Ref: "main"}
	manager, err := catalog.NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}

	original, err := Resolve(manager, manifest, "demo", "company", true)
	if err != nil {
		t.Fatal(err)
	}
	second := commitLockedCatalogSkill(t, repository, "v2")
	entry := state.LockSkill{
		Catalog: "company",
		Source:  catalog.RedactSource(catalog.NormalizeSource(source)),
		Ref:     "",
		Commit:  first,
		Digest:  original.Digest,
	}

	pinned, applied, err := ResolveLocked(manager, manifest, "demo", "company", false, entry)
	if err != nil {
		t.Fatal(err)
	}
	if !applied || pinned.Catalog.Commit != first || pinned.Digest != original.Digest {
		t.Fatalf("omitted lock ref resolution = commit %s digest %s applied %v, want %s %s true", pinned.Catalog.Commit, pinned.Digest, applied, first, original.Digest)
	}
	content, err := os.ReadFile(filepath.Join(pinned.Root, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "v1") || strings.Contains(string(content), "v2") {
		t.Fatalf("pinned content = %q, want older v1 instead of %s", content, second)
	}

	manifestWithoutRef := state.NewManifest()
	manifestWithoutRef.Catalogs["company"] = state.CatalogRegistration{Source: source}
	entry.Ref = "main"
	pinned, applied, err = ResolveLocked(manager, manifestWithoutRef, "demo", "company", false, entry)
	if err != nil {
		t.Fatal(err)
	}
	if !applied || pinned.Catalog.Commit != first || pinned.Digest != original.Digest {
		t.Fatalf("explicit lock ref resolution = commit %s digest %s applied %v, want %s %s true", pinned.Catalog.Commit, pinned.Digest, applied, first, original.Digest)
	}
}

func TestResolveLockedPinsWithoutCachedClone(t *testing.T) {
	t.Parallel()
	repository := initLockedCatalogRepo(t, "v1")
	first := installGitOutput(t, repository, "rev-parse", "HEAD")
	// A tip that cannot be loaded proves the pin is resolved without reading it.
	if err := os.WriteFile(filepath.Join(repository, "repertoire.yaml"), []byte("schema: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	installGitOutput(t, repository, "commit", "-qam", "break the catalog")
	source := "file://" + repository

	for _, testCase := range []struct{ name, lockRef, manifestRef string }{
		{name: "omitted lock ref", lockRef: "", manifestRef: "main"},
		{name: "omitted manifest ref", lockRef: "main", manifestRef: ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			manager, err := catalog.NewManager(filepath.Join(t.TempDir(), "cache"))
			if err != nil {
				t.Fatal(err)
			}
			manifest := state.NewManifest()
			manifest.Catalogs["company"] = state.CatalogRegistration{Source: source, Ref: testCase.manifestRef}
			resolved, applied, err := ResolveLocked(manager, manifest, "demo", "company", false, state.LockSkill{
				Catalog: "company",
				Source:  catalog.RedactSource(catalog.NormalizeSource(source)),
				Ref:     testCase.lockRef,
				Commit:  first,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !applied || resolved.Catalog.Commit != first {
				t.Fatalf("resolution = commit %s applied %v, want %s true", resolved.Catalog.Commit, applied, first)
			}
		})
	}
}

func TestResolveLockedMissingCommitNamesRecoveryCommand(t *testing.T) {
	t.Parallel()
	repository := initLockedCatalogRepo(t, "v1")
	source := "file://" + repository
	manifest := state.NewManifest()
	manifest.Catalogs["company"] = state.CatalogRegistration{Source: source, Ref: "main"}
	manager, err := catalog.NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	missing := strings.Repeat("b", 40)
	_, _, err = ResolveLocked(manager, manifest, "demo", "company", false, state.LockSkill{
		Catalog: "company",
		Source:  catalog.RedactSource(catalog.NormalizeSource(source)),
		Ref:     "main",
		Commit:  missing,
	})
	if err == nil {
		t.Fatal("expected a missing pinned commit to fail")
	}
	for _, want := range []string{"company", missing, "repertoire sync"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want %q", err, want)
		}
	}
}

func TestResolveLockedDoesNotChangeLocalCatalogWorktree(t *testing.T) {
	t.Parallel()
	repository := initLockedCatalogRepo(t, "v1")
	first := installGitOutput(t, repository, "rev-parse", "HEAD")
	second := commitLockedCatalogSkill(t, repository, "v2")
	dirty := "---\nname: demo\ndescription: Test skill\n---\n\nv2 dirty\n"
	skillPath := filepath.Join(repository, "skills", "demo", "SKILL.md")
	if err := os.WriteFile(skillPath, []byte(dirty), 0o644); err != nil {
		t.Fatal(err)
	}
	headBefore := installGitOutput(t, repository, "rev-parse", "HEAD")
	statusBefore := installGitOutput(t, repository, "status", "--porcelain")
	manifest := state.NewManifest()
	manifest.Catalogs["company"] = state.CatalogRegistration{Source: repository}
	manager, err := catalog.NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}

	resolved, pinned, err := ResolveLocked(manager, manifest, "demo", "company", false, state.LockSkill{
		Catalog: "company",
		Source:  repository,
		Commit:  first,
		Digest:  "digest-from-old-commit",
	})
	if err != nil {
		t.Fatal(err)
	}
	if pinned {
		t.Fatal("local catalog pin was reported applied")
	}
	if resolved.Catalog.Commit != second {
		t.Fatalf("local catalog commit = %s, want current HEAD %s", resolved.Catalog.Commit, second)
	}
	content, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != dirty {
		t.Fatalf("local catalog content changed to %q", content)
	}
	if head := installGitOutput(t, repository, "rev-parse", "HEAD"); head != headBefore {
		t.Fatalf("local catalog HEAD moved from %s to %s", headBefore, head)
	}
	if status := installGitOutput(t, repository, "status", "--porcelain"); status != statusBefore {
		t.Fatalf("local catalog status changed from %q to %q", statusBefore, status)
	}
}

func TestResolveLockedReadsOverrideWithoutChangingItsWorktree(t *testing.T) {
	t.Parallel()
	repository := initLockedCatalogRepo(t, "v1")
	first := installGitOutput(t, repository, "rev-parse", "HEAD")
	second := commitLockedCatalogSkill(t, repository, "v2")
	headBefore := installGitOutput(t, repository, "rev-parse", "HEAD")
	manifest := state.NewManifest()
	manifest.Catalogs["company"] = state.CatalogRegistration{
		Source: "https://example.invalid/skills.git",
		Ref:    "main",
	}
	manager, err := catalog.NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	manager.Overrides = map[string]string{"company": repository}

	resolved, pinned, err := ResolveLocked(manager, manifest, "demo", "company", false, state.LockSkill{
		Catalog: "company",
		Source:  "https://example.invalid/skills.git",
		Ref:     "main",
		Commit:  first,
		Digest:  "digest-from-old-commit",
	})
	if err != nil {
		t.Fatal(err)
	}
	if pinned {
		t.Fatal("override pin was reported applied")
	}
	if resolved.Catalog.Commit != second {
		t.Fatalf("override commit = %s, want current HEAD %s", resolved.Catalog.Commit, second)
	}
	content, err := os.ReadFile(filepath.Join(repository, "skills", "demo", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "v2") {
		t.Fatalf("override content = %q, want current v2", content)
	}
	if head := installGitOutput(t, repository, "rev-parse", "HEAD"); head != headBefore {
		t.Fatalf("override HEAD moved from %s to %s", headBefore, head)
	}
	if status := installGitOutput(t, repository, "status", "--porcelain"); status != "" {
		t.Fatalf("override worktree status = %q, want clean", status)
	}
}
