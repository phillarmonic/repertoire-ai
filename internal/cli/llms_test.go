package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var (
	llmsFlagToken    = regexp.MustCompile(`--[a-z][a-z0-9-]*`)
	llmsBacktick     = regexp.MustCompile("`([^`]+)`")
	llmsTargetValue  = regexp.MustCompile(`--target\s+([A-Za-z0-9_,-]+)`)
	llmsNavPageEntry = regexp.MustCompile(`"([^"]+\.md)"`)
)

func TestLLMsTxtCommandsExist(t *testing.T) {
	text := readLLMsTxt(t)
	tree := newLLMsCLITree()

	for _, command := range lineValues(t, text, "CLI commands:") {
		if _, ok := tree.commands[command]; !ok {
			t.Errorf("docs/llms.txt names command %q that does not exist", command)
		}
	}

	for _, block := range llmsShellBlocks(text) {
		for line := range strings.SplitSeq(block, "\n") {
			trimmed := strings.TrimSpace(line)
			if isRepertoireInvocation(trimmed) {
				tree.checkInvocation(t, "shell example", trimmed)
			}
		}
	}

	for _, span := range llmsInlineCodeSpans(text) {
		trimmed := strings.TrimSpace(span)
		if isRepertoireInvocation(trimmed) {
			tree.checkInvocation(t, "inline code", trimmed)
		}
	}
}

func TestLLMsTxtFlagsExist(t *testing.T) {
	text := readLLMsTxt(t)
	tree := newLLMsCLITree()

	for _, flag := range lineValues(t, text, "CLI flags:") {
		if _, ok := tree.flags[flag]; !ok {
			t.Errorf("docs/llms.txt names flag %q that does not exist", flag)
		}
	}

	for _, span := range llmsInlineCodeSpans(text) {
		for _, flag := range llmsFlagToken.FindAllString(span, -1) {
			if _, ok := tree.flags[flag]; !ok {
				t.Errorf("docs/llms.txt inline code names flag %q that does not exist", flag)
			}
		}
	}

	for _, block := range llmsShellBlocks(text) {
		for _, flag := range llmsFlagToken.FindAllString(block, -1) {
			if _, ok := tree.flags[flag]; !ok {
				t.Errorf("docs/llms.txt shell example uses flag %q that does not exist", flag)
			}
		}
	}
}

func TestLLMsTxtTargetsExist(t *testing.T) {
	text := readLLMsTxt(t)
	names := installer.SupportedTargetNames()
	known := map[string]bool{"all": true}
	for _, name := range names {
		known[name] = true
	}

	listed := lineValues(t, text, "Targets for --target:")
	seen := map[string]bool{}
	for _, target := range listed {
		if !known[target] {
			t.Errorf("docs/llms.txt names target %q that does not exist", target)
		}
		seen[target] = true
	}
	for _, name := range names {
		if !seen[name] {
			t.Errorf("docs/llms.txt does not list supported target %q", name)
		}
	}

	checkTargetValues := func(where, body string) {
		for _, match := range llmsTargetValue.FindAllStringSubmatch(body, -1) {
			for value := range strings.SplitSeq(match[1], ",") {
				if !known[value] {
					t.Errorf("%s uses --target value %q that does not exist", where, value)
				}
			}
		}
	}
	for _, span := range llmsInlineCodeSpans(text) {
		checkTargetValues("docs/llms.txt inline code", span)
	}
	for _, block := range llmsShellBlocks(text) {
		checkTargetValues("docs/llms.txt shell example", block)
	}
}

