package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/google/jsonschema-go/jsonschema"
)

// The published manifest schema is part of the public surface: an editor flags
// what Repertoire accepts, and Repertoire accepts what the schema documents.
// These tests hold the two together, using the Go structs and the rule
// constants as the source of truth for key names and allowed values.

const manifestSchemaPath = "../../docs/schema/repertoire.v1.json"

func loadManifestSchema(t *testing.T) (*jsonschema.Schema, *jsonschema.Resolved) {
	t.Helper()
	return loadSchema(t, manifestSchemaPath)
}

func loadSchema(t *testing.T, path string) (*jsonschema.Schema, *jsonschema.Resolved) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	var root jsonschema.Schema
	if uerr := json.Unmarshal(data, &root); uerr != nil {
		t.Fatalf("%s: %v", path, uerr)
	}
	resolved, err := root.Resolve(&jsonschema.ResolveOptions{ValidateDefaults: true})
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return &root, resolved
}

// readDocumentValue lowers a YAML or JSON document to the JSON value the schema
// sees.
func readDocumentValue(t *testing.T, path string) any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	encoded, err := yaml.YAMLToJSON(data)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	var value any
	if err := json.Unmarshal(encoded, &value); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return value
}

func schemaFixturePaths(t *testing.T, format, kind, pattern string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join("testdata", "schema", format, kind, pattern))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) == 0 {
		t.Fatalf("no %s fixtures under testdata/schema/%s/%s", kind, format, kind)
	}
	return matches
}

// TestManifestSchemaAcceptsValidFixtures proves the schema accepts the shapes
// the loader accepts, including this repository's own manifest.
func TestManifestSchemaAcceptsValidFixtures(t *testing.T) {
	_, resolved := loadManifestSchema(t)
	for _, path := range schemaFixturePaths(t, "manifest", "valid", "*.yaml") {
		t.Run(filepath.Base(path), func(t *testing.T) {
			if err := resolved.Validate(readDocumentValue(t, path)); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
		})
	}
	t.Run("repository-repertoire.yaml", func(t *testing.T) {
		path := filepath.Join("..", "..", "repertoire.yaml")
		if err := resolved.Validate(readDocumentValue(t, path)); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	})
}

