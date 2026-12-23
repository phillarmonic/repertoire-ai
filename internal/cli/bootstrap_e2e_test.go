package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func TestBootstrapAndSyncEndToEnd(t *testing.T) {
	binary := testBinaryPath(t)
	moduleRoot := filepath.Clean(filepath.Join("..", ".."))
	runCommand(t, moduleRoot, "go", "build", "-o", binary, "./cmd/repertoire")

	t.Run("mixed scopes repair additive lifecycle and origins", func(t *testing.T) {
		project, home, environment := bootstrapEnvironment(t)
		catalogRoot := createBootstrapCatalog(t, "local", map[string]string{
			"global-demo":  "global-v1",
			"project-demo": "project-v1",
		})
		writeBootstrapFile(t, project, `schema: 1
catalogs:
  local:
    source: `+catalogRoot+`
skills:
  global-demo:
    catalog: local
    targets: [agents]
  project-demo:
    catalog: local
    scope: project
    targets: [agents]
`)
		output := runCommandWithEnv(t, project, environment, binary, "bootstrap")
		if !strings.Contains(output, "bootstrapped global-demo (global)") ||
			!strings.Contains(output, "bootstrapped project-demo (project)") {
			t.Fatalf("bootstrap output:\n%s", output)
		}
		projectSkill := filepath.Join(project, ".agents", "skills", "project-demo", "SKILL.md")
		globalSkill := filepath.Join(home, ".agents", "skills", "global-demo", "SKILL.md")
		for _, path := range []string{projectSkill, globalSkill} {
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("installed skill %s: %v", path, err)
			}
		}
		if output := runCommandWithEnv(t, project, environment, binary, "--project", "list"); !strings.Contains(output, "project-demo\tlocal\tbootstrap\tagents") {
			t.Fatalf("project list:\n%s", output)
		}
		if output := runCommandWithEnv(t, project, environment, binary, "list"); !strings.Contains(output, "global-demo\tlocal\tbootstrap\tagents") {
			t.Fatalf("global list:\n%s", output)
		}

		projectManifest := filepath.Join(project, "repertoire.yaml")
		manifestBeforeRemove := readFileForTest(t, projectManifest)
		runCommandWithEnv(t, project, environment, binary, "--project", "remove", "project-demo")
		runCommandWithEnv(t, project, environment, binary, "remove", "global-demo")
		if after := readFileForTest(t, projectManifest); after != manifestBeforeRemove {
			t.Fatalf("removing bootstrap skill changed project manifest:\n%s", after)
		}
		if _, err := os.Stat(filepath.Join(globalConfigRoot(home), "repertoire.yaml")); !os.IsNotExist(err) {
			t.Fatalf("removing bootstrap skill created a global requirements manifest: %v", err)
		}
		runCommandWithEnv(t, project, environment, binary, "bootstrap")

		if err := os.RemoveAll(filepath.Dir(projectSkill)); err != nil {
			t.Fatal(err)
		}
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		if _, err := os.Stat(projectSkill); err != nil {
			t.Fatalf("bootstrap did not repair project skill: %v", err)
		}

		writeBootstrapFile(t, project, `schema: 1
catalogs:
  local:
    source: `+catalogRoot+`
skills:
  global-demo:
    catalog: local
    targets: [agents]
`)
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		if _, err := os.Stat(projectSkill); err != nil {
			t.Fatalf("omitted project skill was removed: %v", err)
		}
	})

	t.Run("modified targets and shared global conflicts stay protected", func(t *testing.T) {
		project, _, environment := bootstrapEnvironment(t)
		first := createBootstrapCatalog(t, "first", map[string]string{"demo": "first"})
		second := createBootstrapCatalog(t, "second", map[string]string{"demo": "second"})
		writeBootstrapFile(t, project, `schema: 1
catalogs:
  first:
    source: `+first+`
skills:
  demo:
    catalog: first
    scope: global
    targets: [agents]
`)
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		writeBootstrapFile(t, project, `schema: 1
catalogs:
  second:
    source: `+second+`
skills:
  demo:
    catalog: second
    scope: global
    targets: [agents]
`)
		output := runCommandWithEnvError(t, project, environment, binary, "bootstrap")
		if !strings.Contains(output, "different catalog source or ref") {
			t.Fatalf("global conflict output:\n%s", output)
		}
		runCommandWithEnv(t, project, environment, binary, "bootstrap", "--force")

		writeBootstrapFile(t, project, `schema: 1
catalogs:
  second:
    source: `+second+`
skills:
  demo:
    catalog: second
    scope: project
    targets: [agents]
`)
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		target := filepath.Join(project, ".agents", "skills", "demo", "local.txt")
		if err := os.WriteFile(target, []byte("modified"), 0o644); err != nil {
			t.Fatal(err)
		}
		output = runCommandWithEnvError(t, project, environment, binary, "bootstrap")
		if !strings.Contains(output, "locally modified") {
			t.Fatalf("modified target output:\n%s", output)
		}
	})

	t.Run("omitted ref matches explicit default branch for global skills", func(t *testing.T) {
		project, home, environment := bootstrapEnvironment(t)
		_, remote, firstCommit := createTrackingCatalog(t)
		writeBootstrapFile(t, project, `schema: 1
catalogs:
  tracking:
    source: file://`+remote+`
skills:
  tracked:
    catalog: tracking
    scope: global
    targets: [agents]
`)
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		globalSkill := filepath.Join(home, ".agents", "skills", "tracked", "version.txt")
		assertFileContent(t, globalSkill, "v1")

		writeBootstrapFile(t, project, `schema: 1
catalogs:
  tracking:
    source: file://`+remote+`
    ref: main
skills:
  tracked:
    catalog: tracking
    scope: global
    targets: [agents]
`)
		dryRun := runCommandWithEnv(t, project, environment, binary, "--dry-run", "bootstrap")
		if strings.Contains(dryRun, "different catalog source or ref") {
			t.Fatalf("dry-run refused the same catalog ref:\n%s", dryRun)
		}
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		assertFileContent(t, globalSkill, "v1")
		lock, err := state.LoadLock(filepath.Join(globalConfigRoot(home), "repertoire.lock.json"))
		if err != nil {
			t.Fatal(err)
		}
		entry := lock.Skills["tracked"]
		if entry.Commit != firstCommit || entry.Ref != "" {
			t.Fatalf("global lock entry = commit %s ref %q, want commit %s and the recorded empty ref", entry.Commit, entry.Ref, firstCommit)
		}
	})

	t.Run("omitted lock ref pins an explicit default branch on an empty cache", func(t *testing.T) {
		firstProject, _, firstEnvironment := bootstrapEnvironment(t)
		work, remote, firstCommit := createTrackingCatalog(t)
		manifest := func(ref string) string {
			return `schema: 1
catalogs:
  tracking:
    source: file://` + remote + ref + `
skills:
  tracked:
    catalog: tracking
    scope: project
    targets: [agents]
`
		}
		writeBootstrapFile(t, firstProject, manifest(""))
		runCommandWithEnv(t, firstProject, firstEnvironment, binary, "bootstrap")
		committedLock := readFileForTest(t, filepath.Join(firstProject, "repertoire.lock.json"))

		if err := os.WriteFile(filepath.Join(work, "skills", "tracked", "version.txt"), []byte("v2"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit(t, work, "commit", "-qam", "v2")
		runGit(t, work, "push", "-q", "origin", "main")

		project, home, environment := bootstrapEnvironment(t)
		writeBootstrapFile(t, project, manifest("\n    ref: main"))
		if err := os.WriteFile(filepath.Join(project, "repertoire.lock.json"), []byte(committedLock), 0o644); err != nil {
			t.Fatal(err)
		}
		before := snapshotTrees(t, home, project)
		dryRun := runCommandWithEnv(t, project, environment, binary, "--dry-run", "bootstrap")
		assertSnapshotUnchanged(t, "empty-cache omitted ref dry-run", before, snapshotTrees(t, home, project))
		if !strings.Contains(dryRun, "at commit "+firstCommit+" if main is the default branch") {
			t.Fatalf("empty-cache dry-run did not report the conditional pin:\n%s", dryRun)
		}
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		assertFileContent(t, filepath.Join(project, ".agents", "skills", "tracked", "version.txt"), "v1")
		lock, err := state.LoadLock(filepath.Join(project, "repertoire.lock.json"))
		if err != nil {
			t.Fatal(err)
		}
		if entry := lock.Skills["tracked"]; entry.Commit != firstCommit || entry.Ref != "main" {
			t.Fatalf("project lock entry = commit %s ref %q, want commit %s ref main", entry.Commit, entry.Ref, firstCommit)
		}
	})

	t.Run("global skill manages project instructions without a project lock", func(t *testing.T) {
		project, home, environment := bootstrapEnvironment(t)
		catalogRoot := createBootstrapIntegrationCatalog(t, "v1")
		if err := os.WriteFile(filepath.Join(project, "AGENTS.md"), []byte("# Project\n\nKeep me.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		writeBootstrapFile(t, project, `schema: 1
catalogs:
  graphify:
    source: `+catalogRoot+`
skills:
  graphify:
    catalog: graphify
    scope: global
    targets: [agents, copilot]
`)
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		assertContainsFile(t, filepath.Join(project, "AGENTS.md"), "Keep me.", "Graphify pointer v1")
		assertContainsFile(t, filepath.Join(project, ".github", "copilot-instructions.md"), "Graphify pointer v1")
		if _, err := os.Stat(filepath.Join(project, ".git", "hooks", "post-commit")); !os.IsNotExist(err) {
			t.Fatalf("hooks should remain optional: %v", err)
		}
		if _, err := os.Stat(filepath.Join(project, "repertoire.lock.json")); !os.IsNotExist(err) {
			t.Fatalf("global bootstrap should not create a project lock: %v", err)
		}
		lock, err := state.LoadLock(filepath.Join(globalConfigRoot(home), "repertoire.lock.json"))
		if err != nil {
			t.Fatal(err)
		}
		projectInfo, err := os.Stat(project)
		if err != nil {
			t.Fatal(err)
		}
		foundProject := false
		for projectRoot, skills := range lock.Projects {
			rootInfo, statErr := os.Stat(projectRoot)
			if statErr != nil || !os.SameFile(projectInfo, rootInfo) {
				continue
			}
			foundProject = skills["graphify"].Instructions
			break
		}
		if !foundProject {
			t.Fatalf("global lock does not contain Graphify instructions for project %s: %+v", project, lock.Projects)
		}

		createBootstrapIntegrationCatalogAt(t, catalogRoot, "v2")
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		assertContainsFile(t, filepath.Join(project, "AGENTS.md"), "Keep me.", "Graphify pointer v2")

		writeBootstrapFile(t, project, `schema: 1
catalogs:
  graphify:
    source: `+catalogRoot+`
skills:
  graphify:
    catalog: graphify
    scope: global
    targets: [agents, copilot]
    hooks: true
`)
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		assertFileContent(t, filepath.Join(project, ".git", "hooks", "post-commit"), "#!/bin/sh\ngraphify update .\n")

		writeBootstrapFile(t, project, `schema: 1
catalogs:
  graphify:
    source: `+catalogRoot+`
skills:
  graphify:
    catalog: graphify
    scope: global
    targets: [agents, copilot]
`)
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		if _, err := os.Stat(filepath.Join(project, ".git", "hooks", "post-commit")); !os.IsNotExist(err) {
			t.Fatalf("disabling hooks should remove the managed hook: %v", err)
		}
		assertContainsFile(t, filepath.Join(project, "AGENTS.md"), "Keep me.", "Graphify pointer v2")

		runCommandWithEnv(t, project, environment, binary, "remove", "graphify")
		assertContainsFile(t, filepath.Join(project, "AGENTS.md"), "Keep me.")
		if strings.Contains(readFileForTest(t, filepath.Join(project, "AGENTS.md")), "Graphify pointer") {
			t.Fatal("global removal left the managed project instruction")
		}
		if _, err := os.Stat(filepath.Join(project, ".github", "copilot-instructions.md")); !os.IsNotExist(err) {
			t.Fatalf("global removal left a created project instruction: %v", err)
		}
	})

	t.Run("bootstrap stays cached sync refreshes and commit refs stay pinned", func(t *testing.T) {
		project, _, environment := bootstrapEnvironment(t)
		work, remote, firstCommit := createTrackingCatalog(t)
		writeBootstrapFile(t, project, `schema: 1
catalogs:
  tracking:
    source: file://`+remote+`
    ref: main
skills:
  tracked:
    catalog: tracking
    scope: project
    targets: [agents]
`)
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		versionPath := filepath.Join(project, ".agents", "skills", "tracked", "version.txt")
		assertFileContent(t, versionPath, "v1")

		if writeErr := os.WriteFile(filepath.Join(work, "skills", "tracked", "version.txt"), []byte("v2"), 0o644); writeErr != nil {
			t.Fatal(writeErr)
		}
		runGit(t, work, "add", ".")
		runGit(t, work, "commit", "-qm", "v2")
		runGit(t, work, "push", "-q", "origin", "main")

		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		assertFileContent(t, versionPath, "v1")
		runCommandWithEnv(t, project, environment, binary, "sync")
		assertFileContent(t, versionPath, "v2")

		writeBootstrapFile(t, project, `schema: 1
catalogs:
  tracking:
    source: file://`+remote+`
    ref: `+firstCommit+`
skills:
  tracked:
    catalog: tracking
    scope: project
    targets: [agents]
`)
		runCommandWithEnv(t, project, environment, binary, "sync")
		assertFileContent(t, versionPath, "v1")
	})

	t.Run("bootstrap reproduces a committed lock on an empty cache and sync advances it", func(t *testing.T) {
		firstProject, firstHome, firstEnvironment := bootstrapEnvironment(t)
		work, remote, firstCommit := createTrackingCatalog(t)
		manifest := `schema: 1
catalogs:
  tracking:
    source: file://` + remote + `
    ref: main
skills:
  tracked:
    catalog: tracking
    scope: project
    targets: [agents]
`
		writeBootstrapFile(t, firstProject, manifest)
		runCommandWithEnv(t, firstProject, firstEnvironment, binary, "bootstrap")
		assertFileContent(t, filepath.Join(firstProject, ".agents", "skills", "tracked", "version.txt"), "v1")
		committedLock := readFileForTest(t, filepath.Join(firstProject, "repertoire.lock.json"))
		committed, err := state.LoadLock(filepath.Join(firstProject, "repertoire.lock.json"))
		if err != nil {
			t.Fatal(err)
		}
		if committed.Skills["tracked"].Commit != firstCommit {
			t.Fatalf("first bootstrap lock commit = %q, want %q", committed.Skills["tracked"].Commit, firstCommit)
		}

		if writeErr := os.WriteFile(filepath.Join(work, "skills", "tracked", "version.txt"), []byte("v2"), 0o644); writeErr != nil {
			t.Fatal(writeErr)
		}
		runGit(t, work, "add", ".")
		runGit(t, work, "commit", "-qm", "v2")
		runGit(t, work, "push", "-q", "origin", "main")
		secondCommit := strings.TrimSpace(runCommand(t, work, "git", "rev-parse", "HEAD"))

		runCommandWithEnv(t, firstProject, firstEnvironment, binary, "--project", "catalog", "update", "tracking")
		beforeCachedDryRun := snapshotTrees(t, firstHome, firstProject)
		cachedDryRun := runCommandWithEnv(t, firstProject, firstEnvironment, binary, "--dry-run", "bootstrap")
		assertSnapshotUnchanged(t, "cached bootstrap dry-run", beforeCachedDryRun, snapshotTrees(t, firstHome, firstProject))
		if !strings.Contains(cachedDryRun, "would write lock entry tracked at commit "+firstCommit) ||
			strings.Contains(cachedDryRun, secondCommit) {
			t.Fatalf("cached bootstrap dry-run:\n%s", cachedDryRun)
		}

		secondProject, secondHome, secondEnvironment := bootstrapEnvironment(t)
		writeBootstrapFile(t, secondProject, manifest)
		if writeErr := os.WriteFile(filepath.Join(secondProject, "repertoire.lock.json"), []byte(committedLock), 0o644); writeErr != nil {
			t.Fatal(writeErr)
		}
		beforeEmptyDryRun := snapshotTrees(t, secondHome, secondProject)
		emptyDryRun := runCommandWithEnv(t, secondProject, secondEnvironment, binary, "--dry-run", "bootstrap")
		assertSnapshotUnchanged(t, "empty-cache bootstrap dry-run", beforeEmptyDryRun, snapshotTrees(t, secondHome, secondProject))
		if !strings.Contains(emptyDryRun, firstCommit) {
			t.Fatalf("empty-cache bootstrap dry-run did not report the pinned commit:\n%s", emptyDryRun)
		}
		runCommandWithEnv(t, secondProject, secondEnvironment, binary, "bootstrap")
		assertFileContent(t, filepath.Join(secondProject, ".agents", "skills", "tracked", "version.txt"), "v1")
		afterBootstrap, err := state.LoadLock(filepath.Join(secondProject, "repertoire.lock.json"))
		if err != nil {
			t.Fatal(err)
		}
		if afterBootstrap.Skills["tracked"].Commit != firstCommit {
			t.Fatalf("empty-cache bootstrap lock commit = %q, want committed %q", afterBootstrap.Skills["tracked"].Commit, firstCommit)
		}

		thirdProject, _, thirdEnvironment := bootstrapEnvironment(t)
		writeBootstrapFile(t, thirdProject, `schema: 1
catalogs:
  tracking:
    source: file://`+remote+`
    ref: main
requirements:
  tracked:
    catalog: tracking
    targets: [agents]
`)
		if writeErr := os.WriteFile(filepath.Join(thirdProject, "repertoire.lock.json"), []byte(committedLock), 0o644); writeErr != nil {
			t.Fatal(writeErr)
		}
		runCommandWithEnv(t, thirdProject, thirdEnvironment, binary, "--project", "install")
		assertFileContent(t, filepath.Join(thirdProject, ".agents", "skills", "tracked", "version.txt"), "v1")
		afterInstall, err := state.LoadLock(filepath.Join(thirdProject, "repertoire.lock.json"))
		if err != nil {
			t.Fatal(err)
		}
		if afterInstall.Skills["tracked"].Commit != firstCommit {
			t.Fatalf("empty-cache install lock commit = %q, want committed %q", afterInstall.Skills["tracked"].Commit, firstCommit)
		}

		runCommandWithEnv(t, secondProject, secondEnvironment, binary, "sync")
		assertFileContent(t, filepath.Join(secondProject, ".agents", "skills", "tracked", "version.txt"), "v2")
		afterSync, err := state.LoadLock(filepath.Join(secondProject, "repertoire.lock.json"))
		if err != nil {
			t.Fatal(err)
		}
		if afterSync.Skills["tracked"].Commit != secondCommit {
			t.Fatalf("sync lock commit = %q, want %q", afterSync.Skills["tracked"].Commit, secondCommit)
		}
	})

	t.Run("bootstrap applies a changed catalog source or ref", func(t *testing.T) {
		project, _, environment := bootstrapEnvironment(t)
		work, remote, firstCommit := createTrackingCatalog(t)
		manifest := func(source, ref string) string {
			return `schema: 1
catalogs:
  tracking:
    source: file://` + source + `
    ref: ` + ref + `
skills:
  tracked:
    catalog: tracking
    scope: project
    targets: [agents]
`
		}
		writeBootstrapFile(t, project, manifest(remote, "main"))
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		assertFileContent(t, filepath.Join(project, ".agents", "skills", "tracked", "version.txt"), "v1")

		if err := os.WriteFile(filepath.Join(work, "skills", "tracked", "version.txt"), []byte("v2"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit(t, work, "add", ".")
		runGit(t, work, "commit", "-qm", "v2")
		runGit(t, work, "push", "-q", "origin", "main")
		secondCommit := strings.TrimSpace(runCommand(t, work, "git", "rev-parse", "HEAD"))
		runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "update", "tracking")

		writeBootstrapFile(t, project, manifest(remote, secondCommit))
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		assertFileContent(t, filepath.Join(project, ".agents", "skills", "tracked", "version.txt"), "v2")
		afterRef, err := state.LoadLock(filepath.Join(project, "repertoire.lock.json"))
		if err != nil {
			t.Fatal(err)
		}
		if afterRef.Skills["tracked"].Commit != secondCommit || afterRef.Skills["tracked"].Ref != secondCommit {
			t.Fatalf("changed ref lock entry = %+v, want commit and ref %s", afterRef.Skills["tracked"], secondCommit)
		}
		if firstCommit == secondCommit {
			t.Fatal("catalog commits did not advance")
		}

		newWork, newRemote, _ := createTrackingCatalog(t)
		if writeErr := os.WriteFile(filepath.Join(newWork, "skills", "tracked", "version.txt"), []byte("new-source"), 0o644); writeErr != nil {
			t.Fatal(writeErr)
		}
		runGit(t, newWork, "add", ".")
		runGit(t, newWork, "commit", "-qm", "new source")
		runGit(t, newWork, "push", "-q", "origin", "main")
		sourceCommit := strings.TrimSpace(runCommand(t, newWork, "git", "rev-parse", "HEAD"))

		writeBootstrapFile(t, project, manifest(newRemote, "main"))
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		assertFileContent(t, filepath.Join(project, ".agents", "skills", "tracked", "version.txt"), "new-source")
		afterSource, err := state.LoadLock(filepath.Join(project, "repertoire.lock.json"))
		if err != nil {
			t.Fatal(err)
		}
		if afterSource.Skills["tracked"].Commit != sourceCommit || !strings.Contains(afterSource.Skills["tracked"].Source, newRemote) {
			t.Fatalf("changed source lock entry = %+v, want commit %s from %s", afterSource.Skills["tracked"], sourceCommit, newRemote)
		}
	})

	t.Run("bootstrap refuses a pinned commit whose digest differs from the lock", func(t *testing.T) {
		project, _, environment := bootstrapEnvironment(t)
		_, remote, firstCommit := createTrackingCatalog(t)
		writeBootstrapFile(t, project, `schema: 1
catalogs:
  tracking:
    source: file://`+remote+`
    ref: main
skills:
  tracked:
    catalog: tracking
    scope: project
    targets: [agents]
`)
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		lockPath := filepath.Join(project, "repertoire.lock.json")
		lock, err := state.LoadLock(lockPath)
		if err != nil {
			t.Fatal(err)
		}
		entry := lock.Skills["tracked"]
		if entry.Commit != firstCommit || entry.Digest == "" {
			t.Fatalf("initial lock entry = %+v, want commit %s and a digest", entry, firstCommit)
		}
		originalDigest := entry.Digest
		entry.Digest = strings.Repeat("f", 64)
		lock.Skills["tracked"] = entry
		if err := state.SaveLock(lockPath, lock); err != nil {
			t.Fatal(err)
		}

		output := runCommandWithEnvError(t, project, environment, binary, "bootstrap")
		if !strings.Contains(output, originalDigest) || !strings.Contains(output, entry.Digest) {
			t.Fatalf("digest mismatch output:\n%s", output)
		}
	})

	t.Run("scope override flags are rejected", func(t *testing.T) {
		project, _, environment := bootstrapEnvironment(t)
		output := runCommandWithEnvError(t, project, environment, binary, "bootstrap", "--global")
		if !strings.Contains(output, "--global and --project are not supported") {
			t.Fatalf("scope flag output:\n%s", output)
		}
	})

	t.Run("missing bootstrap creates namespaced global starter", func(t *testing.T) {
		project, home, environment := bootstrapEnvironment(t)
		seedBuiltinCatalogCache(t, home, map[string]string{
			"demo": "demo-v1",
		})
		if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
			t.Fatal(err)
		}
		output := runCommandWithEnv(t, project, environment, binary, "bootstrap")
		if !strings.Contains(output, "created repertoire.yaml") ||
			!strings.Contains(output, "bootstrapped github.com/phillarmonic/ai-skills/demo (global)") {
			t.Fatalf("bootstrap create output:\n%s", output)
		}
		content, err := os.ReadFile(filepath.Join(project, "repertoire.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		body := string(content)
		if !strings.Contains(body, "github.com/phillarmonic/ai-skills/demo:") ||
			!strings.Contains(body, "scope: global") {
			t.Fatalf("created manifest:\n%s", body)
		}
		if _, err := os.Stat(filepath.Join(home, ".codex", "skills", "demo", "SKILL.md")); err != nil {
			t.Fatalf("expected global install of short skill name: %v", err)
		}
		if _, err := os.Stat(filepath.Join(project, ".codex", "skills", "demo")); !os.IsNotExist(err) {
			t.Fatalf("project should not contain installed skill: %v", err)
		}
		emptyProject, _, emptyEnv := bootstrapEnvironment(t)
		output = runCommandWithEnvError(t, emptyProject, emptyEnv, binary, "sync")
		if !strings.Contains(output, "declares no bootstrap skills") {
			t.Fatalf("sync without manifest:\n%s", output)
		}
	})

	t.Run("legacy bootstrap manifest is migrated into repertoire.yaml", func(t *testing.T) {
		project, _, environment := bootstrapEnvironment(t)
		catalogRoot := createBootstrapCatalog(t, "local", map[string]string{
			"legacy-demo":   "v1",
			"code-reviewer": "review-v1",
		})
		if err := os.WriteFile(filepath.Join(project, "repertoire.yaml"), []byte(`schema: 1
requirements:
  code-reviewer:
    catalog: local
    targets: [agents]
`), 0o644); err != nil {
			t.Fatal(err)
		}
		writeLegacyBootstrapFile(t, project, `schema: 1
catalogs:
  local:
    source: `+catalogRoot+`
skills:
  legacy-demo:
    catalog: local
    scope: project
    targets: [agents]
`)
		output := runCommandWithEnv(t, project, environment, binary, "bootstrap")
		if !strings.Contains(output, "migrated .repertoire.yaml into repertoire.yaml") ||
			!strings.Contains(output, "bootstrapped legacy-demo (project)") {
			t.Fatalf("migration output:\n%s", output)
		}
		if _, err := os.Stat(filepath.Join(project, state.BootstrapFileName)); !os.IsNotExist(err) {
			t.Fatalf("legacy bootstrap manifest was not removed: %v", err)
		}
		manifestBody := readFileForTest(t, filepath.Join(project, "repertoire.yaml"))
		if !strings.Contains(manifestBody, "legacy-demo:") || !strings.Contains(manifestBody, "code-reviewer:") {
			t.Fatalf("migrated manifest lost declarations:\n%s", manifestBody)
		}
		for _, skill := range []string{"legacy-demo", "code-reviewer"} {
			if _, err := os.Stat(filepath.Join(project, ".agents", "skills", skill, "SKILL.md")); err != nil {
				t.Fatalf("migrated %s was not installed: %v", skill, err)
			}
		}
	})

	t.Run("repertoire.yaml skills take precedence over legacy file", func(t *testing.T) {
		project, _, environment := bootstrapEnvironment(t)
		catalogRoot := createBootstrapCatalog(t, "local", map[string]string{
			"new-demo": "new-v1",
			"old-demo": "old-v1",
		})
		writeBootstrapFile(t, project, `schema: 1
catalogs:
  local:
    source: `+catalogRoot+`
skills:
  new-demo:
    catalog: local
    scope: project
    targets: [agents]
`)
		writeLegacyBootstrapFile(t, project, `schema: 1
skills:
  old-demo:
    catalog: local
    scope: project
    targets: [agents]
`)
		output := runCommandWithEnv(t, project, environment, binary, "bootstrap")
		if !strings.Contains(output, "deprecated and ignored") {
			t.Fatalf("conflict warning output:\n%s", output)
		}
		if _, err := os.Stat(filepath.Join(project, state.BootstrapFileName)); err != nil {
			t.Fatalf("legacy file should be left for manual cleanup: %v", err)
		}
		if _, err := os.Stat(filepath.Join(project, ".agents", "skills", "new-demo", "SKILL.md")); err != nil {
			t.Fatalf("manifest skill was not installed: %v", err)
		}
		if _, err := os.Stat(filepath.Join(project, ".agents", "skills", "old-demo")); !os.IsNotExist(err) {
			t.Fatalf("legacy skill should not be installed: %v", err)
		}
	})

	t.Run("catalog remove is guarded by bootstrap skills", func(t *testing.T) {
		project, _, environment := bootstrapEnvironment(t)
		catalogRoot := createBootstrapCatalog(t, "local", map[string]string{"guarded": "v1"})
		writeBootstrapFile(t, project, `schema: 1
catalogs:
  local:
    source: `+catalogRoot+`
skills:
  guarded:
    catalog: local
    scope: project
    targets: [agents]
`)
		output := runCommandWithEnvError(t, project, environment, binary, "--project", "catalog", "remove", "local")
		if !strings.Contains(output, "required by bootstrap skill") {
			t.Fatalf("guard output:\n%s", output)
		}
		runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "remove", "local", "--force")
	})
}

func bootstrapEnvironment(t *testing.T) (string, string, []string) {
	t.Helper()
	project := t.TempDir()
	runCommand(t, project, "git", "init", "-q")
	home := testHomeDir(t)
	environment := make([]string, 0, len(os.Environ())+7)
	for _, value := range os.Environ() {
		if strings.HasPrefix(value, "HOME=") || strings.HasPrefix(value, "XDG_CONFIG_HOME=") ||
			strings.HasPrefix(value, "XDG_CACHE_HOME=") || strings.HasPrefix(value, "CODEX_HOME=") || strings.HasPrefix(value, "DSH_HOME=") ||
			strings.HasPrefix(value, "APPDATA=") || strings.HasPrefix(value, "LOCALAPPDATA=") || strings.HasPrefix(value, "KIMI_CODE_HOME=") || strings.HasPrefix(value, "OPENCLAW_STATE_DIR=") ||
			strings.HasPrefix(value, "USERPROFILE=") {
			continue
		}
		environment = append(environment, value)
	}
	environment = append(environment,
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, "config"),
		"XDG_CACHE_HOME="+filepath.Join(home, "cache"),
		"APPDATA="+filepath.Join(home, "config"),
		"LOCALAPPDATA="+filepath.Join(home, "cache"),
		"USERPROFILE="+home,
	)
	return project, home, environment
}

func testHomeDir(t *testing.T) string {
	t.Helper()
	parent := ""
	if runtime.GOOS == "windows" {
		// GnuPG creates the agent socket under %USERPROFILE%\AppData\Local\gnupg.
		// Windows rejects that name past 108 bytes, and t.TempDir() includes
		// the full test name.
		parent = `C:\Windows\Temp`
	}
	home, err := os.MkdirTemp(parent, "rh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	return home
}

func seedBuiltinCatalogCache(t *testing.T, home string, skills map[string]string) {
	t.Helper()
	root := createBootstrapCatalog(t, "phillarmonic", skills)
	runGit(t, root, "init", "-q", "-b", "main")
	runGit(t, root, "config", "user.email", "test@example.test")
	runGit(t, root, "config", "user.name", "Test")
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-qm", "seed")
	cacheParent := filepath.Join(userCacheRoot(home), "repertoire", "catalogs")
	if err := os.MkdirAll(cacheParent, 0o755); err != nil {
		t.Fatal(err)
	}
	runCommand(t, cacheParent, "git", "clone", "-q", root, "phillarmonic")
	// A name-only clone left by v1.13.0 is reused only when its origin matches
	// the registered source.
	runGit(t, filepath.Join(cacheParent, "phillarmonic"), "remote", "set-url", "origin", "https://github.com/phillarmonic/ai-skills.git")
}

func userCacheRoot(home string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Caches")
	case "windows":
		return filepath.Join(home, "cache")
	default:
		return filepath.Join(home, "cache")
	}
}

func userConfigRoot(home string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support")
	default:
		return filepath.Join(home, "config")
	}
}

func createBootstrapCatalog(t *testing.T, name string, skills map[string]string) string {
	t.Helper()
	root := t.TempDir()
	var manifest strings.Builder
	manifest.WriteString("schema: 1\ncatalog:\n  name: " + name + "\n  skills:\n")
	for skill, marker := range skills {
		directory := filepath.Join(root, "skills", skill)
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
		content := "---\nname: " + skill + "\ndescription: Test skill\n---\n\n" + marker + "\n"
		if err := os.WriteFile(filepath.Join(directory, "SKILL.md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		manifest.WriteString("    " + skill + ":\n      path: skills/" + skill + "\n")
	}
	if err := os.WriteFile(filepath.Join(root, "repertoire.yaml"), []byte(manifest.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func createBootstrapIntegrationCatalog(t *testing.T, version string) string {
	t.Helper()
	root := t.TempDir()
	createBootstrapIntegrationCatalogAt(t, root, version)
	return root
}

func createBootstrapIntegrationCatalogAt(t *testing.T, root, version string) {
	t.Helper()
	for _, directory := range []string{
		filepath.Join(root, "skills", "graphify"),
		filepath.Join(root, "project-files"),
	} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	skill := "---\nname: graphify\ndescription: Test Graphify skill\n---\n"
	if err := os.WriteFile(filepath.Join(root, "skills", "graphify", "SKILL.md"), []byte(skill), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(root, "project-files", "agents.md"),
		[]byte("## Graphify pointer "+version+"\n"),
		0o644,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(root, "project-files", "post-commit"),
		[]byte("#!/bin/sh\ngraphify update .\n"),
		0o755,
	); err != nil {
		t.Fatal(err)
	}
	manifest := `schema: 1
catalog:
  name: graphify
  skills:
    graphify:
      path: skills/graphify
      instructions:
        agents:
          - id: guidance
            source: project-files/agents.md
            destination: AGENTS.md
            mode: markdown-section
        copilot:
          - id: copilot-guidance
            source: project-files/agents.md
            destination: .github/copilot-instructions.md
            mode: markdown-section
      artifacts:
        all:
          - id: post-commit
            source: project-files/post-commit
            destination: .git/hooks/post-commit
            mode: copy
            executable: true
`
	if err := os.WriteFile(filepath.Join(root, "repertoire.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}

func createTrackingCatalog(t *testing.T) (string, string, string) {
	t.Helper()
	work := t.TempDir()
	runGit(t, work, "init", "-q", "-b", "main")
	runGit(t, work, "config", "user.email", "test@example.test")
	runGit(t, work, "config", "user.name", "Test")
	skill := filepath.Join(work, "skills", "tracked")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: tracked\ndescription: Test\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "version.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := "schema: 1\ncatalog:\n  name: tracking\n  skills:\n    tracked:\n      path: skills/tracked\n"
	if err := os.WriteFile(filepath.Join(work, "repertoire.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, work, "add", ".")
	runGit(t, work, "commit", "-qm", "v1")
	firstCommit := strings.TrimSpace(runCommand(t, work, "git", "rev-parse", "HEAD"))
	remote := filepath.Join(t.TempDir(), "tracking.git")
	runCommand(t, work, "git", "clone", "-q", "--bare", ".", remote)
	runGit(t, work, "remote", "add", "origin", remote)
	return work, remote, firstCommit
}

func writeBootstrapFile(t *testing.T, project, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(project, "repertoire.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeLegacyBootstrapFile(t *testing.T, project, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(project, state.BootstrapFileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runCommandWithEnvError(t *testing.T, directory string, environment []string, name string, arguments ...string) string {
	t.Helper()
	command := exec.Command(name, arguments...)
	command.Dir = directory
	command.Env = environment
	output, err := command.CombinedOutput()
	if err == nil {
		t.Fatalf("%s %v unexpectedly succeeded\n%s", name, arguments, output)
	}
	return string(output)
}

func runGit(t *testing.T, directory string, arguments ...string) {
	t.Helper()
	runCommand(t, directory, "git", arguments...)
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != want {
		t.Fatalf("%s = %q, want %q", path, content, want)
	}
}

func globalConfigRoot(home string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "repertoire")
	}
	return filepath.Join(home, "config", "repertoire")
}

// A project whose manifest declares requirements, which is what
// `repertoire add --project` writes, must bootstrap on a fresh clone. Before
// this test the manifest looked empty to bootstrap: it wrote the starter
// skills list over it and then failed on target detection.
func TestBootstrapInstallsDeclaredRequirements(t *testing.T) {
	binary := testBinaryPath(t)
	moduleRoot := filepath.Clean(filepath.Join("..", ".."))
	runCommand(t, moduleRoot, "go", "build", "-o", binary, "./cmd/repertoire")

	project, _, environment := bootstrapEnvironment(t)
	catalogRoot := createBootstrapCatalog(t, "local", map[string]string{"demo": "v1"})
	manifest := `schema: 1
catalogs:
  local:
    source: ` + catalogRoot + `
requirements:
  demo:
    catalog: local
    targets: [agents]
`
	writeBootstrapFile(t, project, manifest)

	output := runCommandWithEnv(t, project, environment, binary, "bootstrap")
	if !strings.Contains(output, "bootstrapped demo (project)") {
		t.Fatalf("bootstrap output:\n%s", output)
	}
	skill := filepath.Join(project, ".agents", "skills", "demo", "SKILL.md")
	assertContainsFile(t, skill, "v1")
	if after := readFileForTest(t, filepath.Join(project, "repertoire.yaml")); after != manifest {
		t.Fatalf("bootstrap rewrote a requirements manifest:\n%s", after)
	}

	if err := os.RemoveAll(filepath.Dir(skill)); err != nil {
		t.Fatal(err)
	}
	runCommandWithEnv(t, project, environment, binary, "bootstrap")
	if _, err := os.Stat(skill); err != nil {
		t.Fatalf("bootstrap did not restore a missing requirement: %v", err)
	}

	syncOutput := runCommandWithEnv(t, project, environment, binary, "sync")
	if !strings.Contains(syncOutput, "synced demo (project)") {
		t.Fatalf("sync output:\n%s", syncOutput)
	}
}
