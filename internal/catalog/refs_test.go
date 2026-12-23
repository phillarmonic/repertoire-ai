package catalog

import (
	"path/filepath"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

func TestRefsMatchResolvesOmittedRefToDefaultBranch(t *testing.T) {
	t.Parallel()
	repository := t.TempDir()
	run(t, repository, "init", "-q", "-b", "main")
	run(t, repository, "config", "user.email", "test@example.test")
	run(t, repository, "config", "user.name", "Test")
	writeCatalog(t, repository)
	run(t, repository, "add", ".")
	run(t, repository, "commit", "-qm", "initial")

	manager, err := NewManager(filepath.Join(t.TempDir(), "cache"))
	if err != nil {
		t.Fatal(err)
	}
	source := Source{
		Name:         "company",
		Registration: state.CatalogRegistration{Source: "file://" + repository},
	}
	if _, materializeErr := manager.Materialize(source, true); materializeErr != nil {
		t.Fatal(materializeErr)
	}
	if !manager.RefsMatch(source, "", "main") {
		t.Fatal("omitted ref did not match the default branch")
	}
	if !manager.RefsMatch(source, "main", "") {
		t.Fatal("default branch did not match an omitted ref")
	}
	if manager.RefsMatch(source, "main", "release") {
		t.Fatal("different branch names matched")
	}
	if manager.RefsMatch(source, "", "release") {
		t.Fatal("omitted ref matched a branch that is not the default")
	}
}
