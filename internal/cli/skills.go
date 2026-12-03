package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/phillarmonic/repertoire-ai/internal/catalog"
	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/phillarmonic/repertoire-ai/internal/state"
	"github.com/spf13/cobra"
)

func newSkillCommands(globalScope, projectScope, force, dryRun *bool, overrideFlags *[]string) []*cobra.Command {
	var catalogName string
	var requestedTargets []string
	var addWithHooks, addNoHooks bool
	var addSourceName string
	var addSkills []string
	add := &cobra.Command{
		Use:   "add <skill|source>[,<skill>...]",
		Short: "Declare and install skills, or register a catalog source and install from it",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			scope, manifest, lock, err := loadInstallationState(*globalScope, *projectScope)
			if err != nil {
				return err
			}
			hooks, err := hookChoiceFromFlags(addWithHooks, addNoHooks, hookChoicePrompt)
			if err != nil {
				return err
			}
			return runAdd(command, scope, &manifest, &lock, args, addOptions{
				catalogName:      catalogName,
				name:             addSourceName,
				skills:           addSkills,
				requestedTargets: requestedTargets,
				overrideFlags:    overrideFlags,
				force:            *force,
				dryRun:           *dryRun,
				hooks:            hooks,
			})
		},
	}
	add.Flags().StringVar(&catalogName, "catalog", "", "resolve from this catalog")
	add.Flags().StringVar(&addSourceName, "name", "", "catalog name when adding a source")
	add.Flags().StringSliceVar(&addSkills, "skill", nil, "install these skills from a source (repeatable)")
	add.Flags().StringSliceVar(&requestedTargets, "target", nil, "agent target (repeatable; omit to detect installed clients)")
	add.Flags().BoolVar(&addWithHooks, "with-hooks", false, "install optional managed hooks and project integrations")
	add.Flags().BoolVar(&addNoHooks, "no-hooks", false, "skip optional managed hooks and project integrations")
	add.ValidArgsFunction = completeAvailableSkills(globalScope, projectScope, &catalogName, overrideFlags)
	_ = add.RegisterFlagCompletionFunc("catalog", completeCatalogs(globalScope, projectScope, false))
	_ = add.RegisterFlagCompletionFunc("name", cobra.NoFileCompletions)
	_ = add.RegisterFlagCompletionFunc("skill", completeAddSourceSkills(&addSourceName, overrideFlags))
	_ = add.RegisterFlagCompletionFunc("target", completeTargets)

	var installCatalog string
	var installTargets []string
	var installWithHooks, installNoHooks bool
	installCommand := &cobra.Command{
		Use:   "install [skill[,skill...]]",
		Short: "Install one or more skills, or synchronize requirements",
		Args:  cobra.ArbitraryArgs,
		RunE: func(command *cobra.Command, args []string) error {
			scope, manifest, lock, err := loadInstallationState(*globalScope, *projectScope)
			if err != nil {
				return err
			}
			hooks, err := hookChoiceFromFlags(installWithHooks, installNoHooks, hookChoicePrompt)
			if err != nil {
				return err
			}
			if selected := splitNameList(args); len(selected) > 0 {
				for _, name := range selected {
					requirement, declared := manifest.Requirements[name]
					selectedCatalog := installCatalog
					targets := installTargets
					nameHooks := hooks
					if declared {
						if selectedCatalog == "" {
							selectedCatalog = requirement.Catalog
						}
						if len(targets) == 0 {
							targets = requirement.Targets
						}
						if !installWithHooks && !installNoHooks {
							nameHooks = hookChoiceNo
							if requirement.Hooks {
								nameHooks = hookChoiceYes
							}
						}
					}
					if _, err := installNamed(command, scope, &manifest, &lock, name, selectedCatalog, targets, declared, *force, false, nameHooks, *dryRun, overrideFlags); err != nil {
						return err
					}
					if !*dryRun {
						_, _ = fmt.Fprintf(command.OutOrStdout(), "installed %s\n", name)
					}
				}
				return nil
			}
			names := sortedRequirements(manifest.Requirements)
			for _, name := range names {
				requirement := manifest.Requirements[name]
				targets := requirement.Targets
				if len(installTargets) > 0 {
					targets = installTargets
				}
				requirementHooks := hooks
				if !installWithHooks && !installNoHooks {
					requirementHooks = hookChoiceNo
					if requirement.Hooks {
						requirementHooks = hookChoiceYes
					}
				}
				if _, err := installNamed(command, scope, &manifest, &lock, name, requirement.Catalog, targets, true, *force, false, requirementHooks, *dryRun, overrideFlags); err != nil {
					return err
				}
				if !*dryRun {
					_, _ = fmt.Fprintf(command.OutOrStdout(), "installed %s\n", name)
				}
			}
			return nil
		},
	}
	installCommand.Flags().StringVar(&installCatalog, "catalog", "", "resolve from this catalog")
	installCommand.Flags().StringSliceVar(&installTargets, "target", nil, "agent target (repeatable)")
	installCommand.Flags().BoolVar(&installWithHooks, "with-hooks", false, "install optional managed hooks and project integrations")
	installCommand.Flags().BoolVar(&installNoHooks, "no-hooks", false, "skip optional managed hooks and project integrations")
	installCommand.ValidArgsFunction = completeAvailableSkills(globalScope, projectScope, &installCatalog, overrideFlags)
	_ = installCommand.RegisterFlagCompletionFunc("catalog", completeCatalogs(globalScope, projectScope, false))
	_ = installCommand.RegisterFlagCompletionFunc("target", completeTargets)

	var available bool
	var listCatalog, listFormat string
	var listWide bool
	list := &cobra.Command{
		Use:   "list",
		Short: "List installed or available skills",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			noteDryRunNoOp(command, *dryRun)
			format, err := resolveSkillListFormat(listFormat, command.OutOrStdout(), listWide)
			if err != nil {
				return err
			}
			_, manifest, lock, err := loadInstallationState(*globalScope, *projectScope)
			if err != nil {
				return err
			}
			if !available {
				names := make([]string, 0, len(lock.Skills))
				for name := range lock.Skills {
					names = append(names, name)
				}
				sort.Strings(names)
				entries := make([]skillListEntry, 0, len(names))
				for _, name := range names {
					entry := lock.Skills[name]
					entries = append(entries, skillListEntry{
						Name: name, Catalog: entry.Catalog, Version: entry.Version,
						Origin: entry.EffectiveOrigin(), Targets: entry.Targets,
					})
				}
				return writeSkillList(command.OutOrStdout(), entries, format, listWide, false)
			}
			manager, err := newCatalogManager("", *overrideFlags)
			if err != nil {
				return err
			}
			type availableSkill struct{ name, catalog, version string }
			var skills []availableSkill
			for _, source := range catalog.Sources(manifest) {
				if listCatalog != "" && source.Name != listCatalog {
					continue
				}
				resolved, err := manager.Materialize(source, true)
				if err != nil {
					if listCatalog != "" {
						return err
					}
					_, _ = fmt.Fprintf(command.ErrOrStderr(), "warning: skipped catalog %s: %v\n", source.Name, err)
					continue
				}
				catalogName := source.Name
				if resolved.Loose {
					catalogName += " (loose)"
				}
				for name, entry := range resolved.Manifest.Catalog.Skills {
					root := filepath.Join(resolved.Root, filepath.FromSlash(entry.Path))
					skills = append(skills, availableSkill{
						name: name, catalog: catalogName, version: installer.SkillVersion(root),
					})
				}
			}
			sort.Slice(skills, func(i, j int) bool {
				if skills[i].name == skills[j].name {
					return skills[i].catalog < skills[j].catalog
				}
				return skills[i].name < skills[j].name
			})
			entries := make([]skillListEntry, 0, len(skills))
			for _, skill := range skills {
				entries = append(entries, skillListEntry{
					Name: skill.name, Catalog: skill.catalog, Version: skill.version, Origin: "available",
				})
			}
			return writeSkillList(command.OutOrStdout(), entries, format, listWide, true)
		},
	}
	list.Flags().BoolVar(&available, "available", false, "list skills offered by catalogs")
	list.Flags().StringVar(&listCatalog, "catalog", "", "limit available skills to a catalog")
	list.Flags().StringVar(&listFormat, "format", "auto", "output format: auto, table, tsv, or json")
	list.Flags().BoolVar(&listWide, "wide", false, "show individual targets in table output")
	_ = list.RegisterFlagCompletionFunc("catalog", completeCatalogs(globalScope, projectScope, false))
	_ = list.RegisterFlagCompletionFunc("format", completeListFormats)

	var updateTargets []string
	var updateWithHooks, updateNoHooks bool
	update := &cobra.Command{
		Use:   "update [skill[,skill...]]",
		Short: "Refresh and update installed skills",
		Args:  cobra.ArbitraryArgs,
		RunE: func(command *cobra.Command, args []string) error {
			scope, manifest, lock, err := loadInstallationState(*globalScope, *projectScope)
			if err != nil {
				return err
			}
			manager, err := newCatalogManager("", *overrideFlags)
			if err != nil {
				return err
			}
			selected := splitNameList(args)
			var names []string
			if len(selected) > 0 {
				var catalogs []string
				for _, name := range selected {
					if _, exists := lock.Skills[name]; exists {
						names = append(names, name)
						continue
					}
					if catalogVisible(manifest, name) {
						catalogs = append(catalogs, name)
						continue
					}
					return fmt.Errorf("skill %q is not installed", name)
				}
				if len(catalogs) > 0 {
					if *dryRun {
						if err := previewCatalogUpdate(command, manager, manifest, catalogs); err != nil {
							return err
						}
					} else {
						refreshed, err := refreshCatalogs(manager, manifest, catalogs)
						if err != nil {
							return err
						}
						for _, source := range refreshed {
							_, _ = fmt.Fprintf(command.OutOrStdout(), "updated catalog %s\t%s\n", source.Name, source.Commit)
						}
					}
				}
			} else {
				if len(lock.Skills) == 0 && len(manifest.Skills) == 0 && len(manifest.Requirements) == 0 {
					_, _ = fmt.Fprintln(command.OutOrStdout(), "update: nothing installed; nothing to update")
					return nil
				}
				if *dryRun {
					if err := previewCatalogUpdate(command, manager, manifest, nil); err != nil {
						return err
					}
				} else {
					refreshed, err := refreshCatalogsWarn(manager, manifest, nil, command.ErrOrStderr())
					if err != nil {
						return err
					}
					for _, source := range refreshed {
						_, _ = fmt.Fprintf(command.OutOrStdout(), "updated catalog %s\t%s\n", source.Name, source.Commit)
					}
				}
				for name := range lock.Skills {
					names = append(names, name)
				}
				sort.Strings(names)
			}
			for _, name := range names {
				entry := lock.Skills[name]
				targets := entry.Targets
				if len(updateTargets) > 0 {
					targets = updateTargets
				}
				hooks, err := hookChoiceFromFlags(updateWithHooks, updateNoHooks, hookChoiceNo)
				if err != nil {
					return err
				}
				if !updateWithHooks && !updateNoHooks &&
					(entry.Hooks || (!entry.Instructions && len(entry.Artifacts) > 0)) {
					hooks = hookChoiceYes
				}
				if _, err := installNamed(command, scope, &manifest, &lock, name, entry.Catalog, targets, entry.Declared, *force, true, hooks, *dryRun, overrideFlags); err != nil {
					return err
				}
				if !*dryRun {
					_, _ = fmt.Fprintf(command.OutOrStdout(), "updated %s\n", name)
				}
			}
			return nil
		},
	}
	update.Flags().StringSliceVar(&updateTargets, "target", nil, "agent target (repeatable; use \"all\" for every target)")
	update.Flags().BoolVar(&updateWithHooks, "with-hooks", false, "install optional managed hooks and project integrations")
	update.Flags().BoolVar(&updateNoHooks, "no-hooks", false, "remove optional managed hooks and project integrations")
	update.ValidArgsFunction = completeInstalledSkillsAndCatalogs(globalScope, projectScope)
	_ = update.RegisterFlagCompletionFunc("target", completeTargets)
	remove := &cobra.Command{
		Use:   "remove <skill>[,<skill>...]",
		Short: "Remove one or more managed skills",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			scope, manifest, lock, err := loadInstallationState(*globalScope, *projectScope)
			if err != nil {
				return err
			}
			for _, name := range splitNameList(args) {
				if err := removeSkill(command, scope, &manifest, &lock, name, *force, *dryRun); err != nil {
					return err
				}
			}
			return nil
		},
	}
	remove.ValidArgsFunction = completeInstalledSkills(globalScope, projectScope)

	var showFormat string
	show := newShowCommand(globalScope, projectScope, dryRun, overrideFlags, &showFormat)
	return []*cobra.Command{add, installCommand, list, show, update, remove}
}

