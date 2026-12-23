---
title: FAQ
description: Answers to common questions about Repertoire installs, edited copies, fresh clones, project lockfiles, private catalogs, supported agents and self-update.
---

# FAQ

## Can a coding agent set up Repertoire from one URL?

Yes. [llms.txt](https://phillarmonic.github.io/repertoire-ai/llms.txt) is a self-contained guide to install Repertoire and set up a project. Give an agent the prompt: "Read https://phillarmonic.github.io/repertoire-ai/llms.txt and set up Repertoire for this project."

## How is Repertoire different from copying SKILL.md folders?

Copying works for one agent on one machine. Repertoire records what it installed, where it came from, and a digest per target copy, then refuses to overwrite a copy you edited. [Repertoire vs copy-paste](vs-copy-paste.md) has the comparison, including when copying is the better answer.

## Does Repertoire overwrite a skill I edited?

No. `update`, `remove` and a reinstall compare the copy on disk with its recorded digest and stop with `target is unmanaged or locally modified; use --force` when they differ. Run `repertoire show <skill>` to see which target is `modified`. Pass `--force` only when you mean to discard the edit, or move the change into a catalog you control.

## Where does Repertoire install skills?

`repertoire show <skill>` prints one path per target. By default skills install under your home directory in each agent's own directory, such as `~/.claude/skills` and `~/.codex/skills`. With `--project` they install inside the Git worktree, for example `.claude/skills` and `.codex/skills`. The full table is in [Targets and security](concepts/targets-security.md).

## How do I get the same skills on a new machine or in CI?

Commit `repertoire.yaml` and `repertoire.lock.json`, then run `repertoire bootstrap` in the clone or CI job. `bootstrap` and `install` reproduce the committed lock: project-scope skills install at the catalog commit the lock records, even after the catalog branch moves. `sync`, `update` and `add` are the commands that accept newer commits and move the lock. See [Set up a project or team](automation.md).

## Why does a fresh clone fail with "no supported agent clients detected"?

`--target` was omitted and Repertoire found no known agent configuration or CLI on that machine. Name the agents you want, list `targets` in each `repertoire.yaml` skill, or install with `--target all`. The error names both usable forms: `use --target <name> or --target all`.

## Why does a manifest written by `--project add` install nothing on a fresh clone?

Older releases read only the `skills` section and replaced a manifest that declared only `requirements`. Since v1.12.1, `bootstrap` and `sync` install both sections and restore a missing manifest copy. Upgrade, then run `repertoire bootstrap`.

## Which coding agents does Repertoire support?

It installs into 30 target directories, including Claude Code, Codex, Cursor, GitHub Copilot, Gemini CLI, Windsurf, OpenCode, Devin and the shared `.agents/skills` layout. `--target all` expands to every one. [Targets and security](concepts/targets-security.md) lists each project and global path.

## Can I use a private Git repository as a catalog?

Yes. Repertoire runs your system `git` with prompts disabled, so SSH agents and credential helpers work as they do for `git clone`. It never stores tokens or passwords. If a clone fails with `could not read Username`, check that `git ls-remote <source>` succeeds first. See [Private and company catalogs](private-repositories.md).

## A clone at another path fails with "destination escapes the project root". What now?

This release reads the absolute locations recorded in a lock relative to the current Git root and rebases them onto the clone, for `bootstrap`, `install --project`, `update`, `remove` and `doctor`. A crafted path that escapes the checkout or traverses a symlink is still refused. If a lock cannot be rebased, `repertoire doctor --reset --yes` rebuilds the project lock and reinstalls from `repertoire.yaml`.

## Does Repertoire store tokens or send telemetry?

No. Repertoire has no credential store and no telemetry client: Git supplies catalog credentials, and the code has no `Authorization` or telemetry path. You can check with the `grep` command in [Get started](get-started.md#check-the-numbers).

## Why did `doctor --fix` replace my edits?

`doctor --fix` repairs managed copies without `--force`, so it discards hand edits. Plain `repertoire doctor` is read-only. Save edits you want to keep or move them into your own catalog before running `--fix`. `--fix` verifies trust signatures and restores the locked commit; a skill with an invalid signature is refused and its files and lock stay unchanged.

## How do I update Repertoire itself?

Run `repertoire --self-update`. It checks the latest compatible release, offers it only when it is newer than the running version, verifies the checksum and replaces the executable after you confirm. It never offers a downgrade. If you installed with the script or a package manager, reinstall with that method to pin a different version.

## Does Repertoire run or sandbox a skill?

No. It copies files and never executes skill scripts or instructions. A skill is text an agent will follow with your credentials, so review a skill before installing it. A digest detects change; only an opt-in signature starts to establish who published the commit or digest.
