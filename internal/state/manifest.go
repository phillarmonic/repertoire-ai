package state

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/goccy/go-yaml"
)

const (
	SchemaVersion = 1
	ManifestTool  = "https://github.com/phillarmonic/repertoire-ai"
	SchemaURL     = "https://phillarmonic.github.io/repertoire-ai/schema/repertoire.v1.json"
)

// NewManifestHeader returns the editor modeline a newly written manifest
// starts with, so an editor validates the file against the published schema.
func NewManifestHeader() []string {
	return []string{"# yaml-language-server: $schema=" + SchemaURL}
}

// SetHeader replaces the leading comment lines written before the document.
// It is how a command marks a manifest it is creating for the first time.
func (m *Manifest) SetHeader(comments []string) {
	m.header = comments
}

var skillNamePattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

type Manifest struct {
	Catalog      *CatalogDefinition             `yaml:"catalog,omitempty"`
	Requires     *Requires                      `yaml:"requires,omitempty"`
	Catalogs     map[string]CatalogRegistration `yaml:"catalogs,omitempty"`
	Skills       map[string]BootstrapSkill      `yaml:"skills,omitempty"`
	Requirements map[string]Requirement         `yaml:"requirements,omitempty"`
	// Directory is the folder that contains this manifest. Trust key paths
	// are resolved from here. It is runtime state and is not written back.
	Directory string `yaml:"-"`
	Tool      string `yaml:"tool,omitempty"`
	// unknown and header are runtime state: keys and leading comments loaded
	// from the file that the struct does not model. A save writes them back.
	unknown []yaml.MapItem
	header  []string
	Schema  int `yaml:"schema"`
}

type CatalogDefinition struct {
	Skills      map[string]SkillEntry `yaml:"skills"`
	Name        string                `yaml:"name"`
	Description string                `yaml:"description,omitempty"`

	// unknown holds keys this binary does not define, in file order.
	unknown []yaml.MapItem
}

type SkillEntry struct {
	Variants     map[string]string          `yaml:"variants,omitempty"`
	Instructions map[string][]ArtifactEntry `yaml:"instructions,omitempty"`
	Artifacts    map[string][]ArtifactEntry `yaml:"artifacts,omitempty"`
	Path         string                     `yaml:"path"`

	// unknown holds keys this binary does not define, in file order.
	unknown []yaml.MapItem
}

const (
	ArtifactModeCopy            = "copy"
	ArtifactModeMarkdownSection = "markdown-section"
	ArtifactModeJSONMerge       = "json-merge"
)

type ArtifactEntry struct {
	ID          string `yaml:"id"`
	Source      string `yaml:"source"`
	Destination string `yaml:"destination"`
	Mode        string `yaml:"mode"`
	Executable  bool   `yaml:"executable,omitempty"`
}

type CatalogRegistration struct {
	Trust  *CatalogTrust `yaml:"trust,omitempty"`
	Source string        `yaml:"source"`
	Ref    string        `yaml:"ref,omitempty"`

	// unknown holds keys this binary does not define, in file order.
	unknown []yaml.MapItem
}

// Requires names the minimum Repertoire release a manifest needs. A binary
// older than the requirement refuses to read the manifest instead of silently
// writing a shape it does not understand.
type Requires struct {
	Repertoire string `yaml:"repertoire,omitempty"`

	// unknown holds keys this binary does not define, in file order.
	unknown []yaml.MapItem
}

// CatalogTrust names the public keys allowed to speak for one catalog.
// It is omitted when a registration does not certify its catalog.
type CatalogTrust struct {
	Keys []CatalogTrustKey `yaml:"keys"`
}

// CatalogTrustKey is one armored public key file and the fingerprint it must match.
// Path is relative to the manifest directory.
type CatalogTrustKey struct {
	Path        string `yaml:"path"`
	Fingerprint string `yaml:"fingerprint"`
}

type Requirement struct {
	Catalog string   `yaml:"catalog"`
	Targets []string `yaml:"targets,omitempty"`
	// unknown holds keys this binary does not define, in file order.
	unknown []yaml.MapItem
	Hooks   bool `yaml:"hooks,omitempty"`
}

func NewManifest() Manifest {
	return Manifest{
		Schema:       SchemaVersion,
		Tool:         ManifestTool,
		Catalogs:     map[string]CatalogRegistration{},
		Skills:       map[string]BootstrapSkill{},
		Requirements: map[string]Requirement{},
	}
}

