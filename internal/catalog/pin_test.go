package catalog

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func writeCatalogSkill(t *testing.T, root, content string) {
	t.Helper()
	writeCatalog(t, root)
	skillDir := filepath.Join(root, "skills", "demo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func initPinnedCatalogRepo(t *testing.T) (string, string) {
	t.Helper()
	repository := t.TempDir()
	run(t, repository, "init", "-q", "-b", "main")
	run(t, repository, "config", "user.email", "test@example.test")
	run(t, repository, "config", "user.name", "Test")
	writeCatalogSkill(t, repository, "v1\n")
	run(t, repository, "add", ".")
	run(t, repository, "commit", "-qm", "first")
	return repository, gitCommit(t, repository)
}

func commitCatalogSkill(t *testing.T, repository, content, message string) string {
	t.Helper()
	if err := os.WriteFile(
		filepath.Join(repository, "skills", "demo", "SKILL.md"),
		[]byte(content),
		0o644,
	); err != nil {
		t.Fatal(err)
	}
	run(t, repository, "add", ".")
	run(t, repository, "commit", "-qm", message)
	return gitCommit(t, repository)
}

func TestMaterializePinnedCommitChecksOutOlderCommit(t *testing.T) {
	t.Parallel()
	repository, first := initPinnedCatalogRepo(t)
	second := commitCatalogSkill(t, repository, "v2\n", "second")

	manager, err := NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	source := Source{
		Name:         "company",
		Registration: state.CatalogRegistration{Source: "file://" + repository, Ref: "main"},
	}
	latest, err := manager.Materialize(source, true)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Commit != second || latest.Pinned {
		t.Fatalf("unpinned materialization = commit %s pinned %v, want %s false", latest.Commit, latest.Pinned, second)
	}

	source.PinnedCommit = first
	pinned, err := manager.Materialize(source, false)
	if err != nil {
		t.Fatal(err)
	}
	if !pinned.Pinned || pinned.Commit != first {
		t.Fatalf("pinned materialization = commit %s pinned %v, want %s true", pinned.Commit, pinned.Pinned, first)
	}
	content, err := os.ReadFile(filepath.Join(pinned.Root, "skills", "demo", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "v1\n" {
		t.Fatalf("pinned content = %q, want older v1", content)
	}
}

func TestMaterializePinnedCommitFetchesOnceIfCacheLacksIt(t *testing.T) {
	t.Parallel()
	repository, _ := initPinnedCatalogRepo(t)

	manager, err := NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	source := Source{
		Name:         "company",
		Registration: state.CatalogRegistration{Source: "file://" + repository, Ref: "main"},
	}
	if _, materializeErr := manager.Materialize(source, false); materializeErr != nil {
		t.Fatal(materializeErr)
	}
	second := commitCatalogSkill(t, repository, "v2\n", "second")

	source.PinnedCommit = second
	pinned, err := manager.Materialize(source, false)
	if err != nil {
		t.Fatalf("materialize pinned commit after one fetch: %v", err)
	}
	if !pinned.Pinned || pinned.Commit != second {
		t.Fatalf("pinned materialization = commit %s pinned %v, want %s true", pinned.Commit, pinned.Pinned, second)
	}
	content, err := os.ReadFile(filepath.Join(pinned.Root, "skills", "demo", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "v2\n" {
		t.Fatalf("fetched pinned content = %q, want v2", content)
	}
}

func TestMaterializeMissingPinnedCommitNamesCommitAndRecoveryCommand(t *testing.T) {
	t.Parallel()
	repository, _ := initPinnedCatalogRepo(t)
	manager, err := NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	source := Source{
		Name:         "company",
		Registration: state.CatalogRegistration{Source: "file://" + repository, Ref: "main"},
	}
	if _, materializeErr := manager.Materialize(source, false); materializeErr != nil {
		t.Fatal(materializeErr)
	}
	missing := strings.Repeat("a", 40)
	source.PinnedCommit = missing
	_, err = manager.Materialize(source, false)
	if err == nil {
		t.Fatal("expected a missing pinned commit to fail")
	}
	message := err.Error()
	for _, want := range []string{"company", missing, "repertoire sync"} {
		if !strings.Contains(message, want) {
			t.Fatalf("error = %q, want %q", message, want)
		}
	}
}

func TestMaterializeRefusesDashPrefixedPinnedCommitBeforeGit(t *testing.T) {
	marker := installRecordingGit(t)
	manager, err := NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = manager.Materialize(Source{
		Name:         "danger",
		PinnedCommit: "--upload-pack=touch /tmp/repertoire-pwned",
		Registration: state.CatalogRegistration{Source: "https://example.test/team/skills.git"},
	}, false)
	if err == nil || !strings.Contains(err.Error(), "danger") {
		t.Fatalf("Materialize error = %v, want an error naming catalog danger", err)
	}
	if invoked, readErr := os.ReadFile(marker); readErr == nil {
		t.Fatalf("git was started with:\n%s", invoked)
	}
}

func TestMaterializePinnedCommitVerifiesCommitTrust(t *testing.T) {
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("gpg is not installed")
	}
	userHome := gpgHome(t)
	t.Setenv("GNUPGHOME", userHome)
	fingerprint := generateSigningKey(t, userHome)
	repository := initCatalogRepo(t, true, userHome)
	signed := gitCommit(t, repository)
	if err := os.WriteFile(filepath.Join(repository, "change.txt"), []byte("unsigned\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repository, "add", "change.txt")
	run(t, repository, "commit", "-qm", "unsigned")
	unsigned := gitCommit(t, repository)
	manifestDir := t.TempDir()
	writeKey(t, userHome, filepath.Join(manifestDir, "keys", "company.asc"))
	deleteKeys(t, userHome, fingerprint)

	manager, err := NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	source := trustedSource("company", "file://"+repository, manifestDir, "keys/company.asc", fingerprint)
	source.PinnedCommit = signed
	materialized, err := manager.Materialize(source, false)
	if err != nil {
		t.Fatalf("signed pinned commit: %v", err)
	}
	if !materialized.Pinned || materialized.Commit != signed || materialized.CommitFingerprint != fingerprint {
		t.Fatalf("signed pinned materialization = %+v", materialized)
	}

	source.PinnedCommit = unsigned
	_, err = manager.Materialize(source, false)
	if err == nil {
		t.Fatal("expected an unsigned pinned commit in a trusted catalog to fail")
	}
	message := err.Error()
	if !strings.Contains(message, "company") || !strings.Contains(message, unsigned) {
		t.Fatalf("error = %q, want catalog name and pinned commit", message)
	}
}
