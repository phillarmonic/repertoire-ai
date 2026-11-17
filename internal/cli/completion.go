package cli

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/phillarmonic/repertoire-ai/internal/catalog"
	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/phillarmonic/repertoire-ai/internal/state"
	"github.com/spf13/cobra"
)

const completionDirective = cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveKeepOrder

// completionMatchRank answers how well a candidate satisfies what has been
// typed. Skills are often remembered by the word they end with, so an indirect
// match is worth offering: "tas" should suggest "design-taste" instead of
// nothing. Ranking keeps the names that start with the fragment at the top,
// where a prefix-only completion would have put them.
type completionMatchRank int

const (
	matchNone completionMatchRank = iota
	matchContains
	matchWordStart
	matchStarts
	matchExact
)

// minIndirectFragment is the shortest typed fragment allowed to match inside a
// name. One character appears in most of a catalog, so it matches the start of
// a name only.
const minIndirectFragment = 2

// rankCompletionMatch scores candidate against fragment, ignoring case. A
// fragment that begins a word is a better match than one that begins mid-word:
// "tas" starts the second word of "design-taste", "esi" does not.
func rankCompletionMatch(candidate, fragment string) completionMatchRank {
	index := strings.Index(strings.ToLower(candidate), strings.ToLower(fragment))
	switch {
	case index < 0:
		return matchNone
	case index == 0 && len(candidate) == len(fragment):
		return matchExact
	case index == 0:
		return matchStarts
	case len(fragment) < minIndirectFragment:
		return matchNone
	case startsCompletionWord(candidate, index):
		return matchWordStart
	default:
		return matchContains
	}
}

// startsCompletionWord reports whether the byte at index begins a word, either
// after a separator or at a change from lower to upper case.
func startsCompletionWord(candidate string, index int) bool {
	if index <= 0 || index >= len(candidate) {
		return false
	}
	switch candidate[index-1] {
	case '-', '_', '.', '/', ' ', ':':
		return true
	}
	previous := rune(candidate[index-1])
	current := rune(candidate[index])
	return unicode.IsLower(previous) && unicode.IsUpper(current)
}

// rankCompletions keeps the candidates that match fragment and returns them
// best match first, alphabetical within a rank.
func rankCompletions(candidates []string, fragment string) []string {
	type ranked struct {
		value string
		rank  completionMatchRank
	}
	matches := make([]ranked, 0, len(candidates))
	for _, candidate := range candidates {
		rank := rankCompletionMatch(candidate, fragment)
		if rank == matchNone {
			continue
		}
		matches = append(matches, ranked{value: candidate, rank: rank})
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].rank != matches[j].rank {
			return matches[i].rank > matches[j].rank
		}
		return matches[i].value < matches[j].value
	})
	values := make([]string, 0, len(matches))
	for _, match := range matches {
		values = append(values, match.value)
	}
	return values
}

// splitCompletionPrefix separates the part of a comma-separated list that is
// already typed from the fragment being completed: "alpha,be" yields "alpha,"
// and "be". A word without a comma yields an empty prefix.
func splitCompletionPrefix(toComplete string) (string, string) {
	index := strings.LastIndex(toComplete, ",")
	if index < 0 {
		return "", toComplete
	}
	return toComplete[:index+1], toComplete[index+1:]
}

// commaAware adapts a completion function to comma-separated argument lists. It
// completes the fragment after the last comma and puts the already-typed prefix
// back on every suggestion, so a command that accepts `alpha,beta` still
// completes after the comma. Names already present before the cursor are not
// suggested again.
func commaAware(complete cobra.CompletionFunc) cobra.CompletionFunc {
	return func(command *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		prefix, fragment := splitCompletionPrefix(toComplete)
		completions, directive := complete(command, args, fragment)
		if prefix == "" {
			return completions, directive
		}
		used := commaListMembers(prefix)
		prefixed := make([]string, 0, len(completions))
		for _, completion := range completions {
			value, detail, hasDetail := strings.Cut(completion, "\t")
			if _, exists := used[value]; exists {
				continue
			}
			if hasDetail {
				prefixed = append(prefixed, prefix+value+"\t"+detail)
				continue
			}
			prefixed = append(prefixed, prefix+value)
		}
		return prefixed, directive
	}
}

