package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"

	"github.com/phillarmonic/repertoire-ai/internal/catalog"
	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/phillarmonic/repertoire-ai/internal/state"
	"github.com/spf13/cobra"
)

const (
	showCachePresent      = "present"
	showCacheAbsent       = "absent"
	showCacheUnregistered = "unregistered"
	showCopyIntact        = "intact"
	showCopyModified      = "modified"
	showCopyMissing       = "missing"
)

type skillShowView struct {
	Name         string            `json:"name"`
	Catalog      string            `json:"catalog"`
	Version      string            `json:"version,omitempty"`
	Source       string            `json:"source"`
	Ref          string            `json:"ref"`
	Commit       string            `json:"commit"`
	Digest       string            `json:"digest"`
	Origin       string            `json:"origin"`
	CatalogCache string            `json:"catalog_cache"`
	Targets      []skillShowTarget `json:"targets"`
	Hooks        bool              `json:"hooks"`
	Loose        bool              `json:"loose"`
}

type skillShowTarget struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Status string `json:"status"`
	// Command is the user-invoked entry point installed beside the skill for a
	// target that lists commands separately. Empty for every other skill and
	// target, so the usual output is unchanged.
	Command string `json:"command,omitempty"`
	// CommandStatus reports the state of that entry point.
	CommandStatus string `json:"command_status,omitempty"`
}

func newShowCommand(globalScope, projectScope, dryRun *bool, overrideFlags *[]string, format *string) *cobra.Command {
	show := &cobra.Command{
		Use:   "show <skill>[,<skill>...]",
		Short: "Show where installed skills came from and whether copies are intact",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			noteDryRunNoOp(command, *dryRun)
			resolvedFormat, err := resolveSkillListFormat(*format, command.OutOrStdout(), false)
			if err != nil {
				return err
			}
			scope, manifest, lock, err := loadInstallationState(*globalScope, *projectScope)
			if err != nil {
				return err
			}
			manager, err := newCatalogManager("", *overrideFlags)
			if err != nil {
				return err
			}
			names := splitNameList(args)
			views := make([]skillShowView, 0, len(names))
			for _, name := range names {
				view, err := buildSkillShowView(scope, manifest, lock, name, manager)
				if err != nil {
					return err
				}
				views = append(views, view)
			}
			return writeSkillShows(command.OutOrStdout(), views, resolvedFormat)
		},
	}
	show.Flags().StringVar(format, "format", "auto", "output format: auto, table, tsv, or json")
	show.ValidArgsFunction = completeInstalledSkills(globalScope, projectScope)
	_ = show.RegisterFlagCompletionFunc("format", completeListFormats)
	return show
}

func buildSkillShowView(
	scope state.Scope,
	manifest state.Manifest,
	lock state.Lock,
	name string,
	manager *catalog.Manager,
) (skillShowView, error) {
	entry, exists := lock.Skills[name]
	if !exists {
		return skillShowView{}, fmt.Errorf("skill %q is not managed in this scope", name)
	}
	targets, err := installer.ResolveTargets(scope, entry.Targets, "")
	if err != nil {
		return skillShowView{}, err
	}
	view := skillShowView{
		Name:         name,
		Catalog:      entry.Catalog,
		Version:      entry.Version,
		Source:       catalog.RedactSource(entry.Source),
		Ref:          entry.Ref,
		Commit:       entry.Commit,
		Digest:       entry.Digest,
		Origin:       entry.EffectiveOrigin(),
		Hooks:        entry.Hooks,
		CatalogCache: showCacheUnregistered,
		Targets:      make([]skillShowTarget, 0, len(targets)),
	}
	annotateShowCatalog(&view, manifest, manager)
	for _, target := range targets {
		path := installer.SkillInstallPath(name, target)
		status, err := showCopyStatus(path, installer.LockedTargetDigest(entry, target.Name))
		if err != nil {
			return skillShowView{}, err
		}
		entryTarget := skillShowTarget{Name: target.Name, Path: path, Status: status}
		for _, command := range entry.Commands {
			if command.Target != target.Name {
				continue
			}
			entryTarget.Command = command.Destination
			commandStatus, statusErr := showFileCopyStatus(command.Destination, command.Digest)
			if statusErr != nil {
				return skillShowView{}, statusErr
			}
			entryTarget.CommandStatus = commandStatus
		}
		view.Targets = append(view.Targets, entryTarget)
	}
	return view, nil
}

func annotateShowCatalog(view *skillShowView, manifest state.Manifest, manager *catalog.Manager) {
	var source catalog.Source
	found := false
	for _, candidate := range catalog.Sources(manifest) {
		if candidate.Name == view.Catalog {
			source = candidate
			found = true
			break
		}
	}
	if !found {
		return
	}
	if manager == nil {
		view.CatalogCache = showCacheAbsent
		return
	}
	resolved, err := manager.InspectCached(source)
	if err != nil {
		view.CatalogCache = showCacheAbsent
		return
	}
	view.Loose = resolved.Loose
	view.CatalogCache = showCachePresent
}

