package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/phillarmonic/repertoire-ai/internal/state"
)

const (
	BuiltinName   = "phillarmonic"
	BuiltinSource = "https://github.com/phillarmonic/ai-skills.git"

	// OverridesEnv carries local catalog overrides for testing: a
	// comma-separated list of name=path or source=path pairs that redirect
	// a catalog to a local checkout so skills can be tested before pushing.
	OverridesEnv = "REPERTOIRE_OVERRIDES"
)

var commitPattern = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

type Source struct {
	Name string
	// PinnedCommit asks Materialize to check out this exact commit instead of
	// resolving Registration.Ref. It is kept apart from Registration.Ref so a
	// lock pin never rewrites the manifest. Local catalogs and overrides cannot
	// be checked out and resolve their current content instead.
	PinnedCommit string
	// TrustRoot is the manifest directory that declared Registration.Trust.
	// Relative trust key paths resolve from here.
	TrustRoot    string
	Registration state.CatalogRegistration
	Builtin      bool
}

type Materialized struct {
	// cleanup releases a temporary inspection checkout created by
	// InspectCached for a pinned commit.
	cleanup func()
	Root    string
	Commit  string
	// CommitFingerprint is the declared key that signed Commit. It is empty
	// when the catalog registration has no trust block.
	CommitFingerprint string
	Manifest          state.Manifest
	Source
	Tracking bool
	Loose    bool
	// Pinned reports that the checkout is at the commit requested by
	// Source.PinnedCommit. It is false for local catalogs and overrides,
	// which resolve their current content.
	Pinned bool
}

// Close releases any temporary checkout held by this materialization. It is a
// no-op for ordinary materializations and for a value already closed.
func (m *Materialized) Close() {
	if m == nil || m.cleanup == nil {
		return
	}
	m.cleanup()
	m.cleanup = nil
}

type Manager struct {
	// Overrides redirects a catalog (matched by catalog name or by the
	// normalized source URL) to a local path. Env-driven overrides set by
	// OverridesFromEnv plus CLI --override pairs are merged here.
	Overrides map[string]string
	CacheRoot string
}

func NewManager(cacheRoot string) (*Manager, error) {
	if cacheRoot == "" {
		userCache, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("resolve user cache: %w", err)
		}
		cacheRoot = filepath.Join(userCache, "repertoire", "catalogs")
	}
	return &Manager{CacheRoot: cacheRoot}, nil
}

func Sources(manifest state.Manifest) []Source {
	sources := make([]Source, 0, len(manifest.Catalogs)+1)
	if _, overridden := manifest.Catalogs[BuiltinName]; !overridden {
		sources = append(sources, Source{
			Name: BuiltinName, Builtin: true, TrustRoot: manifest.Directory,
			Registration: state.CatalogRegistration{Source: BuiltinSource},
		})
	}
	for name, registration := range manifest.Catalogs {
		sources = append(sources, Source{
			Name: name, Registration: registration, TrustRoot: manifest.Directory,
		})
	}
	return sources
}

// ParseOverrides parses a comma-separated list of name=path or source=path
// pairs into an override map. Empty entries are ignored.
func ParseOverrides(raw string) (map[string]string, error) {
	overrides := map[string]string{}
	for pair := range strings.SplitSeq(raw, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		name, path, ok := strings.Cut(pair, "=")
		if !ok || strings.TrimSpace(name) == "" || strings.TrimSpace(path) == "" {
			return nil, fmt.Errorf("invalid catalog override %q: expected name=path or source=path", pair)
		}
		overrides[strings.TrimSpace(name)] = strings.TrimSpace(path)
	}
	return overrides, nil
}

// OverridesFromEnv reads catalog overrides from the REPERTOIRE_OVERRIDES
// environment variable. A missing or empty variable yields an empty map.
func OverridesFromEnv() (map[string]string, error) {
	return ParseOverrides(os.Getenv(OverridesEnv))
}

// OverrideFor returns the local override path for a source, if any. A source
// matches by catalog name or by its normalized source URL.
func (m *Manager) OverrideFor(source Source) (string, bool) {
	if len(m.Overrides) == 0 {
		return "", false
	}
	if path, ok := m.Overrides[source.Name]; ok {
		return path, true
	}
	if path, ok := m.Overrides[NormalizeSource(source.Registration.Source)]; ok {
		return path, true
	}
	return "", false
}

