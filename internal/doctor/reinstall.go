package doctor

import (
	"fmt"

	"github.com/phillarmonic/repertoire-ai/internal/catalog"
	installer "github.com/phillarmonic/repertoire-ai/internal/install"
	"github.com/phillarmonic/repertoire-ai/internal/state"
)

// reinstallKind selects which lock entry and installed files a repair owns.
type reinstallKind int

const (
	reinstallProjectSkillKind reinstallKind = iota
	reinstallGlobalSkillKind
	reinstallProjectArtifactsKind
	reinstallGlobalProjectArtifactsKind
)

type reinstallRequest struct {
	name        string
	catalogName string
	scope       state.Scope
	targetNames []string
	entry       state.LockSkill
	manifest    state.Manifest
	kind        reinstallKind
	hooks       bool
}

// reinstallProjectSkill repairs one project-scope skill from the catalog cache
// with force semantics, restoring its copies, commands and project artifacts.
func reinstallProjectSkill(env *Env, name string) error {
	entry, exists := env.ProjectLock.Skills[name]
	if !exists {
		return fmt.Errorf("skill %q is not installed in the project", name)
	}
	return reinstallSkill(env, reinstallRequest{
		kind:        reinstallProjectSkillKind,
		name:        name,
		manifest:    env.ProjectManifest,
		scope:       env.ProjectScope,
		entry:       entry,
		catalogName: entry.Catalog,
		targetNames: entry.Targets,
		hooks:       entry.Hooks,
	})
}

// reinstallGlobalSkill repairs one global skill from the catalog cache with
// force semantics, restoring its copies and command files.
func reinstallGlobalSkill(env *Env, name string) error {
	entry, exists := env.GlobalLock.Skills[name]
	if !exists {
		return fmt.Errorf("skill %q is not installed", name)
	}
	manifest := env.GlobalManifest
	if !manifestRegistersCatalog(manifest, entry.Catalog) && env.HasProject &&
		manifestRegistersCatalog(env.ProjectManifest, entry.Catalog) {
		// bootstrap installs global skills using the project manifest, which
		// owns the catalog registration and trust keys they were installed
		// with; the per-machine global manifest is often empty.
		manifest = env.ProjectManifest
	}
	return reinstallSkill(env, reinstallRequest{
		kind:        reinstallGlobalSkillKind,
		name:        name,
		manifest:    manifest,
		scope:       env.GlobalScope,
		entry:       entry,
		catalogName: entry.Catalog,
		targetNames: entry.Targets,
		hooks:       entry.Hooks,
	})
}

func manifestRegistersCatalog(manifest state.Manifest, name string) bool {
	if name == "" || name == catalog.BuiltinName {
		return true
	}
	_, exists := manifest.Catalogs[name]
	return exists
}

// reinstallProjectArtifacts reinstalls one skill's project artifacts from
// the catalog cache with force semantics, repairing missing destinations and
// locally modified managed content in one pass.
func reinstallProjectArtifacts(env *Env, skill string, global bool) error {
	if global {
		entry, exists := env.GlobalLock.Projects[env.ProjectRoot][skill]
		if !exists {
			return fmt.Errorf("skill %q has no locked artifacts for this project", skill)
		}
		pin := state.LockSkill{
			Catalog:           entry.Catalog,
			Source:            entry.Source,
			Ref:               entry.Ref,
			Commit:            entry.Commit,
			Version:           entry.Version,
			CommitFingerprint: entry.CommitFingerprint,
			DigestFingerprint: entry.DigestFingerprint,
		}
		return reinstallSkill(env, reinstallRequest{
			kind:        reinstallGlobalProjectArtifactsKind,
			name:        skill,
			manifest:    env.ProjectManifest,
			scope:       env.ProjectScope,
			entry:       pin,
			catalogName: entry.Catalog,
			targetNames: entry.Targets,
			hooks:       entry.Hooks,
		})
	}
	entry, exists := env.ProjectLock.Skills[skill]
	if !exists {
		return fmt.Errorf("skill %q is not installed in the project lock", skill)
	}
	return reinstallSkill(env, reinstallRequest{
		kind:        reinstallProjectArtifactsKind,
		name:        skill,
		manifest:    env.ProjectManifest,
		scope:       env.ProjectScope,
		entry:       entry,
		catalogName: entry.Catalog,
		targetNames: entry.Targets,
		hooks:       entry.Hooks,
	})
}

// reinstallSkill is the one repair path shared by every doctor fix. It
// resolves the skill at the locked commit, verifies the catalog digest
// signature before writing anything, and then installs and records the
// repaired files with their commit, version, digest and fingerprints together.
func reinstallSkill(env *Env, request reinstallRequest) error {
	resolved, err := env.resolveForRepair(request.manifest, request.name, request.catalogName, request.entry)
	if err != nil {
		if request.kind == reinstallProjectArtifactsKind || request.kind == reinstallGlobalProjectArtifactsKind {
			return fmt.Errorf("resolve %q: %w", request.name, err)
		}
		return err
	}
	digestFingerprint, err := installer.VerifyTrustedDigest(resolved)
	if err != nil {
		return err
	}
	targets, err := installer.ResolveTargets(request.scope, request.targetNames, "")
	if err != nil {
		return err
	}
	switch request.kind {
	case reinstallProjectSkillKind:
		return applyProjectSkillRepair(env, request, resolved, digestFingerprint, targets)
	case reinstallGlobalSkillKind:
		return applyGlobalSkillRepair(env, request, resolved, digestFingerprint, targets)
	case reinstallProjectArtifactsKind:
		return applyProjectArtifactsRepair(env, request, resolved, digestFingerprint, targets)
	case reinstallGlobalProjectArtifactsKind:
		return applyGlobalProjectArtifactsRepair(env, request, resolved, digestFingerprint, targets)
	default:
		return fmt.Errorf("unknown reinstall kind for %q", request.name)
	}
}

