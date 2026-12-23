package install

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

const lockRecoveryCommand = "repertoire doctor --reset --yes"

// RelocateProjectLock rewrites the paths recorded in a project lock so they
// address the checkout at root. A lock written in another checkout stores the
// absolute paths of that checkout; its locations reveal the former root
// because each ends in the target's relative install path. Paths recorded
// relative to the project root are read as already relative to root.
//
// Global locks and LockCommand destinations are user-level paths and are not
// handled here.
func RelocateProjectLock(lock *state.Lock, root string) error {
	if lock == nil {
		return nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve project root %q: %w", root, err)
	}
	absRoot = filepath.Clean(absRoot)
	resolvedRoot := absRoot
	if resolved, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil {
		resolvedRoot = filepath.Clean(resolved)
	}

	names := make([]string, 0, len(lock.Skills))
	for name := range lock.Skills {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		relocated, relocateErr := relocateLockSkill(name, lock.Skills[name], absRoot, resolvedRoot)
		if relocateErr != nil {
			return relocateErr
		}
		lock.Skills[name] = relocated
	}
	return nil
}

type relocationContext struct {
	current         string
	resolvedCurrent string
	former          string
	relPaths        []string
}

func relocateLockSkill(name string, entry state.LockSkill, root, resolvedRoot string) (state.LockSkill, error) {
	var relPaths []string
	if len(entry.Locations) > 0 {
		paths, err := targetRelativeInstallPaths(root, name, entry.Targets)
		if err != nil {
			return state.LockSkill{}, relocationError(name, err)
		}
		relPaths = paths
	}
	ctx := relocationContext{current: root, resolvedCurrent: resolvedRoot, relPaths: relPaths}
	if len(entry.Locations) > 0 {
		locations := make([]string, 0, len(entry.Locations))
		for _, recorded := range entry.Locations {
			mapped, err := ctx.relocateLocation(recorded)
			if err != nil {
				return state.LockSkill{}, relocationError(name, err)
			}
			locations = append(locations, mapped)
		}
		entry.Locations = locations
	}
	if len(entry.Artifacts) > 0 {
		artifacts := make([]state.LockArtifact, len(entry.Artifacts))
		copy(artifacts, entry.Artifacts)
		for index := range artifacts {
			destination, err := ctx.relocateArtifactDestination(artifacts[index].Destination)
			if err != nil {
				return state.LockSkill{}, relocationError(name, err)
			}
			artifacts[index].Destination = destination
		}
		entry.Artifacts = artifacts
	}
	return entry, nil
}

func relocationError(name string, err error) error {
	return fmt.Errorf("relocate lock entry %q: %w; run %q to rebuild the lock", name, err, lockRecoveryCommand)
}

func (ctx *relocationContext) relocateLocation(recorded string) (string, error) {
	if strings.TrimSpace(recorded) == "" {
		return "", errors.New("location must not be empty")
	}
	clean := filepath.Clean(filepath.FromSlash(recorded))
	if !filepath.IsAbs(clean) {
		mapped := filepath.Clean(filepath.Join(ctx.current, clean))
		if err := ensureContained(ctx.current, mapped); err != nil {
			return "", fmt.Errorf("location %q: %w", recorded, err)
		}
		return mapped, nil
	}
	if ctx.isUnderCurrent(clean) {
		return clean, nil
	}
	if ctx.former == "" {
		former, ok := deriveFormerRoot(clean, ctx.relPaths)
		if !ok {
			return "", fmt.Errorf("cannot derive the former project root from location %q", recorded)
		}
		ctx.former = former
	} else if _, err := containedRelative(ctx.former, clean); err != nil {
		former, ok := deriveFormerRoot(clean, ctx.relPaths)
		if !ok {
			return "", fmt.Errorf("location %q lies outside the former project root %q", recorded, ctx.former)
		}
		if filepath.Clean(former) != ctx.former {
			return "", fmt.Errorf("locations come from different project roots %q and %q", ctx.former, filepath.Clean(former))
		}
	}
	rel, err := containedRelative(ctx.former, clean)
	if err != nil {
		return "", fmt.Errorf("location %q: %w", recorded, err)
	}
	mapped := filepath.Clean(filepath.Join(ctx.current, rel))
	if err := ensureContained(ctx.current, mapped); err != nil {
		return "", fmt.Errorf("location %q: %w", recorded, err)
	}
	return mapped, nil
}

