package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func buildRecoveryBinary(t *testing.T) string {
	t.Helper()
	binary := testBinaryPath(t)
	moduleRoot := filepath.Clean(filepath.Join("..", ".."))
	runCommand(t, moduleRoot, "go", "build", "-o", binary, "./cmd/repertoire")
	return binary
}

func assertRecoveryTreeUnchanged(t *testing.T, name string, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("%s changed path count: before %d after %d", name, len(before), len(after))
	}
	for path, digest := range before {
		if after[path] != digest {
			t.Fatalf("%s changed %s", name, path)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			t.Fatalf("%s created %s", name, path)
		}
	}
}

func TestHookConflictLeavesProjectUnchangedAndRetrySucceeds(t *testing.T) {
	project, _, environment := bootstrapEnvironment(t)
	catalogRoot := t.TempDir()
	writeGraphifyCatalogFixture(t, catalogRoot, "v1")
	binary := buildRecoveryBinary(t)
	runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "add", catalogRoot, "--name", "graphify")
	if err := os.WriteFile(filepath.Join(project, "AGENTS.md"), []byte("# User\n\nKeep me.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(project, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	hooksPath := filepath.Join(project, ".codex", "hooks.json")
	if err := os.WriteFile(hooksPath, []byte(`{"hooks":"not-an-object"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	before := snapshotTrees(t, project)
	output := runCommandWithEnvError(t, project, environment, binary, "--project", "add", "graphify", "--catalog", "graphify", "--target", "codex", "--with-hooks")
	if !strings.Contains(output, "conflicting unmanaged entries") {
		t.Fatalf("expected the hooks conflict, got:\n%s", output)
	}
	assertRecoveryTreeUnchanged(t, "hook conflict", before, snapshotTrees(t, project))

	if err := os.WriteFile(hooksPath, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runCommandWithEnv(t, project, environment, binary, "--project", "add", "graphify", "--catalog", "graphify", "--target", "codex", "--with-hooks")
	if _, err := os.Stat(filepath.Join(project, ".codex", "skills", "graphify", "SKILL.md")); err != nil {
		t.Fatalf("retry did not install the skill: %v", err)
	}
	assertContainsFile(t, filepath.Join(project, "AGENTS.md"), "Graphify v1", "Keep me.")
	assertContainsFile(t, hooksPath, "graphify-v1")
	lock, err := state.LoadLock(filepath.Join(project, "repertoire.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := lock.Skills["graphify"]; !ok {
		t.Fatalf("retry did not record graphify in the lock: %+v", lock.Skills)
	}
}

func TestCommandConflictLeavesProjectUnchangedAndRetrySucceeds(t *testing.T) {
	project, _, environment := bootstrapEnvironment(t)
	catalogRoot := t.TempDir()
	root := filepath.Join(catalogRoot, "skills", "slash-demo")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: slash-demo\ndescription: Run the slash demo\nargument-hint: [target]\ndisable-model-invocation: true\n---\n\n# slash-demo\n\nBody text.\n"
	if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := "schema: 1\ncatalog:\n  name: local\n  skills:\n    slash-demo:\n      path: skills/slash-demo\n"
	if err := os.WriteFile(filepath.Join(catalogRoot, "repertoire.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := buildRecoveryBinary(t)
	runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "add", catalogRoot, "--name", "local")

	commandDir := filepath.Join(project, ".opencode", "command")
	if err := os.MkdirAll(commandDir, 0o755); err != nil {
		t.Fatal(err)
	}
	commandPath := filepath.Join(commandDir, "slash-demo.md")
	if err := os.WriteFile(commandPath, []byte("someone else's command\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	before := snapshotTrees(t, project)
	output := runCommandWithEnvError(t, project, environment, binary, "--project", "add", "slash-demo", "--catalog", "local", "--target", "opencode", "--no-hooks")
	if !strings.Contains(output, "unmanaged or locally modified") || !strings.Contains(output, "command") {
		t.Fatalf("expected the command conflict, got:\n%s", output)
	}
	assertRecoveryTreeUnchanged(t, "command conflict", before, snapshotTrees(t, project))

	if err := os.Remove(commandPath); err != nil {
		t.Fatal(err)
	}
	runCommandWithEnv(t, project, environment, binary, "--project", "add", "slash-demo", "--catalog", "local", "--target", "opencode", "--no-hooks")
	assertContainsFile(t, filepath.Join(project, ".opencode", "skills", "slash-demo", "SKILL.md"), "# slash-demo")
	assertContainsFile(t, commandPath, "Run the slash demo", "Body text.", "$ARGUMENTS")
	lock, err := state.LoadLock(filepath.Join(project, "repertoire.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := lock.Skills["slash-demo"]
	if !ok || len(entry.Commands) != 1 {
		t.Fatalf("retry lock entry = %+v", entry)
	}
}

func TestFailureAfterPreflightRecordsWrittenFilesInLock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory permissions do not prevent writes on Windows")
	}
	project, _, environment := bootstrapEnvironment(t)
	catalogRoot := t.TempDir()
	writeRecoveryCatalogFixture(t, catalogRoot)
	binary := buildRecoveryBinary(t)
	runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "add", catalogRoot, "--name", "local")

	blockedDir := filepath.Join(project, ".readonly")
	if err := os.MkdirAll(blockedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(blockedDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blockedDir, 0o755) })

	output := runCommandWithEnvError(t, project, environment, binary, "--project", "add", "demo", "--catalog", "local", "--target", "codex", "--with-hooks")
	if !strings.Contains(output, "blocked") {
		t.Fatalf("expected the blocked artifact failure, got:\n%s", output)
	}

	skillDir := filepath.Join(project, ".codex", "skills", "demo")
	if _, err := os.Stat(filepath.Join(skillDir, "SKILL.md")); err != nil {
		t.Fatalf("skill copy was not written before the failure: %v", err)
	}
	assertContainsFile(t, filepath.Join(project, "AGENTS.md"), "Always read this.")
	assertContainsFile(t, filepath.Join(project, ".written", "one.md"), "First optional")
	if _, err := os.Stat(filepath.Join(blockedDir, "rule.md")); !os.IsNotExist(err) {
		t.Fatalf("blocked artifact exists: %v", err)
	}

	lock, err := state.LoadLock(filepath.Join(project, "repertoire.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := lock.Skills["demo"]
	if !ok {
		t.Fatalf("partial install was not recorded in the lock: %+v", lock.Skills)
	}
	if len(entry.Locations) != 1 || !sameTestPath(entry.Locations[0], skillDir) {
		t.Fatalf("partial lock locations = %v, want %s", entry.Locations, skillDir)
	}
	recorded := map[string]bool{}
	for _, artifact := range entry.Artifacts {
		recorded[artifact.ID] = true
		if _, statErr := os.Stat(artifact.Destination); statErr != nil {
			t.Fatalf("recorded artifact %s is missing on disk: %v", artifact.ID, statErr)
		}
	}
	if !recorded["guidance"] || !recorded["first"] || recorded["blocked"] {
		t.Fatalf("partial lock artifacts = %+v", entry.Artifacts)
	}

	if chmodErr := os.Chmod(blockedDir, 0o755); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	runCommandWithEnv(t, project, environment, binary, "--project", "add", "demo", "--catalog", "local", "--target", "codex", "--with-hooks")
	assertContainsFile(t, filepath.Join(blockedDir, "rule.md"), "Blocked rule")
	lock, err = state.LoadLock(filepath.Join(project, "repertoire.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	entry, ok = lock.Skills["demo"]
	if !ok || len(entry.Artifacts) != 3 {
		t.Fatalf("retried lock entry = %+v", entry)
	}
}

func writeRecoveryCatalogFixture(t *testing.T, root string) {
	t.Helper()
	for _, directory := range []string{
		filepath.Join(root, "skills", "demo"),
		filepath.Join(root, "project-files"),
	} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	skill := "---\nname: demo\ndescription: Recovery demo\n---\n\n# Demo\n"
	if err := os.WriteFile(filepath.Join(root, "skills", "demo", "SKILL.md"), []byte(skill), 0o644); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"agents.md": "## Guidance\n\nAlways read this.\n",
		"one.md":    "First optional\n",
		"rule.md":   "Blocked rule\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, "project-files", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	manifest := `schema: 1
catalog:
  name: local
  skills:
    demo:
      path: skills/demo
      instructions:
        codex:
          - id: guidance
            source: project-files/agents.md
            destination: AGENTS.md
            mode: markdown-section
      artifacts:
        codex:
          - id: first
            source: project-files/one.md
            destination: .written/one.md
            mode: copy
          - id: blocked
            source: project-files/rule.md
            destination: .readonly/rule.md
            mode: copy
`
	if err := os.WriteFile(filepath.Join(root, "repertoire.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}
