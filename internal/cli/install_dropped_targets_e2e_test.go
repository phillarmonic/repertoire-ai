package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func writeDroppedTargetsCatalogFixture(t *testing.T, root string) {
	t.Helper()
	for _, name := range []string{"demo", "slash-demo"} {
		if err := os.MkdirAll(filepath.Join(root, "skills", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	demo := "---\nname: demo\ndescription: Demo skill\n---\n\n# Demo\n"
	if err := os.WriteFile(filepath.Join(root, "skills", "demo", "SKILL.md"), []byte(demo), 0o644); err != nil {
		t.Fatal(err)
	}
	slashDemo := "---\nname: slash-demo\ndescription: Run the slash demo\nargument-hint: [target]\ndisable-model-invocation: true\n---\n\n# slash-demo\n\nBody text.\n"
	if err := os.WriteFile(filepath.Join(root, "skills", "slash-demo", "SKILL.md"), []byte(slashDemo), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := "schema: 1\ncatalog:\n  name: local\n  skills:\n    demo:\n      path: skills/demo\n    slash-demo:\n      path: skills/slash-demo\n"
	if err := os.WriteFile(filepath.Join(root, "repertoire.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReinstallRemovesDroppedTargetCopiesAndCommands(t *testing.T) {
	project, _, environment := bootstrapEnvironment(t)
	catalogRoot := t.TempDir()
	writeDroppedTargetsCatalogFixture(t, catalogRoot)
	binary := buildRecoveryBinary(t)
	runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "add", catalogRoot, "--name", "local")
	runCommandWithEnv(t, project, environment, binary, "--project", "add", "slash-demo", "--catalog", "local", "--target", "opencode", "--target", "codex", "--no-hooks")

	opencodeDir := filepath.Join(project, ".opencode", "skills", "slash-demo")
	codexDir := filepath.Join(project, ".codex", "skills", "slash-demo")
	commandPath := filepath.Join(project, ".opencode", "command", "slash-demo.md")
	for _, path := range []string{
		filepath.Join(opencodeDir, "SKILL.md"),
		filepath.Join(codexDir, "SKILL.md"),
		commandPath,
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("initial install missing %s: %v", path, err)
		}
	}

	dryRun := runCommandWithEnv(t, project, environment, binary, "--project", "--dry-run", "install", "slash-demo", "--target", "codex", "--no-hooks")
	opencodeRel := filepath.Join(".opencode", "skills", "slash-demo")
	commandRel := filepath.Join(".opencode", "command", "slash-demo.md")
	if !strings.Contains(dryRun, "would remove slash-demo from ") || !strings.Contains(dryRun, opencodeRel) {
		t.Fatalf("dry-run did not show the dropped copy removal:\n%s", dryRun)
	}
	if !strings.Contains(dryRun, commandRel) {
		t.Fatalf("dry-run did not show the dropped command removal:\n%s", dryRun)
	}
	if _, err := os.Stat(opencodeDir); err != nil {
		t.Fatalf("dry-run removed the dropped copy: %v", err)
	}

	runCommandWithEnv(t, project, environment, binary, "--project", "install", "slash-demo", "--target", "codex", "--no-hooks")
	if _, err := os.Stat(opencodeDir); !os.IsNotExist(err) {
		t.Fatalf("dropped opencode copy still exists: %v", err)
	}
	if _, err := os.Stat(commandPath); !os.IsNotExist(err) {
		t.Fatalf("dropped opencode command still exists: %v", err)
	}
	assertContainsFile(t, filepath.Join(codexDir, "SKILL.md"), "# slash-demo")

	lock, err := state.LoadLock(filepath.Join(project, "repertoire.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := lock.Skills["slash-demo"]
	if !ok {
		t.Fatalf("lock entry missing: %+v", lock.Skills)
	}
	if len(entry.Targets) != 1 || entry.Targets[0] != "codex" {
		t.Fatalf("lock targets = %v, want [codex]", entry.Targets)
	}
	if len(entry.Commands) != 0 {
		t.Fatalf("lock still records dropped commands: %+v", entry.Commands)
	}
}

func TestReinstallRemovesDroppedUneditedCopy(t *testing.T) {
	project, _, environment := bootstrapEnvironment(t)
	catalogRoot := t.TempDir()
	writeDroppedTargetsCatalogFixture(t, catalogRoot)
	binary := buildRecoveryBinary(t)
	runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "add", catalogRoot, "--name", "local")
	runCommandWithEnv(t, project, environment, binary, "--project", "add", "demo", "--catalog", "local", "--target", "claude", "--target", "codex", "--no-hooks")

	claudeDir := filepath.Join(project, ".claude", "skills", "demo")
	codexDir := filepath.Join(project, ".codex", "skills", "demo")
	if _, err := os.Stat(filepath.Join(claudeDir, "SKILL.md")); err != nil {
		t.Fatalf("initial claude copy missing: %v", err)
	}
	runCommandWithEnv(t, project, environment, binary, "--project", "install", "demo", "--target", "codex", "--no-hooks")
	if _, err := os.Stat(claudeDir); !os.IsNotExist(err) {
		t.Fatalf("dropped claude copy still exists: %v", err)
	}
	assertContainsFile(t, filepath.Join(codexDir, "SKILL.md"), "# Demo")
	lock, err := state.LoadLock(filepath.Join(project, "repertoire.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	entry := lock.Skills["demo"]
	if len(entry.Targets) != 1 || entry.Targets[0] != "codex" {
		t.Fatalf("lock targets = %v, want [codex]", entry.Targets)
	}
}

func TestReinstallRefusesEditedDroppedCopyUnlessForced(t *testing.T) {
	project, _, environment := bootstrapEnvironment(t)
	catalogRoot := t.TempDir()
	writeDroppedTargetsCatalogFixture(t, catalogRoot)
	binary := buildRecoveryBinary(t)
	runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "add", catalogRoot, "--name", "local")
	runCommandWithEnv(t, project, environment, binary, "--project", "add", "demo", "--catalog", "local", "--target", "claude", "--target", "codex", "--no-hooks")

	claudeDir := filepath.Join(project, ".claude", "skills", "demo")
	if err := os.WriteFile(filepath.Join(claudeDir, "local.txt"), []byte("my edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshotTrees(t, project)
	output := runCommandWithEnvError(t, project, environment, binary, "--project", "install", "demo", "--target", "codex", "--no-hooks")
	if !strings.Contains(output, "locally modified") || !outputContainsPath(output, claudeDir) {
		t.Fatalf("expected refusal naming %s, got:\n%s", claudeDir, output)
	}
	assertRecoveryTreeUnchanged(t, "edited dropped copy", before, snapshotTrees(t, project))

	runCommandWithEnv(t, project, environment, binary, "--project", "install", "demo", "--target", "codex", "--no-hooks", "--force")
	if _, err := os.Stat(claudeDir); !os.IsNotExist(err) {
		t.Fatalf("forced reinstall kept the dropped claude copy: %v", err)
	}
	assertContainsFile(t, filepath.Join(project, ".codex", "skills", "demo", "SKILL.md"), "# Demo")
}

func TestReinstallKeepsSharedTargetDirectory(t *testing.T) {
	project, _, environment := bootstrapEnvironment(t)
	catalogRoot := t.TempDir()
	writeDroppedTargetsCatalogFixture(t, catalogRoot)
	binary := buildRecoveryBinary(t)
	runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "add", catalogRoot, "--name", "local")
	runCommandWithEnv(t, project, environment, binary, "--project", "add", "demo", "--catalog", "local", "--target", "claude", "--target", "windows", "--no-hooks")

	sharedDir := filepath.Join(project, ".claude", "skills", "demo")
	if _, err := os.Stat(filepath.Join(sharedDir, "SKILL.md")); err != nil {
		t.Fatalf("initial shared copy missing: %v", err)
	}
	runCommandWithEnv(t, project, environment, binary, "--project", "install", "demo", "--target", "windows", "--no-hooks")
	if _, err := os.Stat(filepath.Join(sharedDir, "SKILL.md")); err != nil {
		t.Fatalf("shared directory was removed with the dropped target: %v", err)
	}
	lock, err := state.LoadLock(filepath.Join(project, "repertoire.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	entry := lock.Skills["demo"]
	if len(entry.Targets) != 1 || entry.Targets[0] != "windows" {
		t.Fatalf("lock targets = %v, want [windows]", entry.Targets)
	}
}