// removeSkill removes one managed skill from the selected scope. It mutates the
// in-memory manifest and lock and saves them, so a caller removing several
// skills can loop over it and persist each change.
func removeSkill(command *cobra.Command, scope state.Scope, manifest *state.Manifest, lock *state.Lock, name string, force, dryRun bool) error {
	entry, exists := lock.Skills[name]
	if !exists {
		return fmt.Errorf("skill %q is not installed", name)
	}
	targets, err := installer.ResolveTargets(scope, entry.Targets, "")
	if err != nil {
		return err
	}
	out := command.OutOrStdout()
	if dryRun {
		plans, planErr := installer.PlanRemove(name, targets, entry, force)
		if planErr != nil {
			return planErr
		}
		commandPlans, commandErr := installer.PlanRemoveCommands(name, entry, force)
		if commandErr != nil {
			return commandErr
		}
		if err := writeRemoveCopyPlans(out, append(plans, commandPlans...)); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "would remove lock entry %s\n", name)
		if entry.EffectiveOrigin() == state.LockOriginDeclared {
			_, _ = fmt.Fprintf(out, "would remove requirement %s\n", name)
		}
		return nil
	}
	if err := installer.RemoveArtifacts(entry.Artifacts, scope.Root, force); err != nil {
		return err
	}
	if scope.Global {
		if err := removeGlobalProjectArtifacts(lock, name, force); err != nil {
			return err
		}
	}
	if err := installer.RemoveCommands(name, entry.Commands, force); err != nil {
		return err
	}
	if err := installer.Remove(name, targets, entry, force); err != nil {
		return err
	}
	delete(lock.Skills, name)
	if entry.EffectiveOrigin() == state.LockOriginDeclared {
		delete(manifest.Requirements, name)
		if err := state.SaveManifest(scope.ManifestPath, *manifest); err != nil {
			return err
		}
	}
	if err := state.SaveLock(scope.LockPath, *lock); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "removed %s\n", name)
	return nil
}

