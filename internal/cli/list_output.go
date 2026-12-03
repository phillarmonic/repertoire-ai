package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	installer "github.com/phillarmonic/repertoire-ai/internal/install"
)

type skillListFormat string

const (
	skillListFormatAuto  skillListFormat = "auto"
	skillListFormatTable skillListFormat = "table"
	skillListFormatTSV   skillListFormat = "tsv"
	skillListFormatJSON  skillListFormat = "json"
)

type skillListEntry struct {
	Name    string   `json:"name"`
	Catalog string   `json:"catalog"`
	Version string   `json:"version,omitempty"`
	Origin  string   `json:"origin"`
	Targets []string `json:"targets,omitempty"`
}

// listHasVersion reports whether any entry declares a version. The column is
// left out entirely when none does, so an unversioned list keeps its old
// shape and its old TSV columns.
func listHasVersion(entries []skillListEntry) bool {
	for _, entry := range entries {
		if entry.Version != "" {
			return true
		}
	}
	return false
}

func resolveSkillListFormat(value string, output io.Writer, wide bool) (skillListFormat, error) {
	format := skillListFormat(value)
	switch format {
	case skillListFormatAuto:
		if wide || isTerminal(output) {
			return skillListFormatTable, nil
		}
		return skillListFormatTSV, nil
	case skillListFormatTable, skillListFormatTSV, skillListFormatJSON:
		if wide && format != skillListFormatTable {
			return "", errors.New("--wide requires --format table")
		}
		return format, nil
	default:
		return "", fmt.Errorf("unsupported list format %q; use auto, table, tsv, or json", value)
	}
}

func isTerminal(output io.Writer) bool {
	file, ok := output.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func writeSkillList(output io.Writer, entries []skillListEntry, format skillListFormat, wide, available bool) error {
	switch format {
	case skillListFormatTable:
		return writeSkillListTable(output, entries, wide, available)
	case skillListFormatTSV:
		return writeSkillListTSV(output, entries, available)
	case skillListFormatJSON:
		return json.NewEncoder(output).Encode(entries)
	default:
		return fmt.Errorf("unsupported list format %q", format)
	}
}

func writeSkillListTable(output io.Writer, entries []skillListEntry, wide, available bool) error {
	if len(entries) == 0 {
		if available {
			_, err := fmt.Fprintln(output, "No available skills.")
			return err
		}
		_, err := fmt.Fprintln(output, "No installed skills.")
		return err
	}

	table := tabwriter.NewWriter(output, 0, 4, 2, ' ', 0)
	withVersion := listHasVersion(entries)
	if available {
		header := "SKILL\tCATALOG"
		if withVersion {
			header += "\tVERSION"
		}
		if _, err := fmt.Fprintln(table, header); err != nil {
			return err
		}
		for _, entry := range entries {
			line := fmt.Sprintf("%s\t%s", entry.Name, entry.Catalog)
			if withVersion {
				line += "\t" + entry.Version
			}
			if _, err := fmt.Fprintln(table, line); err != nil {
				return err
			}
		}
		return table.Flush()
	}

	header := "SKILL\tCATALOG"
	if withVersion {
		header += "\tVERSION"
	}
	header += "\tORIGIN\tTARGETS"
	if _, err := fmt.Fprintln(table, header); err != nil {
		return err
	}
	for _, entry := range entries {
		targets := summarizeTargets(entry.Targets)
		if wide {
			targets = strings.Join(entry.Targets, ",")
		}
		line := fmt.Sprintf("%s\t%s", entry.Name, entry.Catalog)
		if withVersion {
			line += "\t" + entry.Version
		}
		line += fmt.Sprintf("\t%s\t%s", entry.Origin, targets)
		if _, err := fmt.Fprintln(table, line); err != nil {
			return err
		}
	}
	return table.Flush()
}

func writeSkillListTSV(output io.Writer, entries []skillListEntry, available bool) error {
	withVersion := listHasVersion(entries)
	for _, entry := range entries {
		line := fmt.Sprintf("%s\t%s", entry.Name, entry.Catalog)
		if withVersion {
			line += "\t" + entry.Version
		}
		if available {
			line += "\tavailable"
		} else {
			line += fmt.Sprintf("\t%s\t%s", entry.Origin, strings.Join(entry.Targets, ","))
		}
		if _, err := fmt.Fprintln(output, line); err != nil {
			return err
		}
	}
	return nil
}

func summarizeTargets(targets []string) string {
	if sameStringSet(targets, installer.SupportedTargetNames()) {
		return fmt.Sprintf("all (%d)", len(targets))
	}
	if len(targets) <= 3 {
		return strings.Join(targets, ",")
	}
	return fmt.Sprintf("%d targets", len(targets))
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	left = append([]string(nil), left...)
	right = append([]string(nil), right...)
	sort.Strings(left)
	sort.Strings(right)
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