// resolveForRepair pins the catalog to the commit recorded in entry when that
// pin still applies, refuses a pinned commit whose digest differs from the
// lock, and returns the resolved skill. Tests may substitute ResolveSkill.
func (env *Env) resolveForRepair(
	manifest state.Manifest,
	name, catalogName string,
	entry state.LockSkill,
) (installer.ResolvedSkill, error) {
	if env.ResolveSkill != nil {
		return env.ResolveSkill(manifest, name, catalogName)
	}
	resolved, pinned, err := installer.ResolveLocked(env.Manager, manifest, name, catalogName, false, entry)
	if err != nil {
		return installer.ResolvedSkill{}, err
	}
	if pinned {
		matches, matchErr := installer.DigestMatchesLockedContent(resolved, entry.Digest)
		if matchErr != nil {
			return installer.ResolvedSkill{}, matchErr
		}
		if !matches {
			return installer.ResolvedSkill{}, fmt.Errorf(
				"skill %q at pinned commit %s has content digest %s, but the lock records %s; run \"repertoire sync\" to update the lock",
				name, resolved.Catalog.Commit, resolved.Digest, entry.Digest,
			)
		}
	}
	return resolved, nil
}

func applyProjectSkillRepair(
	env *Env,
	request reinstallRequest,
	resolved installer.ResolvedSkill,
	digestFingerprint string,
	targets []installer.Target,
) error {
	previous := request.entry
	locations, digests, err := installer.SkillWithDigests(resolved, targets, &previous, true)
	if err != nil {
		return err
	}
	artifacts, err := installer.InstallArtifacts(
		installer.ProjectArtifacts(resolved, request.hooks),
		targets,
		env.ProjectRoot,
		request.entry.Artifacts,
		true,
	)
	if err != nil {
		return err
	}
	commands, err := installer.InstallCommands(resolved, targets, request.entry.Commands, true)
	if err != nil {
		return err
	}
	entry := request.entry
	entry.Locations = locations
	entry.TargetDigests = digests
	entry.Artifacts = artifacts
	entry.Commands = commands
	applyResolvedMetadata(&entry, resolved, digestFingerprint)
	env.ProjectLock.Skills[request.name] = entry
	return env.saveProjectLock()
}

func applyGlobalSkillRepair(
	env *Env,
	request reinstallRequest,
	resolved installer.ResolvedSkill,
	digestFingerprint string,
	targets []installer.Target,
) error {
	previous := request.entry
	locations, digests, err := installer.SkillWithDigests(resolved, targets, &previous, true)
	if err != nil {
		return err
	}
	commands, err := installer.InstallCommands(resolved, targets, request.entry.Commands, true)
	if err != nil {
		return err
	}
	entry := request.entry
	entry.Locations = locations
	entry.TargetDigests = digests
	entry.Commands = commands
	applyResolvedMetadata(&entry, resolved, digestFingerprint)
	env.GlobalLock.Skills[request.name] = entry
	return env.saveGlobalLock()
}

func applyProjectArtifactsRepair(
	env *Env,
	request reinstallRequest,
	resolved installer.ResolvedSkill,
	digestFingerprint string,
	targets []installer.Target,
) error {
	artifacts, err := installer.InstallArtifacts(
		installer.ProjectArtifacts(resolved, request.hooks),
		targets,
		env.ProjectRoot,
		request.entry.Artifacts,
		true,
	)
	if err != nil {
		return err
	}
	entry := request.entry
	entry.Artifacts = artifacts
	applyResolvedMetadata(&entry, resolved, digestFingerprint)
	env.ProjectLock.Skills[request.name] = entry
	return env.saveProjectLock()
}

func applyGlobalProjectArtifactsRepair(
	env *Env,
	request reinstallRequest,
	resolved installer.ResolvedSkill,
	digestFingerprint string,
	targets []installer.Target,
) error {
	projects := env.GlobalLock.Projects[env.ProjectRoot]
	entry := projects[request.name]
	artifacts, err := installer.InstallArtifacts(
		installer.ProjectArtifacts(resolved, request.hooks),
		targets,
		env.ProjectRoot,
		entry.Artifacts,
		true,
	)
	if err != nil {
		return err
	}
	entry.Artifacts = artifacts
	entry.Version = resolved.Version
	entry.Commit = resolved.Catalog.Commit
	entry.CommitFingerprint = resolved.Catalog.CommitFingerprint
	entry.DigestFingerprint = digestFingerprint
	projects[request.name] = entry
	env.GlobalLock.Projects[env.ProjectRoot] = projects
	return env.saveGlobalLock()
}

func applyResolvedMetadata(entry *state.LockSkill, resolved installer.ResolvedSkill, digestFingerprint string) {
	entry.Commit = resolved.Catalog.Commit
	entry.Version = resolved.Version
	entry.Digest = resolved.Digest
	entry.CommitFingerprint = resolved.Catalog.CommitFingerprint
	entry.DigestFingerprint = digestFingerprint
}
