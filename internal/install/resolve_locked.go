package install

import (
	"path/filepath"
	"strings"

	"github.com/phillarmonic/repertoire-ai/internal/catalog"
	"github.com/phillarmonic/repertoire-ai/internal/state"
)

// ResolveLocked resolves a skill from the manifest, pinning the catalog to the
// commit the lock entry records when that entry still names the same catalog,
// source, and ref as the manifest registration. It reports whether the pin was
// applied. A local catalog or an override cannot be checked out, so it resolves
// its current content and reports false, letting the caller warn when the
// digest no longer matches the lock.
func ResolveLocked(
	manager *catalog.Manager,
	manifest state.Manifest,
	name, catalogName string,
	refresh bool,
	entry state.LockSkill,
) (ResolvedSkill, bool, error) {
	return resolveLockedWith(manager, manifest, name, catalogName, entry, func(source catalog.Source) (catalog.Materialized, error) {
		return manager.Materialize(source, refresh)
	}, manager.EnsureClone)
}

// ResolveLockedCached is ResolveLocked for dry-run. It inspects an existing
// clone at the pinned commit without moving its working tree; callers must
// call resolved.Catalog.Close after they finish using the resolved skill.
func ResolveLockedCached(
	manager *catalog.Manager,
	manifest state.Manifest,
	name, catalogName string,
	entry state.LockSkill,
) (ResolvedSkill, bool, error) {
	return resolveLockedWith(manager, manifest, name, catalogName, entry, func(source catalog.Source) (catalog.Materialized, error) {
		return manager.InspectCached(source)
	}, nil)
}

func resolveLockedWith(
	manager *catalog.Manager,
	manifest state.Manifest,
	name, catalogName string,
	entry state.LockSkill,
	materialize func(catalog.Source) (catalog.Materialized, error),
	ensureClone func(catalog.Source) error,
) (ResolvedSkill, bool, error) {
	resolved, err := resolveWith(manifest, name, catalogName, func(source catalog.Source) (catalog.Materialized, error) {
		// An omitted ref and an explicit default branch can only be matched
		// against a clone, so create it before deciding whether the pin applies.
		if ensureClone != nil && sameRegistration(entry, source) {
			if err := ensureClone(source); err != nil {
				return catalog.Materialized{}, err
			}
		}
		source.PinnedCommit = LockedCommitForSource(manager, entry, source)
		return materialize(source)
	})
	if err != nil {
		return ResolvedSkill{}, false, err
	}
	return resolved, resolved.Catalog.Pinned, nil
}

// LockedCommitForSource returns the commit entry pins for source. It is empty
// when entry does not describe this manifest registration or when the source
// is a local catalog or override, which always resolves current content.
func LockedCommitForSource(manager *catalog.Manager, entry state.LockSkill, source catalog.Source) string {
	if !pinApplies(manager, entry, source) || isLocalOrOverridden(manager, source) {
		return ""
	}
	return entry.Commit
}

// ConditionalLockedCommit covers a dry-run without a cached clone, where an
// omitted ref cannot be compared with an explicit one. It returns the locked
// commit and the ref that must be the default branch for the pin to apply, or
// empty strings when the outcome does not depend on the default branch.
func ConditionalLockedCommit(manager *catalog.Manager, entry state.LockSkill, source catalog.Source) (commit, ref string) {
	if !sameRegistration(entry, source) || isLocalOrOverridden(manager, source) {
		return "", ""
	}
	locked := strings.TrimSpace(entry.Ref)
	registered := strings.TrimSpace(source.Registration.Ref)
	if (locked == "") == (registered == "") {
		return "", ""
	}
	return entry.Commit, locked + registered
}

// DigestMatchesLockedContent reports whether resolved content matches the
// digest recorded in the lock, accepting the legacy permission-sensitive digest
// for a lock written by an older release.
func DigestMatchesLockedContent(resolved ResolvedSkill, expected string) (bool, error) {
	if expected == "" {
		return true, nil
	}
	return digestMatchesLocked(resolved.Root, resolved.Digest, expected)
}

// pinApplies reports whether entry was recorded from this manifest catalog
// registration. A changed catalog name, source, or ref means the lock no longer
// describes what the manifest asks for, so its commit is not forced. An
// omitted ref and the default branch it tracks are the same ref.
func pinApplies(manager *catalog.Manager, entry state.LockSkill, source catalog.Source) bool {
	return sameRegistration(entry, source) && manager.RefsMatch(source, entry.Ref, source.Registration.Ref)
}

// sameRegistration reports whether entry records a commit from the same catalog
// name and source as this registration, leaving the ref out of the comparison.
func sameRegistration(entry state.LockSkill, source catalog.Source) bool {
	if strings.TrimSpace(entry.Commit) == "" || entry.Catalog == "" {
		return false
	}
	if entry.Catalog != source.Name {
		return false
	}
	locked := normalizeCatalogSource(entry.Source)
	registered := normalizeCatalogSource(source.Registration.Source)
	return locked != "" && locked == registered
}

func normalizeCatalogSource(source string) string {
	trimmed := strings.TrimSpace(source)
	trimmed = strings.TrimPrefix(trimmed, "file://")
	if trimmed == "" {
		return ""
	}
	trimmed = catalog.RedactSource(catalog.NormalizeSource(trimmed))
	if catalog.IsLocal(trimmed) || filepath.IsAbs(trimmed) {
		return filepath.Clean(trimmed)
	}
	return trimmed
}

func isLocalOrOverridden(manager *catalog.Manager, source catalog.Source) bool {
	if catalog.IsLocal(source.Registration.Source) {
		return true
	}
	if manager == nil {
		return false
	}
	_, overridden := manager.OverrideFor(source)
	return overridden
}