func removeGlobalProjectArtifacts(lock *state.Lock, skillName string, force bool) error {
	for projectRoot, skills := range lock.Projects {
		entry, exists := skills[skillName]
		if !exists {
			continue
		}
		if err := installer.RemoveArtifacts(entry.Artifacts, projectRoot, force); err != nil {
			return fmt.Errorf("remove project artifacts from %s: %w", projectRoot, err)
		}
		delete(skills, skillName)
		if len(skills) == 0 {
			delete(lock.Projects, projectRoot)
		} else {
			lock.Projects[projectRoot] = skills
		}
	}
	return nil
}

func loadInstallationState(globalScope, projectScope bool) (state.Scope, state.Manifest, state.Lock, error) {
	scope, manifest, err := loadScope(globalScope, projectScope)
	if err != nil {
		return state.Scope{}, state.Manifest{}, state.Lock{}, err
	}
	lock, err := state.LoadLock(scope.LockPath)
	return scope, manifest, lock, err
}

func installNamed(
	command *cobra.Command,
	scope state.Scope,
	manifest *state.Manifest,
	lock *state.Lock,
	name, catalogName string,
	requestedTargets []string,
	declared, force, refresh bool,
	hooks hookChoice,
	dryRun bool,
	overrideFlags *[]string,
) (bool, error) {
	origin := state.LockOriginAdHoc
	if declared {
		origin = state.LockOriginDeclared
	}
	return installManaged(command, scope, *manifest, manifest, lock, name, catalogName, requestedTargets, origin, force, refresh, false, hooks, dryRun, overrideFlags)
}