func LoadManifest(path string) (Manifest, error) {
	// #nosec G304 -- path is the resolved manifest path
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		manifest := NewManifest()
		manifest.Directory = filepath.Dir(path)
		return manifest, nil
	}
	if err != nil {
		return Manifest{}, fmt.Errorf("read manifest: %w", err)
	}

	manifest := NewManifest()
	if err := yaml.Unmarshal(content, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode manifest: %w", err)
	}
	defaultSkillScopes(manifest.Skills)
	if err := manifest.Validate(); err != nil {
		return Manifest{}, err
	}
	manifest.header = leadingComments(content)
	manifest.Directory = filepath.Dir(path)
	return manifest, nil
}

// leadingComments returns the comment lines at the very top of a file. The
// editor modeline lives there, and a save that dropped it would silently
// disarm the schema hint on the next edit.
func leadingComments(content []byte) []string {
	var comments []string
	for line := range strings.SplitSeq(string(content), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			break
		}
		comments = append(comments, line)
	}
	return comments
}

// collectUnknownKeys returns the entries of a mapping whose key is not in
// known, in the order the file listed them. Values keep their parsed shape,
// and a nested mapping decodes as yaml.MapSlice, which keeps its key order.
func collectUnknownKeys(content []byte, known ...string) ([]yaml.MapItem, error) {
	switch trimmed := strings.TrimSpace(string(content)); trimmed {
	case "", "null", "~":
		return nil, nil
	}
	var items yaml.MapSlice
	if err := yaml.UnmarshalWithOptions(content, &items, yaml.UseOrderedMap()); err != nil {
		return nil, err
	}
	knownKeys := make(map[string]struct{}, len(known))
	for _, key := range known {
		knownKeys[key] = struct{}{}
	}
	var unknown []yaml.MapItem
	for _, item := range items {
		key, ok := item.Key.(string)
		if !ok {
			continue
		}
		if _, exists := knownKeys[key]; !exists {
			unknown = append(unknown, item)
		}
	}
	return unknown, nil
}

func (m *Manifest) UnmarshalYAML(content []byte) error {
	type manifestFields Manifest
	decoded := manifestFields(NewManifest())
	if err := yaml.Unmarshal(content, &decoded); err != nil {
		return err
	}
	unknown, err := collectUnknownKeys(content, "schema", "tool", "requires", "catalog", "catalogs", "skills", "requirements")
	if err != nil {
		return fmt.Errorf("decode manifest: %w", err)
	}
	*m = Manifest(decoded)
	m.unknown = unknown
	return nil
}

func (c *CatalogDefinition) UnmarshalYAML(content []byte) error {
	type catalogFields CatalogDefinition
	var decoded catalogFields
	if err := yaml.Unmarshal(content, &decoded); err != nil {
		return err
	}
	unknown, err := collectUnknownKeys(content, "name", "description", "skills")
	if err != nil {
		return fmt.Errorf("decode catalog: %w", err)
	}
	*c = CatalogDefinition(decoded)
	c.unknown = unknown
	return nil
}

func (e *SkillEntry) UnmarshalYAML(content []byte) error {
	type entryFields SkillEntry
	var decoded entryFields
	if err := yaml.Unmarshal(content, &decoded); err != nil {
		return err
	}
	unknown, err := collectUnknownKeys(content, "path", "variants", "instructions", "artifacts")
	if err != nil {
		return fmt.Errorf("decode catalog skill: %w", err)
	}
	*e = SkillEntry(decoded)
	e.unknown = unknown
	return nil
}

func (r *Requires) UnmarshalYAML(content []byte) error {
	type requiresFields Requires
	var decoded requiresFields
	if err := yaml.Unmarshal(content, &decoded); err != nil {
		return err
	}
	unknown, err := collectUnknownKeys(content, "repertoire")
	if err != nil {
		return fmt.Errorf("decode requires: %w", err)
	}
	*r = Requires(decoded)
	r.unknown = unknown
	return nil
}

func (c *CatalogRegistration) UnmarshalYAML(content []byte) error {
	type registrationFields CatalogRegistration
	var decoded registrationFields
	if err := yaml.Unmarshal(content, &decoded); err != nil {
		return err
	}
	unknown, err := collectUnknownKeys(content, "source", "ref", "trust")
	if err != nil {
		return fmt.Errorf("decode catalog registration: %w", err)
	}
	*c = CatalogRegistration(decoded)
	c.unknown = unknown
	return nil
}

func (r *Requirement) UnmarshalYAML(content []byte) error {
	type requirementFields Requirement
	var decoded requirementFields
	if err := yaml.Unmarshal(content, &decoded); err != nil {
		return err
	}
	unknown, err := collectUnknownKeys(content, "catalog", "targets", "hooks")
	if err != nil {
		return fmt.Errorf("decode requirement: %w", err)
	}
	*r = Requirement(decoded)
	r.unknown = unknown
	return nil
}

