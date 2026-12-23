---
title: Changelog
description: Release history and unreleased changes for Repertoire, mirrored from the repository changelog.
---

# Changelog

This page mirrors [`CHANGELOG.md`](https://github.com/phillarmonic/repertoire-ai/blob/master/CHANGELOG.md) in the repository. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and releases follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

### Changed

### Fixed

### Security

## [1.14.1] - 2026-12-23

### Added

### Changed

### Fixed

- An omitted catalog ref and the remote default branch it tracks are now the
  same ref when matching a lock entry or protecting a global skill. A project
  that spells out the default branch no longer conflicts with a global skill
  installed from the built-in catalog, and the lock pin still applies, even
  without a cached clone or when the branch tip is broken. The global lock keeps
  the ref spelling it already records, and a dry-run without a clone names the
  locked commit and the default branch it depends on.

### Security

## [1.14.0] - 2026-12-23

### Added

### Changed

- `bootstrap` and `install` now install each project-scope skill at the catalog
  commit recorded in `repertoire.lock.json` instead of the catalog ref's
  current tip. A fresh machine or CI job therefore gets the committed version,
  and a pinned commit whose content digest differs from the lock is refused
  with both digests named. `sync`, `update`, and `add` remain the commands that
  move a locked commit; changing a catalog's `source` or `ref` in the manifest
  still takes effect. `--dry-run` reports the commit a locked install would
  use.
- A `scope: global` skill is recorded only in the per-machine global lock, so
  the committed project lock cannot pin it on another machine; a fresh machine
  resolves the current catalog ref on its first bootstrap.

### Fixed

- Catalog checkouts disable Git's `core.autocrlf` conversion, so the files Repertoire hashes keep the committed bytes and a signature made on Linux or macOS verifies on Windows with a converting Git config.
- Skill frontmatter now ends only at a delimiter line, so a description
  containing three dashes no longer splits the header early. That used to
  truncate the description and drop `disable-model-invocation` (so no command
  file was written for the slash-only skill), and the generated body could
  start in the remaining frontmatter; CRLF files split the same way. Command
  files are now encoded with the YAML library, so a description starting with
  `[`, `*`, `&`, `@`, or `- ` installs to a command file that parses as YAML
  and returns the original description instead of failing to parse or decoding
  to a different value. Plain descriptions render byte for byte as before, so
  recorded command digests stay valid.
- `repertoire --self-update` now offers a release only when it is newer than
  the running version. A binary ahead of the newest compatible release used to
  be prompted and replaced with that older release; it now reports that it is
  ahead and exits without prompting or changing the executable. Prereleases
  compare by semantic version, and dev or unparseable versions are still
  offered the latest release.
- `repertoire doctor --reset` and `--reset --global` now remove every file
  recorded in the locks, including OpenCode command files and project pointers
  a global skill wrote into other checkouts. A global reset lists the affected
  project directories in its confirmation prompt and warns with the path when a
  recorded project directory is gone or cannot be written, continuing with the
  rest. Text outside managed markers in `AGENTS.md` is kept, and a fresh
  install succeeds without `--force` immediately after either reset.
- Reinstalling a skill with fewer targets now removes the managed copies and
  command files of the dropped targets instead of leaving them behind. An
  edited dropped copy stops the command before anything changes unless
  `--force` is passed, and a directory shared with a kept target is kept.
  `--dry-run` lists the removals, and `repertoire doctor` reports a leftover
  copy matching the locked digest at a target the lock no longer lists without
  deleting it.
- A failed install now leaves the project recoverable. A managed hook, artifact
  or command file conflict is detected before anything is written, so the
  skill directories and lock stay unchanged and the same command succeeds
  once the conflict is fixed without `--force`. If an install fails partway
  after those checks, every file already written is recorded in the lock and
  the retry completes without `--force` instead of reporting the copies as
  unmanaged.
- The content digest no longer hashes raw permission bits, so one commit gives
  the same digest under any umask. Regular files normalize by their owner
  execute bit, directories to `0755`, and symlinks to one fixed mode. A copy
  locked by an older release under another umask is still accepted when
  checking the installed copy, and the next lock write records the canonical
  digest. Executable files still hash differently on Windows, where the
  filesystem does not store an executable bit.
- The catalog cache is keyed by catalog name and source. Two projects that
  registered different repositories under the same catalog name used to share
  one clone, so the second project installed the first project's skills while
  its lock named its own repository. A name-only cache clone from an earlier
  release is still reused when its origin matches the registered source.
- A project lock now works in a clone at a different path. Recorded locations
  and artifact destinations are read relative to the current Git root, so
  `bootstrap`, `install --project`, `update`, `remove` and `doctor` no longer
  fail with `destination escapes the project root`. Relative paths are read
  as relative to the checkout, locks still write absolute paths for older
  releases, and crafted destinations that escape the root or traverse a
  symlink are refused. `repertoire doctor --reset --yes` rebuilds a project
  lock whose paths cannot be rebased.

### Security

- `repertoire doctor --fix` now verifies the catalog commit and skill digest
  signatures before repairing a trusted skill, the same way `install` does.
  A skill whose digest signature is invalid is refused and its files, lock
  and manifest stay unchanged. Repairs resolve at the commit recorded in the
  lock, so healing a damaged copy after the catalog moved restores the locked
  content and leaves the recorded commit alone. The repaired lock entry
  updates the commit, version, digest and fingerprints together.
- Catalog registrations whose `source` or `ref` starts with a dash are rejected
  when the manifest is loaded, and `git clone` now passes `--` before the
  source, so a manifest cannot pass options to Git. The error names the catalog
  and Git is not started.

## [1.13.0] - 2026-12-03

### Added

- Shell completion ranks indirect matches instead of filtering to prefixes, so
  `repertoire add tas` offers `design-taste` behind the names that start with
  `tas`. A name that starts with the fragment comes first, then one where the
  fragment begins a word, then one that merely contains it; a single character
  still matches only the start of a name. The ranking is visible in Zsh when a
  `matcher-list` allows left-anchored matching (Oh My Zsh's default does), while
  Bash and PowerShell keep to names that start with what has been typed.

### Fixed

### Security

## [1.12.1] - 2026-11-13

### Added

### Fixed

- `repertoire bootstrap` and `sync` install the `requirements` section of a
  project manifest. A project set up with `repertoire --project add` writes its
  skills there, and a fresh clone used to see an empty manifest: it replaced
  the file with the starter list and then failed on target detection. The same
  command now restores a missing copy as well.

- `repertoire doctor` audits project-scope installs. A checkout whose agent
  directories were never restored reported `no issues found` while `show`
  listed every target as `missing`. The new `project-skill-health` check reports
  it, and `doctor --fix` reinstalls the missing copy.

- The error `add` prints when no agent client is detected names a usable value.
  It said `use --target`, which leaves the reader to guess the names; it now
  says `use --target <name> or --target all`, and the quickstart shows the
  `--project` form that writes a lock you can commit.

### Security

## [1.12.0] - 2026-11-12

### Added

- Slash-only skills are installed as commands for the `opencode` target. A skill
  whose frontmatter declares `disable-model-invocation: true` is meant to be
  invoked explicitly, but OpenCode offers every skill it finds to the model —
  its user-invoked entries live in a `command` directory instead. Such a skill
  is now written there too (`~/.config/opencode/command/<name>.md`, or
  `.opencode/command/` in a project), carrying the skill's description and body.
  When the skill declares `argument-hint`, the command template names
  `$ARGUMENTS`, because OpenCode substitutes the typed text only where the
  template asks for it. The skill directory is still installed, so companion
  files stay reachable. Removal, `--dry-run`, `show` and `doctor --fix` all
  account for the command file.

- Commands that take a skill or catalog name accept a comma-separated list as
  well as several arguments. `install`, `update`, `remove`, `show`,
  `stub list`, `stub get`, `catalog update`, and `catalog remove` now treat
  `repertoire catalog update phillarmonic,andy` as two catalogs instead of one
  name containing a comma. `add` already behaved this way, and shell
  completion keeps working after the comma.

### Fixed

- Reading a skill's invocation fields no longer rejects spells the convention
  allows. `argument-hint: [target]` is a YAML sequence unless the author quotes
  it, and the flag may be written as a quoted string; a strict field turned
  either into an invalid-frontmatter error, which fails the skill outright.

- The `opencode` target follows `XDG_CONFIG_HOME`. OpenCode resolves its
  configuration directory from that variable rather than hardcoding
  `~/.config`, so a global install on a machine that sets it wrote skills to
  `~/.config/opencode/skills` — a directory OpenCode never reads. The global
  root is now `$XDG_CONFIG_HOME/opencode/skills` when the variable is set and
  `~/.config/opencode/skills` otherwise; the project root is unchanged.
  `devin`, `kilo` and `amp` keep their fixed `~/.config` paths, because their
  clients' handling has not been verified and moving the path for a client that
  does hardcode `~/.config` would break it in the same way.

### Security

## [1.11.0] - 2026-09-25

### Added

- Trust blocks on catalogs. A registration may name armored public key files
  with the fingerprint each file must match; materializing the catalog then
  verifies the checked-out commit with `git verify-commit` through a temporary
  keyring, so the personal GnuPG keyring is neither read nor written and no
  keyserver is contacted. A registration with no `trust` block loads and
  installs exactly as before, and the manifest schema stays at `1`.

- A detached signature per skill. A trusted catalog skill may carry
  `REPERTOIRE.digest.asc`, a signature over the same content digest the lock
  records, and either declared key may sign it. The signature file is not part
  of the hash, so adding it does not change the digest. A changed skill, a
  missing signature, a fingerprint that does not match, a commit signed by none
  of the declared keys, or a missing `gpg` fails materialize, names the
  catalog, the skill and the commit, and leaves the lock unchanged.

- `docs/concepts/manifests.md` and `docs/concepts/targets-security.md`, which
  document the trust fields and what a trust block does and does not protect.

## [1.10.0] - 2026-09-16

### Added

- Loose catalogs: a Git repository of `SKILL.md` trees can be registered and
  used even when it has no `repertoire.yaml`.
- One-shot `add` from a catalog source (Git URL, `owner/repo`, or local path)
  registers the catalog and installs its skills in a single command.
- `repertoire show <skill>` prints provenance, catalog cache status, and
  per-target copy integrity.
- `repertoire init` writes a starter project `repertoire.yaml` without
  installing skills.
- `repertoire catalog init` scaffolds a catalog repository (optional
  `--skill` placeholders).
- Persistent `--dry-run` prints planned writes and refusals without changing
  disk, lock, or manifest.
- Shell completion covers `show`, `init`, `catalog init`, and `add --skill`.

### Changed

- Updated README and zensical docs

### Deprecated

### Removed

### Fixed

### Security

## [1.9.0] - 2026-09-15

### Added
Changelog
Visual identity

### Changed
Documentation is now clearer
### Deprecated

### Removed

### Fixed
Edge cases on repo checks

### Security
