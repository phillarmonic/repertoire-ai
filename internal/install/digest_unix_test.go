//go:build !windows

package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

const (
	goldenFixtureDigest = "102cf033a54fe262fc07d59de03411e0d9de5b3f6f9abab81b18847acf19f668"
	goldenSkillContent  = "---\nname: fixture\ndescription: Digest fixture\n---\nbody\n"
	goldenRunContent    = "#!/bin/sh\necho ok\n"
	goldenInnerContent  = "nested\n"
)

func withUmask(t *testing.T, mask int, create func()) {
	t.Helper()
	previous := syscall.Umask(mask)
	defer syscall.Umask(previous)
	create()
}

func createDigestFixture(t *testing.T, root string) {
	t.Helper()
	for _, directory := range []string{root, filepath.Join(root, "scripts"), filepath.Join(root, "notes")} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFixtureFile(t, filepath.Join(root, "SKILL.md"), goldenSkillContent, 0o644)
	writeFixtureFile(t, filepath.Join(root, "scripts", "run.sh"), goldenRunContent, 0o755)
	writeFixtureFile(t, filepath.Join(root, "notes", "inner.txt"), goldenInnerContent, 0o644)
	if err := os.Symlink("SKILL.md", filepath.Join(root, "latest.md")); err != nil {
		t.Fatal(err)
	}
}

func writeFixtureFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func TestDigestMatchesGoldenFromUmask022(t *testing.T) {
	root := filepath.Join(t.TempDir(), "fixture")
	withUmask(t, 0o022, func() {
		createDigestFixture(t, root)
	})
	digest, err := Digest(root)
	if err != nil {
		t.Fatal(err)
	}
	if digest != goldenFixtureDigest {
		t.Fatalf("digest = %s, want golden %s", digest, goldenFixtureDigest)
	}
}

func TestDigestIsIndependentOfUmask(t *testing.T) {
	digests := map[int]string{}
	for _, mask := range []int{0o022, 0o002, 0o077} {
		root := filepath.Join(t.TempDir(), "fixture")
		withUmask(t, mask, func() {
			createDigestFixture(t, root)
		})
		digest, err := Digest(root)
		if err != nil {
			t.Fatal(err)
		}
		digests[mask] = digest
	}
	for _, mask := range []int{0o002, 0o077} {
		if digests[mask] != digests[0o022] {
			t.Fatalf("umask %03o digest = %s, want %s from umask 022", mask, digests[mask], digests[0o022])
		}
	}
}

func TestDigestChangesWithByteOrExecuteBit(t *testing.T) {
	root := filepath.Join(t.TempDir(), "fixture")
	withUmask(t, 0o022, func() {
		createDigestFixture(t, root)
	})
	before, err := Digest(root)
	if err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(root, "SKILL.md")
	writeFixtureFile(t, skillPath, goldenSkillContent+"changed\n", 0o644)
	afterByte, err := Digest(root)
	if err != nil {
		t.Fatal(err)
	}
	if afterByte == before {
		t.Fatal("changing a file byte did not change the digest")
	}
	writeFixtureFile(t, skillPath, goldenSkillContent, 0o644)
	scriptPath := filepath.Join(root, "scripts", "run.sh")
	if chmodErr := os.Chmod(scriptPath, 0o644); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	afterChmod, err := Digest(root)
	if err != nil {
		t.Fatal(err)
	}
	if afterChmod == before {
		t.Fatal("changing the execute bit did not change the digest")
	}
	if chmodErr := os.Chmod(scriptPath, 0o755); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	restored, err := Digest(root)
	if err != nil {
		t.Fatal(err)
	}
	if restored != before {
		t.Fatalf("restored digest = %s, want %s", restored, before)
	}
}

