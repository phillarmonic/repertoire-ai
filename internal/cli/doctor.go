package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/phillarmonic/repertoire-ai/internal/doctor"
	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/phillarmonic/repertoire-ai/internal/state"
	"github.com/spf13/cobra"
)

func newDoctorCommand(globalScope, projectScope, force, dryRun *bool, overrideFlags *[]string) *cobra.Command {
	var fix, reset, yes bool
	var format string
	command := &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose and repair managed installations",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			noteDryRunNoOp(command, *dryRun)
			if *globalScope && *projectScope {
				return errors.New("--global and --project are mutually exclusive")
			}
			if (*globalScope || *projectScope) && !reset {
				return errors.New("doctor inspects the current project and global state; --global and --project are only supported together with --reset")
			}
			if reset {
				if *globalScope {
					// A global reset is a clean-slate operation: it never
					// falls through to doctor or bootstrap, so nothing gets
					// reinstalled from a project manifest afterwards.
					return runDoctorGlobalReset(command, yes, overrideFlags)
				}
				if err := runDoctorReset(command, yes, *force, overrideFlags); err != nil {
					return err
				}
			}
			env, err := doctorEnvironment(overrideFlags)
			if err != nil {
				return err
			}
			result, err := doctor.Run(env, fix)
			if err != nil {
				return err
			}
			if fix && hasDoctorCheck(result.Issues, "manifest-drift") {
				if runErr := runBootstrap(command, false, false, true, false, false, overrideFlags); runErr != nil {
					return runErr
				}
				env, err = doctorEnvironment(overrideFlags)
				if err != nil {
					return err
				}
				result, err = doctor.Run(env, false)
				if err != nil {
					return err
				}
			}
			if err := writeDoctorReport(command, env, result, format); err != nil {
				return err
			}
			if len(result.Issues) > 0 {
				if fix {
					return fmt.Errorf("doctor could not fix %d issue(s); see the report above", len(result.Issues))
				}
				return fmt.Errorf("doctor found %d issue(s); run repertoire doctor --fix to repair", len(result.Issues))
			}
			return nil
		},
	}
	command.Flags().BoolVar(&fix, "fix", false, "repair the issues doctor finds")
	command.Flags().BoolVar(&reset, "reset", false, "remove every managed artifact for the project and reinstall from repertoire.yaml; with --global, wipe the local configuration instead")
	command.Flags().BoolVar(&yes, "yes", false, "skip the --reset confirmation prompt")
	command.Flags().StringVar(&format, "format", "auto", "output format: auto, table, tsv, or json")
	return command
}

// doctorEnvironment loads both scopes. Outside a Git worktree the project
// half stays empty and doctor runs its global checks only.
func doctorEnvironment(overrideFlags *[]string) (*doctor.Env, error) {
	manager, err := newCatalogManager("", *overrideFlags)
	if err != nil {
		return nil, err
	}
	globalScope, err := state.ResolveScope(state.ScopeOptions{Global: true})
	if err != nil {
		return nil, err
	}
	globalManifest, err := loadManifest(globalScope.ManifestPath)
	if err != nil {
		return nil, err
	}
	globalLock, err := state.LoadLock(globalScope.LockPath)
	if err != nil {
		return nil, err
	}
	env := &doctor.Env{
		GlobalScope:    globalScope,
		GlobalManifest: globalManifest,
		GlobalLock:     globalLock,
		Manager:        manager,
	}
	projectScope, err := state.ResolveScope(state.ScopeOptions{Project: true})
	if err != nil {
		//nolint:nilerr // outside a Git worktree the project half stays empty; doctor runs global checks only
		return env, nil
	}
	projectManifest, err := loadManifest(projectScope.ManifestPath)
	if err != nil {
		return nil, err
	}
	projectLock, err := state.LoadLock(projectScope.LockPath)
	if err != nil {
		return nil, err
	}
	if relocateErr := installer.RelocateProjectLock(&projectLock, projectScope.Root); relocateErr != nil {
		return nil, relocateErr
	}
	env.ProjectRoot = projectScope.Root
	env.HasProject = true
	env.ProjectScope = projectScope
	env.ProjectManifest = projectManifest
	env.ProjectLock = projectLock
	return env, nil
}

func hasDoctorCheck(issues []doctor.Issue, check string) bool {
	for _, issue := range issues {
		if issue.Check == check {
			return true
		}
	}
	return false
}

