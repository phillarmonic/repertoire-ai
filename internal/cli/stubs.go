package cli

import (
	"fmt"
	"os"
	"sort"
	"strings"

	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/phillarmonic/repertoire-ai/internal/state"
	"github.com/phillarmonic/repertoire-ai/internal/stub"
	"github.com/spf13/cobra"
)

type resolvedStub struct {
	ID         string
	Definition stub.Definition
	AssetPath  string
}

func newStubCommand(globalScope, projectScope, dryRun *bool) *cobra.Command {
	command := &cobra.Command{
		Use:   "stub",
		Short: "Discover file stubs from installed skills",
	}

	var raw bool
	get := &cobra.Command{
		Use:   "get <skill>/<stub>[,<skill>/<stub>...]",
		Short: "Show an agent how to use one or more installed stubs",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			noteDryRunNoOp(command, *dryRun)
			_, _, lock, err := loadInstallationState(*globalScope, *projectScope)
			if err != nil {
				return err
			}
			out := command.OutOrStdout()
			for _, id := range splitNameList(args) {
				resolved, err := resolveStub(lock, id)
				if err != nil {
					return err
				}
				if raw {
					content, err := os.ReadFile(resolved.AssetPath)
					if err != nil {
						return fmt.Errorf("read stub %q asset: %w", resolved.ID, err)
					}
					if _, err := out.Write(content); err != nil {
						return err
					}
					continue
				}
				_, _ = fmt.Fprintf(
					out,
					"Stub: %s\nDescription: %s\nAsset: %s\nInstructions:\n%s\n",
					resolved.ID,
					strings.TrimSpace(resolved.Definition.Description),
					resolved.AssetPath,
					strings.TrimSpace(resolved.Definition.Instructions),
				)
			}
			return nil
		},
	}
	get.Flags().BoolVar(&raw, "raw", false, "Write only the stub asset content to stdout, suitable for redirection")
	get.ValidArgsFunction = completeInstalledStubs(globalScope, projectScope)

	list := &cobra.Command{
		Use:   "list [skill[,skill...]]",
		Short: "List stubs exposed by installed skills",
		Args:  cobra.ArbitraryArgs,
		RunE: func(command *cobra.Command, args []string) error {
			noteDryRunNoOp(command, *dryRun)
			_, _, lock, err := loadInstallationState(*globalScope, *projectScope)
			if err != nil {
				return err
			}
			names := splitNameList(args)
			if len(names) == 0 {
				names = sortedInstalledSkillNames(lock)
			} else {
				for _, name := range names {
					if _, exists := lock.Skills[name]; !exists {
						return fmt.Errorf("skill %q is not installed", name)
					}
				}
			}
			for _, name := range names {
				root, err := intactSkillRoot(name, lock.Skills[name])
				if err != nil {
					return err
				}
				manifest, err := stub.Load(root)
				if err != nil {
					return fmt.Errorf("load stubs for installed skill %q: %w", name, err)
				}
				stubNames := make([]string, 0, len(manifest.Stubs))
				for stubName := range manifest.Stubs {
					stubNames = append(stubNames, stubName)
				}
				sort.Strings(stubNames)
				for _, stubName := range stubNames {
					definition := manifest.Stubs[stubName]
					_, _ = fmt.Fprintf(command.OutOrStdout(), "%s/%s\t%s\n", name, stubName, strings.TrimSpace(definition.Description))
				}
			}
			return nil
		},
	}
	list.ValidArgsFunction = completeInstalledSkills(globalScope, projectScope)

	command.AddCommand(get, list)
	return command
}

func resolveStub(lock state.Lock, id string) (resolvedStub, error) {
	index := strings.LastIndex(id, "/")
	if index <= 0 || index == len(id)-1 {
		return resolvedStub{}, fmt.Errorf("stub id %q must be <skill>/<stub>", id)
	}
	skillName, stubName := id[:index], id[index+1:]
	if err := state.ValidateSkillReference(skillName); err != nil {
		return resolvedStub{}, fmt.Errorf("stub skill %q: %w", skillName, err)
	}
	if err := state.ValidateName(stubName); err != nil {
		return resolvedStub{}, fmt.Errorf("stub name %q: %w", stubName, err)
	}
	entry, exists := lock.Skills[skillName]
	if !exists {
		return resolvedStub{}, fmt.Errorf("skill %q is not installed", skillName)
	}
	root, err := intactSkillRoot(skillName, entry)
	if err != nil {
		return resolvedStub{}, err
	}
	manifest, err := stub.Load(root)
	if err != nil {
		return resolvedStub{}, fmt.Errorf("load stubs for installed skill %q: %w", skillName, err)
	}
	definition, exists := manifest.Stubs[stubName]
	if !exists {
		return resolvedStub{}, fmt.Errorf("stub %q is not exposed by installed skill %q", stubName, skillName)
	}
	assetPath, err := stub.AssetPath(root, definition)
	if err != nil {
		return resolvedStub{}, fmt.Errorf("resolve stub %q asset: %w", id, err)
	}
	return resolvedStub{ID: id, Definition: definition, AssetPath: assetPath}, nil
}

func intactSkillRoot(name string, entry state.LockSkill) (string, error) {
	locations := append([]string(nil), entry.Locations...)
	sort.Strings(locations)
	for _, location := range locations {
		exists, matches, err := installer.DigestMatches(location, map[string]bool{entry.Digest: true})
		if err == nil && exists && matches {
			return location, nil
		}
	}
	return "", fmt.Errorf("skill %q has no intact managed installation; run \"repertoire install %s\" to repair it", name, name)
}

func sortedInstalledSkillNames(lock state.Lock) []string {
	names := make([]string, 0, len(lock.Skills))
	for name := range lock.Skills {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func completeInstalledStubs(globalScope, projectScope *bool) cobra.CompletionFunc {
	return commaAware(func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		_, _, lock, err := loadInstallationState(*globalScope, *projectScope)
		if err != nil {
			return nil, completionDirective
		}
		return installedStubCompletions(lock, toComplete), completionDirective
	})
}

func installedStubCompletions(lock state.Lock, toComplete string) []string {
	var candidates []string
	descriptions := map[string]string{}
	for _, name := range sortedInstalledSkillNames(lock) {
		root, err := intactSkillRoot(name, lock.Skills[name])
		if err != nil {
			continue
		}
		manifest, err := stub.Load(root)
		if err != nil {
			continue
		}
		for stubName, entry := range manifest.Stubs {
			id := name + "/" + stubName
			candidates = append(candidates, id)
			descriptions[id] = strings.TrimSpace(entry.Description)
		}
	}
	ids := rankCompletions(candidates, toComplete)
	completions := make([]string, 0, len(ids))
	for _, id := range ids {
		completions = append(completions, id+"\t[stub] "+descriptions[id])
	}
	return completions
}
