---
description: "The lockfile for agent skills: Repertoire installs one SKILL.md into every coding agent your team uses and pins each copy with a committed lockfile."
---

# The lockfile for agent skills

For teams whose coding agents each need the same skills, Repertoire is the package manager for agent skills: it installs one `SKILL.md` into every agent you use and pins each copy with a committed lockfile.

```text
$ repertoire add zensical --target all
added zensical from phillarmonic (all (30))

$ echo "my local note" >> ~/.claude/skills/zensical/SKILL.md
$ repertoire update
error: install "zensical" to claude: target is unmanaged or locally modified; use --force to replace it
$ echo $?
1
```

One edited copy stops `update` with exit code 1. The other copies stay intact, and a CI job fails instead of shipping somebody's local edit. [The skill lockfile](concepts/lockfile.md) explains what is recorded and exactly what the digest covers.

## Install

On Linux or macOS, install release v1.13.0 with one command:

```bash
curl -fsSL https://raw.githubusercontent.com/phillarmonic/repertoire-ai/master/install.sh | bash -s -- v1.13.0
```

Windows, building from source and verifying with `repertoire --version` are in [Get started](get-started.md#install).

## Three numbers

| Number | What it counts | Check it |
| --- | --- | --- |
| **30** | agent target directories that `--target all` expands to | `repertoire show <skill> --format json` lists one entry per target; the command in [Get started](get-started.md#check-the-numbers) counts them |
| **2** | files a project commits to reproduce its skills: `repertoire.yaml` and `repertoire.lock.json` | `repertoire --project add <skill>` writes both; check with `ls repertoire.yaml repertoire.lock.json` |
| **0** | credential or telemetry code in Repertoire; Git supplies the credentials and there is nothing to send home | the `grep` in [Get started](get-started.md#check-the-numbers) finds no match under `internal/` |

## What it replaces

Copying `SKILL.md` folders by hand, or keeping a shared skills repository and copying its folders into each agent again. [Repertoire vs copy-paste](vs-copy-paste.md) has the full comparison, including when copying is the better answer.

A *skill* is a folder with a `SKILL.md` file that teaches an AI coding agent how to do something. Codex, Claude Code, Cursor, Gemini CLI, GitHub Copilot and the rest read the same format and look for it in different directories. Repertoire treats that as a packaging problem: a catalog is a Git source, `add` installs a skill, and the manifest and lock are the pair you commit so a teammate or CI job gets the same set.

## What it does not do

- It does not host skills. A catalog is a Git repository you control.
- It does not run or sandbox a skill. A skill is instructions, and the agent acts on them.
- It does not manage `CLAUDE.md`, `AGENTS.md` or settings files, except files a skill itself ships.
- Signatures are opt-in per catalog. Without a [trust block](concepts/targets-security.md), a digest still detects change; it does not establish who published it.

[Limitations](limitations.md) lists the specific cases, including the project-scope pin and the repair rules from the recent lock work.

## More

- [Get started](get-started.md): install, make a first lockfile, and check the numbers.
- [FAQ](faq.md): edited copies, fresh clones, private catalogs, supported agents and self-update.
- [Limitations](limitations.md): what Repertoire does not do and the edge cases in the lock.
- [The skill lockfile](concepts/lockfile.md): what `repertoire.lock.json` records and what `update` refuses.
- [Repertoire vs copy-paste](vs-copy-paste.md): the comparison, and when copying is the right answer.
- [Set up a project or team](automation.md): commit a manifest and lock so every contributor and CI job gets the same skills.
- [Private and company catalogs](private-repositories.md): publish your own skills from a private Git repository.
- [Let your agent drive Repertoire](agent-skill.md): install the built-in `repertoire` skill and delegate the commands to your agent.
- [llms.txt](https://phillarmonic.github.io/repertoire-ai/llms.txt): a self-contained setup guide for coding agents; prompt one with "Read https://phillarmonic.github.io/repertoire-ai/llms.txt and set up Repertoire for this project."
- [Command reference](commands.md), [Glossary](glossary.md) and [Troubleshooting](troubleshooting.md).
- [GitHub](https://github.com/phillarmonic/repertoire-ai), [Changelog](changelog.md) and the [MIT licence](https://github.com/phillarmonic/repertoire-ai/blob/master/LICENSE).