func runDoctorReset(command *cobra.Command, yes, force bool, overrideFlags *[]string) error {
	projectScope, err := state.ResolveScope(state.ScopeOptions{Project: true})
	if err != nil {
		return err
	}
	if !yes {
		_, _ = fmt.Fprintf(
			command.OutOrStdout(),
			"Remove every managed artifact for %s and reinstall from repertoire.yaml? [y/N] ",
			projectScope.Root,
		)
		answer, readErr := bufio.NewReader(command.InOrStdin()).ReadString('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return readErr
		}
		answer = strings.ToLower(strings.TrimSpace(answer))
		if answer == "" {
			return errors.New("--reset requires --yes when standard input is not interactive")
		}
		if answer != "y" && answer != "yes" {
			return errors.New("reset aborted")
		}
	}

	projectLock, err := state.LoadLock(projectScope.LockPath)
	if err != nil {
		return err
	}
	lockUnreadable := false
	if relocateErr := installer.RelocateProjectLock(&projectLock, projectScope.Root); relocateErr != nil {
		// Reset is the recovery path for a lock whose recorded paths cannot be
		// trusted. Drop its entries without touching any path it names; the
		// forced bootstrap below rebuilds them inside this checkout.
		_, _ = fmt.Fprintf(command.ErrOrStderr(), "warning: ignoring project lock: %v\n", relocateErr)
		projectLock = state.NewLock()
		lockUnreadable = true
	}
	globalScope, err := state.ResolveScope(state.ScopeOptions{Global: true, Directory: projectScope.Root})
	if err != nil {
		return err
	}
	globalLock, err := state.LoadLock(globalScope.LockPath)
	if err != nil {
		return err
	}
	if !lockUnreadable {
		for _, name := range sortedMapKeys(projectLock.Skills) {
			entry := projectLock.Skills[name]
			targets, resolveErr := installer.ResolveTargets(projectScope, entry.Targets, "")
			if resolveErr != nil {
				writeRemovalWarning(command.ErrOrStderr(), "warning: could not resolve targets for %s: %v\n", name, resolveErr)
				targets = nil
			}
			if err := removeSkillFiles(projectScope, &projectLock, name, entry, targets, true, command.ErrOrStderr()); err != nil {
				return fmt.Errorf("reset %q: %w", name, err)
			}
			delete(projectLock.Skills, name)
		}
	}
	if err := state.SaveLock(projectScope.LockPath, projectLock); err != nil {
		return err
	}
	if pointers, exists := globalLock.Projects[projectScope.Root]; exists {
		for _, name := range sortedMapKeys(pointers) {
			entry := pointers[name]
			if err := removeProjectPointers(projectScope.Root, name, entry.Artifacts, true, command.ErrOrStderr()); err != nil {
				return fmt.Errorf("reset %q project pointers: %w", name, err)
			}
		}
		delete(globalLock.Projects, projectScope.Root)
	}
	if err := state.SaveLock(globalScope.LockPath, globalLock); err != nil {
		return err
	}
	_ = force // removal above already uses force semantics
	return runBootstrap(command, false, false, true, false, false, overrideFlags)
}

