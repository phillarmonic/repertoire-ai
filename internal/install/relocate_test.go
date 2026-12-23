package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func TestRelocateProjectLockRebasesFormerRootAndAcceptsRelativePaths(t *testing.T) {
	t.Parallel()
	currentRoot := filepath.Join(t.TempDir(), "current")
	formerRoot := filepath.Join(t.TempDir(), "former")
	commandDestination := filepath.Join(formerRoot, ".config", "opencode", "command", "demo.md")

	lock := state.NewLock()
	lock.Skills["demo"] = state.LockSkill{
		Targets:   []string{"codex"},
		Locations: []string{filepath.Join(formerRoot, ".codex", "skills", "demo")},
		Artifacts: []state.LockArtifact{
			{ID: "guidance", Target: "codex", Destination: filepath.Join(formerRoot, "AGENTS.md")},
			{ID: "hooks", Target: "codex", Destination: filepath.Join(formerRoot, ".codex", "hooks.json")},
		},
		Commands: []state.LockCommand{{Target: "opencode", Destination: commandDestination}},
	}
	lock.Skills["relative"] = state.LockSkill{
		Targets:   []string{"codex"},
		Locations: []string{".codex/skills/relative"},
		Artifacts: []state.LockArtifact{
			{ID: "guidance", Target: "codex", Destination: "AGENTS.md"},
		},
	}
	lock.Skills["already-here"] = state.LockSkill{
		Targets:   []string{"codex"},
		Locations: []string{filepath.Join(currentRoot, ".codex", "skills", "already-here")},
		Artifacts: []state.LockArtifact{
			{ID: "hooks", Target: "codex", Destination: filepath.Join(currentRoot, ".codex", "hooks.json")},
		},
	}

	if err := RelocateProjectLock(&lock, currentRoot); err != nil {
		t.Fatal(err)
	}

	demo := lock.Skills["demo"]
	if got := demo.Locations[0]; got != filepath.Join(currentRoot, ".codex", "skills", "demo") {
		t.Fatalf("relocated location = %q", got)
	}
	if got := demo.Artifacts[0].Destination; got != filepath.Join(currentRoot, "AGENTS.md") {
		t.Fatalf("relocated markdown destination = %q", got)
	}
	if got := demo.Artifacts[1].Destination; got != filepath.Join(currentRoot, ".codex", "hooks.json") {
		t.Fatalf("relocated JSON destination = %q", got)
	}
	if got := demo.Commands[0].Destination; got != commandDestination {
		t.Fatalf("command destination changed to %q, want user-level path %q", got, commandDestination)
	}

	relative := lock.Skills["relative"]
	if got := relative.Locations[0]; got != filepath.Join(currentRoot, ".codex", "skills", "relative") {
		t.Fatalf("relative location = %q", got)
	}
	if got := relative.Artifacts[0].Destination; got != filepath.Join(currentRoot, "AGENTS.md") {
		t.Fatalf("relative artifact destination = %q", got)
	}

	already := lock.Skills["already-here"]
	if got := already.Locations[0]; got != filepath.Join(currentRoot, ".codex", "skills", "already-here") {
		t.Fatalf("already local location = %q", got)
	}
	if got := already.Artifacts[0].Destination; got != filepath.Join(currentRoot, ".codex", "hooks.json") {
		t.Fatalf("already local destination = %q", got)
	}
}

func TestRelocateProjectLockRefusesCraftedPaths(t *testing.T) {
	t.Parallel()
	formerRoot := filepath.Join(t.TempDir(), "former")
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name        string
		destination func(root string) string
		setup       func(t *testing.T, root string)
		want        string
	}{
		{
			name: "dot-dot relative segment",
			destination: func(string) string {
				return "../outside/victim.txt"
			},
			want: "destination escapes the project root",
		},
		{
			name: "dot-dot through former root",
			destination: func(string) string {
				return filepath.Join(formerRoot, "..", "outside", "victim.txt")
			},
			want: "is not inside the former project root",
		},
		{
			name: "symlinked parent",
			destination: func(root string) string {
				return filepath.Join(root, "link", "victim.txt")
			},
			setup: func(t *testing.T, root string) {
				t.Helper()
				if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			},
			want: "destination traverses symlink",
		},
		{
			name: "unrelated absolute path",
			destination: func(string) string {
				return victim
			},
			want: "is not inside the former project root",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			if test.setup != nil {
				test.setup(t, root)
			}
			lock := state.NewLock()
			lock.Skills["demo"] = state.LockSkill{
				Targets:   []string{"codex"},
				Locations: []string{filepath.Join(formerRoot, ".codex", "skills", "demo")},
				Artifacts: []state.LockArtifact{{
					ID: "guidance", Target: "codex", Destination: test.destination(root),
				}},
			}
			err := RelocateProjectLock(&lock, root)
			if err == nil {
				t.Fatalf("RelocateProjectLock accepted crafted destination %q", test.destination(root))
			}
			if !strings.Contains(err.Error(), `lock entry "demo"`) || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want entry name and %q", err, test.want)
			}
			if err := RemoveArtifacts(lock.Skills["demo"].Artifacts, root, true); err == nil {
				t.Fatal("RemoveArtifacts accepted crafted destination")
			}
			content, readErr := os.ReadFile(victim)
			if readErr != nil || string(content) != "keep\n" {
				t.Fatalf("victim outside root changed: %v, %q", readErr, content)
			}
		})
	}
}

func TestRelocateProjectLockNamesEntryAndRecoveryWhenFormerRootMissing(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	lock := state.NewLock()
	lock.Skills["demo"] = state.LockSkill{
		Targets:   []string{"codex"},
		Locations: []string{filepath.Join(t.TempDir(), "unrelated", "demo")},
	}
	err := RelocateProjectLock(&lock, root)
	if err == nil {
		t.Fatal("RelocateProjectLock accepted a location that cannot be rebased")
	}
	for _, want := range []string{`lock entry "demo"`, "repertoire doctor --reset --yes"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %v, want %q", err, want)
		}
	}
}
