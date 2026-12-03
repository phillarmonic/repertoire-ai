package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func TestInitWritesStarterManifestEndToEnd(t *testing.T) {
	binary := testBinaryPath(t)
	moduleRoot := filepath.Clean(filepath.Join("..", ".."))
	runCommand(t, moduleRoot, "go", "build", "-o", binary, "./cmd/repertoire")

	t.Run("fresh repo writes starter without installing", func(t *testing.T) {
		project, home, environment := bootstrapEnvironment(t)
		seedBuiltinCatalogCache(t, home, map[string]string{
			"demo": "demo-v1",
		})
		output := runCommandWithEnv(t, project, environment, binary, "init")
		if !strings.Contains(output, "created repertoire.yaml") ||
			!strings.Contains(output, "repertoire bootstrap") ||
			!strings.Contains(output, initDocsURL) {
			t.Fatalf("init output:\n%s", output)
		}
		content := readFileForTest(t, filepath.Join(project, "repertoire.yaml"))
		if !strings.HasPrefix(content, "# yaml-language-server: $schema="+state.SchemaURL+"\n") {
			t.Fatalf("fresh manifest does not start with the schema modeline:\n%s", content)
		}
		if !strings.Contains(content, "schema: 1") ||
			!strings.Contains(content, "tool: https://github.com/phillarmonic/repertoire-ai") ||
			!strings.Contains(content, "github.com/phillarmonic/ai-skills/demo:") ||
			!strings.Contains(content, "scope: global") {
			t.Fatalf("created manifest:\n%s", content)
		}
		schema := strings.Index(content, "schema:")
		tool := strings.Index(content, "tool:")
		skills := strings.Index(content, "skills:")
		if schema < 0 || tool < 0 || skills < 0 || schema > tool || tool > skills {
			t.Fatalf("expected schema, then tool, then skills:\n%s", content)
		}
		if _, err := os.Stat(filepath.Join(home, ".codex", "skills", "demo")); !os.IsNotExist(err) {
			t.Fatalf("init installed a skill: %v", err)
		}
		if _, err := os.Stat(filepath.Join(project, ".agents", "skills", "demo")); !os.IsNotExist(err) {
			t.Fatalf("init installed a project skill: %v", err)
		}
	})

	t.Run("existing skills section is refused and --force rewrites", func(t *testing.T) {
		project, home, environment := bootstrapEnvironment(t)
		seedBuiltinCatalogCache(t, home, map[string]string{
			"demo": "demo-v1",
		})
		if err := os.WriteFile(filepath.Join(project, "repertoire.yaml"), []byte(`schema: 1
catalogs:
  company:
    source: /catalogs/company
requirements:
  leftover:
    catalog: company
    targets: [codex]
skills:
  leftover:
    catalog: company
    scope: project
    targets: [agents]
`), 0o644); err != nil {
			t.Fatal(err)
		}
		output := runCommandWithEnvError(t, project, environment, binary, "init")
		if !strings.Contains(output, "already declares skills") {
			t.Fatalf("refuse output:\n%s", output)
		}
		before := readFileForTest(t, filepath.Join(project, "repertoire.yaml"))
		if !strings.Contains(before, "leftover:") {
			t.Fatalf("refused init changed the manifest:\n%s", before)
		}
		output = runCommandWithEnv(t, project, environment, binary, "init", "--force")
		if !strings.Contains(output, "updated repertoire.yaml") {
			t.Fatalf("force output:\n%s", output)
		}
		after := readFileForTest(t, filepath.Join(project, "repertoire.yaml"))
		if !strings.Contains(after, "github.com/phillarmonic/ai-skills/demo:") ||
			!strings.Contains(after, "source: /catalogs/company") ||
			!strings.Contains(after, "leftover:") ||
			strings.Contains(after, "scope: project") {
			t.Fatalf("forced manifest:\n%s", after)
		}
	})

	t.Run("existing catalogs section survives when skills are missing", func(t *testing.T) {
		project, home, environment := bootstrapEnvironment(t)
		seedBuiltinCatalogCache(t, home, map[string]string{
			"demo": "demo-v1",
		})
		if err := os.WriteFile(filepath.Join(project, "repertoire.yaml"), []byte(`schema: 1
catalogs:
  company:
    source: /catalogs/company
requirements:
  leftover:
    catalog: company
    targets: [codex]
`), 0o644); err != nil {
			t.Fatal(err)
		}
		output := runCommandWithEnv(t, project, environment, binary, "init")
		if !strings.Contains(output, "updated repertoire.yaml") {
			t.Fatalf("init with catalogs:\n%s", output)
		}
		content := readFileForTest(t, filepath.Join(project, "repertoire.yaml"))
		if !strings.Contains(content, "source: /catalogs/company") ||
			!strings.Contains(content, "leftover:") ||
			!strings.Contains(content, "github.com/phillarmonic/ai-skills/demo:") {
			t.Fatalf("preserved manifest:\n%s", content)
		}
	})

	t.Run("global flag is rejected", func(t *testing.T) {
		project, _, environment := bootstrapEnvironment(t)
		output := runCommandWithEnvError(t, project, environment, binary, "init", "--global")
		if !strings.Contains(output, "--global is not supported") {
			t.Fatalf("global flag output:\n%s", output)
		}
	})
}

