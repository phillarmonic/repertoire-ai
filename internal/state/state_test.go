package state

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestRoundTripAndValidation(t *testing.T) {
	t.Parallel()
	manifest := NewManifest()
	manifest.Catalog = &CatalogDefinition{
		Name: "example",
		Skills: map[string]SkillEntry{
			"code-reviewer": {
				Path:     "skills/code-reviewer",
				Variants: map[string]string{"codex": "platforms/codex"},
				Instructions: map[string][]ArtifactEntry{
					"codex": {{
						ID: "guidance", Source: "platforms/codex/agents.md",
						Destination: "AGENTS.md", Mode: ArtifactModeMarkdownSection,
					}},
				},
				Artifacts: map[string][]ArtifactEntry{
					"codex": {{
						ID: "hooks", Source: "platforms/codex/hooks.json",
						Destination: ".codex/hooks.json", Mode: ArtifactModeJSONMerge,
					}},
				},
			},
		},
	}
	manifest.Catalogs["private"] = CatalogRegistration{Source: "git@example.test:org/skills.git", Ref: "main"}
	manifest.Skills["github.com/phillarmonic/ai-skills/zensical"] = BootstrapSkill{Scope: BootstrapScopeGlobal}
	manifest.Skills["shared-helpers"] = BootstrapSkill{
		Catalog: "private",
		Scope:   BootstrapScopeProject,
		Targets: []string{"agents"},
		Hooks:   true,
	}
	manifest.Requirements["code-reviewer"] = Requirement{Catalog: "example", Targets: []string{"codex"}}

	first, err := manifest.Marshal()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(first), "tool: https://github.com/phillarmonic/repertoire-ai\n") {
		t.Fatalf("manifest marker missing:\n%s", first)
	}
	assertYAMLKeyOrder(t, string(first), "schema:", "tool:", "catalog:", "catalogs:", "skills:", "requirements:")
	path := filepath.Join(t.TempDir(), "repertoire.yaml")
	if writeErr := WriteFileAtomic(path, first, 0o644); writeErr != nil {
		t.Fatalf("write: %v", writeErr)
	}
	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	second, err := loaded.Marshal()
	if err != nil {
		t.Fatalf("marshal loaded: %v", err)
	}
	if string(first) != string(second) {
		t.Fatalf("manifest is not deterministic:\n%s\n%s", first, second)
	}

	loaded.Catalog.Skills["escape"] = SkillEntry{Path: "../escape"}
	if _, err := loaded.Marshal(); err == nil {
		t.Fatal("expected escaping path to fail")
	}
}

func TestLoadManifestAcceptsLegacyFileWithoutToolMarker(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "repertoire.yaml")
	content := `schema: 1
catalog:
  name: example
  skills:
    demo:
      path: skills/demo
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest, err := LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Tool != ManifestTool {
		t.Fatalf("legacy manifest default tool marker = %q", manifest.Tool)
	}
}

func TestLoadManifestDefaultsSkillScopes(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "repertoire.yaml")
	content := `schema: 1
skills:
  demo:
    targets: [codex]
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest, err := LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Skills["demo"].Scope != BootstrapScopeGlobal {
		t.Fatalf("default skill scope = %q", manifest.Skills["demo"].Scope)
	}
}

func TestCatalogTrustRoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "repertoire.yaml")
	content := []byte(`schema: 1
catalogs:
  company:
    source: git@example.test:org/skills.git
    ref: main
    trust:
      keys:
        - path: keys/company.asc
          fingerprint: ABCDEF0123456789ABCDEF0123456789ABCDEF01
`)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.Schema != SchemaVersion {
		t.Fatalf("schema = %d", loaded.Schema)
	}
	registration := loaded.Catalogs["company"]
	if registration.Trust == nil || len(registration.Trust.Keys) != 1 {
		t.Fatalf("trust keys = %#v", registration.Trust)
	}
	key := registration.Trust.Keys[0]
	if key.Path != "keys/company.asc" || key.Fingerprint != "ABCDEF0123456789ABCDEF0123456789ABCDEF01" {
		t.Fatalf("trust key = %#v", key)
	}
	encoded, err := loaded.Marshal()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	again, err := loadManifestBytes(t, encoded)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	second, err := again.Marshal()
	if err != nil {
		t.Fatalf("marshal reloaded: %v", err)
	}
	if string(encoded) != string(second) {
		t.Fatalf("trust block is not stable:\n%s\n%s", encoded, second)
	}
	if !strings.Contains(string(encoded), "fingerprint: ABCDEF0123456789ABCDEF0123456789ABCDEF01\n") {
		t.Fatalf("fingerprint missing:\n%s", encoded)
	}
}

