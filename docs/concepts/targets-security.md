---
description: "Every agent target Repertoire installs into, where the project and global roots live, and what the validated copy and trust block do and do not protect."
---

# Targets and security

Repertoire copies a validated skill directory into one or more agent-specific skill roots. By default those roots are
under the home directory (Global root). Use `--project` for the Project root column. With no `--target`, it detects
existing client configuration or skill directories, and in global scope also well-known CLIs on `PATH`. An explicit
target creates its skills directory when needed. The special `--target all` value expands to every target in the table,
including clients that are not currently detected.

A skill whose frontmatter declares `disable-model-invocation: true` is meant to be invoked explicitly rather than
loaded by the model. OpenCode keeps those apart from skills, in a `command` directory it offers in the same palette as
its built-in commands, so a slash-only skill is installed there as well as in its skill root. The skill directory is
kept because skills carry companions — references, scripts, licences — that a single command file has nowhere to put.
Every other target installs skills only, and a target that gains a command layout must be verified before it is added.

| Target                | Project root                                   | Global root                                          |
|-----------------------|------------------------------------------------|------------------------------------------------------|
| `agents`              | `.agents/skills`                               | `~/.agents/skills`                                   |
| `aider`               | `.aider`                                       | `~/.aider`                                           |
| `amp`                 | `.agents/skills`                               | `~/.config/agents/skills`                            |
| `antigravity`         | `.agents/skills`                               | `~/.gemini/config/skills`                            |
| `antigravity-windows` | `.agents/skills`                               | `~/.gemini/config/skills`                            |
| `claude`              | `.claude/skills`                               | `~/.claude/skills`                                   |
| `claw`                | `.openclaw/skills`                             | `~/.openclaw/skills`                                 |
| `cline`               | `.cline/skills`                                | `~/.cline/skills`                                    |
| `codebuddy`           | `.codebuddy/skills`                            | `~/.codebuddy/skills`                                |
| `codex`               | `.codex/skills`                                | `$CODEX_HOME/skills` or `~/.codex/skills`            |
| `copilot`             | `.github/skills` or existing `.copilot/skills` | `~/.copilot/skills`                                  |
| `cursor`              | `.cursor/skills`                               | `~/.cursor/skills`                                   |
| `devin`               | `.devin/skills`                                | `~/.config/devin/skills`                             |
| `droid`               | `.factory/skills`                              | `~/.factory/skills`                                  |
| `dsh`                 | `.dsh/skills`                                  | `$DSH_HOME/skills` or `~/.dsh/skills`                |
| `gemini`              | `.gemini/skills`                               | `~/.gemini/skills`                                   |
| `hermes`              | `.hermes/skills`                               | `~/.hermes/skills`                                   |
| `junie`               | `.junie/skills`                                | `~/.junie/skills`                                    |
| `kilo`                | `.config/kilo/skills`                          | `~/.config/kilo/skills`                              |
| `kimi`                | `.kimi-code/skills`                            | `$KIMI_CODE_HOME/skills` or `~/.kimi-code/skills`    |
| `kiro`                | `.kiro/skills`                                 | `~/.kiro/skills`                                     |
| `opencode`            | `.opencode/skills`                             | `$XDG_CONFIG_HOME/opencode/skills` or `~/.config/opencode/skills` |
| `openclaw`            | `skills`                                       | `$OPENCLAW_STATE_DIR/skills` or `~/.openclaw/skills` |
| `pi`                  | `.pi/agent/skills`                             | `~/.pi/agent/skills`                                 |
| `roo`                 | `.roo/skills`                                  | `~/.roo/skills`                                      |
| `trae`                | `.trae/skills`                                 | `~/.trae/skills`                                     |
| `trae-cn`             | `.trae-cn/skills`                              | `~/.trae-cn/skills`                                  |
| `vscode`              | `.github/skills`                               | `~/.copilot/skills`                                  |
| `windows`             | `.claude/skills`                               | `~/.claude/skills`                                   |
| `windsurf`            | `.windsurf/skills`                             | `~/.codeium/windsurf/skills`                         |

The `all` value is accepted by `add`, `install`, and `update`. For bulk operations, these commands apply the override to
every selected skill:

```bash
repertoire install --target all
repertoire update --target all
```

The expanded concrete target names (not `all`) are saved in the manifest and lock, keeping installation state explicit.

## Catalog commit signatures

A catalog registration can name the public keys allowed to sign that catalog.
The key files sit next to the manifest that registers the catalog, and each
fingerprint has to match its armored file. Repertoire checks the commit in a
temporary keyring created for that check. Your GnuPG home is left untouched,
and no keyserver is contacted.

The check runs for remote catalogs, local paths, and `--override` or
`REPERTOIRE_OVERRIDES` checkouts. A registration with no trust block is
unchanged and does not invoke GnuPG. A failed check stops materialize and
names the catalog, the skill, and the commit, and says the commit signature
failed. `add`, `install`, `update`, and `bootstrap` share that step, so they
stop before writing the lock.

## Skill digest signatures

