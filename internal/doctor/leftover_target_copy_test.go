package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/phillarmonic/repertoire-ai/internal/state"
)

// A lock written after dropping a target in v1.13.0 could leave the old copy
// on disk. Doctor reports the leftover when its content matches the locked
// digest, and leaves the directory in place in both report and fix mode.
func TestDoctorLeftoverTargetCopyIsReportedAndKept(t *testing.T) {
	skillRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(skillRoot, "SKILL.md"), []byte("---\nname: demo\ndescription: Test\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	digest, err := installer.Digest(skillRoot)
	if err != nil {
		t.Fatal(err)
	}
	resolved := installer.ResolvedSkill{Name: "demo", Root: skillRoot, Digest: digest}
	env := doctorEnvironment(t, resolved)
	targets, err := installer.ResolveTargets(env.ProjectScope, []string{"claude", "codex"}, "")
	if err != nil {
		t.Fatal(err)
	}
	locations, digests, err := installer.SkillWithDigests(resolved, targets, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(locations) != 2 {
		t.Fatalf("locations = %v", locations)
	}
	leftover := filepath.Join(env.ProjectScope.Root, ".claude", "skills", "demo")

	// The lock lists only codex even though the claude copy is still on disk.
	env.ProjectLock.Skills["demo"] = state.LockSkill{
		Catalog: "test", Targets: []string{"codex"},
		Locations:     []string{filepath.Join(env.ProjectScope.Root, ".codex", "skills", "demo")},
		TargetDigests: map[string]string{"codex": digests["codex"]},
		Digest:        digest,
	}
	if saveErr := env.saveProjectLock(); saveErr != nil {
		t.Fatal(saveErr)
	}

	report, err := Run(env, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Issues) != 1 || report.Issues[0].Check != "leftover-target-copy" ||
		report.Issues[0].Scope != scopeProject || report.Issues[0].Subject != leftover ||
		!strings.Contains(report.Issues[0].Detail, "claude") {
		t.Fatalf("report = %+v", report.Issues)
	}

	fixed, err := Run(env, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(fixed.Fixed) != 0 || len(fixed.Issues) != 1 || fixed.Issues[0].Check != "leftover-target-copy" {
		t.Fatalf("fix = %+v / %+v", fixed.Fixed, fixed.Issues)
	}
	if _, statErr := os.Stat(filepath.Join(leftover, "SKILL.md")); statErr != nil {
		t.Fatalf("doctor removed the leftover copy: %v", statErr)
	}

	if removeErr := os.RemoveAll(leftover); removeErr != nil {
		t.Fatal(removeErr)
	}
	clean, err := Run(env, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(clean.Issues) != 0 {
		t.Fatalf("clean report = %+v", clean.Issues)
	}
}