// TestManifestSchemaRejectsInvalidFixtures pairs each fixture with the schema
// keyword the rule uses, so a fixture that starts failing for another reason,
// or one that unexpectedly passes, names the rule it targets.
func TestManifestSchemaRejectsInvalidFixtures(t *testing.T) {
	_, resolved := loadManifestSchema(t)
	expected := map[string]string{
		"artifact-executable":      "const:",
		"artifact-mode":            "enum:",
		"catalog-empty":            "minProperties:",
		"catalog-name":             "pattern:",
		"catalog-skill-name":       "pattern:",
		"duplicate-targets":        "uniqueItems:",
		"fingerprint":              "pattern:",
		"path-escape":              "not:",
		"registration-credentials": "not:",
		"registration-source":      "required:",
		"requirement-catalog":      "required:",
		"requires-version":         "pattern:",
		"schema-version":           "const:",
		"scope":                    "enum:",
		"skill-key":                "pattern:",
		"skill-path-missing":       "required:",
		"target-name":              "pattern:",
		"trust-empty":              "minItems:",
		"trust-key-path":           "required:",
		"unknown-key":              "additional properties",
	}
	matched := map[string]bool{}
	for _, path := range schemaFixturePaths(t, "manifest", "invalid", "*.yaml") {
		name := strings.TrimSuffix(filepath.Base(path), ".yaml")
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

// TestManifestSchemaMatchesGoTypes walks the yaml tags of the manifest types.
// A tag added without a schema property fails here, and so does a schema
// property that no field writes.
func TestManifestSchemaMatchesGoTypes(t *testing.T) {
	root, _ := loadManifestSchema(t)
	cases := []struct {
		sample     any
		schemaPath string
	}{
		{Manifest{}, "the root object"},
		{CatalogDefinition{}, "$defs/catalog"},
		{SkillEntry{}, "$defs/skillEntry"},
		{ArtifactEntry{}, "$defs/artifactEntry"},
		{CatalogRegistration{}, "$defs/registration"},
		{CatalogTrust{}, "$defs/trust"},
		{CatalogTrustKey{}, "$defs/trustKey"},
		{Requires{}, "$defs/requires"},
		{Requirement{}, "$defs/requirement"},
		{BootstrapSkill{}, "$defs/bootstrapSkill"},
	}
	for _, tc := range cases {
		typ := reflect.TypeOf(tc.sample)
		t.Run(typ.Name(), func(t *testing.T) {
			assertSchemaFields(t, typ, schemaNode(t, root, tc.schemaPath), tc.schemaPath, "yaml")
		})
	}
}

// schemaNode walks a slash-separated path such as $defs/skillEntry or
// properties/projects/additionalProperties.
func schemaNode(t *testing.T, root *jsonschema.Schema, path string) *jsonschema.Schema {
	t.Helper()
	if path == "the root object" {
		return root
	}
	current := root
	parts := strings.Split(path, "/")
	for index := 0; index < len(parts); index++ {
		part := parts[index]
		switch part {
		case "$defs":
			index++
			if index >= len(parts) {
				t.Fatalf("%s: $defs needs a name", path)
			}
			next, ok := current.Defs[parts[index]]
			if !ok || next == nil {
				t.Fatalf("%s: no $defs.%s", path, parts[index])
			}
			current = next
		case "properties":
			index++
			if index >= len(parts) {
				t.Fatalf("%s: properties needs a name", path)
			}
			next, ok := current.Properties[parts[index]]
			if !ok || next == nil {
				t.Fatalf("%s: no property %q", path, parts[index])
			}
			current = next
		case "additionalProperties":
			if current.AdditionalProperties == nil {
				t.Fatalf("%s: no additionalProperties", path)
			}
			current = current.AdditionalProperties
		default:
			t.Fatalf("%s: unsupported path segment %q", path, part)
		}
	}
	return current
}

// assertSchemaFields compares the tagged fields of a struct with the
// properties a schema node declares, in both directions.
func assertSchemaFields(t *testing.T, typ reflect.Type, node *jsonschema.Schema, schemaPath, tagName string) {
	t.Helper()
	fields := map[string]bool{}
	for field := range typ.Fields() {
		if !field.IsExported() {
			continue
		}
		tag, ok := field.Tag.Lookup(tagName)
		if !ok {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" || name == "-" {
			continue
		}
		fields[name] = true
		if _, ok := node.Properties[name]; !ok {
			t.Errorf("%s: %s field %q has no property in %s", typ.Name(), tagName, name, schemaPath)
		}
	}
	for name := range node.Properties {
		if !fields[name] {
			t.Errorf("%s: %s declares %q but no %s field writes it", typ.Name(), schemaPath, name, tagName)
		}
	}
}

// TestManifestSchemaRulesMatchCode keeps the enums and patterns honest about
// the values Repertoire itself defines.
func TestManifestSchemaRulesMatchCode(t *testing.T) {
	root, _ := loadManifestSchema(t)

	version, ok := root.Properties["schema"]
	if !ok || version.Const == nil {
		t.Fatal("schema has no version const")
	}
	number, ok := (*version.Const).(float64)
	if !ok || int(number) != SchemaVersion {
		t.Fatalf("schema version const is %v, want %d", *version.Const, SchemaVersion)
	}

	assertEnum(t, "$defs.artifactEntry mode", root.Defs["artifactEntry"].Properties["mode"].Enum,
		[]string{ArtifactModeCopy, ArtifactModeMarkdownSection, ArtifactModeJSONMerge})
	assertEnum(t, "$defs.bootstrapSkill scope", root.Defs["bootstrapSkill"].Properties["scope"].Enum,
		[]string{BootstrapScopeProject, BootstrapScopeGlobal})

	target, ok := root.Defs["target"]
	if !ok || target.Pattern == "" {
		t.Fatal("schema has no target pattern")
	}
	pattern, err := regexp.Compile(target.Pattern)
	if err != nil {
		t.Fatal(err)
	}
	targets := make([]string, 0, len(bootstrapTargets)+1)
	for name := range bootstrapTargets {
		targets = append(targets, name)
	}
	targets = append(targets, "all")
	slices.Sort(targets)
	for _, name := range targets {
		if !pattern.MatchString(name) {
			t.Errorf("target %q does not match the schema pattern %q", name, target.Pattern)
		}
	}
}

func assertEnum(t *testing.T, label string, got []any, want []string) {
	t.Helper()
	values := make([]string, 0, len(got))
	for _, raw := range got {
		value, ok := raw.(string)
		if !ok {
			t.Fatalf("%s: enum holds %T", label, raw)
		}
		values = append(values, value)
	}
	slices.Sort(values)
	slices.Sort(want)
	if !slices.Equal(values, want) {
		t.Fatalf("%s: schema offers %v, code defines %v", label, values, want)
	}
}