// runDoctorGlobalReset completely resets the local configuration: it removes
// every globally managed skill, wipes the global config directory
// (repertoire.yaml and repertoire.lock.json), and clears the catalog cache.
// It recreates nothing — the machine is left greenfield.
func runDoctorGlobalReset(command *cobra.Command, yes bool, overrideFlags *[]string) error {
	globalScope, err := state.ResolveScope(state.ScopeOptions{Global: true})
	if err != nil {
		return err
	}
	globalLock, err := state.LoadLock(globalScope.LockPath)
	if err != nil {
		return err
	}
	projectRoots := sortedMapKeys(globalLock.Projects)
	if !yes {
		_, _ = fmt.Fprintf(
			command.OutOrStdout(),
			"Remove every globally managed skill and reset the local configuration at %s?",
			globalScope.Root,
		)
		if len(projectRoots) > 0 {
			_, _ = fmt.Fprintln(command.OutOrStdout(), "\nThis also removes managed content from these project directories:")
			for _, projectRoot := range projectRoots {
				_, _ = fmt.Fprintf(command.OutOrStdout(), "  %s\n", projectRoot)
			}
		}
		_, _ = fmt.Fprint(command.OutOrStdout(), " [y/N] ")
		answer, readErr := bufio.NewReader(command.InOrStdin()).ReadString('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return readErr
		}
		answer = strings.ToLower(strings.TrimSpace(answer))
		if answer == "" {
			return errors.New("--reset requires --yes when standard input is not interactive")
		}
		if answer != "y" && answer != "yes" {
			return errors.New("reset aborted")
		}
	}

	for _, name := range sortedMapKeys(globalLock.Skills) {
		entry := globalLock.Skills[name]
		targets, resolveErr := installer.ResolveTargets(globalScope, entry.Targets, "")
		if resolveErr != nil {
			writeRemovalWarning(command.ErrOrStderr(), "warning: could not resolve targets for %s: %v\n", name, resolveErr)
			targets = nil
		}
		if removeErr := removeSkillFiles(globalScope, &globalLock, name, entry, targets, true, command.ErrOrStderr()); removeErr != nil {
			return fmt.Errorf("reset %q: %w", name, removeErr)
		}
		delete(globalLock.Skills, name)
	}
	// Remove any project pointers the skills loop did not reach, such as an
	// entry left behind after the global skill record itself was lost.
	for _, projectRoot := range sortedMapKeys(globalLock.Projects) {
		skills := globalLock.Projects[projectRoot]
		for _, name := range sortedMapKeys(skills) {
			entry := skills[name]
			if removeErr := removeProjectPointers(projectRoot, name, entry.Artifacts, true, command.ErrOrStderr()); removeErr != nil {
				return fmt.Errorf("reset %q project pointers: %w", name, removeErr)
			}
		}
		delete(globalLock.Projects, projectRoot)
	}

	manager, err := newCatalogManager("", *overrideFlags)
	if err != nil {
		return err
	}
	if manager.CacheRoot != "" {
		if err := os.RemoveAll(manager.CacheRoot); err != nil {
			return fmt.Errorf("clear catalog cache: %w", err)
		}
	}
	if err := os.RemoveAll(globalScope.Root); err != nil {
		return fmt.Errorf("remove %s: %w", globalScope.Root, err)
	}
	_, _ = fmt.Fprintf(command.OutOrStdout(), "reset local configuration at %s\n", globalScope.Root)
	return nil
}

func writeDoctorReport(command *cobra.Command, env *doctor.Env, result doctor.Result, format string) error {
	output := command.OutOrStdout()
	resolved, err := resolveDoctorFormat(format, output)
	if err != nil {
		return err
	}
	if resolved == "json" {
		return json.NewEncoder(output).Encode(result)
	}
	if !env.HasProject {
		_, _ = fmt.Fprintln(output, "note: not inside a Git worktree; skipped project checks")
	}
	if len(result.Issues) == 0 && len(result.Fixed) == 0 {
		_, err := fmt.Fprintln(output, "doctor: no issues found")
		return err
	}
	if len(result.Fixed) > 0 {
		if _, err := fmt.Fprintf(output, "fixed %d issue(s)\n", len(result.Fixed)); err != nil {
			return err
		}
		if resolved == "table" {
			if err := writeDoctorTable(output, result.Fixed); err != nil {
				return err
			}
		}
	}
	if len(result.Issues) > 0 {
		if resolved == "table" {
			return writeDoctorTable(output, result.Issues)
		}
		return writeDoctorTSV(output, result.Issues)
	}
	return nil
}

func resolveDoctorFormat(value string, output io.Writer) (string, error) {
	switch value {
	case "auto":
		if isTerminal(output) {
			return "table", nil
		}
		return "tsv", nil
	case "table", "tsv", "json":
		return value, nil
	default:
		return "", fmt.Errorf("unsupported doctor format %q; use auto, table, tsv, or json", value)
	}
}

func writeDoctorTable(output io.Writer, issues []doctor.Issue) error {
	table := tabwriter.NewWriter(output, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(table, "CHECK\tSCOPE\tSUBJECT\tDETAIL\tREMEDY"); err != nil {
		return err
	}
	for _, issue := range issues {
		if _, err := fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n",
			issue.Check, issue.Scope, issue.Subject, issue.Detail, issue.Remedy); err != nil {
			return err
		}
	}
	return table.Flush()
}

func writeDoctorTSV(output io.Writer, issues []doctor.Issue) error {
	for _, issue := range issues {
		if _, err := fmt.Fprintf(output, "%s\t%s\t%s\t%s\t%s\n",
			issue.Check, issue.Scope, issue.Subject, issue.Detail, issue.Remedy); err != nil {
			return err
		}
	}
	return nil
}
