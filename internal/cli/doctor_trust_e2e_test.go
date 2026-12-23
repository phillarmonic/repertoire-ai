package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	installer "github.com/phillarmonic/repertoire-ai/internal/install"
)

func TestDoctorFixRefusesInvalidDigestSignatureWithoutChangingFiles(t *testing.T) {
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("gpg is not installed")
	}
	binary := testBinaryPath(t)
	moduleRoot := filepath.Clean(filepath.Join("..", ".."))
	runCommand(t, moduleRoot, "go", "build", "-o", binary, "./cmd/repertoire")

	t.Run("project skill", func(t *testing.T) {
		fixture := newTrustCatalog(t, true, true)
		project, _, environment := bootstrapEnvironment(t)
		writeTrustManifest(t, project, fixture, fixture.repo, true, false)
		runCommandWithEnv(t, project, environment, binary, "--project", "add", "demo", "--catalog", "company", "--target", "agents")

		installed := filepath.Join(project, ".agents", "skills", "demo", "SKILL.md")
		lockPath := filepath.Join(project, "repertoire.lock.json")
		if err := os.WriteFile(installed, []byte("damaged copy\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		corruptTrustDigestSignature(t, fixture.repo)
		beforeInstalled := readOptionalFile(t, installed)
		beforeLock := readOptionalFile(t, lockPath)

		output := runCommandWithEnvError(t, project, environment, binary, "doctor", "--fix")
		if !strings.Contains(output, "digest signature failed") {
			t.Fatalf("doctor --fix output did not name the digest signature:\n%s", output)
		}
		if after := readOptionalFile(t, installed); after != beforeInstalled {
			t.Fatalf("doctor --fix changed the installed copy:\n%s", after)
		}
		if after := readOptionalFile(t, lockPath); after != beforeLock {
			t.Fatalf("doctor --fix changed the lock:\n%s", after)
		}
	})

	t.Run("project artifact", func(t *testing.T) {
		fixture := newTrustCatalogWithInstruction(t)
		project, _, environment := bootstrapEnvironment(t)
		writeTrustManifest(t, project, fixture, fixture.repo, true, true)
		runCommandWithEnv(t, project, environment, binary, "bootstrap")

		destination := filepath.Join(project, "AGENTS.md")
		content := readFileForTest(t, destination)
		if err := os.WriteFile(destination, []byte(strings.Replace(content, "## Demo", "## Local edit", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		corruptTrustDigestSignature(t, fixture.repo)
		beforeAgents := readOptionalFile(t, destination)
		beforeLock := readOptionalFile(t, filepath.Join(project, "repertoire.lock.json"))

		output := runCommandWithEnvError(t, project, environment, binary, "doctor", "--fix")
		if !strings.Contains(output, "digest signature failed") {
			t.Fatalf("doctor --fix output did not name the digest signature:\n%s", output)
		}
		if after := readOptionalFile(t, destination); after != beforeAgents {
			t.Fatalf("doctor --fix changed the managed artifact:\n%s", after)
		}
		if after := readOptionalFile(t, filepath.Join(project, "repertoire.lock.json")); after != beforeLock {
			t.Fatalf("doctor --fix changed the lock:\n%s", after)
		}
	})

	t.Run("global skill", func(t *testing.T) {
		fixture := newTrustCatalog(t, true, true)
		project, home, environment := bootstrapEnvironment(t)
		writeTrustManifest(t, project, fixture, fixture.repo, true, true)
		manifestPath := filepath.Join(project, "repertoire.yaml")
		manifest := strings.Replace(readFileForTest(t, manifestPath), "scope: project", "scope: global", 1)
		if err := os.WriteFile(manifestPath, []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		runCommandWithEnv(t, project, environment, binary, "bootstrap")

		installed := filepath.Join(home, ".agents", "skills", "demo", "SKILL.md")
		lockPath := filepath.Join(globalConfigRoot(home), "repertoire.lock.json")
		if err := os.WriteFile(installed, []byte("damaged copy\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		corruptTrustDigestSignature(t, fixture.repo)
		beforeInstalled := readOptionalFile(t, installed)
		beforeLock := readOptionalFile(t, lockPath)

		output := runCommandWithEnvError(t, project, environment, binary, "doctor", "--fix")
		if !strings.Contains(output, "digest signature failed") {
			t.Fatalf("doctor --fix output did not name the digest signature:\n%s", output)
		}
		if after := readOptionalFile(t, installed); after != beforeInstalled {
			t.Fatalf("doctor --fix changed the global installed copy:\n%s", after)
		}
		if after := readOptionalFile(t, lockPath); after != beforeLock {
			t.Fatalf("doctor --fix changed the global lock:\n%s", after)
		}
	})
}

func TestDoctorFixRestoresLockedCommitAfterCatalogMoves(t *testing.T) {
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("gpg is not installed")
	}
	binary := testBinaryPath(t)
	moduleRoot := filepath.Clean(filepath.Join("..", ".."))
	runCommand(t, moduleRoot, "go", "build", "-o", binary, "./cmd/repertoire")

	fixture := newTrustCatalog(t, true, true)
	project, _, environment := bootstrapEnvironment(t)
	source := "file://" + fixture.repo
	writeTrustManifest(t, project, fixture, source, true, false)
	runCommandWithEnv(t, project, environment, binary, "--project", "add", "demo", "--catalog", "company", "--target", "agents")

	lockPath := filepath.Join(project, "repertoire.lock.json")
	installed := filepath.Join(project, ".agents", "skills", "demo", "SKILL.md")
	before := loadTrustSkill(t, lockPath)
	if before.Commit != fixture.commit {
		t.Fatalf("initial lock commit = %q, want %q", before.Commit, fixture.commit)
	}

	// Move the catalog ref to a newer signed commit with a valid digest
	// signature, and refresh the cache so an unpinned repair would see it.
	skillDir := filepath.Join(fixture.repo, "skills", "demo")
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: demo\ndescription: Test skill\n---\nv2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	digest, err := installer.Digest(skillDir)
	if err != nil {
		t.Fatal(err)
	}
	signTrustDetached(t, fixture.keyHome, digest, filepath.Join(skillDir, installer.DigestSignatureFile))
	runCommand(t, fixture.repo, "git", "add", ".")
	signTrustCommitMessage(t, fixture.repo, fixture.keyHome, "second")
	moved := trustHead(t, fixture.repo)
	if moved == fixture.commit {
		t.Fatal("catalog commit did not move")
	}
	runCommandWithEnv(t, project, environment, binary, "--project", "catalog", "update", "company")

	if err := os.WriteFile(installed, []byte("damaged copy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runCommandWithEnv(t, project, environment, binary, "doctor", "--fix")

	content := readFileForTest(t, installed)
	if !strings.Contains(content, "v1") || strings.Contains(content, "v2") {
		t.Fatalf("doctor --fix did not restore the locked content:\n%s", content)
	}
	after := loadTrustSkill(t, lockPath)
	if after.Commit != fixture.commit {
		t.Fatalf("doctor --fix moved the lock commit to %q, want locked %q", after.Commit, fixture.commit)
	}
	if after.Commit == moved {
		t.Fatal("doctor --fix moved the lock to the catalog's newer commit")
	}
	if after.Digest != before.Digest {
		t.Fatalf("doctor --fix changed the lock digest to %q, want %q", after.Digest, before.Digest)
	}
	assertTrustFingerprints(t, after.CommitFingerprint, after.DigestFingerprint, fixture.fingerprint)
}

func corruptTrustDigestSignature(t *testing.T, repo string) {
	t.Helper()
	path := filepath.Join(repo, "skills", "demo", installer.DigestSignatureFile)
	if err := os.WriteFile(path, []byte("not a signature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func signTrustCommitMessage(t *testing.T, repo, home, message string) {
	t.Helper()
	command := exec.Command("git", "-C", repo, "commit", "-S", "-qm", message)
	command.Env = append(os.Environ(), "GNUPGHOME="+home)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("sign commit: %v: %s", err, output)
	}
}