// commaListMembers returns the non-empty, trimmed names in a completion prefix
// such as "alpha," or "alpha,beta,".
func commaListMembers(prefix string) map[string]struct{} {
	members := map[string]struct{}{}
	for part := range strings.SplitSeq(prefix, ",") {
		if part = strings.TrimSpace(part); part != "" {
			members[part] = struct{}{}
		}
	}
	return members
}

func newCompletionCommand(dryRun *bool) *cobra.Command {
	command := &cobra.Command{
		Use:                   "completion <shell>",
		Short:                 "Generate shell completion scripts",
		Args:                  cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		ValidArgs:             []string{"bash", "zsh", "fish", "powershell"},
		DisableFlagsInUseLine: true,
		RunE: func(command *cobra.Command, args []string) error {
			noteDryRunNoOp(command, *dryRun)
			root := command.Root()
			output := command.OutOrStdout()
			switch args[0] {
			case "bash":
				return root.GenBashCompletion(output)
			case "zsh":
				return root.GenZshCompletion(output)
			case "fish":
				return root.GenFishCompletion(output, true)
			case "powershell":
				return root.GenPowerShellCompletionWithDesc(output)
			default:
				return fmt.Errorf("unsupported shell %q", args[0])
			}
		},
	}
	return command
}

func completeAvailableSkills(globalScope, projectScope *bool, catalogName *string, overrideFlags *[]string) cobra.CompletionFunc {
	return commaAware(func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		manifest := knownManifest(*globalScope, *projectScope, "")
		completions := availableSkillCompletions(manifest, *catalogName, toComplete, "", *overrideFlags)
		return completions, completionDirective
	})
}

func availableSkillCompletions(manifest state.Manifest, catalogName, toComplete, cacheRoot string, overrideFlags []string) []string {
	manager, err := newCatalogManager(cacheRoot, overrideFlags)
	if err != nil {
		return nil
	}
	type skillMatch struct {
		catalogs []string
	}
	byName := map[string]skillMatch{}
	record := func(candidate, sourceName string) {
		match := byName[candidate]
		match.catalogs = append(match.catalogs, sourceName)
		byName[candidate] = match
	}
	wantNamespaced := strings.Contains(toComplete, "/") || strings.Contains(toComplete, ".")
	for _, source := range catalog.Sources(manifest) {
		if catalogName != "" && source.Name != catalogName {
			continue
		}
		resolved, err := manager.InspectCached(source)
		if err != nil {
			continue
		}
		for name := range resolved.Manifest.Catalog.Skills {
			record(name, source.Name)
			if !wantNamespaced {
				continue
			}
			// A source-qualified ID is offered only while it is being typed.
			// Ranking it indirectly would surface local catalogs as the
			// absolute paths their IDs are built from.
			id := catalog.SkillID(source.Registration.Source, name)
			if strings.HasPrefix(id, toComplete) {
				record(id, source.Name)
			}
		}
	}
	candidates := make([]string, 0, len(byName))
	for name := range byName {
		candidates = append(candidates, name)
	}
	names := rankCompletions(candidates, toComplete)
	completions := make([]string, 0, len(names))
	for _, name := range names {
		match := byName[name]
		catalogs := append([]string(nil), match.catalogs...)
		sort.Strings(catalogs)
		completions = append(completions, name+"\t[available] "+strings.Join(catalogs, ", "))
	}
	return completions
}

func completeInstalledSkills(globalScope, projectScope *bool) cobra.CompletionFunc {
	return commaAware(func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		_, _, lock, err := loadInstallationState(*globalScope, *projectScope)
		if err != nil {
			return nil, completionDirective
		}
		candidates := make([]string, 0, len(lock.Skills))
		for name := range lock.Skills {
			candidates = append(candidates, name)
		}
		names := rankCompletions(candidates, toComplete)
		completions := make([]string, 0, len(names))
		for _, name := range names {
			entry := lock.Skills[name]
			detail := "[" + entry.EffectiveOrigin() + "] " + entry.Catalog
			if len(entry.Targets) != 0 {
				detail += " → " + strings.Join(entry.Targets, ",")
			}
			completions = append(completions, name+"\t"+detail)
		}
		return completions, completionDirective
	})
}

