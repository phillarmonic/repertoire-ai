package install

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

// PlanDropped classifies the managed copies and command files left behind by
// targets that a previous install recorded and the current install no longer
// selects, without deleting anything. A copy at a path still shared with a
// kept target is skipped. An edited copy is refused unless force is set.
func PlanDropped(
	name string,
	scope state.Scope,
	previous *state.LockSkill,
	keptTargets []Target,
	force bool,
) ([]SkillCopyPlan, error) {
	if previous == nil {
		return nil, nil
	}
	keptNames := make(map[string]bool, len(keptTargets))
	keptDestinations := make(map[string]bool, len(keptTargets))
	keptCommandDestinations := make(map[string]bool, len(keptTargets))
	for _, target := range keptTargets {
		keptNames[target.Name] = true
		keptDestinations[filepath.Clean(SkillInstallPath(name, target))] = true
		if target.Commands != "" {
			keptCommandDestinations[filepath.Clean(commandDestination(target, name))] = true
		}
	}
	var droppedNames []string
	for _, targetName := range previous.Targets {
		if !keptNames[targetName] {
			droppedNames = append(droppedNames, targetName)
		}
	}
	var plans []SkillCopyPlan
	if len(droppedNames) > 0 {
		droppedTargets, err := ResolveTargets(scope, droppedNames, "")
		if err != nil {
			return nil, err
		}
		for _, target := range droppedTargets {
			destination := SkillInstallPath(name, target)
			if keptDestinations[filepath.Clean(destination)] {
				continue
			}
			if _, statErr := os.Lstat(destination); os.IsNotExist(statErr) {
				continue
			} else if statErr != nil {
				return nil, statErr
			}
			action := SkillCopyRemove
			matches, matchErr := installedDigestMatches(destination, lockedTargetDigest(previous, target.Name))
			if (matchErr != nil || !matches) && !force {
				action = SkillCopyRefuseModified
			}
			plan := SkillCopyPlan{Skill: name, Target: target.Name, Path: destination, Action: action}
			if action == SkillCopyRefuseModified {
				plan.Err = fmt.Errorf(
					"remove %q from %s: target is locally modified at %s; use --force",
					name, target.Name, destination,
				)
			}
			plans = append(plans, plan)
		}
	}
	for _, command := range previous.Commands {
		if keptCommandDestinations[filepath.Clean(command.Destination)] {
			continue
		}
		exists, matches, err := DigestFileMatches(command.Destination, command.Digest)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		action := SkillCopyRemove
		if !matches && !force {
			action = SkillCopyRefuseModified
		}
		plan := SkillCopyPlan{Skill: name, Target: command.Target, Path: command.Destination, Action: action}
		if action == SkillCopyRefuseModified {
			plan.Err = fmt.Errorf(
				"remove %q from %s: command is locally modified at %s; use --force",
				name, command.Target, command.Destination,
			)
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

// RemoveDropped deletes the dropped copies and command files PlanDropped
// classifies as removable. It checks every plan before deleting anything so a
// refused edited copy leaves the other dropped files in place too.
func RemoveDropped(
	name string,
	scope state.Scope,
	previous *state.LockSkill,
	keptTargets []Target,
	force bool,
) error {
	plans, err := PlanDropped(name, scope, previous, keptTargets, force)
	if err != nil {
		return err
	}
	for _, plan := range plans {
		if plan.Err != nil {
			return plan.Err
		}
		if plan.Action == SkillCopyRefuseModified {
			return fmt.Errorf("remove %q from %s: target is locally modified at %s; use --force", name, plan.Target, plan.Path)
		}
	}
	commandDestinations := map[string]bool{}
	if previous != nil {
		for _, command := range previous.Commands {
			commandDestinations[filepath.Clean(command.Destination)] = true
		}
	}
	for _, plan := range plans {
		if plan.Action != SkillCopyRemove {
			continue
		}
		if commandDestinations[filepath.Clean(plan.Path)] {
			if removeErr := os.Remove(plan.Path); removeErr != nil && !os.IsNotExist(removeErr) {
				return fmt.Errorf("remove command %s: %w", plan.Path, removeErr)
			}
			continue
		}
		root, openErr := os.OpenRoot(filepath.Dir(plan.Path))
		if openErr != nil {
			return openErr
		}
		removeErr := root.RemoveAll(filepath.Base(plan.Path))
		closeErr := root.Close()
		if removeErr != nil {
			return removeErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