func TestCatalogRegistrationWithoutTrustStaysUnchanged(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "repertoire.yaml")
	content := []byte(`schema: 1
catalogs:
  company:
    source: git@example.test:org/skills.git
    ref: main
`)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	registration := loaded.Catalogs["company"]
	if registration.Source != "git@example.test:org/skills.git" || registration.Ref != "main" || registration.Trust != nil {
		t.Fatalf("registration = %#v", registration)
	}
	encoded, err := loaded.Marshal()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(encoded), "trust:") {
		t.Fatalf("trust block leaked into registration without trust:\n%s", encoded)
	}
}

func TestCatalogTrustRejectsInvalidKeys(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "empty path",
			body: "schema: 1\ncatalogs:\n  company:\n    source: git@example.test:org/skills.git\n    trust:\n      keys:\n        - path: \"\"\n          fingerprint: ABCDEF\n",
			want: "empty path",
		},
		{
			name: "empty fingerprint",
			body: "schema: 1\ncatalogs:\n  company:\n    source: git@example.test:org/skills.git\n    trust:\n      keys:\n        - path: keys/company.asc\n          fingerprint: \"\"\n",
			want: "empty fingerprint",
		},
		{
			name: "escaping path",
			body: "schema: 1\ncatalogs:\n  company:\n    source: git@example.test:org/skills.git\n    trust:\n      keys:\n        - path: ../keys/company.asc\n          fingerprint: ABCDEF\n",
			want: "escapes the manifest directory",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "repertoire.yaml")
			if err := os.WriteFile(path, []byte(test.body), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadManifest(path); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func loadManifestBytes(t *testing.T, content []byte) (Manifest, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "repertoire.yaml")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadManifest(path)
}

