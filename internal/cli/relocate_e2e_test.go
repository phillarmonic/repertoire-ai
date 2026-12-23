package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func TestProjectLockWorksInCloneAtAnotherPath(t *testing.T) {
	binary := testBinaryPath(t)
	moduleRoot := filepath.Clean(filepath.Join("..", ".."))
	runCommand(t, moduleRoot, "go", "build", "-o", binary, "./cmd/repertoire")

	project, _, environment := bootstrapEnvironment(t)
	catalogRoot := t.TempDir()
	writeGraphifyCatalogFixture(t, catalogRoot, "v1")

	runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "add", catalogRoot, "--name", "graphify")
	runCommandWithEnv(t, project, environment, binary, "--project", "add", "graphify", "--catalog", "graphify", "--target", "codex", "--with-hooks")
	assertContainsFile(t, filepath.Join(project, "AGENTS.md"), "Graphify v1")
	assertContainsFile(t, filepath.Join(project, ".codex", "hooks.json"), "graphify-v1")

	runGit(t, project, "config", "user.email", "test@example.test")
	runGit(t, project, "config", "user.name", "Test")
	runGit(t, project, "add", "repertoire.yaml", "repertoire.lock.json")
	runGit(t, project, "commit", "-qm", "project lock")

	cloneParent := t.TempDir()
	clone := filepath.Join(cloneParent, "moved-clone")
	runGit(t, cloneParent, "clone", "-q", project, clone)

	runCommandWithEnv(t, clone, environment, binary, "bootstrap")
	assertContainsFile(t, filepath.Join(clone, "AGENTS.md"), "Graphify v1")
	assertContainsFile(t, filepath.Join(clone, ".codex", "hooks.json"), "graphify-v1")
	assertContainsFile(t, filepath.Join(clone, ".codex", "skills", "graphify", "SKILL.md"), "Test Graphify skill")

	runCommandWithEnv(t, clone, environment, binary, "--project", "install")
	runCommandWithEnv(t, clone, environment, binary, "--project", "update")
	doctorOutput := runCommandWithEnv(t, clone, environment, binary, "doctor")
	if !strings.Contains(doctorOutput, "no issues found") {
		t.Fatalf("doctor in moved clone:\n%s", doctorOutput)
	}
	// Commands in the clone never touch the checkout that wrote the lock.
	assertContainsFile(t, filepath.Join(project, "AGENTS.md"), "Graphify v1")
	assertContainsFile(t, filepath.Join(project, ".codex", "hooks.json"), "graphify-v1")

	runCommandWithEnv(t, clone, environment, binary, "--project", "remove", "graphify")
	if _, err := os.Stat(filepath.Join(clone, ".codex", "skills", "graphify")); !os.IsNotExist(err) {
		t.Fatalf("skill copy remains after remove: %v", err)
	}
	assertContainsFile(t, filepath.Join(project, "AGENTS.md"), "Graphify v1")
}

func TestCraftedProjectLockCannotTouchOutsideRoot(t *testing.T) {
	binary := testBinaryPath(t)
	moduleRoot := filepath.Clean(filepath.Join("..", ".."))
	runCommand(t, moduleRoot, "go", "build", "-o", binary, "./cmd/repertoire")

	project, _, environment := bootstrapEnvironment(t)
	catalogRoot := t.TempDir()
	writeGraphifyCatalogFixture(t, catalogRoot, "v1")
	runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "add", catalogRoot, "--name", "graphify")
	runCommandWithEnv(t, project, environment, binary, "--project", "add", "graphify", "--catalog", "graphify", "--target", "codex", "--with-hooks")

	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(project, "repertoire.lock.json")
	lock, err := state.LoadLock(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	entry := lock.Skills["graphify"]
	if len(entry.Artifacts) == 0 {
		t.Fatal("fixture has no artifacts")
	}
	entry.Artifacts[0].Destination = victim
	lock.Skills["graphify"] = entry
	if saveErr := state.SaveLock(lockPath, lock); saveErr != nil {
		t.Fatal(saveErr)
	}

	commands := [][]string{
		{"bootstrap"},
		{"--project", "install"},
		{"--project", "update"},
		{"--project", "remove", "graphify"},
		{"doctor"},
	}
	for _, arguments := range commands {
		output := runCommandWithEnvError(t, project, environment, binary, arguments...)
		if !strings.Contains(output, `lock entry "graphify"`) ||
			!strings.Contains(output, "repertoire doctor --reset --yes") {
			t.Fatalf("%v output did not name the entry and recovery command:\n%s", arguments, output)
		}
		if content := readFileForTest(t, victim); content != "keep\n" {
			t.Fatalf("%v changed the path outside the project: %q", arguments, content)
		}
	}

	runCommandWithEnv(t, project, environment, binary, "doctor", "--reset", "--yes")
	if content := readFileForTest(t, victim); content != "keep\n" {
		t.Fatalf("doctor --reset changed the path outside the project: %q", content)
	}
	recovered, err := state.LoadLock(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, artifact := range recovered.Skills["graphify"].Artifacts {
		if !sameTestPath(artifact.Destination, filepath.Join(project, "AGENTS.md")) &&
			!sameTestPath(artifact.Destination, filepath.Join(project, ".codex", "hooks.json")) {
			t.Fatalf("recovered artifact destination = %q, want a path inside %s", artifact.Destination, project)
		}
	}
}