// isUnderCurrent reports whether path already belongs to this checkout. Git
// reports a resolved root while a caller may have formed the path through a
// symlinked parent such as /var on macOS, so an existing path is also checked
// against the resolved root.
func (ctx *relocationContext) isUnderCurrent(path string) bool {
	if ensureContained(ctx.current, path) == nil {
		return true
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	return ensureContained(ctx.resolvedCurrent, resolved) == nil
}

func (ctx *relocationContext) relocateArtifactDestination(recorded string) (string, error) {
	if strings.TrimSpace(recorded) == "" {
		return "", errors.New("artifact destination must not be empty")
	}
	clean := filepath.Clean(filepath.FromSlash(recorded))
	var candidate string
	switch {
	case !filepath.IsAbs(clean):
		candidate = filepath.Clean(filepath.Join(ctx.current, clean))
	case ensureContained(ctx.current, clean) == nil:
		candidate = clean
	default:
		if ctx.former == "" {
			return "", fmt.Errorf("cannot derive the former project root to rebase destination %q", recorded)
		}
		rel, err := containedRelative(ctx.former, clean)
		if err != nil {
			return "", fmt.Errorf("destination %q is not inside the former project root %q", recorded, ctx.former)
		}
		candidate = filepath.Clean(filepath.Join(ctx.current, rel))
	}
	destination, err := validateLockedDestination(ctx.current, candidate)
	if err != nil {
		return "", fmt.Errorf("destination %q: %w", recorded, err)
	}
	return destination, nil
}

func targetRelativeInstallPaths(root, skillName string, targetNames []string) ([]string, error) {
	scope := state.Scope{Root: root}
	seen := map[string]bool{}
	var paths []string
	add := func(targetName string) error {
		targetDir, err := targetRoot(scope, "", targetName)
		if err != nil {
			return err
		}
		installPath := filepath.Join(targetDir, installDirectoryName(skillName))
		rel, err := filepath.Rel(root, installPath)
		if err != nil {
			return err
		}
		rel = filepath.Clean(rel)
		if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return fmt.Errorf("target %s install path %s is outside project root %s", targetName, installPath, root)
		}
		if !seen[rel] {
			seen[rel] = true
			paths = append(paths, rel)
		}
		return nil
	}
	for _, targetName := range targetNames {
		if err := add(targetName); err != nil {
			return nil, err
		}
		if targetName == "copilot" {
			// Copilot uses .copilot/skills when that directory exists in the
			// checkout and .github/skills otherwise. Accept either recorded
			// layout when deriving the former root.
			for _, candidate := range []string{
				filepath.Join(".copilot", "skills", installDirectoryName(skillName)),
				filepath.Join(".github", "skills", installDirectoryName(skillName)),
			} {
				candidate = filepath.Clean(candidate)
				if !seen[candidate] {
					seen[candidate] = true
					paths = append(paths, candidate)
				}
			}
		}
	}
	return paths, nil
}

func deriveFormerRoot(location string, relPaths []string) (string, bool) {
	clean := filepath.Clean(location)
	var found string
	for _, rel := range relPaths {
		rel = filepath.Clean(rel)
		if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			continue
		}
		suffix := string(filepath.Separator) + rel
		if !strings.HasSuffix(clean, suffix) {
			continue
		}
		prefix := strings.TrimSuffix(clean, suffix)
		if prefix == "" {
			prefix = string(filepath.Separator)
		}
		candidate := filepath.Clean(prefix)
		if !filepath.IsAbs(candidate) {
			continue
		}
		if found != "" && found != candidate {
			return "", false
		}
		found = candidate
	}
	return found, found != ""
}

func containedRelative(root, path string) (string, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", err
	}
	rel = filepath.Clean(rel)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path %s is outside %s", path, root)
	}
	return rel, nil
}