func showCopyStatus(path, expectedDigest string) (string, error) {
	exists, matches, err := installer.DigestMatches(path, map[string]bool{expectedDigest: true})
	if err != nil {
		return "", err
	}
	switch {
	case !exists:
		return showCopyMissing, nil
	case matches:
		return showCopyIntact, nil
	default:
		return showCopyModified, nil
	}
}

// showFileCopyStatus is showCopyStatus for a destination that is a single file.
// The directory comparison hashes with a walker that reports the empty-input
// digest for a file, so a command that is exactly what was written would
// otherwise always read as modified.
func showFileCopyStatus(path, expectedDigest string) (string, error) {
	exists, matches, err := installer.DigestFileMatches(path, expectedDigest)
	if err != nil {
		return "", err
	}
	switch {
	case !exists:
		return showCopyMissing, nil
	case matches:
		return showCopyIntact, nil
	default:
		return showCopyModified, nil
	}
}

// writeSkillShows writes one or more skill reports. A single skill keeps the
// original single-object output (and single-object JSON) that existing scripts
// parse; several skills print one block each, with a JSON array under
// --format json.
func writeSkillShows(output io.Writer, views []skillShowView, format skillListFormat) error {
	if len(views) == 1 {
		return writeSkillShow(output, views[0], format)
	}
	switch format {
	case skillListFormatJSON:
		return json.NewEncoder(output).Encode(views)
	case skillListFormatTable, skillListFormatTSV:
		for index, view := range views {
			if index > 0 {
				if _, err := fmt.Fprintln(output); err != nil {
					return err
				}
			}
			if err := writeSkillShow(output, view, format); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported list format %q", format)
	}
}

func writeSkillShow(output io.Writer, view skillShowView, format skillListFormat) error {
	switch format {
	case skillListFormatTable:
		return writeSkillShowTable(output, view)
	case skillListFormatTSV:
		return writeSkillShowTSV(output, view)
	case skillListFormatJSON:
		return json.NewEncoder(output).Encode(view)
	default:
		return fmt.Errorf("unsupported list format %q", format)
	}
}

func writeSkillShowTable(output io.Writer, view skillShowView) error {
	table := tabwriter.NewWriter(output, 0, 4, 2, ' ', 0)
	rows := [][2]string{
		{"SKILL", view.Name},
		{"CATALOG", view.Catalog},
	}
	// The version line appears only for a skill that declares one, so the
	// table is byte-identical to before for every other skill.
	if view.Version != "" {
		rows = append(rows, [2]string{"VERSION", view.Version})
	}
	rows = append(rows, [][2]string{
		{"SOURCE", view.Source},
		{"REF", view.Ref},
		{"COMMIT", view.Commit},
		{"DIGEST", view.Digest},
		{"ORIGIN", view.Origin},
		{"HOOKS", strconv.FormatBool(view.Hooks)},
		{"LOOSE", strconv.FormatBool(view.Loose)},
		{"CACHE", view.CatalogCache},
	}...)
	for _, row := range rows {
		if _, err := fmt.Fprintf(table, "%s\t%s\n", row[0], row[1]); err != nil {
			return err
		}
	}
	// The command column appears only for a skill that has one, so the table is
	// byte-identical to before for every other skill.
	withCommands := false
	for _, target := range view.Targets {
		if target.Command != "" {
			withCommands = true
		}
	}
	header := "TARGET\tPATH\tSTATUS"
	if withCommands {
		header += "\tCOMMAND\tCOMMAND STATUS"
	}
	if _, err := fmt.Fprintln(table, header); err != nil {
		return err
	}
	for _, target := range view.Targets {
		line := fmt.Sprintf("%s\t%s\t%s", target.Name, target.Path, target.Status)
		if withCommands {
			line += fmt.Sprintf("\t%s\t%s", target.Command, target.CommandStatus)
		}
		if _, err := fmt.Fprintln(table, line); err != nil {
			return err
		}
	}
	return table.Flush()
}

func writeSkillShowTSV(output io.Writer, view skillShowView) error {
	rows := [][2]string{
		{"name", view.Name},
		{"catalog", view.Catalog},
	}
	if view.Version != "" {
		rows = append(rows, [2]string{"version", view.Version})
	}
	rows = append(rows, [][2]string{
		{"source", view.Source},
		{"ref", view.Ref},
		{"commit", view.Commit},
		{"digest", view.Digest},
		{"origin", view.Origin},
		{"hooks", strconv.FormatBool(view.Hooks)},
		{"loose", strconv.FormatBool(view.Loose)},
		{"catalog_cache", view.CatalogCache},
	}...)
	for _, row := range rows {
		if _, err := fmt.Fprintf(output, "%s\t%s\n", row[0], row[1]); err != nil {
			return err
		}
	}
	for _, target := range view.Targets {
		if _, err := fmt.Fprintf(output, "target\t%s\t%s\t%s\n", target.Name, target.Path, target.Status); err != nil {
			return err
		}
		if target.Command != "" {
			if _, err := fmt.Fprintf(output, "command\t%s\t%s\t%s\n", target.Name, target.Command, target.CommandStatus); err != nil {
				return err
			}
		}
	}
	return nil
}
