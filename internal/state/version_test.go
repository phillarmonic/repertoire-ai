package state

import "testing"

func TestParseVersion(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		text string
		want Version
	}{
		{name: "release", text: "1.2.3", want: Version{Major: 1, Minor: 2, Patch: 3}},
		{name: "tag", text: "v2.0.0", want: Version{Major: 2}},
		{name: "prerelease", text: "1.2.3-rc.1", want: Version{Major: 1, Minor: 2, Patch: 3, Prerelease: "rc.1"}},
		{name: "build metadata", text: "1.2.3+build.7", want: Version{Major: 1, Minor: 2, Patch: 3}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseVersion(test.text)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if got != test.want {
				t.Fatalf("ParseVersion(%q) = %#v, want %#v", test.text, got, test.want)
			}
		})
	}
	t.Run("invalid", func(t *testing.T) {
		t.Parallel()
		for _, text := range []string{"", "latest", "1.2", "1.2.3.4", "v1.2.x"} {
			if _, err := ParseVersion(text); err == nil {
				t.Fatalf("ParseVersion(%q) accepted an invalid version", text)
			}
		}
	})
}

func TestVersionCompare(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		left, right string
		want        int
	}{
		{left: "1.2.3", right: "1.2.3", want: 0},
		{left: "1.2.3", right: "1.2.4", want: -1},
		{left: "1.3.0", right: "1.2.9", want: 1},
		{left: "2.0.0", right: "1.99.99", want: 1},
		{left: "1.2.3-rc.1", right: "1.2.3", want: -1},
		{left: "1.2.3", right: "1.2.3-rc.1", want: 1},
		{left: "1.2.3-rc.2", right: "1.2.3-rc.10", want: -1},
		{left: "1.2.3-alpha", right: "1.2.3-beta", want: -1},
		{left: "1.2.3-beta.2", right: "1.2.3-beta", want: 1},
	} {
		left, err := ParseVersion(test.left)
		if err != nil {
			t.Fatalf("parse %q: %v", test.left, err)
		}
		right, err := ParseVersion(test.right)
		if err != nil {
			t.Fatalf("parse %q: %v", test.right, err)
		}
		if got := left.Compare(right); got != test.want {
			t.Fatalf("%s.Compare(%s) = %d, want %d", test.left, test.right, got, test.want)
		}
	}
}