func (m Manifest) Marshal() ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	// Encode with a fixed 2-space indent and sequences nested under their
	// parent key so generated manifests keep one consistent indentation
	// style instead of the mixed alignment yaml.v3 produced.
	content, err := yaml.MarshalWithOptions(m, yaml.Indent(2), yaml.IndentSequence(true))
	if err != nil {
		return nil, fmt.Errorf("encode manifest: %w", err)
	}
	return content, nil
}

func (m Manifest) MarshalYAML() (any, error) {
	items := yaml.MapSlice{{Key: "schema", Value: m.Schema}}
	items = appendYAML(items, "tool", m.Tool, true)
	items = appendYAML(items, "requires", m.Requires, true)
	items = appendYAML(items, "catalog", m.Catalog, true)
	items = appendYAML(items, "catalogs", m.Catalogs, true)
	items = appendYAML(items, "skills", m.Skills, true)
	items = appendYAML(items, "requirements", m.Requirements, true)
	return append(items, m.unknown...), nil
}

func (r Requires) MarshalYAML() (any, error) {
	items := yaml.MapSlice{}
	items = appendYAML(items, "repertoire", r.Repertoire, true)
	return append(items, r.unknown...), nil
}

func (c CatalogRegistration) MarshalYAML() (any, error) {
	items := yaml.MapSlice{{Key: "source", Value: c.Source}}
	items = appendYAML(items, "ref", c.Ref, true)
	items = appendYAML(items, "trust", c.Trust, true)
	return append(items, c.unknown...), nil
}

func (c CatalogDefinition) MarshalYAML() (any, error) {
	items := yaml.MapSlice{{Key: "name", Value: c.Name}}
	items = appendYAML(items, "description", c.Description, true)
	items = append(items, yaml.MapItem{Key: "skills", Value: c.Skills})
	return append(items, c.unknown...), nil
}

func (e SkillEntry) MarshalYAML() (any, error) {
	items := yaml.MapSlice{{Key: "path", Value: e.Path}}
	items = appendYAML(items, "variants", e.Variants, true)
	items = appendYAML(items, "instructions", e.Instructions, true)
	items = appendYAML(items, "artifacts", e.Artifacts, true)
	return append(items, e.unknown...), nil
}

func (r Requirement) MarshalYAML() (any, error) {
	items := yaml.MapSlice{{Key: "catalog", Value: r.Catalog}}
	items = appendYAML(items, "targets", r.Targets, true)
	items = appendYAML(items, "hooks", r.Hooks, true)
	return append(items, r.unknown...), nil
}

func appendYAML(items yaml.MapSlice, key string, value any, omitempty bool) yaml.MapSlice {
	if omitempty && yamlEmpty(value) {
		return items
	}
	return append(items, yaml.MapItem{Key: key, Value: value})
}

func yamlEmpty(value any) bool {
	switch typed := value.(type) {
	case string:
		return typed == ""
	case *CatalogDefinition:
		return typed == nil
	case *Requires:
		return typed == nil
	case *CatalogTrust:
		return typed == nil
	case map[string]CatalogRegistration:
		return len(typed) == 0
	case map[string]BootstrapSkill:
		return len(typed) == 0
	case map[string]Requirement:
		return len(typed) == 0
	case map[string]string:
		return len(typed) == 0
	case map[string][]ArtifactEntry:
		return len(typed) == 0
	case []string:
		return len(typed) == 0
	case bool:
		return !typed
	default:
		return value == nil
	}
}

