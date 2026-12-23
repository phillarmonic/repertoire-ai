package cli

import (
	"fmt"

	"github.com/phillarmonic/repertoire-ai/internal/catalog"
	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/phillarmonic/repertoire-ai/internal/state"
	"github.com/spf13/cobra"
)

type managedInstall struct {
	command              *cobra.Command
	scope                state.Scope
	resolutionManifest   state.Manifest
	requirementsManifest *state.Manifest
	lock                 *state.Lock
	name                 string
	catalogName          string
	requestedTargets     []string
	origin               string
	overrideFlags        *[]string
	resolved             installer.ResolvedSkill
	digestFingerprint    string
	targets              []installer.Target
	previous             *state.LockSkill
	locations            []string
	targetDigests        map[string]string
	artifacts            []state.LockArtifact
	commands             []state.LockCommand
	entry                state.LockSkill
	selected             installer.ResolvedSkill
	hooks                hookChoice
	force                bool
	refresh              bool
	protectGlobal        bool
	pin                  bool
	dryRun               bool
	locked               bool
	keepLockedRef        bool
	hooksEnabled         bool
	instructionsEnabled  bool
}

func installManaged(
	command *cobra.Command,
	scope state.Scope,
	resolutionManifest state.Manifest,
	requirementsManifest *state.Manifest,
	lock *state.Lock,
	name, catalogName string,
	requestedTargets []string,
	origin string,
	force, refresh, protectGlobal, pin bool,
	hooks hookChoice,
	dryRun bool,
	overrideFlags *[]string,
) (bool, error) {
	run := &managedInstall{
		command:              command,
		scope:                scope,
		resolutionManifest:   resolutionManifest,
		requirementsManifest: requirementsManifest,
		lock:                 lock,
		name:                 name,
		catalogName:          catalogName,
		requestedTargets:     requestedTargets,
		origin:               origin,
		force:                force,
		refresh:              refresh,
		protectGlobal:        protectGlobal,
		pin:                  pin,
		hooks:                hooks,
		dryRun:               dryRun,
		overrideFlags:        overrideFlags,
	}
	previewed, err := run.resolve()
	if err != nil {
		return false, err
	}
	if previewed {
		return false, nil
	}
	defer run.resolved.Catalog.Close()
	if run.dryRun {
		if err := run.preview(); err != nil {
			return false, err
		}
		return false, nil
	}
	if err := run.preflight(); err != nil {
		return false, err
	}
	if err := run.apply(); err != nil {
		return false, err
	}
	if err := run.record(); err != nil {
		return false, err
	}
	return run.hooksEnabled, nil
}

// resolve loads the catalog, checks trust and the locked digest, and works out
// which targets the install applies to.
func (run *managedInstall) resolve() (bool, error) {
	manager, err := newCatalogManager("", *run.overrideFlags)
	if err != nil {
		return false, err
	}
	if run.lock != nil {
		run.entry, run.locked = run.lock.Skills[run.name]
	}
	var resolved installer.ResolvedSkill
	var pinned bool
	if run.dryRun {
		if run.pin && run.locked {
			resolved, pinned, err = installer.ResolveLockedCached(manager, run.resolutionManifest, run.name, run.catalogName, run.entry)
		} else {
			resolved, err = installer.ResolveCached(manager, run.resolutionManifest, run.name, run.catalogName)
		}
	} else {
		if run.pin && run.locked {
			resolved, pinned, err = installer.ResolveLocked(manager, run.resolutionManifest, run.name, run.catalogName, run.refresh, run.entry)
		} else {
			resolved, err = installer.Resolve(manager, run.resolutionManifest, run.name, run.catalogName, run.refresh)
		}
	}
	if err != nil {
		if run.dryRun {
			if source, cloneLine, ok := dryRunCloneLine(manager, run.resolutionManifest, run.catalogName); ok {
				if run.pin && run.locked {
					if commit := installer.LockedCommitForSource(manager, run.entry, source); commit != "" {
						cloneLine += " at commit " + commit
					} else if commit, ref := installer.ConditionalLockedCommit(manager, run.entry, source); commit != "" {
						cloneLine += fmt.Sprintf(" at commit %s if %s is the default branch", commit, ref)
					}
				}
				_, _ = fmt.Fprintln(run.command.OutOrStdout(), cloneLine)
				return true, nil
			}
		}
		return false, err
	}
	run.resolved = resolved
	if pinned && run.entry.Digest != "" {
		matches, matchErr := installer.DigestMatchesLockedContent(resolved, run.entry.Digest)
		if matchErr != nil {
			return false, matchErr
		}
		if !matches {
			return false, fmt.Errorf(
				"skill %q at pinned commit %s has content digest %s, but the lock records %s; run \"repertoire sync\" to update the lock",
				run.name, resolved.Catalog.Commit, resolved.Digest, run.entry.Digest,
			)
		}
	}
	digestFingerprint, digestErr := installer.VerifyTrustedDigest(resolved)
	if digestErr != nil {
		return false, digestErr
	}
	run.digestFingerprint = digestFingerprint
	targets, err := installer.ResolveTargets(run.scope, run.requestedTargets, "")
	if err != nil {
		return false, err
	}
	run.targets = targets
	if run.locked {
		if run.protectGlobal && run.scope.Global {
			source := catalog.RedactSource(catalog.NormalizeSource(run.resolved.Catalog.Registration.Source))
			// Projects sharing a global skill may spell the same ref differently.
			// Keep the recorded spelling so they do not rewrite each other's lock.
			run.keepLockedRef = run.entry.Catalog == run.resolved.Catalog.Name && run.entry.Source == source &&
				manager.RefsMatch(run.resolved.Catalog.Source, run.entry.Ref, run.resolved.Catalog.Registration.Ref)
			if !run.keepLockedRef && !run.force {
				if run.dryRun {
					_, _ = fmt.Fprintf(run.command.OutOrStdout(), "would refuse: global skill %q is managed from a different catalog source or ref\n", run.name)
				}
				return false, fmt.Errorf("global skill %q is managed from a different catalog source or ref; use --force to replace it", run.name)
			}
		}
		run.previous = &run.entry
	}
	return false, nil
}

