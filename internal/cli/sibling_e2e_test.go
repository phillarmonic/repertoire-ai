package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSiblingCatalogProjectAndGlobalWorkflows(t *testing.T) {
	siblingCatalog, err := filepath.Abs(filepath.Join("..", "..", "..", "ai-skills"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(siblingCatalog, "repertoire.yaml")); err != nil {
		t.Skipf("sibling catalog unavailable: %v", err)
	}
	binary := testBinaryPath(t)
	runCommand(t, filepath.Clean(filepath.Join("..", "..")), "go", "build", "-o", binary, "./cmd/repertoire")

	project := t.TempDir()
	runCommand(t, project, "git", "init", "-q")
	runCommand(t, project, binary, "--project", "catalog", "add", siblingCatalog, "--name", "phillarmonic", "--force")
	runCommand(t, project, binary, "--project", "add", "zensical", "--target", "agents")
	runCommand(t, project, binary, "--project", "update", "zensical")
	runCommand(t, project, binary, "--project", "remove", "zensical")

	home := t.TempDir()
	environment := append(os.Environ(),
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
		"CODEX_HOME="+filepath.Join(home, ".codex"),
	)
	runCommandWithEnv(t, t.TempDir(), environment, binary, "--global", "catalog", "add", siblingCatalog, "--name", "phillarmonic", "--force")
	runCommandWithEnv(t, t.TempDir(), environment, binary, "--global", "install", "zensical", "--target", "agents")
	output := runCommandWithEnv(t, t.TempDir(), environment, binary, "--global", "list")
	entry := ""
	for line := range strings.SplitSeq(output, "\n") {
		if strings.HasPrefix(line, "zensical\tphillarmonic\t") {
			entry = line
			break
		}
	}
	fields := strings.Split(entry, "\t")
	if len(fields) < 4 || fields[0] != "zensical" || fields[1] != "phillarmonic" ||
		fields[len(fields)-2] != "ad-hoc" || fields[len(fields)-1] != "agents" {
		t.Fatalf("unexpected global list: %s", output)
	}
	runCommandWithEnv(t, t.TempDir(), environment, binary, "--global", "remove", "zensical")
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "zensical")); !os.IsNotExist(err) {
		t.Fatalf("global target was not removed: %v", err)
	}
}
