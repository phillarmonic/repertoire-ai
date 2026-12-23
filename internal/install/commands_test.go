package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phillarmonic/repertoire-ai/internal/catalog"
)

// A description is arbitrary prose. Three dashes can end the frontmatter early,
// and a value starting with YAML punctuation is not a plain scalar unless it is
// quoted. Each case is installed as a slash-only skill and the generated command
// must parse back to the exact description.
func TestSlashCommandKeepsAwkwardDescriptions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name            string
		descriptionLine string
		wantDescription string
	}{
		{
			name:            "three dashes",
			descriptionLine: "Use --- dashes in a line",
			wantDescription: "Use --- dashes in a line",
		},
		{
			name:            "starts with bracket",
			descriptionLine: `"[experimental] Run the demo"`,
			wantDescription: "[experimental] Run the demo",
		},
		{
			name:            "starts with asterisk",
			descriptionLine: `"*match* the path"`,
			wantDescription: "*match* the path",
		},
		{
			name:            "starts with ampersand",
			descriptionLine: `"&keep the anchor"`,
			wantDescription: "&keep the anchor",
		},
		{
			name:            "starts with at sign",
			descriptionLine: `"@mention the team"`,
			wantDescription: "@mention the team",
		},
		{
			name:            "starts with dash and space",
			descriptionLine: `"- do the thing"`,
			wantDescription: "- do the thing",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			root := filepath.Join(t.TempDir(), "awkward")
			if err := os.MkdirAll(root, 0o755); err != nil {
				t.Fatal(err)
			}
			skill := "---\nname: awkward\ndescription: " + test.descriptionLine +
				"\ndisable-model-invocation: true\n---\n\n# awkward\n\nBody text.\n"
			if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(skill), 0o644); err != nil {
				t.Fatal(err)
			}
			digest, err := Digest(root)
			if err != nil {
				t.Fatal(err)
			}
			target := opencodeTarget(t.TempDir())
			resolved := ResolvedSkill{Name: "awkward", Root: root, Digest: digest}
			if _, installErr := InstallCommands(resolved, []Target{target}, nil, false); installErr != nil {
				t.Fatalf("install command: %v", installErr)
			}
			content, err := os.ReadFile(filepath.Join(target.Commands, "awkward.md"))
			if err != nil {
				t.Fatal(err)
			}
			header, err := catalog.ParseSkillFrontmatter(content)
			if err != nil {
				t.Fatalf("generated command is not valid YAML frontmatter: %v\n%s", err, content)
			}
			if header.Description != test.wantDescription {
				t.Errorf("parsed description = %q, want %q\n%s", header.Description, test.wantDescription, content)
			}
			_, body, err := catalog.SplitSkillFrontmatter(content)
			if err != nil {
				t.Fatalf("split generated command: %v", err)
			}
			for _, want := range []string{"# awkward", "Body text."} {
				if !strings.Contains(string(body), want) {
					t.Errorf("command body is missing %q:\n%s", want, body)
				}
			}
			for _, leaked := range []string{"disable-model-invocation", "description:"} {
				if strings.Contains(string(body), leaked) {
					t.Errorf("command body leaks frontmatter %q:\n%s", leaked, body)
				}
			}
		})
	}
}

// Existing test skills have plain descriptions, and their command files must
// render byte for byte as before so recorded command digests stay valid.
func TestRenderCommandKeepsPlainDescriptionByteForByte(t *testing.T) {
	t.Parallel()
	tests := []struct {
		description string
		body        string
		want        string
	}{
		{
			description: "Do the slash-demo thing",
			body:        "\n# slash-demo\n\nThe text after the name is a target.\n",
			want:        "---\ndescription: Do the slash-demo thing\n---\n\n# slash-demo\n\nThe text after the name is a target.\n",
		},
		{
			description: "Run the slash demo",
			body:        "\n# slash-demo\n\nBody text.\n",
			want:        "---\ndescription: Run the slash demo\n---\n\n# slash-demo\n\nBody text.\n",
		},
	}
	for _, test := range tests {
		t.Run(test.description, func(t *testing.T) {
			t.Parallel()
			rendered, err := renderCommand(catalog.SkillFrontmatter{Description: test.description}, []byte(test.body))
			if err != nil {
				t.Fatal(err)
			}
			if string(rendered) != test.want {
				t.Errorf("rendered command =\n%q\nwant\n%q", rendered, test.want)
			}
		})
	}
}
