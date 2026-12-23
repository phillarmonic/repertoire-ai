package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func writeDoctorResetCatalogFixture(t *testing.T, root string) {
	t.Helper()
	for _, name := range []string{"demo", "slash-demo"} {
		if err := os.MkdirAll(filepath.Join(root, "skills", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "project-files"), 0o755); err != nil {
		t.Fatal(err)
	}
	demo := "---\nname: demo\ndescription: Reset demo skill\n---\n\n# Demo\n"
	if err := os.WriteFile(filepath.Join(root, "skills", "demo", "SKILL.md"), []byte(demo), 0o644); err != nil {
		t.Fatal(err)
	}
	slashDemo := "---\nname: slash-demo\ndescription: Run the slash demo\nargument-hint: [target]\ndisable-model-invocation: true\n---\n\n# slash-demo\n\nBody text.\n"
	if err := os.WriteFile(filepath.Join(root, "skills", "slash-demo", "SKILL.md"), []byte(slashDemo), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "project-files", "agents.md"), []byte("## Reset pointer\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `schema: 1
catalog:
  name: local
  skills:
    demo:
      path: skills/demo
      instructions:
        agents:
          - id: guidance
            source: project-files/agents.md
            destination: AGENTS.md
            mode: markdown-section
    slash-demo:
      path: skills/slash-demo
`
	if err := os.WriteFile(filepath.Join(root, "repertoire.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorProjectResetRemovesSlashCommandAndPreservesAgentsText(t *testing.T) {
	project, _, environment := bootstrapEnvironment(t)
	catalogRoot := t.TempDir()
	writeDoctorResetCatalogFixture(t, catalogRoot)
	binary := buildRecoveryBinary(t)

	userText := "# My project\n\nText I wrote.\n"
	if err := os.WriteFile(filepath.Join(project, "AGENTS.md"), []byte(userText), 0o644); err != nil {
		t.Fatal(err)
	}
	runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "add", catalogRoot, "--name", "local")
	runCommandWithEnv(t, project, environment, binary, "--project", "add", "demo", "--catalog", "local", "--target", "agents", "--no-hooks")
	runCommandWithEnv(t, project, environment, binary, "--project", "add", "slash-demo", "--catalog", "local", "--target", "opencode", "--no-hooks")

	commandPath := filepath.Join(project, ".opencode", "command", "slash-demo.md")
	assertContainsFile(t, commandPath, "Run the slash demo")
	assertContainsFile(t, filepath.Join(project, "AGENTS.md"), "Reset pointer", "Text I wrote.")

	runCommandWithEnv(t, project, environment, binary, "doctor", "--reset", "--yes")

	assertContainsFile(t, commandPath, "Run the slash demo", "Body text.", "$ARGUMENTS")
	assertContainsFile(t, filepath.Join(project, "AGENTS.md"), "Reset pointer", "Text I wrote.")
	if agents := readFileForTest(t, filepath.Join(project, "AGENTS.md")); !strings.HasPrefix(agents, userText) {
		t.Fatalf("reset changed text outside managed markers:\n%s", agents)
	}
	// A fresh reinstall after the reset succeeds without --force.
	runCommandWithEnv(t, project, environment, binary, "--project", "install", "slash-demo", "--target", "opencode", "--no-hooks")
	assertContainsFile(t, commandPath, "Run the slash demo")
}

func TestDoctorGlobalResetRemovesSlashCommandAndReinstalls(t *testing.T) {
	project, home, environment := bootstrapEnvironment(t)
	catalogRoot := t.TempDir()
	writeDoctorResetCatalogFixture(t, catalogRoot)
	binary := buildRecoveryBinary(t)

	runCommandWithEnv(t, project, environment, binary, "--global", "catalog", "add", catalogRoot, "--name", "local")
	runCommandWithEnv(t, project, environment, binary, "--global", "add", "slash-demo", "--catalog", "local", "--target", "opencode", "--no-hooks")
	commandPath := filepath.Join(home, "config", "opencode", "command", "slash-demo.md")
	skillDir := filepath.Join(home, "config", "opencode", "skills", "slash-demo")
	assertContainsFile(t, commandPath, "Run the slash demo")

	runCommandWithEnv(t, project, environment, binary, "doctor", "--reset", "--global", "--yes")

	if _, err := os.Stat(commandPath); !os.IsNotExist(err) {
		t.Fatalf("global reset left command file %s: %v", commandPath, err)
	}
	if _, err := os.Stat(skillDir); !os.IsNotExist(err) {
		t.Fatalf("global reset left skill copy %s: %v", skillDir, err)
	}
	// A fresh install after the reset succeeds without --force.
	runCommandWithEnv(t, project, environment, binary, "--global", "catalog", "add", catalogRoot, "--name", "local")
	runCommandWithEnv(t, project, environment, binary, "--global", "add", "slash-demo", "--catalog", "local", "--target", "opencode", "--no-hooks")
	assertContainsFile(t, commandPath, "Run the slash demo")
}

func TestDoctorGlobalResetRemovesProjectPointersAndWarns(t *testing.T) {
	firstProject, home, environment := bootstrapEnvironment(t)
	secondProject := t.TempDir()
	runCommand(t, secondProject, "git", "init", "-q")
	catalogRoot := t.TempDir()
	writeDoctorResetCatalogFixture(t, catalogRoot)
	binary := buildRecoveryBinary(t)

	userTexts := map[string]string{
		firstProject:  "# First\n\nKeep first.\n",
		secondProject: "# Second\n\nKeep second.\n",
	}
	for project, userText := range userTexts {
		if err := os.WriteFile(filepath.Join(project, "AGENTS.md"), []byte(userText), 0o644); err != nil {
			t.Fatal(err)
		}
		writeBootstrapFile(t, project, `schema: 1
catalogs:
  local:
    source: `+catalogRoot+`
skills:
  demo:
    catalog: local
    scope: global
    targets: [agents]
`)
		runCommandWithEnv(t, project, environment, binary, "bootstrap")
		assertContainsFile(t, filepath.Join(project, "AGENTS.md"), "Reset pointer", strings.TrimSpace(userText))
	}

	lockPath := filepath.Join(globalConfigRoot(home), "repertoire.lock.json")
	lock, err := state.LoadLock(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	firstRoot := findLockedProject(t, lock, firstProject)
	secondRoot := findLockedProject(t, lock, secondProject)

	decline := exec.Command(binary, "doctor", "--reset", "--global")
	decline.Dir = firstProject
	decline.Env = environment
	decline.Stdin = strings.NewReader("n\n")
	promptOutput, promptErr := decline.CombinedOutput()
	if promptErr == nil {
		t.Fatalf("declining the reset prompt unexpectedly succeeded:\n%s", promptOutput)
	}
	for _, root := range []string{firstRoot, secondRoot} {
		if !strings.Contains(string(promptOutput), root) {
			t.Fatalf("reset confirmation prompt did not list %s:\n%s", root, promptOutput)
		}
	}

	goneRoot := filepath.Join(t.TempDir(), "gone-project")
	lock.Projects[goneRoot] = map[string]state.LockProjectArtifacts{
		"demo": {Catalog: "local"},
	}
	blockedRoot := ""
	if runtime.GOOS != "windows" {
		blockedRoot = filepath.Join(t.TempDir(), "blocked-project")
		if mkdirErr := os.MkdirAll(blockedRoot, 0o755); mkdirErr != nil {
			t.Fatal(mkdirErr)
		}
		marker := "repertoire:ghost:all:guidance"
		if writeErr := os.WriteFile(
			filepath.Join(blockedRoot, "AGENTS.md"),
			installer.RenderMarkedSection(marker, []byte("## Blocked pointer\n")),
			0o644,
		); writeErr != nil {
			t.Fatal(writeErr)
		}
		lock.Projects[blockedRoot] = map[string]state.LockProjectArtifacts{
			"ghost": {
				Catalog: "local",
				Artifacts: []state.LockArtifact{{
					ID: "guidance", Target: "all", Destination: filepath.Join(blockedRoot, "AGENTS.md"),
					Mode: state.ArtifactModeMarkdownSection, Marker: marker,
				}},
			},
		}
		if chmodErr := os.Chmod(blockedRoot, 0o555); chmodErr != nil {
			t.Fatal(chmodErr)
		}
		t.Cleanup(func() { _ = os.Chmod(blockedRoot, 0o755) })
	}
	if saveErr := state.SaveLock(lockPath, lock); saveErr != nil {
		t.Fatal(saveErr)
	}

	output := runCommandWithEnv(t, firstProject, environment, binary, "doctor", "--reset", "--global", "--yes")
	if !strings.Contains(output, "warning") || !strings.Contains(output, goneRoot) {
		t.Fatalf("reset did not warn about the vanished project %s:\n%s", goneRoot, output)
	}
	if blockedRoot != "" && (!strings.Contains(output, "warning") || !strings.Contains(output, blockedRoot)) {
		t.Fatalf("reset did not warn about the unwritable project %s:\n%s", blockedRoot, output)
	}
	for project, want := range userTexts {
		if got := readFileForTest(t, filepath.Join(project, "AGENTS.md")); got != want {
			t.Fatalf("%s AGENTS.md after global reset = %q, want %q", project, got, want)
		}
	}
	if _, statErr := os.Stat(filepath.Join(home, ".agents", "skills", "demo")); !os.IsNotExist(statErr) {
		t.Fatalf("global reset left the global skill copy: %v", statErr)
	}
}
