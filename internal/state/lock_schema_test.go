package state

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

// The lock schema describes a file the binary writes. These tests prove the
// published schema accepts what the writer emits, rejects the mistakes an
// editor can catch, and keeps its property names in step with the Go structs.

const lockSchemaPath = "../../docs/schema/repertoire-lock.v1.json"

func loadLockSchema(t *testing.T) (*jsonschema.Schema, *jsonschema.Resolved) {
	t.Helper()
	return loadSchema(t, lockSchemaPath)
}

// TestLockSchemaAcceptsValidFixtures proves the schema accepts the shapes the
// writer emits, including this repository's own lock.
func TestLockSchemaAcceptsValidFixtures(t *testing.T) {
	_, resolved := loadLockSchema(t)
	for _, path := range schemaFixturePaths(t, "lock", "valid", "*.json") {
		t.Run(filepath.Base(path), func(t *testing.T) {
			if err := resolved.Validate(readDocumentValue(t, path)); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
		})
	}
	t.Run("repository-repertoire.lock.json", func(t *testing.T) {
		path := filepath.Join("..", "..", "repertoire.lock.json")
		if err := resolved.Validate(readDocumentValue(t, path)); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	})
}

// TestLockSchemaRejectsInvalidFixtures pairs each fixture with the schema
// keyword the rule uses, so a fixture that starts failing for another reason,
// or one that unexpectedly passes, names the rule it targets.
func TestLockSchemaRejectsInvalidFixtures(t *testing.T) {
	_, resolved := loadLockSchema(t)
	expected := map[string]string{
		"artifact-id":                  "pattern:",
		"artifact-missing-destination": "required:",
		"artifact-mode":                "enum:",
		"command-missing-target":       "required:",
		"digest-shape":                 "pattern:",
		"fingerprint":                  "pattern:",
		"origin":                       "enum:",
		"project-unknown-key":          "additional properties",
		"schema-version":               "const:",
		"skill-key":                    "pattern:",
		"skill-missing-digest":         "required:",
		"skill-unknown-key":            "additional properties",
		"target-digest-shape":          "pattern:",
		"target-name":                  "pattern:",
		"unknown-key":                  "additional properties",
	}
	matched := map[string]bool{}
	for _, path := range schemaFixturePaths(t, "lock", "invalid", "*.json") {
		name := strings.TrimSuffix(filepath.Base(path), ".json")
		t.Run(name, func(t *testing.T) {
			want, ok := expected[name]
			if !ok {
				t.Fatalf("%s: record the rule this fixture targets in expected", path)
			}
			matched[name] = true
			err := resolved.Validate(readDocumentValue(t, path))
			if err == nil {
				t.Fatalf("%s: schema accepted an invalid fixture", path)
			}
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("%s: want %q in the failure, got: %v", path, want, err)
			}
		})
	}
	for name := range expected {
		if !matched[name] {
			t.Errorf("expected invalid fixture %q has no file", name)
		}
	}
}

// TestLockSchemaMatchesGoTypes walks the json tags of the lock types. A tag
// added without a schema property fails here, and so does a schema property
// that no field writes.
func TestLockSchemaMatchesGoTypes(t *testing.T) {
	root, _ := loadLockSchema(t)
	cases := []struct {
		sample     any
		schemaPath string
	}{
		{Lock{}, "the root object"},
		{LockSkill{}, "$defs/lockSkill"},
		{LockProjectArtifacts{}, "$defs/projectArtifacts"},
		{LockArtifact{}, "$defs/artifact"},
		{LockCommand{}, "$defs/command"},
	}
	for _, tc := range cases {
		typ := reflect.TypeOf(tc.sample)
		t.Run(typ.Name(), func(t *testing.T) {
			assertSchemaFields(t, typ, schemaNode(t, root, tc.schemaPath), tc.schemaPath, "json")
		})
	}
}

// TestLockSchemaRulesMatchCode keeps the enums honest about the values the
// loader and installer define.
func TestLockSchemaRulesMatchCode(t *testing.T) {
	root, _ := loadLockSchema(t)

	version, ok := root.Properties["schema"]
	if !ok || version.Const == nil {
		t.Fatal("schema has no version const")
	}
	number, ok := (*version.Const).(float64)
	if !ok || int(number) != SchemaVersion {
		t.Fatalf("schema version const is %v, want %d", *version.Const, SchemaVersion)
	}

	assertEnum(t, "$defs/origin", root.Defs["origin"].Enum,
		[]string{LockOriginDeclared, LockOriginBootstrap, LockOriginAdHoc})
	assertEnum(t, "$defs/artifactMode", root.Defs["artifactMode"].Enum,
		[]string{ArtifactModeCopy, ArtifactModeMarkdownSection, ArtifactModeJSONMerge})
}
