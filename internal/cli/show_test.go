package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/catalog"
	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func TestWriteSkillShowJSONIsStableObject(t *testing.T) {
	t.Parallel()
	view := sampleShowView()
	var output bytes.Buffer
	if err := writeSkillShow(&output, view, skillListFormatJSON); err != nil {
		t.Fatal(err)
	}
	var decoded skillShowView
	if err := json.Unmarshal(output.Bytes(), &decoded); err != nil {
		t.Fatalf("decode JSON: %v\n%s", err, output.String())
	}
	if decoded.Name != "demo" || decoded.Catalog != "local" || decoded.Origin != "declared" {
		t.Fatalf("JSON object = %+v", decoded)
	}
	if len(decoded.Targets) != 2 || decoded.Targets[0].Status != showCopyIntact || decoded.Targets[1].Status != showCopyModified {
		t.Fatalf("JSON targets = %+v", decoded.Targets)
	}
}

func TestWriteSkillShowTableListsIntegrity(t *testing.T) {
	t.Parallel()
	view := sampleShowView()
	var output bytes.Buffer
	if err := writeSkillShow(&output, view, skillListFormatTable); err != nil {
		t.Fatal(err)
	}
	result := output.String()
	for _, expected := range []string{
		"SKILL", "demo", "CATALOG", "local", "SOURCE", "/catalogs/local",
		"COMMIT", "abc123", "DIGEST", "deadbeef", "ORIGIN", "declared",
		"LOOSE", "true", "CACHE", "present",
		"agents", "/project/.agents/skills/demo", "intact",
		"codex", "/project/.codex/skills/demo", "modified",
	} {
		if !strings.Contains(result, expected) {
			t.Fatalf("table missing %q:\n%s", expected, result)
		}
	}
}

// A skill that declares metadata.version gets a version line right after the
// catalog in both the table and the TSV, and the same value in JSON.
func TestWriteSkillShowPrintsTheVersion(t *testing.T) {
	t.Parallel()
	view := sampleShowView()
	view.Version = "1.4.0"

	var table bytes.Buffer
	if err := writeSkillShow(&table, view, skillListFormatTable); err != nil {
		t.Fatal(err)
	}
	result := table.String()
	if !strings.Contains(result, "VERSION") || !strings.Contains(result, "1.4.0") {
		t.Fatalf("table missing the version line:\n%s", result)
	}
	catalogIndex := strings.Index(result, "CATALOG")
	versionIndex := strings.Index(result, "VERSION")
	sourceIndex := strings.Index(result, "SOURCE")
	if catalogIndex > versionIndex || versionIndex > sourceIndex {
		t.Fatalf("version line is not after the catalog:\n%s", result)
	}

	var tsv bytes.Buffer
	if err := writeSkillShow(&tsv, view, skillListFormatTSV); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tsv.String(), "version\t1.4.0\n") {
		t.Fatalf("TSV missing the version line:\n%s", tsv.String())
	}

	var encoded bytes.Buffer
	if err := writeSkillShow(&encoded, view, skillListFormatJSON); err != nil {
		t.Fatal(err)
	}
	var decoded skillShowView
	if err := json.Unmarshal(encoded.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Version != "1.4.0" {
		t.Fatalf("JSON version = %q", decoded.Version)
	}
}

// A skill without a version prints exactly what the command printed before
// the field existed. The literals are the pre-change output for sampleShowView.
func TestWriteSkillShowWithoutVersionMatchesThePreviousOutput(t *testing.T) {
	t.Parallel()
	view := sampleShowView()

	var table bytes.Buffer
	if err := writeSkillShow(&table, view, skillListFormatTable); err != nil {
		t.Fatal(err)
	}
	wantTable := `SKILL    demo
CATALOG  local
SOURCE   /catalogs/local
REF      main
COMMIT   abc123
DIGEST   deadbeef
ORIGIN   declared
HOOKS    true
LOOSE    true
CACHE    present
TARGET   PATH                          STATUS
agents   /project/.agents/skills/demo  intact
codex    /project/.codex/skills/demo   modified
`
	if table.String() != wantTable {
		t.Fatalf("unversioned table changed:\n%s", table.String())
	}

	var tsv bytes.Buffer
	if err := writeSkillShow(&tsv, view, skillListFormatTSV); err != nil {
		t.Fatal(err)
	}
	wantTSV := "name\tdemo\ncatalog\tlocal\nsource\t/catalogs/local\nref\tmain\ncommit\tabc123\ndigest\tdeadbeef\norigin\tdeclared\nhooks\ttrue\nloose\ttrue\ncatalog_cache\tpresent\ntarget\tagents\t/project/.agents/skills/demo\tintact\ntarget\tcodex\t/project/.codex/skills/demo\tmodified\n"
	if tsv.String() != wantTSV {
		t.Fatalf("unversioned TSV changed:\n%s", tsv.String())
	}
}