func (run *managedInstall) preview() error {
	plans, planErr := installer.PlanSkill(run.resolved, run.targets, run.previous, run.force)
	if planErr != nil {
		return planErr
	}
	commandPlans, commandErr := installer.PlanCommands(run.resolved, run.targets, run.previous, run.force)
	if commandErr != nil {
		return commandErr
	}
	dropPlans, dropErr := installer.PlanDropped(run.name, run.scope, run.previous, run.targets, run.force)
	if dropErr != nil {
		return dropErr
	}
	previewPlans := make([]installer.SkillCopyPlan, 0, len(plans)+len(commandPlans)+len(dropPlans))
	previewPlans = append(previewPlans, plans...)
	previewPlans = append(previewPlans, commandPlans...)
	previewPlans = append(previewPlans, dropPlans...)
	if writeErr := writeSkillCopyPlans(run.command.OutOrStdout(), previewPlans); writeErr != nil {
		return writeErr
	}
	if run.origin == state.LockOriginDeclared && run.requirementsManifest != nil {
		_, _ = fmt.Fprintf(run.command.OutOrStdout(), "would write requirement %s\n", run.name)
	}
	if run.resolved.Catalog.Commit != "" {
		_, _ = fmt.Fprintf(run.command.OutOrStdout(), "would write lock entry %s at commit %s\n", run.name, run.resolved.Catalog.Commit)
	} else {
		_, _ = fmt.Fprintf(run.command.OutOrStdout(), "would write lock entry %s\n", run.name)
	}
	return nil
}

// preflight reports every known conflict before anything is written, so a
// refused install leaves the skill directories, artifacts, commands and lock
// untouched.
func (run *managedInstall) preflight() error {
	hooksEnabled, err := resolveHookChoice(run.command, run.scope, run.resolved, run.targets, run.hooks)
	if err != nil {
		return err
	}
	run.hooksEnabled = hooksEnabled
	run.instructionsEnabled = !run.scope.Global && hasProjectInstructions(run.resolved, run.targets)

	skillPlans, err := installer.PlanSkill(run.resolved, run.targets, run.previous, run.force)
	if err != nil {
		return err
	}
	if refusalErr := firstPlanRefusal(skillPlans); refusalErr != nil {
		return refusalErr
	}
	dropPlans, dropErr := installer.PlanDropped(run.name, run.scope, run.previous, run.targets, run.force)
	if dropErr != nil {
		return dropErr
	}
	if refusalErr := firstPlanRefusal(dropPlans); refusalErr != nil {
		return refusalErr
	}
	if !run.scope.Global {
		run.selected = installer.ProjectArtifacts(run.resolved, hooksEnabled)
		artifactPlans, planErr := installer.PlanArtifacts(
			run.selected,
			run.targets,
			run.scope.Root,
			previousArtifacts(run.previous),
			run.force,
		)
		if planErr != nil {
			return planErr
		}
		if refusalErr := firstPlanRefusal(artifactPlans); refusalErr != nil {
			return refusalErr
		}
	}
	commandPlans, err := installer.PlanCommands(run.resolved, run.targets, run.previous, run.force)
	if err != nil {
		return err
	}
	return firstPlanRefusal(commandPlans)
}

