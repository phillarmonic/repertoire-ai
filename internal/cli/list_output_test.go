package cli

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	installer "github.com/phillarmonic/repertoire-ai/internal/install"
)

func TestResolveSkillListFormat(t *testing.T) {
	var output bytes.Buffer

	format, err := resolveSkillListFormat("auto", &output, false)
	if err != nil || format != skillListFormatTSV {
		t.Fatalf("auto format = %q, %v; want tsv", format, err)
	}

	format, err = resolveSkillListFormat("auto", &output, true)
	if err != nil || format != skillListFormatTable {
		t.Fatalf("wide auto format = %q, %v; want table", format, err)
	}

	if _, err := resolveSkillListFormat("json", &output, true); err == nil {
		t.Fatal("wide JSON format unexpectedly succeeded")
	}
	if _, err := resolveSkillListFormat("yaml", &output, false); err == nil {
		t.Fatal("unknown format unexpectedly succeeded")
	}
}

func TestWriteInstalledSkillListTableSummarizesTargets(t *testing.T) {
	entries := []skillListEntry{
		{Name: "all-targets", Catalog: "local", Origin: "declared", Targets: installer.SupportedTargetNames()},
		{Name: "several-targets", Catalog: "local", Origin: "ad-hoc", Targets: []string{"claude", "codex", "cursor", "windsurf"}},
		{Name: "one-target", Catalog: "local", Origin: "declared", Targets: []string{"codex"}},
	}
	var output bytes.Buffer

	if err := writeSkillList(&output, entries, skillListFormatTable, false, false); err != nil {
		t.Fatal(err)
	}
	result := output.String()
	for _, expected := range []string{
		"SKILL", "CATALOG", "ORIGIN", "TARGETS",
		"all-targets", fmt.Sprintf("all (%d)", len(installer.SupportedTargetNames())),
		"several-targets", "4 targets",
		"one-target", "codex",
	} {
		if !strings.Contains(result, expected) {
			t.Fatalf("table missing %q:\n%s", expected, result)
		}
	}
	if strings.Contains(result, "claude,codex,cursor,windsurf") {
		t.Fatalf("compact table contains expanded targets:\n%s", result)
	}
}

func TestWriteInstalledSkillListWideTableShowsTargets(t *testing.T) {
	entries := []skillListEntry{{
		Name: "demo", Catalog: "local", Origin: "declared",
		Targets: []string{"claude", "codex", "cursor", "windsurf"},
	}}
	var output bytes.Buffer

	if err := writeSkillList(&output, entries, skillListFormatTable, true, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "claude,codex,cursor,windsurf") {
		t.Fatalf("wide table did not expand targets:\n%s", output.String())
	}
}

func TestWriteAvailableSkillListTableOmitsRedundantStatus(t *testing.T) {
	entries := []skillListEntry{
		{Name: "demo", Catalog: "local", Origin: "available"},
	}
	var output bytes.Buffer

	if err := writeSkillList(&output, entries, skillListFormatTable, false, true); err != nil {
		t.Fatal(err)
	}
	result := output.String()
	if !strings.Contains(result, "SKILL") || !strings.Contains(result, "CATALOG") {
		t.Fatalf("available table is missing headers:\n%s", result)
	}
	if strings.Contains(result, "ORIGIN") || strings.Contains(result, "available") {
		t.Fatalf("available table contains redundant status:\n%s", result)
	}
}

// A list with at least one version prints a version column after the catalog
// in the table, in TSV, and as an omitted-when-empty JSON key.
func TestWriteSkillListPrintsTheVersionColumn(t *testing.T) {
	entries := []skillListEntry{
		{Name: "demo", Catalog: "local", Version: "1.4.0", Origin: "declared", Targets: []string{"codex"}},
		{Name: "plain", Catalog: "local", Origin: "ad-hoc", Targets: []string{"codex"}},
	}

	var installedTable bytes.Buffer
	if err := writeSkillList(&installedTable, entries, skillListFormatTable, false, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(installedTable.String(), "VERSION") || !strings.Contains(installedTable.String(), "1.4.0") {
		t.Fatalf("installed table missing the version column:\n%s", installedTable.String())
	}

	var installedTSV bytes.Buffer
	if err := writeSkillList(&installedTSV, entries, skillListFormatTSV, false, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(installedTSV.String(), "demo\tlocal\t1.4.0\tdeclared\tcodex\n") {
		t.Fatalf("installed TSV missing the version:\n%s", installedTSV.String())
	}
	if !strings.Contains(installedTSV.String(), "plain\tlocal\t\tad-hoc\tcodex\n") {
		t.Fatalf("unversioned row is misaligned:\n%s", installedTSV.String())
	}

	var availableTable bytes.Buffer
	if err := writeSkillList(&availableTable, entries, skillListFormatTable, false, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(availableTable.String(), "VERSION") || !strings.Contains(availableTable.String(), "1.4.0") {
		t.Fatalf("available table missing the version column:\n%s", availableTable.String())
	}

	var availableTSV bytes.Buffer
	if err := writeSkillList(&availableTSV, entries, skillListFormatTSV, false, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(availableTSV.String(), "demo\tlocal\t1.4.0\tavailable\n") {
		t.Fatalf("available TSV missing the version:\n%s", availableTSV.String())
	}

	var encoded bytes.Buffer
	if err := writeSkillList(&encoded, entries, skillListFormatJSON, false, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(encoded.String(), `"version":"1.4.0"`) {
		t.Fatalf("JSON missing the version:\n%s", encoded.String())
	}
	if strings.Count(encoded.String(), `"version"`) != 1 {
		t.Fatalf("JSON wrote a version key for an unversioned entry:\n%s", encoded.String())
	}
}

// With no version anywhere the output keeps the pre-change columns and bytes.
func TestWriteSkillListOmitsVersionColumnWhenAbsent(t *testing.T) {
	entries := []skillListEntry{{
		Name: "demo", Catalog: "local", Origin: "declared", Targets: []string{"codex"},
	}}

	var table bytes.Buffer
	if err := writeSkillList(&table, entries, skillListFormatTable, false, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(table.String(), "VERSION") {
		t.Fatalf("unversioned table gained a version column:\n%s", table.String())
	}

	var tsv bytes.Buffer
	if err := writeSkillList(&tsv, entries, skillListFormatTSV, false, false); err != nil {
		t.Fatal(err)
	}
	if got := tsv.String(); got != "demo\tlocal\tdeclared\tcodex\n" {
		t.Fatalf("unversioned installed TSV changed: %q", got)
	}

	var available bytes.Buffer
	if err := writeSkillList(&available, entries, skillListFormatTSV, false, true); err != nil {
		t.Fatal(err)
	}
	if got := available.String(); got != "demo\tlocal\tavailable\n" {
		t.Fatalf("unversioned available TSV changed: %q", got)
	}
}

func TestWriteSkillListJSON(t *testing.T) {
	entries := []skillListEntry{{
		Name: "demo", Catalog: "local", Origin: "declared", Targets: []string{"codex"},
	}}
	var output bytes.Buffer

	if err := writeSkillList(&output, entries, skillListFormatJSON, false, false); err != nil {
		t.Fatal(err)
	}
	expected := `[{"name":"demo","catalog":"local","origin":"declared","targets":["codex"]}]`
	if strings.TrimSpace(output.String()) != expected {
		t.Fatalf("JSON output = %q, want %q", strings.TrimSpace(output.String()), expected)
	}
}