func TestProjectAddKeepsUnknownSkillKeys(t *testing.T) {
	binary := testBinaryPath(t)
	moduleRoot := filepath.Clean(filepath.Join("..", ".."))
	runCommand(t, moduleRoot, "go", "build", "-o", binary, "./cmd/repertoire")

	project, _, environment := bootstrapEnvironment(t)
	catalogRoot := createBootstrapCatalog(t, "local", map[string]string{
		"existing": "v1",
		"other":    "v1",
	})
	manifest := `# yaml-language-server: $schema=https://phillarmonic.github.io/repertoire-ai/schema/repertoire.v1.json
schema: 1
catalogs:
  local:
    source: ` + catalogRoot + `
skills:
  existing:
    catalog: local
    scope: project
    targets: [agents]
    future-key: keep-me
`
	if err := os.WriteFile(filepath.Join(project, "repertoire.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	output := runCommandWithEnv(
		t, project, environment, binary,
		"--project", "add", "other", "--catalog", "local", "--target", "agents", "--no-hooks",
	)
	if !strings.Contains(output, "added other") {
		t.Fatalf("add output:\n%s", output)
	}
	saved := readFileForTest(t, filepath.Join(project, "repertoire.yaml"))
	if !strings.Contains(saved, "future-key: keep-me") {
		t.Fatalf("add dropped the unknown skill key:\n%s", saved)
	}
	if !strings.HasPrefix(saved, "# yaml-language-server: $schema=") {
		t.Fatalf("add dropped the modeline:\n%s", saved)
	}

	t.Run("existing manifest without a modeline keeps its first line", func(t *testing.T) {
		project, _, environment := bootstrapEnvironment(t)
		catalogRoot := createBootstrapCatalog(t, "local", map[string]string{
			"existing": "v1",
			"other":    "v1",
		})
		manifest := `schema: 1
catalogs:
  local:
    source: ` + catalogRoot + `
skills:
  existing:
    catalog: local
    scope: project
    targets: [agents]
`
		if err := os.WriteFile(filepath.Join(project, "repertoire.yaml"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		runCommandWithEnv(
			t, project, environment, binary,
			"--project", "add", "other", "--catalog", "local", "--target", "agents", "--no-hooks",
		)
		saved := readFileForTest(t, filepath.Join(project, "repertoire.yaml"))
		firstLine, _, _ := strings.Cut(saved, "\n")
		if firstLine != "schema: 1" {
			t.Fatalf("add rewrote the first line of a manifest without a modeline:\n%s", saved)
		}
	})
}