// applyOverride redirects source to a local checkout when an override matches,
// and reports whether it did. The override path must be an existing directory.
func (m *Manager) applyOverride(source *Source) (bool, error) {
	path, ok := m.OverrideFor(*source)
	if !ok {
		return false, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return false, fmt.Errorf("catalog override for %q: %s: %w", source.Name, path, err)
	}
	if !info.IsDir() {
		return false, fmt.Errorf("catalog override for %q: %s is not a directory", source.Name, path)
	}
	source.Registration.Source = path
	source.Registration.Ref = ""
	return true, nil
}

func NormalizeSource(source string) string {
	source = strings.TrimSpace(source)
	if strings.HasPrefix(source, "github.com/") {
		return "https://" + strings.TrimSuffix(source, ".git") + ".git"
	}
	return source
}

func RedactSource(source string) string {
	parsed, err := url.Parse(source)
	if err == nil && parsed.User != nil {
		parsed.User = nil
		return parsed.String()
	}
	return source
}

func IsLocal(source string) bool {
	if strings.Contains(source, "://") || strings.HasPrefix(source, "git@") {
		return false
	}
	_, err := os.Stat(source)
	return err == nil
}

// HasCachedClone reports whether the catalog can be read without cloning.
// Local paths and overrides count as cached; remotes need an existing clone.
func (m *Manager) HasCachedClone(source Source) bool {
	source.Registration.Source = NormalizeSource(source.Registration.Source)
	if path, ok := m.OverrideFor(source); ok {
		info, err := os.Stat(path)
		return err == nil && info.IsDir()
	}
	if IsLocal(source.Registration.Source) {
		return true
	}
	if source.Name == "" {
		return false
	}
	_, cached, err := m.lookupCachedClone(source)
	return err == nil && cached
}

// validateCatalogSource refuses manifest values git could read as options.
// Manifest validation rejects them too; this guards direct callers before any
// git command runs.
func validateCatalogSource(source Source) error {
	if strings.HasPrefix(strings.TrimSpace(source.Registration.Source), "-") {
		return fmt.Errorf("catalog registration %q source must not start with a dash", source.Name)
	}
	if strings.HasPrefix(strings.TrimSpace(source.Registration.Ref), "-") {
		return fmt.Errorf("catalog registration %q ref must not start with a dash", source.Name)
	}
	if strings.HasPrefix(strings.TrimSpace(source.PinnedCommit), "-") {
		return fmt.Errorf("catalog registration %q pinned commit must not start with a dash", source.Name)
	}
	return nil
}

func pinUnavailableError(name, commit string) error {
	return fmt.Errorf("catalog %q pinned commit %s is not available; run \"repertoire sync\" to update the lock", name, commit)
}

func hasCommit(root, commit string) bool {
	return runGit(root, "cat-file", "-e", commit+"^{commit}") == nil
}

// EnsureClone clones a remote catalog into the cache when it is not there yet.
// It does not read the catalog or verify its commit, so a bad branch tip cannot
// fail it. Local catalogs and overrides need no clone.
func (m *Manager) EnsureClone(source Source) error {
	if err := validateCatalogSource(source); err != nil {
		return err
	}
	source.Registration.Source = NormalizeSource(source.Registration.Source)
	if _, overridden := m.OverrideFor(source); overridden || IsLocal(source.Registration.Source) {
		return nil
	}
	_, err := m.ensureClone(source)
	return err
}

// ensureClone returns the cached clone for a validated, normalized remote
// source, creating it when it is missing.
func (m *Manager) ensureClone(source Source) (string, error) {
	root, cached, err := m.lookupCachedClone(source)
	if err != nil {
		return "", fmt.Errorf("inspect catalog cache: %w", err)
	}
	if cached {
		return root, nil
	}
	// #nosec G301 -- cache root keeps the shared 0755 directory convention
	if mkdirErr := os.MkdirAll(m.CacheRoot, 0o755); mkdirErr != nil {
		return "", fmt.Errorf("create catalog cache: %w", mkdirErr)
	}
	if runErr := runGit("", "clone", "--quiet", "--", source.Registration.Source, root); runErr != nil {
		return "", fmt.Errorf("clone catalog %q from %s: %w", source.Name, RedactSource(source.Registration.Source), runErr)
	}
	return root, nil
}

