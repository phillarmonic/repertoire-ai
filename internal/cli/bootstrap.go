package cli

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sort"

	"github.com/phillarmonic/repertoire-ai/internal/catalog"
	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/phillarmonic/repertoire-ai/internal/state"
	"github.com/spf13/cobra"
)

func newBootstrapCommands(globalScope, projectScope, force, dryRun *bool, overrideFlags *[]string) []*cobra.Command {
	bootstrap := &cobra.Command{
		Use:   "bootstrap",
		Short: "Install skills declared by the project bootstrap manifest",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return runBootstrap(command, *globalScope, *projectScope, *force, false, *dryRun, overrideFlags)
		},
	}
	syncCommand := &cobra.Command{
		Use:   "sync",
		Short: "Refresh and synchronize project bootstrap skills",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			return runBootstrap(command, *globalScope, *projectScope, *force, true, *dryRun, overrideFlags)
		},
	}
	return []*cobra.Command{bootstrap, syncCommand}
}

func runBootstrap(command *cobra.Command, globalFlag, projectFlag, force, refresh, dryRun bool, overrideFlags *[]string) error {
	if globalFlag || projectFlag {
		return errors.New("bootstrap and sync use per-skill scope; --global and --project are not supported")
	}
	projectScope, err := state.ResolveScope(state.ScopeOptions{Project: true})
	if err != nil {
		return err
	}
	manifest, err := loadManifest(projectScope.ManifestPath)
	if err != nil {
		return err
	}
	legacyPath := filepath.Join(projectScope.Root, state.BootstrapFileName)
	if ensureErr := ensureBootstrapSkills(command, &manifest, projectScope.ManifestPath, legacyPath, refresh, dryRun, overrideFlags); ensureErr != nil {
		return ensureErr
	}
	if refresh && !dryRun {
		if refreshErr := refreshBootstrapCatalogs(manifest, overrideFlags); refreshErr != nil {
			return refreshErr
		}
	}
	if refresh && dryRun {
		manager, managerErr := newCatalogManager("", *overrideFlags)
		if managerErr != nil {
			return managerErr
		}
		if previewErr := previewCatalogUpdate(command, manager, manifest, nil); previewErr != nil {
			return previewErr
		}
	}

	projectLock, err := state.LoadLock(projectScope.LockPath)
	if err != nil {
		return err
	}
	if relocateErr := installer.RelocateProjectLock(&projectLock, projectScope.Root); relocateErr != nil {
		return relocateErr
	}
	var globalScope state.Scope
	var globalLock state.Lock
	globalLoaded := false

	for _, declaration := range bootstrapDeclarations(manifest) {
		name := declaration.name
		scope := projectScope
		lock := &projectLock
		protectGlobal := false
		if declaration.scope == state.BootstrapScopeGlobal {
			if !globalLoaded {
				globalScope, err = state.ResolveScope(state.ScopeOptions{Global: true, Directory: projectScope.Root})
				if err != nil {
					return err
				}
				globalLock, err = state.LoadLock(globalScope.LockPath)
				if err != nil {
					return err
				}
				globalLoaded = true
			}
			scope = globalScope
			lock = &globalLock
			protectGlobal = true
		}
		hooks := hookChoiceNo
		if declaration.hooks {
			hooks = hookChoiceYes
		}
		if _, err := installManaged(
			command,
			scope,
			manifest,
			nil,
			lock,
			name,
			declaration.catalog,
			declaration.targets,
			state.LockOriginBootstrap,
			force,
			false,
			protectGlobal,
			!refresh,
			hooks,
			dryRun,
			overrideFlags,
		); err != nil {
			return err
		}
		if declaration.scope == state.BootstrapScopeGlobal && !dryRun {
			entry := globalLock.Skills[name]
			if err := installBootstrapProjectArtifacts(
				projectScope,
				globalScope.LockPath,
				manifest,
				&globalLock,
				name,
				declaration.catalog,
				entry.Targets,
				declaration.hooks,
				force,
				overrideFlags,
			); err != nil {
				return err
			}
		}
		if dryRun {
			continue
		}
		action := "bootstrapped"
		if refresh {
			action = "synced"
		}
		_, _ = fmt.Fprintf(command.OutOrStdout(), "%s %s (%s)\n", action, name, declaration.scope)
	}
	return nil
}

// bootstrapDeclaration is one skill bootstrap installs, flattened from either
// manifest section. A requirements entry is what `repertoire add --project`
// writes, so bootstrap has to install it or a fresh clone of such a project
// installs nothing.
type bootstrapDeclaration struct {
	name    string
	catalog string
	scope   string
	targets []string
	hooks   bool
}

