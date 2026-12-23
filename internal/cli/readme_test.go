package cli

import (
	"html"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	installer "github.com/phillarmonic/repertoire-ai/internal/install"
)

var (
	readmeTargetCount = regexp.MustCompile("`--target all` expands to ([0-9]+) agent targets")
	readmeTargetRow   = regexp.MustCompile("^\\| `([^`]+)` \\|")
	readmeLink        = regexp.MustCompile(`\[[^\[\]]*\]\(([^()\s]+)(?:\s+"[^"]*")?\)`)
	readmeAttr        = regexp.MustCompile(`(?:href|src)="([^"]+)"`)
	readmeHeading     = regexp.MustCompile(`^(#+)\s+(.*)$`)
	readmeAnchorStrip = regexp.MustCompile(`[^a-z0-9 -]`)
)

func TestREADMETargetTableMatchesRegistry(t *testing.T) {
	text := readREADME(t)
	got := readmeTargetTable(t, text)
	want := installer.SupportedTargetNames()
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("README target table = %v, want SupportedTargetNames() = %v", got, want)
	}

	matches := readmeTargetCount.FindAllStringSubmatch(text, -1)
	if len(matches) != 1 {
		t.Fatalf("README must state the --target all count once, found %d matches", len(matches))
	}
	count, err := strconv.Atoi(matches[0][1])
	if err != nil {
		t.Fatalf("README --target all count %q: %v", matches[0][1], err)
	}
	if count != len(want) {
		t.Errorf("README says --target all expands to %d targets, registry has %d", count, len(want))
	}
}

func TestREADMEQuickStartMatchesCLI(t *testing.T) {
	text := readREADME(t)
	tree := newLLMsCLITree()

	quickStart := readmeSection(t, text, "## Quick start")
	if got := readmeCheckShellBlocks(t, tree, "README quick start", quickStart); got == 0 {
		t.Fatal("README quick start has no repertoire command")
	}
	readmeCheckShellBlocks(t, tree, "README", text)

	for _, span := range llmsInlineCodeSpans(text) {
		trimmed := strings.TrimSpace(span)
		if isRepertoireInvocation(trimmed) {
			tree.checkInvocation(t, "README inline code", trimmed)
			for _, flag := range llmsFlagToken.FindAllString(span, -1) {
				if _, ok := tree.flags[flag]; !ok {
					t.Errorf("README inline code names flag %q that does not exist", flag)
				}
			}
		} else if strings.HasPrefix(trimmed, "--") {
			for _, flag := range llmsFlagToken.FindAllString(span, -1) {
				if _, ok := tree.flags[flag]; !ok {
					t.Errorf("README inline code names flag %q that does not exist", flag)
				}
			}
		}
	}
}

func TestREADMEHeroComesBeforeBody(t *testing.T) {
	text := readREADME(t)
	hero, _, found := strings.Cut(text, "</div>")
	if !found {
		t.Fatal("README has no centered hero ending in </div>")
	}
	for _, want := range []string{
		`src="docs/images/repertoire500.png"`,
		"<h1>Repertoire</h1>",
		"<strong>The lockfile for agent skills.</strong>",
		"actions/workflows/test.yml/badge.svg",
		"license-MIT-green",
	} {
		if !strings.Contains(hero, want) {
			t.Errorf("README hero is missing %s", want)
		}
	}

	firstSection := strings.Index(text, "\n## ")
	capturedRun := strings.Index(text, "```sh")
	pain := strings.Index(text, "Every coding agent keeps skills in a different directory")
	if firstSection < 0 || capturedRun < 0 {
		t.Fatal("README has no section heading or captured run")
	}
	if pain < 0 || pain > capturedRun {
		t.Error("README pain paragraph must appear before the captured run")
	}
	if capturedRun > firstSection {
		t.Error("README captured run must start before the first section heading")
	}
}

func TestREADMELinksResolve(t *testing.T) {
	root := filepath.Join("..", "..")
	text := readREADME(t)
	links := readmeLinkTargets(text)
	if len(links) == 0 {
		t.Fatal("README has no links")
	}
	for _, link := range links {
		checkReadmeLink(t, root, link)
	}
}

func readREADME(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

func readmeTargetTable(t *testing.T, text string) []string {
	t.Helper()
	const header = "| Target | Project root | Global root |"
	lines := strings.Split(text, "\n")
	start := -1
	for index, line := range lines {
		if line == header {
			start = index
			break
		}
	}
	if start < 0 {
		t.Fatalf("README has no target table header %q", header)
	}

	var names []string
	seen := map[string]bool{}
	for _, line := range lines[start+2:] {
		if !strings.HasPrefix(line, "|") {
			break
		}
		match := readmeTargetRow.FindStringSubmatch(line)
		if match == nil {
			t.Fatalf("README target table row has no backticked target name: %q", line)
		}
		name := match[1]
		if seen[name] {
			t.Fatalf("README target table names %q twice", name)
		}
		seen[name] = true
		names = append(names, name)
	}
	if len(names) == 0 {
		t.Fatal("README target table has no rows")
	}
	slices.Sort(names)
	return names
}

func readmeSection(t *testing.T, text, heading string) string {
	t.Helper()
	lines := strings.Split(text, "\n")
	start := -1
	for index, line := range lines {
		if line == heading {
			start = index
			break
		}
	}
	if start < 0 {
		t.Fatalf("README has no heading %q", heading)
	}
	end := len(lines)
	for index := start + 1; index < len(lines); index++ {
		if strings.HasPrefix(lines[index], "## ") {
			end = index
			break
		}
	}
	return strings.Join(lines[start+1:end], "\n")
}

func readmeCheckShellBlocks(t *testing.T, tree *llmsCLITree, where, text string) int {
	t.Helper()
	invocations := 0
	for _, block := range llmsShellBlocks(text) {
		for line := range strings.SplitSeq(block, "\n") {
			trimmed := strings.TrimSpace(line)
			trimmed = strings.TrimPrefix(trimmed, "$ ")
			if isRepertoireInvocation(trimmed) {
				tree.checkInvocation(t, where, trimmed)
				invocations++
			}
		}
		for _, flag := range llmsFlagToken.FindAllString(block, -1) {
			if _, ok := tree.flags[flag]; !ok {
				t.Errorf("%s shell example uses flag %q that does not exist", where, flag)
			}
		}
	}
	return invocations
}

func readmeLinkTargets(text string) []string {
	var targets []string
	inFence := false
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, match := range readmeLink.FindAllStringSubmatch(line, -1) {
			targets = append(targets, html.UnescapeString(match[1]))
		}
		for _, match := range readmeAttr.FindAllStringSubmatch(line, -1) {
			targets = append(targets, html.UnescapeString(match[1]))
		}
	}
	return targets
}

