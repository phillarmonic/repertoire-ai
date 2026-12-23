package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two projects that register different repositories under one catalog name
// must each install from their own repository, whichever project runs first.
func TestCatalogCacheIsKeyedBySourceAndName(t *testing.T) {
	binary := testBinaryPath(t)
	moduleRoot := filepath.Clean(filepath.Join("..", ".."))
	runCommand(t, moduleRoot, "go", "build", "-o", binary, "./cmd/repertoire")

	remoteA := createRemoteCatalog(t, "from-remote-a")
	remoteB := createRemoteCatalog(t, "from-remote-b")

	for _, test := range []struct {
		name  string
		order []string
	}{
		{name: "a then b", order: []string{"a", "b"}},
		{name: "b then a", order: []string{"b", "a"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := testHomeDir(t)
			environment := isolatedEnvironment(home)
			remotes := map[string]string{"a": remoteA, "b": remoteB}
			markers := map[string]string{"a": "from-remote-a", "b": "from-remote-b"}
			projects := map[string]string{}
			for _, key := range test.order {
				project := t.TempDir()
				runCommand(t, project, "git", "init", "-q")
				projects[key] = project
				runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "add", "file://"+remotes[key], "--name", "team", "--ref", "main")
				runCommandWithEnv(t, project, environment, binary, "--project", "add", "demo", "--catalog", "team", "--target", "agents")
				installed := filepath.Join(project, ".agents", "skills", "demo", "SKILL.md")
				content, err := os.ReadFile(installed)
				if err != nil {
					t.Fatalf("project %s installed skill: %v", key, err)
				}
				if !strings.Contains(string(content), markers[key]) {
					t.Fatalf("project %s installed skill has wrong content:\n%s", key, content)
				}
			}
		})
	}
}

func createRemoteCatalog(t *testing.T, marker string) string {
	t.Helper()
	work := createBootstrapCatalog(t, "team", map[string]string{"demo": marker})
	runGit(t, work, "init", "-q", "-b", "main")
	runGit(t, work, "config", "user.email", "test@example.test")
	runGit(t, work, "config", "user.name", "Test")
	runGit(t, work, "add", ".")
	runGit(t, work, "commit", "-qm", "seed")
	remote := filepath.Join(t.TempDir(), "team.git")
	runCommand(t, work, "git", "clone", "-q", "--bare", ".", remote)
	return remote
}

func isolatedEnvironment(home string) []string {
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
	return append(environment,
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, "config"),
		"XDG_CACHE_HOME="+filepath.Join(home, "cache"),
		"APPDATA="+filepath.Join(home, "config"),
		"LOCALAPPDATA="+filepath.Join(home, "cache"),
		"USERPROFILE="+home,
	)
}