func firstPlanRefusal(plans []installer.SkillCopyPlan) error {
	for _, plan := range plans {
		if plan.Err != nil {
			return plan.Err
		}
		if plan.Action == installer.SkillCopyRefuseModified || plan.Action == installer.SkillCopyRefuseUnmanaged {
			return installer.InstallConflictError(plan.Skill, plan.Target)
		}
	}
	return nil
}

// apply writes the skill copies, project artifacts and command files in order.
// A failure after preflight still records what was written before returning
// the original error.
func (run *managedInstall) apply() error {
	locations, targetDigests, err := installer.SkillWithDigests(run.resolved, run.targets, run.previous, run.force)
	run.locations = locations
	run.targetDigests = targetDigests
	if err != nil {
		return run.failAfterWrites(err)
	}
	if !run.scope.Global {
		artifacts, artifactErr := installer.InstallArtifacts(
			run.selected,
			run.targets,
			run.scope.Root,
			previousArtifacts(run.previous),
			run.force,
		)
		run.artifacts = artifacts
		if artifactErr != nil {
			return run.failAfterWrites(artifactErr)
		}
	}
	// A slash-only skill is also installed as a command for a target that lists
	// user-invoked entries separately. Unlike the artifacts above this applies at
	// both scopes, so it is recorded on its own lock field rather than alongside
	// them.
	commands, commandErr := installer.InstallCommands(run.resolved, run.targets, previousCommands(run.previous), run.force)
	run.commands = commands
	if commandErr != nil {
		return run.failAfterWrites(commandErr)
	}
	if dropErr := installer.RemoveDropped(run.name, run.scope, run.previous, run.targets, run.force); dropErr != nil {
		return run.failAfterWrites(dropErr)
	}
	return nil
}

func (run *managedInstall) failAfterWrites(original error) error {
	if len(run.locations) == 0 && len(run.artifacts) == 0 && len(run.commands) == 0 {
		return original
	}
	targetNames := installedTargetNames(run.targets, run.targetDigests)
	run.lock.Skills[run.name] = run.lockEntry(targetNames)
	if saveErr := state.SaveLock(run.scope.LockPath, *run.lock); saveErr != nil {
		return fmt.Errorf("%w (also failed to record the partial install in the lock: %w)", original, saveErr)
	}
	return original
}

func (run *managedInstall) record() error {
	targetNames := make([]string, 0, len(run.targets))
	for _, target := range run.targets {
		targetNames = append(targetNames, target.Name)
	}
	run.lock.Skills[run.name] = run.lockEntry(targetNames)
	if run.origin == state.LockOriginDeclared && run.requirementsManifest != nil {
		run.requirementsManifest.Requirements[run.name] = state.Requirement{
			Catalog: run.resolved.Catalog.Name, Targets: targetNames, Hooks: run.hooksEnabled,
		}
		if err := state.SaveManifest(run.scope.ManifestPath, *run.requirementsManifest); err != nil {
			return err
		}
	}
	return state.SaveLock(run.scope.LockPath, *run.lock)
}

func (run *managedInstall) lockEntry(targetNames []string) state.LockSkill {
	source := catalog.RedactSource(run.resolved.Catalog.Registration.Source)
	ref := run.resolved.Catalog.Registration.Ref
	if run.keepLockedRef {
		ref = run.entry.Ref
	}
	return state.LockSkill{
		Catalog: run.resolved.Catalog.Name, Source: source, Ref: ref,
		Version: run.resolved.Version,
		Commit:  run.resolved.Catalog.Commit, Digest: run.resolved.Digest, TargetDigests: run.targetDigests,
		Targets: targetNames, Locations: run.locations, Artifacts: run.artifacts, Commands: run.commands,
		Instructions: run.instructionsEnabled, Hooks: run.hooksEnabled,
		Declared: run.origin == state.LockOriginDeclared, Origin: run.origin,
		CommitFingerprint: run.resolved.Catalog.CommitFingerprint,
		DigestFingerprint: run.digestFingerprint,
	}
}

func previousArtifacts(previous *state.LockSkill) []state.LockArtifact {
	if previous == nil {
		return nil
	}
	return previous.Artifacts
}

func installedTargetNames(targets []installer.Target, targetDigests map[string]string) []string {
	names := make([]string, 0, len(targets))
	for _, target := range targets {
		if _, installed := targetDigests[target.Name]; installed {
			names = append(names, target.Name)
		}
	}
	return names
}