func bootstrapDeclarations(manifest state.Manifest) []bootstrapDeclaration {
	names := make([]string, 0, len(manifest.Skills))
	for name := range manifest.Skills {
		names = append(names, name)
	}
	sort.Strings(names)
	declarations := make([]bootstrapDeclaration, 0, len(names)+len(manifest.Requirements))
	declared := make(map[string]bool, len(names))
	for _, name := range names {
		skill := manifest.Skills[name]
		declarations = append(declarations, bootstrapDeclaration{
			name:    name,
			catalog: skill.Catalog,
			scope:   skill.Scope,
			targets: skill.Targets,
			hooks:   skill.Hooks,
		})
		declared[name] = true
	}
	required := make([]string, 0, len(manifest.Requirements))
	for name := range manifest.Requirements {
		required = append(required, name)
	}
	sort.Strings(required)
	for _, name := range required {
		if declared[name] {
			continue
		}
		requirement := manifest.Requirements[name]
		declarations = append(declarations, bootstrapDeclaration{
			name:    name,
			catalog: requirement.Catalog,
			scope:   state.BootstrapScopeProject,
			targets: requirement.Targets,
			hooks:   requirement.Hooks,
		})
	}
	return declarations
}

func installBootstrapProjectArtifacts(
	projectScope state.Scope,
	globalLockPath string,
	resolutionManifest state.Manifest,
	globalLock *state.Lock,
	name, catalogName string,
	targetNames []string,
	includeOptional, force bool,
	overrideFlags *[]string,
) error {
	manager, err := newCatalogManager("", *overrideFlags)
	if err != nil {
		return err
	}
	entry := globalLock.Skills[name]
	resolved, _, err := installer.ResolveLocked(manager, resolutionManifest, name, catalogName, false, entry)
	if err != nil {
		return err
	}
	targets, err := installer.ResolveTargets(projectScope, targetNames, "")
	if err != nil {
		return err
	}
	projectArtifacts := globalLock.Projects[projectScope.Root]
	if projectArtifacts == nil {
		projectArtifacts = map[string]state.LockProjectArtifacts{}
	}
	previous := projectArtifacts[name]
	selected := installer.ProjectArtifacts(resolved, includeOptional)
	artifacts, err := installer.InstallArtifacts(
		selected,
		targets,
		projectScope.Root,
		previous.Artifacts,
		force,
	)
	if err != nil {
		return err
	}
	if len(artifacts) == 0 {
		delete(projectArtifacts, name)
		if len(projectArtifacts) == 0 {
			delete(globalLock.Projects, projectScope.Root)
		} else {
			globalLock.Projects[projectScope.Root] = projectArtifacts
		}
		return state.SaveLock(globalLockPath, *globalLock)
	}
	skill := globalLock.Skills[name]
	projectArtifacts[name] = state.LockProjectArtifacts{
		Catalog:           resolved.Catalog.Name,
		Version:           resolved.Version,
		Source:            catalog.RedactSource(resolved.Catalog.Registration.Source),
		Ref:               resolved.Catalog.Registration.Ref,
		Commit:            resolved.Catalog.Commit,
		Targets:           targetNames,
		Artifacts:         artifacts,
		Instructions:      hasProjectInstructions(resolved, targets),
		Hooks:             includeOptional && hasManagedArtifacts(resolved, targets),
		CommitFingerprint: skill.CommitFingerprint,
		DigestFingerprint: skill.DigestFingerprint,
	}
	globalLock.Projects[projectScope.Root] = projectArtifacts
	return state.SaveLock(globalLockPath, *globalLock)
}