func TestLegacyUmask002LockedCopyIsNotLocallyModified(t *testing.T) {
	source := filepath.Join(t.TempDir(), "fixture")
	var legacy string
	withUmask(t, 0o002, func() {
		createDigestFixture(t, source)
		var err error
		legacy, err = legacyDigest(source)
		if err != nil {
			t.Fatal(err)
		}
	})
	canonical, err := Digest(source)
	if err != nil {
		t.Fatal(err)
	}
	if canonical == legacy {
		t.Fatal("umask 002 fixture should have a different legacy digest")
	}
	targets := []Target{{Name: "agents", Root: filepath.Join(t.TempDir(), "targets")}}
	resolved := ResolvedSkill{Name: "fixture", Root: source, Digest: canonical}
	var locations []string
	withUmask(t, 0o002, func() {
		locations, _, err = SkillWithDigests(resolved, targets, nil, false)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(locations) != 1 {
		t.Fatalf("locations = %v", locations)
	}
	installed := locations[0]
	installedLegacy, err := legacyDigest(installed)
	if err != nil {
		t.Fatal(err)
	}
	if installedLegacy != legacy {
		t.Fatalf("installed legacy digest = %s, want %s", installedLegacy, legacy)
	}
	exists, matches, err := DigestMatches(installed, map[string]bool{legacy: true})
	if err != nil || !exists || !matches {
		t.Fatalf("legacy locked copy match = %v, %v, %v", exists, matches, err)
	}
	previous := &state.LockSkill{Digest: legacy, TargetDigests: map[string]string{"agents": legacy}}
	plans, err := PlanSkill(resolved, targets, previous, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || plans[0].Action != SkillCopySkip {
		t.Fatalf("plan for legacy locked copy = %+v, want skip", plans)
	}
	removePlans, err := PlanRemove("fixture", targets, *previous, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(removePlans) != 1 || removePlans[0].Action != SkillCopyRemove {
		t.Fatalf("remove plan for legacy locked copy = %+v, want remove", removePlans)
	}
	_, digests, err := SkillWithDigests(resolved, targets, previous, false)
	if err != nil {
		t.Fatal(err)
	}
	if digests["agents"] != canonical {
		t.Fatalf("rewritten target digest = %s, want canonical %s", digests["agents"], canonical)
	}
	if err := Remove("fixture", targets, *previous, false); err != nil {
		t.Fatalf("remove legacy locked copy: %v", err)
	}
}

func TestVerifyDigestSignatureUsesCanonicalDigestAcrossUmask(t *testing.T) {
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("gpg is not installed")
	}
	userHome := gpgHome(t)
	t.Setenv("GNUPGHOME", userHome)
	fingerprint := generateSigningKey(t, userHome)
	manifestDir := t.TempDir()
	writePublicKey(t, userHome, filepath.Join(manifestDir, "keys", "company.asc"))
	umask022 := filepath.Join(t.TempDir(), "umask022")
	umask002 := filepath.Join(t.TempDir(), "umask002")
	withUmask(t, 0o022, func() {
		createDigestFixture(t, umask022)
	})
	withUmask(t, 0o002, func() {
		createDigestFixture(t, umask002)
	})
	canonical, err := Digest(umask022)
	if err != nil {
		t.Fatal(err)
	}
	checkoutCanonical, err := Digest(umask002)
	if err != nil {
		t.Fatal(err)
	}
	if checkoutCanonical != canonical {
		t.Fatalf("umask 002 digest = %s, want %s", checkoutCanonical, canonical)
	}
	signature := filepath.Join(umask022, DigestSignatureFile)
	signDetached(t, userHome, canonical, signature)
	content, err := os.ReadFile(signature)
	if err != nil {
		t.Fatal(err)
	}
	if writeErr := os.WriteFile(filepath.Join(umask002, DigestSignatureFile), content, 0o644); writeErr != nil {
		t.Fatal(writeErr)
	}
	source := trustedSkillSource(manifestDir, "keys/company.asc", fingerprint)
	if _, verifyErr := VerifyDigestSignature(umask002, source); verifyErr != nil {
		t.Fatalf("canonical signature from umask 002 checkout: %v", verifyErr)
	}
	legacy, err := legacyDigest(umask002)
	if err != nil {
		t.Fatal(err)
	}
	if legacy == canonical {
		t.Fatal("umask 002 fixture should have a different legacy digest")
	}
	signDetached(t, userHome, legacy, filepath.Join(umask002, DigestSignatureFile))
	if _, verifyErr := VerifyDigestSignature(umask002, source); verifyErr == nil {
		t.Fatal("signature over the legacy digest should be rejected")
	}
}