func TestWriteSkillShowsMultipleSkills(t *testing.T) {
	t.Parallel()
	first := sampleShowView()
	second := sampleShowView()
	second.Name = "other"
	views := []skillShowView{first, second}

	var jsonOutput bytes.Buffer
	if err := writeSkillShows(&jsonOutput, views, skillListFormatJSON); err != nil {
		t.Fatal(err)
	}
	var decoded []skillShowView
	if err := json.Unmarshal(jsonOutput.Bytes(), &decoded); err != nil {
		t.Fatalf("decode JSON: %v\n%s", err, jsonOutput.String())
	}
	if len(decoded) != 2 || decoded[0].Name != "demo" || decoded[1].Name != "other" {
		t.Fatalf("JSON array = %+v", decoded)
	}

	var tsvOutput bytes.Buffer
	if err := writeSkillShows(&tsvOutput, views, skillListFormatTSV); err != nil {
		t.Fatal(err)
	}
	if strings.Count(tsvOutput.String(), "name\tdemo") != 1 || strings.Count(tsvOutput.String(), "name\tother") != 1 {
		t.Fatalf("TSV blocks:\n%s", tsvOutput.String())
	}

	// A single skill keeps the original single-object JSON shape.
	var single bytes.Buffer
	if err := writeSkillShows(&single, []skillShowView{first}, skillListFormatJSON); err != nil {
		t.Fatal(err)
	}
	var object skillShowView
	if err := json.Unmarshal(single.Bytes(), &object); err != nil {
		t.Fatalf("single JSON should stay an object: %v\n%s", err, single.String())
	}
}

func TestBuildSkillShowViewReportsPerTargetIntegrity(t *testing.T) {
	t.Parallel()
	project := t.TempDir()
	catalogRoot := t.TempDir()
	skillRoot := filepath.Join(catalogRoot, "skills", "demo")
	if err := os.MkdirAll(skillRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("---\nname: demo\ndescription: Test skill\n---\nbody\n")
	if err := os.WriteFile(filepath.Join(skillRoot, "SKILL.md"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catalogRoot, "repertoire.yaml"), []byte("schema: 1\ncatalog:\n  name: local\n  skills:\n    demo:\n      path: skills/demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	digest, err := installer.Digest(skillRoot)
	if err != nil {
		t.Fatal(err)
	}
	agentsPath := filepath.Join(project, ".agents", "skills", "demo")
	codexPath := filepath.Join(project, ".codex", "skills", "demo")
	copySkillDir(t, skillRoot, agentsPath)
	copySkillDir(t, skillRoot, codexPath)
	if writeErr := os.WriteFile(filepath.Join(codexPath, "SKILL.md"), append(content, []byte("edit\n")...), 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}

	manifest := state.NewManifest()
	manifest.Catalogs["local"] = state.CatalogRegistration{Source: catalogRoot}
	lock := state.NewLock()
	lock.Skills["demo"] = state.LockSkill{
		Catalog: "local", Version: "1.4.0", Source: catalogRoot, Commit: "abc123", Digest: digest,
		Origin: state.LockOriginDeclared, Declared: true,
		Targets:       []string{"agents", "codex"},
		Locations:     []string{agentsPath, codexPath},
		TargetDigests: map[string]string{"agents": digest, "codex": digest},
	}
	manager, err := catalog.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	view, err := buildSkillShowView(state.Scope{Root: project}, manifest, lock, "demo", manager)
	if err != nil {
		t.Fatal(err)
	}
	if view.Origin != "declared" || view.CatalogCache != showCachePresent || view.Loose {
		t.Fatalf("view = %+v", view)
	}
	if view.Version != "1.4.0" {
		t.Fatalf("view version = %q", view.Version)
	}
	if len(view.Targets) != 2 {
		t.Fatalf("targets = %+v", view.Targets)
	}
	if view.Targets[0].Name != "agents" || view.Targets[0].Status != showCopyIntact {
		t.Fatalf("agents target = %+v", view.Targets[0])
	}
	if view.Targets[1].Name != "codex" || view.Targets[1].Status != showCopyModified {
		t.Fatalf("codex target = %+v", view.Targets[1])
	}

	_, err = buildSkillShowView(state.Scope{Root: project}, manifest, lock, "missing", manager)
	if err == nil || !strings.Contains(err.Error(), `skill "missing" is not managed in this scope`) {
		t.Fatalf("missing skill error = %v", err)
	}
}

func TestAnnotateShowCatalogNotesAbsentCache(t *testing.T) {
	t.Parallel()
	view := skillShowView{Catalog: "remote"}
	manifest := state.NewManifest()
	manifest.Catalogs["remote"] = state.CatalogRegistration{Source: "https://example.invalid/skills.git"}
	manager, err := catalog.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	annotateShowCatalog(&view, manifest, manager)
	if view.CatalogCache != showCacheAbsent {
		t.Fatalf("cache = %q, want absent", view.CatalogCache)
	}
}

func sampleShowView() skillShowView {
	return skillShowView{
		Name: "demo", Catalog: "local", Source: "/catalogs/local",
		Ref: "main", Commit: "abc123", Digest: "deadbeef",
		Origin: "declared", Hooks: true, Loose: true, CatalogCache: showCachePresent,
		Targets: []skillShowTarget{
			{Name: "agents", Path: "/project/.agents/skills/demo", Status: showCopyIntact},
			{Name: "codex", Path: "/project/.codex/skills/demo", Status: showCopyModified},
		},
	}
}

func copySkillDir(t *testing.T, source, destination string) {
	t.Helper()
	if err := os.MkdirAll(destination, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(source, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(destination, entry.Name()), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