// ensureBootstrapSkills guarantees the project repertoire.yaml carries
// bootstrap declarations before bootstrap/sync runs. A legacy .repertoire.yaml
// is migrated into repertoire.yaml (and removed); a project without any
// declarations gets a generated starter on bootstrap, while sync errors.
func ensureBootstrapSkills(command *cobra.Command, manifest *state.Manifest, manifestPath, legacyPath string, refresh, dryRun bool, overrideFlags *[]string) error {
	out := command.OutOrStdout()
	_, statErr := os.Stat(legacyPath)
	legacyExists := statErr == nil

	if len(manifest.Skills) > 0 {
		if legacyExists {
			_, _ = fmt.Fprintf(
				out,
				"warning: %s is deprecated and ignored; merge its declarations into %s and delete it\n",
				state.BootstrapFileName,
				filepath.Base(manifestPath),
			)
		}
		return nil
	}

	if legacyExists {
		legacy, err := state.LoadBootstrapManifest(legacyPath)
		if err != nil {
			return err
		}
		for name, registration := range legacy.Catalogs {
			if existing, ok := manifest.Catalogs[name]; ok && existing.Source != registration.Source {
				_, _ = fmt.Fprintf(
					out,
					"warning: keeping catalog %q from %s; %s registers a different source\n",
					name,
					filepath.Base(manifestPath),
					state.BootstrapFileName,
				)
				continue
			}
			manifest.Catalogs[name] = registration
		}
		maps.Copy(manifest.Skills, legacy.Skills)
		if dryRun {
			_, _ = fmt.Fprintf(out, "would migrate %s into %s\n", state.BootstrapFileName, filepath.Base(manifestPath))
			return nil
		}
		if err := state.SaveManifest(manifestPath, *manifest); err != nil {
			return err
		}
		if err := os.Remove(legacyPath); err != nil {
			return fmt.Errorf("remove legacy bootstrap manifest: %w", err)
		}
		_, _ = fmt.Fprintf(out, "migrated %s into %s\n", state.BootstrapFileName, filepath.Base(manifestPath))
		return nil
	}

	// A manifest with declared requirements is not empty. `add --project`
	// writes requirements, so writing a starter skills list here would bury
	// the project's own declaration.
	if len(manifest.Requirements) > 0 {
		return nil
	}

	if refresh {
		return fmt.Errorf("%s declares no bootstrap skills", filepath.Base(manifestPath))
	}

	if dryRun {
		cloned, err := previewUncachedBuiltinClone(command, *overrideFlags)
		if err != nil {
			return err
		}
		if cloned {
			_, _ = fmt.Fprintf(out, "would create %s\n", filepath.Base(manifestPath))
			return nil
		}
	}
	starter, err := starterBootstrapSkills(*overrideFlags, dryRun)
	if err != nil {
		return err
	}
	maps.Copy(manifest.Skills, starter)
	_, statErr = os.Stat(manifestPath)
	manifestExists := statErr == nil
	if dryRun {
		if manifestExists {
			_, _ = fmt.Fprintf(out, "would add bootstrap skills to %s\n", filepath.Base(manifestPath))
		} else {
			_, _ = fmt.Fprintf(out, "would create %s\n", filepath.Base(manifestPath))
		}
		return nil
	}
	if !manifestExists {
		manifest.SetHeader(state.NewManifestHeader())
	}
	if err := state.SaveManifest(manifestPath, *manifest); err != nil {
		return err
	}
	if manifestExists {
		_, _ = fmt.Fprintf(out, "added bootstrap skills to %s\n", filepath.Base(manifestPath))
	} else {
		_, _ = fmt.Fprintf(out, "created %s\n", filepath.Base(manifestPath))
	}
	return nil
}

func starterBootstrapSkills(overrideFlags []string, cachedOnly bool) (map[string]state.BootstrapSkill, error) {
	manager, err := newCatalogManager("", overrideFlags)
	if err != nil {
		return nil, err
	}
	source := catalog.Source{
		Name:    catalog.BuiltinName,
		Builtin: true,
		Registration: state.CatalogRegistration{
			Source: catalog.BuiltinSource,
		},
	}
	var materialized catalog.Materialized
	if cachedOnly {
		materialized, err = manager.InspectCached(source)
	} else {
		materialized, err = manager.Materialize(source, false)
	}
	if err != nil {
		return nil, err
	}
	if materialized.Manifest.Catalog == nil || len(materialized.Manifest.Catalog.Skills) == 0 {
		return nil, errors.New("built-in catalog declares no skills")
	}
	names := make([]string, 0, len(materialized.Manifest.Catalog.Skills))
	for name := range materialized.Manifest.Catalog.Skills {
		names = append(names, name)
	}
	sort.Strings(names)
	return catalog.DefaultBootstrapSkills(catalog.BuiltinSource, names), nil
}

func refreshBootstrapCatalogs(manifest state.Manifest, overrideFlags *[]string) error {
	refreshAll := false
	used := map[string]struct{}{}
	for _, skill := range manifest.Skills {
		if skill.Catalog == "" {
			refreshAll = true
		} else {
			used[skill.Catalog] = struct{}{}
		}
	}
	for _, requirement := range manifest.Requirements {
		if requirement.Catalog == "" {
			refreshAll = true
		} else {
			used[requirement.Catalog] = struct{}{}
		}
	}
	manager, err := newCatalogManager("", *overrideFlags)
	if err != nil {
		return err
	}
	for _, source := range catalog.Sources(manifest) {
		if !refreshAll {
			if _, required := used[source.Name]; !required {
				continue
			}
		}
		if _, err := manager.Materialize(source, true); err != nil {
			return err
		}
	}
	return nil
}
