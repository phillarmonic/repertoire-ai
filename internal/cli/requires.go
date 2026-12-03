package cli

import (
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

const installDocsURL = "https://github.com/phillarmonic/repertoire-ai#install"

// runningVersion is the release identity of the process. Execute installs it
// before the command tree runs. A direct NewRootCommand caller (tests) leaves
// it empty, which never blocks a manifest.
var runningVersion atomic.Value

func currentRunningVersion() string {
	if version, ok := runningVersion.Load().(string); ok {
		return version
	}
	return "dev"
}

// loadManifest reads path and refuses a manifest that asks for a newer
// Repertoire than this process is.
func loadManifest(path string) (state.Manifest, error) {
	return loadManifestVersion(currentRunningVersion(), path)
}

func loadManifestVersion(version, path string) (state.Manifest, error) {
	manifest, err := state.LoadManifest(path)
	if err != nil {
		return state.Manifest{}, err
	}
	if err := checkRequires(version, path, manifest); err != nil {
		return state.Manifest{}, err
	}
	return manifest, nil
}

func checkRequires(version, path string, manifest state.Manifest) error {
	if manifest.Requires == nil {
		return nil
	}
	required := strings.TrimSpace(manifest.Requires.Repertoire)
	if required == "" {
		return nil
	}
	want, err := state.ParseVersion(required)
	if err != nil {
		return fmt.Errorf("%s: requires.repertoire: %w", path, err)
	}
	current, release := releaseVersion(version)
	if !release {
		// A dev or source build cannot be compared with a release; refusing it
		// would make working on Repertoire itself impossible.
		return nil
	}
	if current.Compare(want) >= 0 {
		return nil
	}
	return fmt.Errorf(
		"%s requires Repertoire %s or newer, but this binary is %s; run `repertoire self-update` or reinstall from %s",
		path,
		required,
		firstWord(version),
		installDocsURL,
	)
}

// releaseVersion reads the release identity out of a --version value such as
// "v1.2.3 (abcdef0, 2026-07-26 UTC)". It reports false for anything that is
// not a semantic version.
func releaseVersion(version string) (state.Version, bool) {
	parsed, err := state.ParseVersion(firstWord(version))
	if err != nil {
		return state.Version{}, false
	}
	return parsed, true
}

func firstWord(version string) string {
	if fields := strings.Fields(strings.TrimSpace(version)); len(fields) > 0 {
		return fields[0]
	}
	return strings.TrimSpace(version)
}
