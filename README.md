<div align="center">
  <img src="docs/images/repertoire500.png" alt="Repertoire logo" width="200">
  <h1>Repertoire</h1>
  <p><strong>The lockfile for agent skills.</strong></p>
  <p>Repertoire installs one <a href="docs/concepts/catalogs.md">skill</a> into every coding agent you use and pins each copy with a committed <a href="docs/concepts/lockfile.md">lockfile</a>.</p>
  <p>
    <a href="https://github.com/phillarmonic/repertoire-ai/releases/latest"><img src="https://img.shields.io/github/v/release/phillarmonic/repertoire-ai?label=release&amp;color=blue" alt="Latest release"></a>
    <a href=".github/workflows/test.yml"><img src="https://github.com/phillarmonic/repertoire-ai/actions/workflows/test.yml/badge.svg" alt="Test Suite"></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-green" alt="MIT License"></a>
  </p>
</div>

Every coding agent keeps skills in a different directory: Claude Code reads
`.claude/skills`, Codex reads `.codex/skills`, Cursor reads `.cursor/skills`,
and the rest of the [30 targets](docs/concepts/targets-security.md) each have
their own path. Copying one `SKILL.md` folder by hand works once, then drifts
across the second agent, the second laptop, and the CI job.

Here is a captured run of [`scripts/readme-demo.sh`](scripts/readme-demo.sh),
which uses a local Git catalog and an isolated `HOME`:

```sh
$ repertoire add "$catalog" --name demo --target all
registered demo
added demo-brief from demo (all (30))

$ echo "my local note" >> ~/.claude/skills/demo-brief/SKILL.md
$ repertoire update demo-brief
error: install "demo-brief" to claude: target is unmanaged or locally modified; use --force to replace it
$ echo $?
1
```

One edited copy stops `update` with exit code 1 and names the target; the other
copies stay intact. `repertoire show` reports one integrity status per target,
and [The skill lockfile](docs/concepts/lockfile.md) explains what the digest
covers.

## Why Repertoire

- **One command installs into 30 agent directories.** The target registry lives
  in [`internal/install/targets.go`](internal/install/targets.go), and
  [`internal/cli/list_output_test.go`](internal/cli/list_output_test.go) pins
  how `--target all` is summarized.
- **The lock records a digest for every copy and refuses an edited one.**
  Installation plans in [`internal/install/plan.go`](internal/install/plan.go)
  stop with `target is unmanaged or locally modified; use --force`, and
  [`internal/cli/skills_e2e_test.go`](internal/cli/skills_e2e_test.go) covers
  the refusal.
- **A committed manifest and lock reproduce the same skills on a new machine
  or in CI.** `bootstrap` resolves project-scope skills at the locked commit in
  [`internal/install/resolve_locked.go`](internal/install/resolve_locked.go),
  tested by
  [`internal/cli/bootstrap_e2e_test.go`](internal/cli/bootstrap_e2e_test.go)
  and documented in [Set up a project or team](docs/automation.md).
- **Private catalogs use your Git credentials, with no tokens stored and no
  telemetry.** Catalog transport lives in
  [`internal/catalog/catalog.go`](internal/catalog/catalog.go);
  [Private and company catalogs](docs/private-repositories.md) and
  [Limitations](docs/limitations.md) spell out the boundaries.
- **Signed skills are verified locally before the lock is written.** Trust
  blocks and digest signatures live in
  [`internal/catalog/trust.go`](internal/catalog/trust.go) and
  [`internal/install/signature.go`](internal/install/signature.go), with
  end-to-end coverage in
  [`internal/cli/trust_e2e_test.go`](internal/cli/trust_e2e_test.go).
- **A coding agent can install Repertoire's own skill and then drive the CLI.**
  [Let your agent drive Repertoire](docs/agent-skill.md) describes the built-in
  `repertoire` skill and its guardrails.

## Before and after