func (m *Manager) Materialize(source Source, refresh bool) (Materialized, error) {
	if err := validateCatalogSource(source); err != nil {
		return Materialized{}, err
	}
	if source.PinnedCommit != "" {
		pinned := strings.ToLower(strings.TrimSpace(source.PinnedCommit))
		if !commitPattern.MatchString(pinned) {
			return Materialized{}, pinUnavailableError(source.Name, source.PinnedCommit)
		}
		source.PinnedCommit = pinned
	}
	source.Registration.Source = NormalizeSource(source.Registration.Source)
	if overridden, err := m.applyOverride(&source); err != nil {
		return Materialized{}, err
	} else if overridden {
		refresh = false
	}
	if IsLocal(source.Registration.Source) {
		root := strings.TrimPrefix(source.Registration.Source, "file://")
		absolute, err := filepath.Abs(root)
		if err != nil {
			return Materialized{}, fmt.Errorf("resolve local catalog: %w", err)
		}
		return m.materializeFromRoot(source, absolute, false)
	}

	root, err := m.ensureClone(source)
	if err != nil {
		return Materialized{}, err
	}
	fetched := false
	if refresh {
		if fetchErr := runGit(root, "fetch", "--quiet", "--all", "--tags", "--prune"); fetchErr != nil {
			return Materialized{}, fmt.Errorf("refresh catalog %q: %w", source.Name, fetchErr)
		}
		fetched = true
	}

	if source.PinnedCommit != "" {
		commit := source.PinnedCommit
		if !hasCommit(root, commit) {
			if !fetched {
				fetchErr := runGit(root, "fetch", "--quiet", "--all", "--tags", "--prune")
				if !hasCommit(root, commit) {
					if fetchErr != nil {
						return Materialized{}, fmt.Errorf(
							"catalog %q pinned commit %s is not available: fetch failed: %w; run \"repertoire sync\" to update the lock",
							source.Name, commit, fetchErr,
						)
					}
					return Materialized{}, pinUnavailableError(source.Name, commit)
				}
			} else {
				return Materialized{}, pinUnavailableError(source.Name, commit)
			}
		}
		if runErr := runGit(root, "checkout", "--quiet", "--detach", commit); runErr != nil {
			return Materialized{}, fmt.Errorf("checkout catalog %q pinned commit %s: %w", source.Name, commit, runErr)
		}
		materialized, materializeErr := m.materializeAt(source, root, commit, false)
		if materializeErr != nil {
			return Materialized{}, materializeErr
		}
		materialized.Pinned = true
		return materialized, nil
	}

	ref, tracking, err := resolveRef(root, source.Registration.Ref)
	if err != nil {
		return Materialized{}, fmt.Errorf("resolve catalog %q ref: %w", source.Name, err)
	}
	commit, err := gitOutput(root, "rev-parse", ref+"^{commit}")
	if err != nil {
		return Materialized{}, fmt.Errorf("resolve catalog %q commit: %w", source.Name, err)
	}
	if runErr := runGit(root, "checkout", "--quiet", "--detach", commit); runErr != nil {
		return Materialized{}, fmt.Errorf("checkout catalog %q: %w", source.Name, runErr)
	}
	return m.materializeAt(source, root, commit, tracking)
}

// InspectCached reads a local catalog or an existing remote catalog cache
// without cloning, fetching, or changing the cached checkout.
func (m *Manager) InspectCached(source Source) (Materialized, error) {
	if source.PinnedCommit != "" {
		pinned := strings.ToLower(strings.TrimSpace(source.PinnedCommit))
		if !commitPattern.MatchString(pinned) {
			return Materialized{}, pinUnavailableError(source.Name, source.PinnedCommit)
		}
		source.PinnedCommit = pinned
	}
	source.Registration.Source = NormalizeSource(source.Registration.Source)
	// An override redirects the source to the local checkout; the local branch
	// below reads it directly regardless of cache state.
	if _, err := m.applyOverride(&source); err != nil {
		return Materialized{}, err
	}
	if IsLocal(source.Registration.Source) {
		root, err := filepath.Abs(source.Registration.Source)
		if err != nil {
			return Materialized{}, fmt.Errorf("resolve local catalog: %w", err)
		}
		return m.materializeFromRoot(source, root, false)
	}

	root, cached, err := m.lookupCachedClone(source)
	if err != nil {
		return Materialized{}, fmt.Errorf("inspect catalog cache: %w", err)
	}
	if !cached {
		return Materialized{}, fmt.Errorf("catalog %q is not cached", source.Name)
	}
	if source.PinnedCommit != "" {
		if !hasCommit(root, source.PinnedCommit) {
			return Materialized{}, pinUnavailableError(source.Name, source.PinnedCommit)
		}
		return inspectPinnedAt(source, root, source.PinnedCommit)
	}
	commit, _ := gitOutput(root, "rev-parse", "HEAD")
	return m.materializeAt(source, root, commit, true)
}