// previousCommands returns the command records of a previous install, so a
// reinstall recognises the files it wrote and refuses to replace an edited one.
func previousCommands(previous *state.LockSkill) []state.LockCommand {
	if previous == nil {
		return nil
	}
	return previous.Commands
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
	force, refresh, protectGlobal bool,
	hooks hookChoice,
	dryRun bool,
	overrideFlags *[]string,
) (bool, error) {
	manager, err := newCatalogManager("", *overrideFlags)
	if err != nil {
		return false, err
	}
	var resolved installer.ResolvedSkill
	if dryRun {
		resolved, err = installer.ResolveCached(manager, resolutionManifest, name, catalogName)
	} else {
		resolved, err = installer.Resolve(manager, resolutionManifest, name, catalogName, refresh)
	}
	if err != nil {
		if dryRun {
			if cloneLine, ok := dryRunCloneLine(manager, resolutionManifest, catalogName); ok {
				_, _ = fmt.Fprintln(command.OutOrStdout(), cloneLine)
				return false, nil
			}
		}
		return false, err
	}
	digestFingerprint, digestErr := installer.VerifyTrustedDigest(resolved)
	if digestErr != nil {
		return false, digestErr
	}
	targets, err := installer.ResolveTargets(scope, requestedTargets, "")
	if err != nil {
		return false, err
	}
	var previous *state.LockSkill
	if entry, exists := lock.Skills[name]; exists {
		if protectGlobal && scope.Global && !force {
			source := catalog.RedactSource(catalog.NormalizeSource(resolved.Catalog.Registration.Source))
			if entry.Catalog != resolved.Catalog.Name || entry.Source != source || entry.Ref != resolved.Catalog.Registration.Ref {
				if dryRun {
					_, _ = fmt.Fprintf(command.OutOrStdout(), "would refuse: global skill %q is managed from a different catalog source or ref\n", name)
				}
				return false, fmt.Errorf("global skill %q is managed from a different catalog source or ref; use --force to replace it", name)
			}
		}
		previous = &entry
	}
	if dryRun {
		plans, planErr := installer.PlanSkill(resolved, targets, previous, force)
		if planErr != nil {
			return false, planErr
		}
		commandPlans, commandErr := installer.PlanCommands(resolved, targets, previous, force)
		if commandErr != nil {
			return false, commandErr
		}
		if writeErr := writeSkillCopyPlans(command.OutOrStdout(), append(plans, commandPlans...)); writeErr != nil {
			return false, writeErr
		}
		if origin == state.LockOriginDeclared && requirementsManifest != nil {
			_, _ = fmt.Fprintf(command.OutOrStdout(), "would write requirement %s\n", name)
		}
		_, _ = fmt.Fprintf(command.OutOrStdout(), "would write lock entry %s\n", name)
		return false, nil
	}
	locations, targetDigests, err := installer.SkillWithDigests(resolved, targets, previous, force)
	if err != nil {
		return false, err
	}
	hooksEnabled, err := resolveHookChoice(command, scope, resolved, targets, hooks)
	if err != nil {
		return false, err
	}
	var artifacts []state.LockArtifact
	instructionsEnabled := !scope.Global && hasProjectInstructions(resolved, targets)
	if !scope.Global {
		var previousArtifacts []state.LockArtifact
		if previous != nil {
			previousArtifacts = previous.Artifacts
		}
		selected := installer.ProjectArtifacts(resolved, hooksEnabled)
		artifacts, err = installer.InstallArtifacts(selected, targets, scope.Root, previousArtifacts, force)
		if err != nil {
			return false, err
		}
	}
	// A slash-only skill is also installed as a command for a target that lists
	// user-invoked entries separately. Unlike the artifacts above this applies at
	// both scopes, so it is recorded on its own lock field rather than alongside
	// them.
	commands, err := installer.InstallCommands(resolved, targets, previousCommands(previous), force)
	if err != nil {
		return false, err
	}
	targetNames := make([]string, 0, len(targets))
	for _, target := range targets {
		targetNames = append(targetNames, target.Name)
	}
	source := catalog.RedactSource(resolved.Catalog.Registration.Source)
	lock.Skills[name] = state.LockSkill{
		Catalog: resolved.Catalog.Name, Source: source, Ref: resolved.Catalog.Registration.Ref,
		Version: resolved.Version,
		Commit:  resolved.Catalog.Commit, Digest: resolved.Digest, TargetDigests: targetDigests,
		Targets: targetNames, Locations: locations, Artifacts: artifacts, Commands: commands,
		Instructions: instructionsEnabled, Hooks: hooksEnabled,
		Declared: origin == state.LockOriginDeclared, Origin: origin,
		CommitFingerprint: resolved.Catalog.CommitFingerprint,
		DigestFingerprint: digestFingerprint,
	}
	if origin == state.LockOriginDeclared && requirementsManifest != nil {
		requirementsManifest.Requirements[name] = state.Requirement{
			Catalog: resolved.Catalog.Name, Targets: targetNames, Hooks: hooksEnabled,
		}
		if err := state.SaveManifest(scope.ManifestPath, *requirementsManifest); err != nil {
			return false, err
		}
	}
	return hooksEnabled, state.SaveLock(scope.LockPath, *lock)
}

