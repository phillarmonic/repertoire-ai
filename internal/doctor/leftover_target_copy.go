package doctor

import (
	"fmt"
	"path/filepath"
	"sort"

	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/phillarmonic/repertoire-ai/internal/state"
)

// leftoverTargetCopy reports a managed skill copy whose content matches the
// locked digest at a target the lock no longer lists. Older releases left such
// a copy behind when a reinstall dropped a target. The check is report-only:
// deleting a directory an agent may still read is the user's decision.
type leftoverTargetCopy struct{}

func (leftoverTargetCopy) id() string { return "leftover-target-copy" }

func (leftoverTargetCopy) audit(env *Env) ([]Issue, error) {
	issues, err := leftoverTargetCopies(env.ProjectScope, env.ProjectLock.Skills, scopeProject)
	if err != nil {
		return nil, err
	}
	globalIssues, err := leftoverTargetCopies(env.GlobalScope, env.GlobalLock.Skills, scopeGlobal)
	if err != nil {
		return nil, err
	}
	return append(issues, globalIssues...), nil
}

func leftoverTargetCopies(scope state.Scope, skills map[string]state.LockSkill, issueScope string) ([]Issue, error) {
	var issues []Issue
	var allTargets []installer.Target
	names := make([]string, 0, len(skills))
	for name := range skills {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entry := skills[name]
		expected := map[string]bool{}
		if entry.Digest != "" {
			expected[entry.Digest] = true
		}
		for _, digest := range entry.TargetDigests {
			if digest != "" {
				expected[digest] = true
			}
		}
		if len(expected) == 0 {
			continue
		}
		if allTargets == nil {
			targets, err := installer.ResolveTargets(scope, []string{"all"}, "")
			if err != nil {
				return nil, err
			}
			allTargets = targets
		}
		listedNames := make(map[string]bool, len(entry.Targets))
		for _, targetName := range entry.Targets {
			listedNames[targetName] = true
		}
		listedPaths := make(map[string]bool, len(entry.Targets)+len(entry.Locations))
		for _, targetName := range entry.Targets {
			listed, err := installer.ResolveTargets(scope, []string{targetName}, "")
			if err != nil {
				return nil, err
			}
			for _, target := range listed {
				listedPaths[filepath.Clean(installer.SkillInstallPath(name, target))] = true
			}
		}
		for _, location := range entry.Locations {
			listedPaths[filepath.Clean(location)] = true
		}
		seen := make(map[string]bool)
		for _, target := range allTargets {
			if listedNames[target.Name] {
				continue
			}
			path := installer.SkillInstallPath(name, target)
			cleaned := filepath.Clean(path)
			if listedPaths[cleaned] || seen[cleaned] {
				continue
			}
			seen[cleaned] = true
			exists, matches, err := installer.DigestMatches(path, expected)
			if err != nil {
				return nil, err
			}
			if !exists || !matches {
				continue
			}
			issues = append(issues, Issue{
				Check:   leftoverTargetCopy{}.id(),
				Scope:   issueScope,
				Subject: path,
				Detail:  fmt.Sprintf("leftover copy of %s for target %s matches the locked digest, but the target is not listed in the lock", name, target.Name),
				Remedy:  "reinstall with --target to record the target and keep the copy, or delete the directory if no agent uses it; doctor will not remove it",
			})
		}
	}
	return issues, nil
}

func (leftoverTargetCopy) fix(_ *Env, _ []Issue) error {
	return nil
}
