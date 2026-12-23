package catalog

import "testing"

// The convention is spelled several ways in the wild. None of them may fail the
// parse: a decode error here is reported as invalid frontmatter, which stops a
// skill from installing at all.
func TestParseSkillFrontmatterReadsTheInvocationFields(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		header      string
		wantDisable bool
		wantHint    string
	}{
		{
			name:        "quoted hint and boolean flag",
			header:      "argument-hint: \"[task-or-wave]\"\ndisable-model-invocation: true",
			wantDisable: true,
			wantHint:    "[task-or-wave]",
		},
		{
			name:        "bare bracket hint is a sequence, not a string",
			header:      "argument-hint: [target]\ndisable-model-invocation: true",
			wantDisable: true,
			wantHint:    "[target]",
		},
		{
			name:        "flag written as text",
			header:      "disable-model-invocation: \"true\"",
			wantDisable: true,
		},
		{
			name:     "plain hint",
			header:   "argument-hint: <manifest-path>",
			wantHint: "<manifest-path>",
		},
		{
			name:   "neither field present",
			header: "",
		},
		{
			name:        "unrecognised flag value leaves the skill model-invocable",
			header:      "disable-model-invocation: sometimes",
			wantDisable: false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			content := "---\nname: demo\ndescription: Demo\n" + test.header + "\n---\n\nBody\n"
			header, err := ParseSkillFrontmatter([]byte(content))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if header.DisableModelInvocation != test.wantDisable {
				t.Errorf("disable-model-invocation = %v, want %v", header.DisableModelInvocation, test.wantDisable)
			}
			if header.ArgumentHint != test.wantHint {
				t.Errorf("argument-hint = %q, want %q", header.ArgumentHint, test.wantHint)
			}
			if header.Name != "demo" || header.Description != "Demo" {
				t.Errorf("unexpected header: %+v", header)
			}
		})
	}
}

// The frontmatter ends at a delimiter line, not at the first three dashes in
// the file. A description may contain a run of dashes, and a CRLF file uses the
// same delimiter lines as an LF one.
func TestSplitSkillFrontmatterUsesDelimiterLines(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		content    string
		wantHeader string
		wantBody   string
	}{
		{
			name:       "three dashes inside a description value",
			content:    "---\nname: demo\ndescription: Use --- dashes\n---\n\nBody\n",
			wantHeader: "name: demo\ndescription: Use --- dashes\n",
			wantBody:   "\nBody\n",
		},
		{
			name:       "CRLF line endings",
			content:    "---\r\nname: demo\r\ndescription: Use --- dashes\r\n---\r\n\r\nBody\r\n",
			wantHeader: "name: demo\r\ndescription: Use --- dashes\r\n",
			wantBody:   "\r\nBody\r\n",
		},
		{
			name:       "delimiter line in the body stays in the body",
			content:    "---\nname: demo\n---\nBody\n---\nMore\n",
			wantHeader: "name: demo\n",
			wantBody:   "Body\n---\nMore\n",
		},
		{
			name:       "blank lines before the opening delimiter",
			content:    "\n---\nname: demo\n---\nBody\n",
			wantHeader: "name: demo\n",
			wantBody:   "Body\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			header, body, err := SplitSkillFrontmatter([]byte(test.content))
			if err != nil {
				t.Fatalf("split: %v", err)
			}
			if string(header) != test.wantHeader {
				t.Errorf("header = %q, want %q", header, test.wantHeader)
			}
			if string(body) != test.wantBody {
				t.Errorf("body = %q, want %q", body, test.wantBody)
			}
		})
	}
}

func TestSplitSkillFrontmatterRejectsMalformedInput(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"missing closing delimiter": "---\nname: demo\n",
		"text before delimiter":     "name: demo\n---\n",
		"no delimiter":              "name: demo\n",
		"empty":                     "",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, _, err := SplitSkillFrontmatter([]byte(content)); err == nil {
				t.Fatalf("expected invalid frontmatter error for %q", content)
			}
		})
	}
}

func TestParseSkillFrontmatterKeepsDashesInDescription(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"LF":   "---\nname: demo\ndescription: Use --- dashes in a line\n---\n\nBody\n",
		"CRLF": "---\r\nname: demo\r\ndescription: Use --- dashes in a line\r\n---\r\n\r\nBody\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			header, err := ParseSkillFrontmatter([]byte(content))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if want := "Use --- dashes in a line"; header.Description != want {
				t.Errorf("description = %q, want %q", header.Description, want)
			}
		})
	}
}

// metadata is a map that other tools and the convention itself fill with
// arbitrary keys. The parser has always accepted it; these cases pin the
// version it reads out of it, and that a malformed block still parses.
func TestParseSkillFrontmatterReadsTheSkillVersion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		header string
		want   string
	}{
		{
			name:   "quoted string version",
			header: "metadata:\n  version: \"1.4.0\"",
			want:   "1.4.0",
		},
		{
			name:   "unquoted version with two dots is text",
			header: "metadata:\n  version: 1.4.0",
			want:   "1.4.0",
		},
		{
			name:   "numeric version is rendered as text",
			header: "metadata:\n  version: 1.2",
			want:   "1.2",
		},
		{
			name:   "integer version is rendered as text",
			header: "metadata:\n  version: 2",
			want:   "2",
		},
		{
			name:   "version beside other metadata",
			header: "metadata:\n  author: someone\n  version: 2.0.1",
			want:   "2.0.1",
		},
		{
			name:   "metadata without a version",
			header: "metadata:\n  author: someone",
			want:   "",
		},
		{
			name:   "missing metadata",
			header: "",
			want:   "",
		},
		{
			name:   "metadata is a list",
			header: "metadata:\n  - version: 1.4.0",
			want:   "",
		},
		{
			name:   "version is a list",
			header: "metadata:\n  version: [1, 4]",
			want:   "",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			content := "---\nname: demo\ndescription: Demo\n" + test.header + "\n---\n\nBody\n"
			header, err := ParseSkillFrontmatter([]byte(content))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if header.Version != test.want {
				t.Errorf("version = %q, want %q", header.Version, test.want)
			}
			if header.Name != "demo" || header.Description != "Demo" {
				t.Errorf("unexpected header: %+v", header)
			}
		})
	}
}