type hookChoice int

const (
	hookChoicePrompt hookChoice = iota
	hookChoiceYes
	hookChoiceNo
)

func hookChoiceFromFlags(withHooks, noHooks bool, fallback hookChoice) (hookChoice, error) {
	if withHooks && noHooks {
		return fallback, errors.New("--with-hooks and --no-hooks are mutually exclusive")
	}
	if withHooks {
		return hookChoiceYes, nil
	}
	if noHooks {
		return hookChoiceNo, nil
	}
	return fallback, nil
}

func resolveHookChoice(
	command *cobra.Command,
	scope state.Scope,
	resolved installer.ResolvedSkill,
	targets []installer.Target,
	choice hookChoice,
) (bool, error) {
	if scope.Global || !hasManagedArtifacts(resolved, targets) {
		return false, nil
	}
	if choice == hookChoiceYes {
		return true, nil
	}
	if choice == hookChoiceNo || !interactiveInput(command.InOrStdin()) {
		return false, nil
	}
	_, _ = fmt.Fprint(command.OutOrStdout(), "Install optional managed hooks and project integrations? [y/N] ")
	answer, err := bufio.NewReader(command.InOrStdin()).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes", nil
}

func hasManagedArtifacts(resolved installer.ResolvedSkill, targets []installer.Target) bool {
	if len(resolved.Artifacts["all"]) > 0 {
		return true
	}
	for _, target := range targets {
		if len(resolved.Artifacts[target.Name]) > 0 {
			return true
		}
	}
	return false
}