func completeInstalledSkillsAndCatalogs(globalScope, projectScope *bool) cobra.CompletionFunc {
	return commaAware(func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		_, manifest, lock, err := loadInstallationState(*globalScope, *projectScope)
		if err != nil {
			return nil, completionDirective
		}
		type completion struct {
			value  string
			detail string
		}
		byValue := map[string]completion{}
		for name, entry := range lock.Skills {
			detail := "[" + entry.EffectiveOrigin() + "] " + entry.Catalog
			if len(entry.Targets) != 0 {
				detail += " → " + strings.Join(entry.Targets, ",")
			}
			byValue[name] = completion{value: name, detail: detail}
		}
		for _, source := range catalog.Sources(manifest) {
			if _, exists := byValue[source.Name]; exists {
				continue
			}
			kind := "catalog"
			if source.Builtin {
				kind = "built-in catalog"
			}
			byValue[source.Name] = completion{
				value:  source.Name,
				detail: "[" + kind + "] " + catalog.RedactSource(source.Registration.Source),
			}
		}
		candidates := make([]string, 0, len(byValue))
		for value := range byValue {
			candidates = append(candidates, value)
		}
		values := rankCompletions(candidates, toComplete)
		completions := make([]string, 0, len(values))
		for _, value := range values {
			match := byValue[value]
			completions = append(completions, match.value+"\t"+match.detail)
		}
		return completions, completionDirective
	})
}

func completeCatalogs(globalScope, projectScope *bool, registeredOnly bool) cobra.CompletionFunc {
	return func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if registeredOnly {
			_, manifest, err := loadScope(*globalScope, *projectScope)
			if err != nil {
				return nil, completionDirective
			}
			candidates := make([]string, 0, len(manifest.Catalogs))
			for name := range manifest.Catalogs {
				candidates = append(candidates, name)
			}
			names := rankCompletions(candidates, toComplete)
			completions := make([]string, 0, len(names))
			for _, name := range names {
				completions = append(completions, name+"\t[registered] "+catalog.RedactSource(manifest.Catalogs[name].Source))
			}
			return completions, completionDirective
		}

		details := map[string]string{}
		var candidates []string
		for _, known := range knownCatalogs(*globalScope, *projectScope, "") {
			if _, exists := details[known.Name]; exists {
				continue
			}
			candidates = append(candidates, known.Name)
			details[known.Name] = "[" + known.Kind + "] " + known.Source
		}
		names := rankCompletions(candidates, toComplete)
		completions := make([]string, 0, len(names))
		for _, name := range names {
			completions = append(completions, name+"\t"+details[name])
		}
		return completions, completionDirective
	}
}

func completeCatalogSources(globalScope, projectScope *bool) cobra.CompletionFunc {
	return func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		details := map[string]string{}
		add := func(source, detail string) {
			source = catalog.RedactSource(catalog.NormalizeSource(source))
			compact := strings.TrimSuffix(strings.TrimPrefix(source, "https://"), ".git")
			for _, candidate := range []string{compact, source} {
				if candidate == "" {
					continue
				}
				if _, exists := details[candidate]; exists {
					continue
				}
				details[candidate] = detail
			}
		}

		add(catalog.BuiltinSource, "[built-in]")
		for _, known := range knownCatalogs(*globalScope, *projectScope, "") {
			add(known.Source, "["+known.Kind+"] "+known.Name)
		}

		candidates := make([]string, 0, len(details))
		for candidate := range details {
			candidates = append(candidates, candidate)
		}
		ranked := rankCompletions(candidates, toComplete)
		completions := make([]string, 0, len(ranked))
		for _, candidate := range ranked {
			completions = append(completions, candidate+"\t"+details[candidate])
		}
		return completions, completionDirective
	}
}