A trusted catalog skill also carries `REPERTOIRE.digest.asc` beside `SKILL.md`.
That file is a detached ASCII signature over the skill's content digest: the
exact hex text Repertoire hashes from paths, normalized modes, symlink targets,
and file bytes. The signature file itself is left out of the hash.

Verification imports only the public keys named in the catalog's trust block
into a temporary keyring, after each file's fingerprint matches the
registration. Your GnuPG home is left untouched, and no keyserver is contacted.
Either declared key may sign. The same file works for a skill in a loose
catalog. A local path or an override does not skip the check when the
registration lists trusted keys.

Verification fails when `gpg` is missing, the signature file is missing or not
a regular file, the skill bytes change, the fingerprint does not match, or the
signature was made by a key outside the trust block. The error names the
catalog, the skill, and the commit, and says the digest signature failed.
`add`, `install`, `update`, and `bootstrap` check it before they write the
lock. `doctor --fix` checks it too, and resolves the repair at the commit the
lock records, so a damaged managed copy is restored to the locked content
instead of jumping to a newer catalog tip. A failed check refuses the repair
and leaves the files, lock and manifest unchanged. A catalog with no trust
block is not checked.

```mermaid
sequenceDiagram
    participant Cmd as install, update, sync, add or doctor --fix
    participant Cache as Catalog cache
    participant Keys as Temporary keyring
    participant Lock as repertoire.lock.json
    participant Disk as Target copies

    Cmd->>Cache: materialize skill at locked commit when pinned, else current ref
    Cache->>Keys: verify commit signature when trusted
    alt commit signature fails
        Keys-->>Cache: failure
        Cache-->>Cmd: stop before any write
    else passes or no trust block
        Keys-->>Cache: commit fingerprint when trusted
        Cache-->>Cmd: catalog checkout and manifest
        Cmd->>Lock: compare resolved digest with locked digest when pinned
        alt digest differs
            Lock-->>Cmd: stop and name both digests
        else matches or no pin
            Cmd->>Keys: verify REPERTOIRE.digest.asc over the skill digest
            alt digest signature fails
                Keys-->>Cmd: stop before any write
            else passes or no trust block
                Keys-->>Cmd: digest fingerprint when trusted
                Cmd->>Disk: stage beside destination and rename atomically
                Cmd->>Lock: record commit, digest, target digests and fingerprints
            end
        end
    end
```

Every command that installs or repairs a copy passes the same gate: a failed
commit signature, a digest that does not match the pin or a failed digest
signature stops the command before it writes the copy or the lock.

Digest signatures are verified against the canonical digest only, never the
legacy permission-sensitive calculation. A catalog signed by an older release
from a checkout created under a umask other than 022 signed the legacy digest
and must be signed again from a canonical checkout. Signatures made from a
umask 022 checkout stay valid.

On Windows the filesystem does not carry an executable bit, so every regular
file normalizes to `0644`. A skill that ships an executable file therefore has
a different digest on Windows than on Unix, and a lock or signature made on one
platform will not match on the other. Repertoire does not read the executable
bit from the Git index to compensate.

When both checks pass, the lock records the fingerprint that signed the
catalog commit (`commit_fingerprint`) and the fingerprint that signed the
skill digest (`digest_fingerprint`). Those fields sit on the skill entry and
on a project-artifact entry for that skill. A catalog with no trust block
omits them. Older lock files that omit them still load, and the lock schema
stays at 1.

## Privacy

Repertoire does not collect usage telemetry and does not phone home. Catalog
access uses your system Git credentials (SSH agent, credential helper, or
provider CLI). Tokens and passwords never belong in catalog URLs or manifests;
Repertoire rejects credential-bearing URLs. `bootstrap` installs from local
catalogs and the catalog cache without refreshing tracking catalogs, though Git
may clone a missing catalog or fetch once for a pinned commit missing from the
cache. `sync` and `update` refresh tracking catalogs.

## Installation safety

- `SKILL.md` must have valid YAML frontmatter with a matching `name` and a non-empty `description`.
- Optional `stubs.yaml` entries must have valid names, descriptions, instructions, and contained paths resolving to
  regular files.
- Catalog paths must stay inside the repository. Symlinks are allowed only when they resolve inside the skill directory.
- Repertoire hashes paths, normalized modes, symlink targets, and file content.
- Installation is staged beside the destination and then renamed atomically.
- An unmanaged or locally modified destination is preserved. Replacement requires an explicit `--force`.
- Skill scripts are copied as data and are never executed during installation.
- Catalogs may declare always-on project instructions and optional managed artifacts. Repertoire supports whole-file
  copies, marked Markdown sections, and additive JSON-object merges.
- Project instructions install whenever their target is installed in project scope. Bootstrap also installs them into
  the worktree for global-scope skills while keeping the full skill under the user's home directory.
- Interactive `add` prompts before installing optional hooks and integrations; noninteractive commands require
  `--with-hooks`.
- Hook configuration committed to a repository should invoke tools by binary name through `PATH`, never through a
  machine-specific absolute executable path.
- `--no-hooks` removes previously managed optional artifacts while retaining project instructions. Unrelated Markdown,
  JSON entries, and locally modified files
  are preserved or rejected unless
  `--force` is explicit.