func TestLoadManifestRejectsInvalidSkillDeclarations(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		want string
	}{
		{name: "scope", body: "schema: 1\nskills:\n  demo:\n    scope: elsewhere\n", want: "scope must be"},
		{name: "target", body: "schema: 1\nskills:\n  demo:\n    targets: [unknown]\n", want: "unknown target"},
		{name: "credentials", body: "schema: 1\ncatalogs:\n  private:\n    source: https://token@example.test/skills.git\n", want: "embedded credentials"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "repertoire.yaml")
			if err := os.WriteFile(path, []byte(test.body), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadManifest(path); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestCatalogRejectsUnsafeVariantAndArtifactDeclarations(t *testing.T) {
	t.Parallel()
	base := func() Manifest {
		manifest := NewManifest()
		manifest.Catalog = &CatalogDefinition{
			Name: "example",
			Skills: map[string]SkillEntry{
				"graphify": {Path: "skills/graphify"},
			},
		}
		return manifest
	}
	variant := base()
	entry := variant.Catalog.Skills["graphify"]
	entry.Variants = map[string]string{"codex": "../escape"}
	variant.Catalog.Skills["graphify"] = entry
	if err := variant.Validate(); err == nil || !strings.Contains(err.Error(), "contained relative path") {
		t.Fatalf("unsafe variant error = %v", err)
	}

	artifact := base()
	entry = artifact.Catalog.Skills["graphify"]
	entry.Artifacts = map[string][]ArtifactEntry{
		"codex": {{
			ID: "hooks", Source: "hooks.json", Destination: "../../escape", Mode: ArtifactModeJSONMerge,
		}},
	}
	artifact.Catalog.Skills["graphify"] = entry
	if err := artifact.Validate(); err == nil || !strings.Contains(err.Error(), "contained relative path") {
		t.Fatalf("unsafe artifact error = %v", err)
	}

	instruction := base()
	entry = instruction.Catalog.Skills["graphify"]
	entry.Instructions = map[string][]ArtifactEntry{
		"codex": {{
			ID: "guidance", Source: "../escape", Destination: "AGENTS.md", Mode: ArtifactModeMarkdownSection,
		}},
	}
	instruction.Catalog.Skills["graphify"] = entry
	if err := instruction.Validate(); err == nil || !strings.Contains(err.Error(), "contained relative path") {
		t.Fatalf("unsafe instruction error = %v", err)
	}

	duplicate := base()
	entry = duplicate.Catalog.Skills["graphify"]
	entry.Instructions = map[string][]ArtifactEntry{
		"codex": {{
			ID: "managed", Source: "agents.md", Destination: "AGENTS.md", Mode: ArtifactModeMarkdownSection,
		}},
	}
	entry.Artifacts = map[string][]ArtifactEntry{
		"codex": {{
			ID: "managed", Source: "hooks.json", Destination: ".codex/hooks.json", Mode: ArtifactModeJSONMerge,
		}},
	}
	duplicate.Catalog.Skills["graphify"] = entry
	if err := duplicate.Validate(); err == nil || !strings.Contains(err.Error(), "across instruction and artifact") {
		t.Fatalf("duplicate managed id error = %v", err)
	}
}

func TestCatalogSkillNamesAllowQualifiedSegments(t *testing.T) {
	t.Parallel()
	manifest := NewManifest()
	manifest.Catalog = &CatalogDefinition{
		Name: "example",
		Skills: map[string]SkillEntry{
			"phillarmonkey/code": {Path: "skills/code"},
		},
	}
	if err := manifest.Validate(); err != nil {
		t.Fatalf("qualified catalog skill name should validate: %v", err)
	}

	manifest.Catalog.Skills["Bad_Vendor/code"] = SkillEntry{Path: "skills/bad"}
	if err := manifest.Validate(); err == nil {
		t.Fatal("expected invalid qualified catalog skill name to fail")
	}
}

func TestManifestMarshalKeyOrder(t *testing.T) {
	t.Parallel()
	manifest := NewManifest()
	manifest.Skills["demo"] = BootstrapSkill{Scope: BootstrapScopeGlobal}
	content, err := manifest.Marshal()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	assertYAMLKeyOrder(t, string(content), "schema:", "tool:", "skills:")
}

func assertYAMLKeyOrder(t *testing.T, content string, keys ...string) {
	t.Helper()
	previous := -1
	previousKey := ""
	for _, key := range keys {
		index := strings.Index(content, "\n"+key)
		if strings.HasPrefix(content, key) {
			index = 0
		} else if index >= 0 {
			index++
		}
		if index < 0 {
			t.Fatalf("missing top-level %q:\n%s", key, content)
		}
		if previous >= 0 && index < previous {
			t.Fatalf("%q appears before %q:\n%s", key, previousKey, content)
		}
		previous = index
		previousKey = key
	}
}

func TestLockMarshalDeterministic(t *testing.T) {
	t.Parallel()
	lock := NewLock()
	lock.Skills["z"] = LockSkill{Catalog: "z", Commit: "1", Digest: "a"}
	lock.Skills["a"] = LockSkill{Catalog: "a", Commit: "2", Digest: "b"}
	first, err := lock.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	second, err := lock.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) || !strings.HasSuffix(string(first), "\n") {
		t.Fatal("lock encoding is not deterministic")
	}
}

func TestLockOriginsRemainBackwardCompatible(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "repertoire.lock.json")
	legacy := `{
  "schema": 1,
  "skills": {
    "declared": {"declared": true},
    "loose": {"declared": false}
  }
}
`
	if err := os.WriteFile(path, []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	lock, err := LoadLock(path)
	if err != nil {
		t.Fatal(err)
	}
	if lock.Skills["declared"].EffectiveOrigin() != LockOriginDeclared {
		t.Fatalf("legacy declared origin = %q", lock.Skills["declared"].EffectiveOrigin())
	}
	if lock.Skills["loose"].EffectiveOrigin() != LockOriginAdHoc {
		t.Fatalf("legacy loose origin = %q", lock.Skills["loose"].EffectiveOrigin())
	}
	if lock.Skills["declared"].CommitFingerprint != "" || lock.Skills["declared"].DigestFingerprint != "" {
		t.Fatal("legacy lock invented fingerprint fields")
	}
	lock.Skills["bootstrapped"] = LockSkill{Origin: LockOriginBootstrap}
	content, err := lock.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), `"origin": "bootstrap"`) {
		t.Fatalf("bootstrap origin missing from lock:\n%s", content)
	}
	if strings.Contains(string(content), "fingerprint") {
		t.Fatalf("empty fingerprints were written:\n%s", content)
	}
	lock.Skills["declared"] = LockSkill{
		CommitFingerprint: "ABCDEF0123456789ABCDEF0123456789ABCDEF01",
		DigestFingerprint: "0123456789ABCDEF0123456789ABCDEF01234567",
	}
	lock.Projects["/work"] = map[string]LockProjectArtifacts{
		"declared": {
			CommitFingerprint: "ABCDEF0123456789ABCDEF0123456789ABCDEF01",
			DigestFingerprint: "0123456789ABCDEF0123456789ABCDEF01234567",
		},
	}
	content, err = lock.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	reloaded := NewLock()
	if err := json.Unmarshal(content, &reloaded); err != nil {
		t.Fatal(err)
	}
	skill := reloaded.Skills["declared"]
	project := reloaded.Projects["/work"]["declared"]
	if skill.CommitFingerprint != lock.Skills["declared"].CommitFingerprint || skill.DigestFingerprint != lock.Skills["declared"].DigestFingerprint {
		t.Fatalf("skill fingerprints = %s %s", skill.CommitFingerprint, skill.DigestFingerprint)
	}
	if project.CommitFingerprint != skill.CommitFingerprint || project.DigestFingerprint != skill.DigestFingerprint {
		t.Fatalf("project fingerprints = %s %s", project.CommitFingerprint, project.DigestFingerprint)
	}
}