func completeAddSourceSkills(sourceName *string, overrideFlags *[]string) cobra.CompletionFunc {
	return func(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		completions := addSourceSkillCompletions(args, *sourceName, toComplete, "", *overrideFlags)
		return completions, completionDirective
	}
}

func addSourceSkillCompletions(args []string, preferredName, toComplete, cacheRoot string, overrideFlags []string) []string {
	parsed, ok := installSourceFromArgs(args)
	if !ok {
		return nil
	}
	manager, err := newCatalogManager(cacheRoot, overrideFlags)
	if err != nil {
		return nil
	}
	resolved, ok := inspectCachedAddSource(manager, parsed, preferredName)
	if !ok || resolved.Manifest.Catalog == nil {
		return nil
	}
	candidates := make([]string, 0, len(resolved.Manifest.Catalog.Skills))
	for name := range resolved.Manifest.Catalog.Skills {
		candidates = append(candidates, name)
	}
	names := rankCompletions(candidates, toComplete)
	catalogName := resolved.Name
	if resolved.Manifest.Catalog.Name != "" {
		catalogName = resolved.Manifest.Catalog.Name
	}
	completions := make([]string, 0, len(names))
	for _, name := range names {
		completions = append(completions, name+"\t[available] "+catalogName)
	}
	return completions
}

func installSourceFromArgs(args []string) (catalog.InstallSource, bool) {
	for _, arg := range args {
		parsed, ok := catalog.ParseInstallSource(arg)
		if ok {
			return parsed, true
		}
	}
	return catalog.InstallSource{}, false
}

func inspectCachedAddSource(manager *catalog.Manager, parsed catalog.InstallSource, preferredName string) (catalog.Materialized, bool) {
	try := func(name string) (catalog.Materialized, bool) {
		if name == "" {
			return catalog.Materialized{}, false
		}
		resolved, err := manager.InspectCached(catalog.Source{
			Name: name,
			Registration: state.CatalogRegistration{
				Source: parsed.Source,
				Ref:    parsed.Ref,
			},
		})
		if err != nil {
			return catalog.Materialized{}, false
		}
		return resolved, true
	}
	if resolved, ok := try(preferredName); ok {
		return resolved, true
	}
	if derived, err := catalog.DefaultCatalogName(parsed.Source); err == nil {
		if resolved, ok := try(derived); ok {
			return resolved, true
		}
	}
	if catalog.IsLocal(parsed.Source) {
		if resolved, ok := try("local"); ok {
			return resolved, true
		}
	}
	cached, err := manager.ListCached()
	if err != nil {
		return catalog.Materialized{}, false
	}
	for _, source := range cached {
		if !catalog.SameSource(source.Registration.Source, parsed.Source) {
			continue
		}
		if resolved, ok := try(source.Name); ok {
			return resolved, true
		}
	}
	return catalog.Materialized{}, false
}

func completeTargets(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	// Agent targets are a short, fixed list that users type from memory, so a
	// prefix is enough; indirect matches would only add noise to it.
	targets := append([]string{"all"}, installer.SupportedTargetNames()...)
	completions := make([]string, 0, len(targets))
	for _, target := range targets {
		if strings.HasPrefix(target, toComplete) {
			detail := "[agent target]"
			if target == "all" {
				detail = "[all agent targets]"
			}
			completions = append(completions, target+"\t"+detail)
		}
	}
	return completions, completionDirective
}

func completeListFormats(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	formats := []struct {
		name, detail string
	}{
		{string(skillListFormatAuto), "[table in terminals, TSV when redirected]"},
		{string(skillListFormatTable), "[compact table]"},
		{string(skillListFormatTSV), "[headerless tab-separated values]"},
		{string(skillListFormatJSON), "[JSON array]"},
	}
	var completions []string
	for _, format := range formats {
		if strings.HasPrefix(format.name, toComplete) {
			completions = append(completions, format.name+"\t"+format.detail)
		}
	}
	return completions, completionDirective
}