func (m *Manager) materializeFromRoot(source Source, root string, tracking bool) (Materialized, error) {
	commit, _ := gitOutput(root, "rev-parse", "HEAD")
	return m.materializeAt(source, root, commit, tracking)
}

func (m *Manager) materializeAt(source Source, root, commit string, tracking bool) (Materialized, error) {
	commitFingerprint, err := verifyTrustedCommit(source, root, commit)
	if err != nil {
		return Materialized{}, err
	}
	manifest, loose, err := loadCatalog(root)
	if err != nil {
		return Materialized{}, err
	}
	if loose {
		if err := assignLooseCatalogName(&manifest, source.Name, root); err != nil {
			return Materialized{}, err
		}
	}
	return Materialized{
		Source: source, Root: root, Commit: commit, CommitFingerprint: commitFingerprint,
		Tracking: tracking, Manifest: manifest, Loose: loose,
	}, nil
}

func loadCatalog(root string) (state.Manifest, bool, error) {
	path := filepath.Join(root, "repertoire.yaml")
	_, statErr := os.Stat(path)
	if errors.Is(statErr, os.ErrNotExist) {
		manifest, err := Synthesize(root)
		if err != nil {
			return state.Manifest{}, true, err
		}
		return manifest, true, nil
	}
	if statErr != nil {
		return state.Manifest{}, false, fmt.Errorf("load catalog at %s: %w", root, statErr)
	}
	manifest, err := state.LoadManifest(path)
	if err != nil {
		return state.Manifest{}, false, fmt.Errorf("load catalog at %s: %w", root, err)
	}
	if manifest.Catalog == nil {
		synthesized, synthErr := Synthesize(root)
		if synthErr != nil {
			return state.Manifest{}, true, synthErr
		}
		return synthesized, true, nil
	}
	return manifest, false, nil
}

func resolveRef(root, requested string) (string, bool, error) {
	if requested == "" {
		ref, err := gitOutput(root, "symbolic-ref", "refs/remotes/origin/HEAD")
		return ref, true, err
	}
	if strings.HasPrefix(strings.TrimSpace(requested), "-") {
		return "", false, fmt.Errorf("ref %q must not start with a dash", requested)
	}
	if commitPattern.MatchString(requested) {
		return requested, false, nil
	}
	// requested cannot start with a dash here, and each probe carries a refs/
	// prefix, so neither can be read as a git option.
	if err := runGit(root, "show-ref", "--verify", "--quiet", "refs/remotes/origin/"+requested); err == nil {
		return "refs/remotes/origin/" + requested, true, nil
	}
	if err := runGit(root, "show-ref", "--verify", "--quiet", "refs/tags/"+requested); err == nil {
		return "refs/tags/" + requested, false, nil
	}
	return requested, false, nil
}

// gitEnvironment disables interactive credential prompts so a catalog that
// needs authentication fails with a clear error instead of blocking on a
// username/password prompt the user cannot attribute to repertoire.
func gitEnvironment() []string {
	if _, ok := os.LookupEnv("GIT_TERMINAL_PROMPT"); ok {
		return os.Environ()
	}
	return append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
}

// gitArguments prefixes catalog operations with -c http.version=HTTP/1.1:
// some networks answer GitHub's HTTP/2 POSTs with spurious 401s, which git
// reports as a credential failure. HTTP/1.1 is unaffected. It also disables
// core.autocrlf so a checkout preserves the committed bytes that skill digests
// and signatures cover, regardless of the user's Git line-ending config.
func gitArguments(directory string, arguments []string) []string {
	commandArguments := []string{"-c", "http.version=HTTP/1.1", "-c", "core.autocrlf=false"}
	if directory != "" {
		commandArguments = append(commandArguments, "-C", directory)
	}
	return append(commandArguments, arguments...)
}

func runGit(directory string, arguments ...string) error {
	// #nosec G204 -- argv is built from the catalog registration, not user input
	command := exec.Command("git", gitArguments(directory, arguments)...)
	command.Env = gitEnvironment()
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(string(output)))
	}
	return nil
}

func gitOutput(directory string, arguments ...string) (string, error) {
	commandArguments := gitArguments(directory, arguments)
	// #nosec G204 -- argv is built from the catalog registration, not user input
	command := exec.Command("git", commandArguments...)
	command.Env = gitEnvironment()
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s", strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)), nil
}