func TestResolveScope(t *testing.T) {
	t.Parallel()
	project := t.TempDir()
	if err := exec.Command("git", "-C", project, "init", "-q").Run(); err != nil {
		t.Fatalf("git init: %v", err)
	}
	nested := filepath.Join(project, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(t.TempDir(), "config")
	scope, err := ResolveScope(ScopeOptions{Directory: nested, ConfigDir: config})
	if err != nil {
		t.Fatal(err)
	}
	if !scope.Global || scope.Root != config {
		t.Fatalf("unexpected default global scope: %+v", scope)
	}

	projectRoot, err := filepath.EvalSymlinks(project)
	if err != nil {
		t.Fatal(err)
	}
	scope, err = ResolveScope(ScopeOptions{Project: true, Directory: nested})
	if err != nil {
		t.Fatal(err)
	}
	if scope.Global || scope.Root != projectRoot {
		t.Fatalf("unexpected project scope: %+v", scope)
	}

	scope, err = ResolveScope(ScopeOptions{Global: true, Directory: nested, ConfigDir: config})
	if err != nil {
		t.Fatal(err)
	}
	if !scope.Global || scope.Root != config {
		t.Fatalf("unexpected global scope: %+v", scope)
	}
	if _, err := ResolveScope(ScopeOptions{Global: true, Project: true}); err == nil {
		t.Fatal("expected conflicting flags to fail")
	}
	if _, err := ResolveScope(ScopeOptions{Project: true, Directory: t.TempDir()}); err == nil {
		t.Fatal("expected --project outside a Git worktree to fail")
	}
}

func TestAtomicWritePreservesExistingFileOnValidationFailure(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "repertoire.yaml")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	invalid := NewManifest()
	invalid.Schema = 99
	if err := SaveManifest(path, invalid); err == nil {
		t.Fatal("expected validation failure")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "original" {
		t.Fatalf("existing content changed: %q", content)
	}
}

func TestManifestSaveKeepsUnknownKeysAndComments(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "repertoire.yaml")
	content := `# yaml-language-server: $schema=https://phillarmonic.github.io/repertoire-ai/schema/repertoire.v1.json
schema: 1
future-top: keep
catalog:
  name: example
  future-catalog: keep
  skills:
    demo:
      path: skills/demo
      future-entry: keep
catalogs:
  company:
    source: /catalogs/company
    future-registration: keep
skills:
  demo:
    catalog: company
    scope: project
    future-skill:
      zeta: 1
      alpha: 2
requirements:
  demo:
    catalog: company
    future-requirement: keep
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if saveErr := SaveManifest(path, loaded); saveErr != nil {
		t.Fatalf("save: %v", saveErr)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(saved)
	if !strings.HasPrefix(text, "# yaml-language-server: $schema=") {
		t.Fatalf("modeline is not the first line:\n%s", text)
	}
	for _, want := range []string{
		"future-top: keep",
		"future-catalog: keep",
		"future-entry: keep",
		"future-registration: keep",
		"future-skill:",
		"future-requirement: keep",
		"zeta: 1",
		"alpha: 2",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("saved manifest lost %q:\n%s", want, text)
		}
	}
	zeta := strings.Index(text, "zeta: 1")
	alpha := strings.Index(text, "alpha: 2")
	if zeta < 0 || alpha < 0 || zeta > alpha {
		t.Fatalf("unknown mapping lost its key order:\n%s", text)
	}
}

func TestManifestSaveWithoutUnknownContentIsUnchanged(t *testing.T) {
	t.Parallel()
	manifest := NewManifest()
	manifest.Catalogs["company"] = CatalogRegistration{Source: "/catalogs/company", Ref: "main"}
	manifest.Skills["demo"] = BootstrapSkill{
		Catalog: "company",
		Scope:   BootstrapScopeProject,
		Targets: []string{"agents"},
	}
	manifest.Requirements["demo"] = Requirement{Catalog: "company", Targets: []string{"agents"}}
	before, err := manifest.Marshal()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	path := filepath.Join(t.TempDir(), "repertoire.yaml")
	if writeErr := WriteFileAtomic(path, before, 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if saveErr := SaveManifest(path, loaded); saveErr != nil {
		t.Fatalf("save: %v", saveErr)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("save changed a manifest with nothing unknown:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}