func TestLLMsTxtLinksEveryNavPage(t *testing.T) {
	text := readLLMsTxt(t)
	data, err := os.ReadFile(filepath.Join("..", "..", "zensical.toml"))
	if err != nil {
		t.Fatal(err)
	}
	pages := llmsNavPages(t, string(data))

	checked := 0
	for _, page := range pages {
		url := "https://phillarmonic.github.io/repertoire-ai/"
		if page != "index.md" {
			url += strings.TrimSuffix(page, ".md") + "/"
		}
		if !strings.Contains(text, "]("+url+")") {
			t.Errorf("docs/llms.txt does not link nav page %q at %s", page, url)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("zensical.toml nav named no non-report pages")
	}
}

type llmsCLITree struct {
	root     *cobra.Command
	commands map[string]*cobra.Command
	flags    map[string]*pflag.Flag
}

func newLLMsCLITree() *llmsCLITree {
	var output bytes.Buffer
	root := NewRootCommand("test-version", &output, &output)
	tree := &llmsCLITree{
		root:     root,
		commands: map[string]*cobra.Command{},
		flags:    map[string]*pflag.Flag{},
	}
	tree.collect(root)
	return tree
}

func (tree *llmsCLITree) collect(command *cobra.Command) {
	command.InitDefaultHelpFlag()
	if command == tree.root {
		command.InitDefaultVersionFlag()
	}
	path := strings.TrimSpace(strings.TrimPrefix(command.CommandPath(), "repertoire"))
	if path != "" {
		tree.commands[path] = command
	}
	addFlag := func(flag *pflag.Flag) {
		tree.flags["--"+flag.Name] = flag
	}
	command.Flags().VisitAll(addFlag)
	command.PersistentFlags().VisitAll(addFlag)
	for _, child := range command.Commands() {
		tree.collect(child)
	}
}

func (tree *llmsCLITree) checkInvocation(t *testing.T, where, invocation string) {
	t.Helper()
	if index := strings.Index(invocation, " #"); index >= 0 {
		invocation = invocation[:index]
	}
	tokens := strings.Fields(invocation)
	if len(tokens) == 0 || tokens[0] != "repertoire" {
		return
	}

	current := tree.root
	expectCommand := true
	for index := 1; index < len(tokens); index++ {
		token := tokens[index]
		if strings.HasPrefix(token, "--") {
			name, value, hasValue := strings.Cut(token, "=")
			flag, exists := tree.flags[name]
			if !exists {
				t.Errorf("%s: unknown flag %q in %q", where, name, invocation)
				continue
			}
			if flag.NoOptDefVal == "" && !hasValue {
				if index+1 >= len(tokens) {
					t.Errorf("%s: flag %q needs a value in %q", where, name, invocation)
					continue
				}
				index++
			}
			_ = value
			continue
		}
		if strings.HasPrefix(token, "-") && token != "-" {
			t.Errorf("%s: unknown short flag %q in %q", where, token, invocation)
			continue
		}
		if !expectCommand {
			continue
		}
		child := findChildCommand(current, token)
		if child != nil {
			current = child
			continue
		}
		if len(current.Commands()) > 0 {
			path := strings.TrimSpace(strings.TrimPrefix(current.CommandPath(), "repertoire"))
			if path == "" {
				path = "repertoire"
			}
			t.Errorf("%s: unknown command %q under %s in %q", where, token, path, invocation)
		}
		expectCommand = false
	}
}

func findChildCommand(parent *cobra.Command, name string) *cobra.Command {
	for _, child := range parent.Commands() {
		if child.Name() == name {
			return child
		}
	}
	return nil
}

func isRepertoireInvocation(line string) bool {
	return line == "repertoire" || strings.HasPrefix(line, "repertoire ")
}

func readLLMsTxt(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "llms.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func lineValues(t *testing.T, text, prefix string) []string {
	t.Helper()
	var (
		found  int
		values []string
	)
	for line := range strings.SplitSeq(text, "\n") {
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		found++
		for _, match := range llmsBacktick.FindAllStringSubmatch(line, -1) {
			values = append(values, match[1])
		}
	}
	if found != 1 {
		t.Fatalf("docs/llms.txt has %d lines starting with %q, want 1", found, prefix)
	}
	if len(values) == 0 {
		t.Fatalf("docs/llms.txt line starting with %q names no backticked values", prefix)
	}
	return values
}

func llmsFencedBlocks(text, language string) []string {
	var (
		blocks  []string
		current []string
		inFence bool
	)
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inFence {
			if trimmed == "```"+language {
				inFence = true
				current = nil
			}
			continue
		}
		if trimmed == "```" {
			blocks = append(blocks, strings.Join(current, "\n")+"\n")
			inFence = false
			continue
		}
		current = append(current, line)
	}
	return blocks
}

func llmsShellBlocks(text string) []string {
	return append(llmsFencedBlocks(text, "sh"), llmsFencedBlocks(text, "bash")...)
}

func llmsInlineCodeSpans(text string) []string {
	var spans []string
	inFence := false
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for {
			start := strings.IndexByte(line, '`')
			if start < 0 {
				break
			}
			line = line[start+1:]
			end := strings.IndexByte(line, '`')
			if end < 0 {
				break
			}
			spans = append(spans, line[:end])
			line = line[end+1:]
		}
	}
	return spans
}

func llmsNavPages(t *testing.T, zensicalTOML string) []string {
	t.Helper()
	var pages []string
	inNav := false
	for line := range strings.SplitSeq(zensicalTOML, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inNav {
			if strings.HasPrefix(trimmed, "nav = [") {
				inNav = true
			}
			continue
		}
		if trimmed == "]" {
			break
		}
		for _, match := range llmsNavPageEntry.FindAllStringSubmatch(line, -1) {
			pages = append(pages, match[1])
		}
	}
	if len(pages) == 0 {
		t.Fatal("zensical.toml nav named no pages")
	}
	return pages
}