Copying by hand means repeating the same directory in every agent root, and
nothing tells you when one copy changes:

```sh
cp -R skills/zensical ~/.claude/skills/
cp -R skills/zensical ~/.codex/skills/
cp -R skills/zensical ~/.cursor/skills/
```

With Repertoire, one command writes every copy and records the lock. For a
project that a team and CI share:

```sh
repertoire --project add zensical --target all
git add repertoire.yaml repertoire.lock.json
```

A teammate or CI job then runs `repertoire bootstrap` to install the locked
commits. [Repertoire vs copy-paste](docs/vs-copy-paste.md) has the full
comparison, including when copying is the better answer.

## Quick start

```sh
repertoire list --available
repertoire add zensical --target all
repertoire show zensical
```

To pin skills in a repository for your team and CI, run these from the Git
worktree root:

```sh
repertoire --project add zensical --target all
git add repertoire.yaml repertoire.lock.json
repertoire bootstrap
```

Edit one installed copy and `repertoire update` stops with exit code 1, naming
the target. Pass `--force` only when you mean to discard the edit.
[Get started](docs/get-started.md) walks through the same commands with a
scratch home and checks the numbers.

Point a coding agent at the published setup guide,
[llms.txt](https://phillarmonic.github.io/repertoire-ai/llms.txt), with this
prompt:

```text
Read https://phillarmonic.github.io/repertoire-ai/llms.txt and set up Repertoire for this project.
```

## Targets

`--target all` expands to 30 agent targets. Name one with `--target <name>`,
repeat `--target` for a subset, or omit it to detect installed clients. The
manifest accepts concrete target names, never `all`.

| Target | Project root | Global root |
| --- | --- | --- |
| `agents` | `.agents/skills` | `~/.agents/skills` |
| `aider` | `.aider` | `~/.aider` |
| `amp` | `.agents/skills` | `~/.config/agents/skills` |
| `antigravity` | `.agents/skills` | `~/.gemini/config/skills` |
| `antigravity-windows` | `.agents/skills` | `~/.gemini/config/skills` |
| `claude` | `.claude/skills` | `~/.claude/skills` |
| `claw` | `.openclaw/skills` | `~/.openclaw/skills` |
| `cline` | `.cline/skills` | `~/.cline/skills` |
| `codebuddy` | `.codebuddy/skills` | `~/.codebuddy/skills` |
| `codex` | `.codex/skills` | `$CODEX_HOME/skills` or `~/.codex/skills` |
| `copilot` | `.github/skills` or existing `.copilot/skills` | `~/.copilot/skills` |
| `cursor` | `.cursor/skills` | `~/.cursor/skills` |
| `devin` | `.devin/skills` | `~/.config/devin/skills` |
| `droid` | `.factory/skills` | `~/.factory/skills` |
| `dsh` | `.dsh/skills` | `$DSH_HOME/skills` or `~/.dsh/skills` |
| `gemini` | `.gemini/skills` | `~/.gemini/skills` |
| `hermes` | `.hermes/skills` | `~/.hermes/skills` |
| `junie` | `.junie/skills` | `~/.junie/skills` |
| `kilo` | `.config/kilo/skills` | `~/.config/kilo/skills` |
| `kimi` | `.kimi-code/skills` | `$KIMI_CODE_HOME/skills` or `~/.kimi-code/skills` |
| `kiro` | `.kiro/skills` | `~/.kiro/skills` |
| `opencode` | `.opencode/skills` | `$XDG_CONFIG_HOME/opencode/skills` or `~/.config/opencode/skills` |
| `openclaw` | `skills` | `$OPENCLAW_STATE_DIR/skills` or `~/.openclaw/skills` |
| `pi` | `.pi/agent/skills` | `~/.pi/agent/skills` |
| `roo` | `.roo/skills` | `~/.roo/skills` |
| `trae` | `.trae/skills` | `~/.trae/skills` |
| `trae-cn` | `.trae-cn/skills` | `~/.trae-cn/skills` |
| `vscode` | `.github/skills` | `~/.copilot/skills` |
| `windows` | `.claude/skills` | `~/.claude/skills` |
| `windsurf` | `.windsurf/skills` | `~/.codeium/windsurf/skills` |

## What it does not do

- It does not host skills or act as a registry. A catalog is a Git repository
  you control.
- It does not run or sandbox a skill. A skill is instructions an agent follows
  with your credentials, so review it first.
- It does not manage `CLAUDE.md`, `AGENTS.md`, or settings files, except files
  a skill itself ships.
- It does not preserve hand edits through `update`, `remove`, or `doctor --fix`;
  save the edit in a catalog before replacing the copy.
- Signatures are opt-in per catalog and verification needs `gpg`. Without a
  trust block, a digest detects change but does not establish who published it.
- It stores no tokens and sends no telemetry; Git supplies catalog credentials.

## Signed skills

A catalog can require signed commits, and a trusted skill ships
`REPERTOIRE.digest.asc`, a detached signature over its content digest.
Verification runs locally in a temporary keyring, imports only the keys named
in the catalog's trust block, and never contacts a keyserver. A failed check
stops `add`, `install`, `update`, and `bootstrap` before the lock is written.
[Targets and security](docs/concepts/targets-security.md) documents the trust
block format.

## Install

Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/phillarmonic/repertoire-ai/master/install.sh | bash
```

Windows: download `repertoire-setup-<version>.exe` from the
[latest release](https://github.com/phillarmonic/repertoire-ai/releases/latest),
or run the installer in PowerShell:

```powershell
irm https://raw.githubusercontent.com/phillarmonic/repertoire-ai/master/install.ps1 | iex
```

With Go 1.27 or newer:

```sh
go install github.com/phillarmonic/repertoire-ai/cmd/repertoire@latest
```

Pass a tag to the script to pin a release, for example
`bash -s -- v1.13.0`. [Get started](docs/get-started.md) covers platforms and
verification.

## Documentation

Full documentation lives at
[phillarmonic.github.io/repertoire-ai](https://phillarmonic.github.io/repertoire-ai/).

- [Get started](docs/get-started.md): install, make a first lockfile, and check
  the numbers.
- [FAQ](docs/faq.md) and [Limitations](docs/limitations.md): edited copies,
  fresh clones, project pins, and what Repertoire does not do.
- [The skill lockfile](docs/concepts/lockfile.md): what the lock records, what
  the digest covers, and why `update` refuses an edited copy.
- [Repertoire vs copy-paste](docs/vs-copy-paste.md): the comparison, and when
  copying is the right answer.
- [Set up a project or team](docs/automation.md): commit the manifest and lock,
  then bootstrap on a new machine or in CI.
- [Private and company catalogs](docs/private-repositories.md): publish skills
  from a private Git repository, with loose catalogs and overrides.
- [Let your agent drive Repertoire](docs/agent-skill.md): the built-in
  `repertoire` skill, plus the prompt for
  [llms.txt](https://phillarmonic.github.io/repertoire-ai/llms.txt).
- [Targets and security](docs/concepts/targets-security.md),
  [Manifests and state](docs/concepts/manifests.md), and
  [Catalogs](docs/concepts/catalogs.md).
- [Command reference](docs/commands.md), [Glossary](docs/glossary.md), and
  [Troubleshooting](docs/troubleshooting.md).
- [Changelog](docs/changelog.md) and [Contributing](docs/contributing.md).

## Contributing

[Contributing](docs/contributing.md) covers setup and the `xdrun ci` gate. Run
`xdrun ci` and `uv run zensical build --clean --strict` before opening a pull
request.

## Licence

MIT. See [LICENSE](LICENSE).

By Phillarmonic Software. If Repertoire keeps one skill in step across your
agents, a star helps other developers find it.