func checkReadmeLink(t *testing.T, root, link string) {
	t.Helper()
	if anchor, ok := strings.CutPrefix(link, "#"); ok {
		checkReadmeAnchor(t, filepath.Join(root, "README.md"), anchor)
		return
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Errorf("README link %q is not a valid URL: %v", link, err)
		return
	}
	if parsed.Scheme == "" {
		local := filepath.Join(root, filepath.FromSlash(parsed.Path))
		if _, err := os.Stat(local); err != nil {
			t.Errorf("README link %q does not resolve: %v", link, err)
			return
		}
		if parsed.Fragment != "" && strings.EqualFold(filepath.Ext(local), ".md") {
			checkReadmeAnchor(t, local, parsed.Fragment)
		}
		return
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		t.Errorf("README link %q uses unsupported scheme %q", link, parsed.Scheme)
		return
	}
	switch parsed.Host {
	case "phillarmonic.github.io":
		if parsed.Path != "/repertoire-ai" && !strings.HasPrefix(parsed.Path, "/repertoire-ai/") {
			t.Errorf("README link %q is outside the Repertoire docs site", link)
			return
		}
		relative := strings.TrimPrefix(parsed.Path, "/repertoire-ai")
		local := filepath.Join(root, readmeDocsPath(relative))
		if _, err := os.Stat(local); err != nil {
			t.Errorf("README docs link %q maps to missing %s: %v", link, local, err)
			return
		}
		if parsed.Fragment != "" && strings.EqualFold(filepath.Ext(local), ".md") {
			checkReadmeAnchor(t, local, parsed.Fragment)
		}
	case "github.com":
		readmeCheckGitHubLink(t, root, link, parsed)
	case "raw.githubusercontent.com":
		const prefix = "/phillarmonic/repertoire-ai/master/"
		if !strings.HasPrefix(parsed.Path, prefix) {
			t.Errorf("README raw link %q is outside the Repertoire repository", link)
			return
		}
		local := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(parsed.Path, prefix)))
		if _, err := os.Stat(local); err != nil {
			t.Errorf("README raw link %q maps to missing %s: %v", link, local, err)
		}
	case "img.shields.io":
		if parsed.Path == "" || parsed.Path == "/" {
			t.Errorf("README badge link %q names no badge", link)
		}
	default:
		t.Errorf("README link %q points to unrecognised host %q", link, parsed.Host)
	}
}

func readmeCheckGitHubLink(t *testing.T, root, link string, parsed *url.URL) {
	t.Helper()
	const repo = "/phillarmonic/repertoire-ai"
	switch {
	case parsed.Path == repo || parsed.Path == repo+"/":
		return
	case parsed.Path == repo+"/releases/latest":
		return
	case parsed.Path == repo+"/actions/workflows/test.yml",
		parsed.Path == repo+"/actions/workflows/test.yml/badge.svg":
		return
	case strings.HasPrefix(parsed.Path, repo+"/blob/master/"),
		strings.HasPrefix(parsed.Path, repo+"/tree/master/"):
		relative := parsed.Path[strings.LastIndex(parsed.Path, "/master/")+len("/master/"):]
		local := filepath.Join(root, filepath.FromSlash(relative))
		if _, err := os.Stat(local); err != nil {
			t.Errorf("README GitHub link %q maps to missing %s: %v", link, local, err)
		}
	default:
		t.Errorf("README link %q points to an unrecognised GitHub path", link)
	}
}

func readmeDocsPath(relative string) string {
	trimmed := strings.Trim(relative, "/")
	if trimmed == "" {
		return filepath.Join("docs", "index.md")
	}
	if strings.Contains(path.Base(trimmed), ".") {
		return filepath.Join("docs", filepath.FromSlash(trimmed))
	}
	return filepath.Join("docs", filepath.FromSlash(trimmed)+".md")
}

func checkReadmeAnchor(t *testing.T, filePath, fragment string) {
	t.Helper()
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Errorf("cannot read %s for anchor #%s: %v", filePath, fragment, err)
		return
	}
	slugs := map[string]bool{}
	inFence := false
	for line := range strings.SplitSeq(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		match := readmeHeading.FindStringSubmatch(trimmed)
		if match == nil {
			continue
		}
		slugs[readmeSlug(match[2])] = true
	}
	if !slugs[fragment] {
		t.Errorf("anchor #%s does not resolve in %s", fragment, filePath)
	}
}

func readmeSlug(heading string) string {
	slug := strings.ToLower(strings.TrimSpace(heading))
	slug = strings.ReplaceAll(slug, "`", "")
	slug = readmeAnchorStrip.ReplaceAllString(slug, "")
	slug = strings.ReplaceAll(slug, " ", "-")
	return slug
}