func hasProjectInstructions(resolved installer.ResolvedSkill, targets []installer.Target) bool {
	if len(resolved.Instructions["all"]) > 0 {
		return true
	}
	for _, target := range targets {
		if len(resolved.Instructions[target.Name]) > 0 {
			return true
		}
	}
	return false
}

func interactiveInput(input io.Reader) bool {
	file, ok := input.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// expandSkillSelectors turns add-command arguments into a concrete, ordered,
// deduplicated list of skill names. Each argument may be a comma-separated
// list, and any element containing glob metacharacters (* or ?) is expanded
// against the skills offered by the visible catalogs. Plain names pass
// through unvalidated; resolution reports unknown names later.
func expandSkillSelectors(manifest state.Manifest, catalogName string, args []string, overrideFlags *[]string) ([]string, error) {
	selectors := splitNameList(args)
	if len(selectors) == 0 {
		return nil, errors.New("at least one skill name is required")
	}
	hasGlob := false
	for _, selector := range selectors {
		if strings.ContainsAny(selector, "*?") {
			hasGlob = true
			break
		}
	}
	if !hasGlob {
		return dedupeNames(selectors), nil
	}
	manager, err := newCatalogManager("", *overrideFlags)
	if err != nil {
		return nil, err
	}
	var available []string
	var materializeErrs []error
	for _, source := range catalog.Sources(manifest) {
		if catalogName != "" && source.Name != catalogName {
			continue
		}
		resolved, err := manager.Materialize(source, true)
		if err != nil {
			materializeErrs = append(materializeErrs, err)
			continue
		}
		for name := range resolved.Manifest.Catalog.Skills {
			available = append(available, name)
		}
	}
	sort.Strings(available)
	expanded := make([]string, 0, len(selectors))
	for _, selector := range selectors {
		if !strings.ContainsAny(selector, "*?") {
			expanded = append(expanded, selector)
			continue
		}
		matched := false
		for _, name := range available {
			if ok, _ := path.Match(selector, name); ok {
				expanded = append(expanded, name)
				matched = true
			}
		}
		if !matched {
			if len(available) == 0 && len(materializeErrs) > 0 {
				return nil, materializeErrs[0]
			}
			return nil, fmt.Errorf("pattern %q matched no available skills", selector)
		}
	}
	return dedupeNames(expanded), nil
}

func dedupeNames(names []string) []string {
	seen := make(map[string]struct{}, len(names))
	result := make([]string, 0, len(names))
	for _, name := range names {
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		result = append(result, name)
	}
	return result
}

func catalogVisible(manifest state.Manifest, name string) bool {
	for _, source := range catalog.Sources(manifest) {
		if source.Name == name {
			return true
		}
	}
	return false
}

func sortedRequirements(requirements map[string]state.Requirement) []string {
	names := make([]string, 0, len(requirements))
	for name := range requirements {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
