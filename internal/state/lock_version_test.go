package state

import (
	"encoding/json"
	"strings"
	"testing"
)

// A skill that declares no version must write the lock bytes the binary wrote
// before the field existed. The literal is the pre-change output for this
// entry, so a new key, a changed order, or a changed default fails here.
func TestLockWithoutVersionWritesThePreVersionBytes(t *testing.T) {
	t.Parallel()
	lock := NewLock()
	lock.Skills["demo"] = LockSkill{
		Source:    "https://example.test/catalog.git",
		Commit:    "0123456789abcdef0123456789abcdef01234567",
		Digest:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		Catalog:   "company",
		Targets:   []string{"agents"},
		Locations: []string{"/home/andy/.agents/skills/demo"},
		Declared:  true,
	}
	content, err := lock.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "skills": {
    "demo": {
      "origin": "declared",
      "source": "https://example.test/catalog.git",
      "commit": "0123456789abcdef0123456789abcdef01234567",
      "digest": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
      "catalog": "company",
      "targets": [
        "agents"
      ],
      "locations": [
        "/home/andy/.agents/skills/demo"
      ],
      "declared": true
    }
  },
  "schema": 1
}
`
	if string(content) != want {
		t.Fatalf("lock without a version changed:\n%s", content)
	}
}

// A skill that declares metadata.version records it on both the skill entry
// and the project-scoped half of a global skill.
func TestLockRecordsTheSkillVersion(t *testing.T) {
	t.Parallel()
	lock := NewLock()
	lock.Skills["demo"] = LockSkill{
		Source:   "https://example.test/catalog.git",
		Commit:   "0123456789abcdef0123456789abcdef01234567",
		Digest:   "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		Catalog:  "company",
		Version:  "1.4.0",
		Targets:  []string{"agents"},
		Declared: true,
	}
	lock.Projects["/home/andy/project"] = map[string]LockProjectArtifacts{
		"demo": {
			Catalog: "company",
			Version: "1.4.0",
			Source:  "https://example.test/catalog.git",
			Commit:  "0123456789abcdef0123456789abcdef01234567",
			Targets: []string{"agents"},
		},
	}
	content, err := lock.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(content), `"version": "1.4.0"`) != 2 {
		t.Fatalf("lock did not record the version twice:\n%s", content)
	}
	reloaded := NewLock()
	if err := json.Unmarshal(content, &reloaded); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Skills["demo"].Version; got != "1.4.0" {
		t.Fatalf("skill version = %q", got)
	}
	if got := reloaded.Projects["/home/andy/project"]["demo"].Version; got != "1.4.0" {
		t.Fatalf("project version = %q", got)
	}
}