func (m Manifest) Validate() error {
	if m.Schema != SchemaVersion {
		return fmt.Errorf("unsupported repertoire schema %d", m.Schema)
	}
	if m.Requires != nil && m.Requires.Repertoire != "" {
		if _, err := ParseVersion(m.Requires.Repertoire); err != nil {
			return fmt.Errorf("requires.repertoire: %w", err)
		}
	}
	if m.Catalog != nil {
		if err := ValidateName(m.Catalog.Name); err != nil {
			return fmt.Errorf("catalog name: %w", err)
		}
		if len(m.Catalog.Skills) == 0 {
			return errors.New("catalog must declare at least one skill")
		}
		for name, entry := range m.Catalog.Skills {
			if err := ValidateCatalogSkillName(name); err != nil {
				return fmt.Errorf("skill %q: %w", name, err)
			}
			if err := ValidateRelativePath(entry.Path); err != nil {
				return fmt.Errorf("skill %q path: %w", name, err)
			}
			for target, path := range entry.Variants {
				if err := ValidateName(target); err != nil {
					return fmt.Errorf("skill %q variant %q: %w", name, target, err)
				}
				if err := ValidateRelativePath(path); err != nil {
					return fmt.Errorf("skill %q variant %q path: %w", name, target, err)
				}
			}
			usedArtifactIDs := map[string]map[string]string{}
			if err := validateArtifactEntries(name, "instruction", entry.Instructions, usedArtifactIDs); err != nil {
				return err
			}
			if err := validateArtifactEntries(name, "artifact", entry.Artifacts, usedArtifactIDs); err != nil {
				return err
			}
		}
	}
	for name, catalog := range m.Catalogs {
		if err := validateCatalogRegistration(name, catalog); err != nil {
			return err
		}
	}
	if err := validateSkillDeclarations(m.Skills); err != nil {
		return err
	}
	for name, requirement := range m.Requirements {
		if err := ValidateSkillReference(name); err != nil {
			return fmt.Errorf("requirement %q: %w", name, err)
		}
		if err := ValidateName(requirement.Catalog); err != nil {
			return fmt.Errorf("requirement %q catalog: %w", name, err)
		}
	}
	return nil
}

func validateArtifactEntries(
	skillName, kind string,
	entries map[string][]ArtifactEntry,
	usedIDs map[string]map[string]string,
) error {
	for target, artifacts := range entries {
		if err := ValidateName(target); err != nil {
			return fmt.Errorf("skill %q %s target %q: %w", skillName, kind, target, err)
		}
		if usedIDs[target] == nil {
			usedIDs[target] = map[string]string{}
		}
		for _, artifact := range artifacts {
			if err := ValidateName(artifact.ID); err != nil {
				return fmt.Errorf("skill %q %s %q id: %w", skillName, kind, artifact.ID, err)
			}
			if previousKind, exists := usedIDs[target][artifact.ID]; exists {
				return fmt.Errorf(
					"skill %q repeats managed artifact id %q for target %q across %s and %s entries",
					skillName,
					artifact.ID,
					target,
					previousKind,
					kind,
				)
			}
			usedIDs[target][artifact.ID] = kind
			if err := ValidateRelativePath(artifact.Source); err != nil {
				return fmt.Errorf("skill %q %s %q source: %w", skillName, kind, artifact.ID, err)
			}
			if err := ValidateRelativePath(artifact.Destination); err != nil {
				return fmt.Errorf("skill %q %s %q destination: %w", skillName, kind, artifact.ID, err)
			}
			switch artifact.Mode {
			case ArtifactModeCopy, ArtifactModeMarkdownSection, ArtifactModeJSONMerge:
			default:
				return fmt.Errorf("skill %q %s %q has unknown mode %q", skillName, kind, artifact.ID, artifact.Mode)
			}
			if artifact.Executable && artifact.Mode != ArtifactModeCopy {
				return fmt.Errorf("skill %q %s %q can only be executable in copy mode", skillName, kind, artifact.ID)
			}
		}
	}
	return nil
}

func ValidateName(name string) error {
	if len(name) == 0 || len(name) > 64 || !skillNamePattern.MatchString(name) {
		return errors.New("must contain 1-64 lowercase letters, digits, or single hyphens")
	}
	return nil
}

func ValidateCatalogSkillName(name string) error {
	if strings.TrimSpace(name) != name || name == "" {
		return errors.New("skill name is required")
	}
	parts := strings.SplitSeq(name, "/")
	for part := range parts {
		if err := ValidateName(part); err != nil {
			return fmt.Errorf("segment %q: %w", part, err)
		}
	}
	return nil
}

// ValidateSkillReference accepts a short skill name or a namespaced skill ID
// such as github.com/phillarmonic/ai-skills/zensical.
func ValidateSkillReference(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("skill id is required")
	}
	if !strings.Contains(id, "/") {
		return ValidateName(id)
	}
	index := strings.LastIndex(id, "/")
	namespace := id[:index]
	skillName := id[index+1:]
	if namespace == "" {
		return errors.New("skill namespace is required")
	}
	if strings.Contains(namespace, " ") {
		return errors.New("skill namespace must not contain spaces")
	}
	if err := ValidateName(skillName); err != nil {
		return fmt.Errorf("skill name: %w", err)
	}
	return nil
}

func ValidateRelativePath(path string) error {
	cleaned := filepath.Clean(path)
	if filepath.IsAbs(path) || cleaned == "." || cleaned == ".." ||
		strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return errors.New("must be a contained relative path")
	}
	return nil
}
