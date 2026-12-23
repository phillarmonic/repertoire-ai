---
title: Troubleshooting
description: What Repertoire's common error messages mean and the command that fixes each one.
---

# Troubleshooting

Each section is named after the message or symptom you see, followed by what it
means and what to do.

## Start with `repertoire doctor`

If you are not sure what is wrong, run:

```bash
repertoire doctor
```

It audits both the current project and your global installation and prints
each problem with a suggested remedy. `repertoire doctor --fix` applies those
remedies, and overwrites any managed copy you edited by hand, so save edits you
want to keep first. See [`doctor`](commands.md#doctor-diagnose-and-repair) for the
escalation path from there.

## `no supported agent clients detected; use --target <name> or --target all`

**What it means.** You ran `add` without `--target`, and Repertoire could not
find any agent on this machine (no known configuration directory, no known CLI
on `PATH`).

**What to do.** Name the agents you want:

```bash
repertoire add <skill> --target codex --target claude
repertoire add <skill> --target agents    # the portable .agents/skills layout
repertoire add <skill> --target all       # every supported agent
```

The full list of target names is in [Targets and security](concepts/targets-security.md).

## `skill "<name>" is defined in multiple catalogs`

**What it means.** Two or more catalogs you have registered define the same
short name, and the built-in `phillarmonic` catalog does not (if it did,
Repertoire would pick that definition). The error lists every match with its
source-qualified ID.

**What to do.** Say which one you mean, either with the catalog name or the
source-qualified ID from the list:

```bash
repertoire add code-reviewer --catalog company
repertoire add github.com/company/agent-skills/code-reviewer
```

## `repertoire.yaml already declares skills; use --force to rewrite the skills section`

**What it means.** `repertoire init` found an existing `skills` section and
will not replace it by default.

**What to do.** Edit the file by hand, or pass `--force` to replace `skills`
with the built-in starter list. `catalogs` and `requirements` stay in place.
`init` does not install anything; run `repertoire bootstrap` after you are
happy with the file.

## `<file> requires Repertoire <version> or newer`

**What it means.** The manifest was written for a newer Repertoire release than
the binary you are running, so it refuses to read the file and risk writing a
shape it does not understand.

**What to do.** Upgrade Repertoire:

```bash
repertoire self-update
```

If you installed from a script or package manager, reinstall with that method
instead, then retry the command.

## `catalog registration "<name>" source must not start with a dash`

**What it means.** A catalog `source` or `ref` in `repertoire.yaml` begins with
`-`. Git would read such a value as an option instead of a repository or ref,
so Repertoire refuses the manifest before running Git.

**What to do.** Correct the `source` or `ref` in the catalog registration. Use a
normal URL, SSH address, or local path, and a branch, tag, or commit name that
does not begin with `-`.

## `catalog "<name>" is already registered from <source>; pass --name`

**What it means.** One-shot `add` derived a catalog name (from the repo
basename, or from `--name`) that already points at a different source.

**What to do.** Pass `--name` with an unused catalog name, or `add` the skills
from the catalog that is already registered.

## `skill "<name>" was not found`

**What it means.** No configured catalog offers a skill with that name.

**What to do.** Check the spelling against `repertoire list --available`. If
the skill lives in a catalog you have not registered yet, use
`repertoire add <source>` (a Git URL, `owner/repo`, or local path) to
register it and install in one step, or `repertoire catalog add <source>
--name <name>` if you only want the catalog. If the catalog was recently
updated, run `repertoire catalog update` to refresh the cache.

## `catalog "<name>" pinned commit <commit> is not available`

**What it means.** The lock records the catalog commit a skill came from, and
Repertoire tried to check out exactly that commit. It was not in the catalog
cache, and fetching once from the catalog source did not bring it back. The
commit was removed or rewritten upstream, or the catalog source could not be
reached.

**What to do.** Check that the catalog source is reachable, then refresh the
catalogs and reinstall what the project declares:

```bash
repertoire sync
```

If the commit was removed upstream, `sync` resolves the manifest's current
catalog ref and records the new commit in `repertoire.lock.json`. Review that
change before committing the lock.

## `relocate lock entry "<name>": ...; run "repertoire doctor --reset --yes" to rebuild the lock`

**What it means.** The project lock records an install location or artifact
destination that cannot be mapped inside the current checkout. It escapes the
project root, traverses a symlink, or does not match any target install path,
so the checkout that wrote it cannot be derived. Repertoire refuses the lock
before writing or deleting anything.

**What to do.** If the lock is committed and came from another clone, check
that the entry names a supported target and a real install path. Otherwise
rebuild the project's lock and reinstall what `repertoire.yaml` declares:

```bash
repertoire doctor --reset --yes
```

The reset discards project lock entries that cannot be rebased and reinstalls
inside the current checkout; it does not touch paths outside the project root.

## `target is unmanaged or locally modified; use --force`

**What it means.** The destination already has content Repertoire does not
own, or a managed copy that you edited since it was installed. Repertoire
refuses to overwrite it.

**What to do.** Look at the directory named in the error. If the content is
yours and you want to keep it, leave it and skip that target or copy your
edits into a skill in your own catalog. If you are happy to discard it, rerun
with `--force`.

## `JSON destination contains conflicting unmanaged entries; use --force`

**What it means.** A `json-merge` hook or integration would add a key to an
existing JSON file where an unmanaged entry already holds a different value.
The same check covers a `markdown-section` whose managed section was edited by
hand, a copied artifact in a modified or unmanaged file, and a command file
that Repertoire did not write.

**What to do.** Reconcile the file named in the error, then rerun the same
command without `--force`. Repertoire checks these conflicts before copying
anything, so the failed run leaves the skill directories, managed files and
`repertoire.lock.json` unchanged. Pass `--force` only when you want to
overwrite the conflicting content.

## A failed install left the lockfile with a partial entry

**What it means.** The install passed its conflict checks and then failed while
writing, for example because a destination directory was read-only. Repertoire
records every file it managed to write in `repertoire.lock.json` before
returning the original error, so nothing it wrote is left unowned.

**What to do.** Fix the underlying problem (permissions, disk space, a vanished
catalog cache) and rerun the same command without `--force`. The lock already
recognises the files that were written, so the retry completes the install
instead of refusing them as unmanaged.

## `target is locally modified; use --force` (on remove)

Same cause as above, on `remove`. Review the copy, then rerun with `--force`
to delete it anyway.

## `target is locally modified at <path>; use --force` (when dropping a target)

**What it means.** You reinstalled a skill with fewer targets (for example
`--target codex` after installing to `claude` and `codex`), and the copy for
the dropped target has edits since Repertoire installed it. Repertoire refuses
to delete an edited copy unless you force it, and checks this before writing
anything, so the failed run leaves the kept targets and the lock unchanged.

**What to do.** Look at the directory named in the error. Move your edits
somewhere safe if you want them, or rerun the same command with `--force` to
remove the dropped copy. A directory shared with a kept target is never
removed.

## `leftover-target-copy` from `repertoire doctor`

**What it means.** A copy of an installed skill sits at a target the lock does
not list, and its content still matches the locked digest. An older release
left the directory behind when the target was dropped. Doctor reports it and
does not delete it.

**What to do.** Reinstall with that target to record it in the lock and keep
the copy, or delete the directory by hand if no agent uses it. `doctor --fix`
will leave it in place.

## I edited an installed skill and now `update` refuses to touch it

**What it means.** This is by design. Every managed copy is tracked by content
digest, so Repertoire can tell the copy differs from what it installed and will
not replace your work silently.

**What to do.** Run `repertoire show <skill>` to see which targets are
`modified` versus still `intact`. Then pick one:

- Move your edits upstream: put the changed skill in a catalog you control
  (see [Private and company catalogs](private-repositories.md)) and install
  from there. This is the durable fix.
- Discard your edits: `repertoire update <skill> --force`.
- Keep the edited copy but stop Repertoire from managing it:
  `repertoire remove <skill> --force` deletes the managed copy, so back it up
  first and put it back afterwards as a plain, unmanaged directory.

A bulk `repertoire update` stops at the first skill it cannot replace, so fix
or force that one before the rest will update.

## Where did my skill get installed?

**What it means.** You are looking for the files on disk.

**What to do.** `repertoire show <skill>` prints each target path and whether
that copy is intact. `repertoire list --wide` shows every target for each
skill. Skills install into home-directory roots by default (for example
`~/.claude/skills`, `~/.codex/skills`, `~/.cursor/skills`); with `--project`
they install into the equivalent directory inside the Git repository (for
example `.claude/skills`). The per-target paths are in
[Targets and security](concepts/targets-security.md).

## A private catalog cannot be cloned or fails with `could not read Username`

**What it means.** Git could not authenticate to the catalog remote.
Repertoire runs Git with prompts disabled, so a missing credential fails
immediately rather than waiting for input.

**What to do.** Test the URL with plain Git:

```bash
git ls-remote <source>
```

Fix your SSH agent or Git credential helper until that succeeds, then run
`repertoire catalog update`. See
[Check Git access](private-repositories.md#check-git-access).

## A skill is missing or broken after an update or a manual deletion

**What to do.** Reinstall it from the locked catalog source:

```bash
repertoire install <skill>
```

or run `repertoire update <skill>` to repair and refresh in one step. For a
whole project, `repertoire bootstrap` repairs every declared skill.

## Managed files are missing, modified, or duplicated across agents

**What it means.** Skills that write shared files (for example a section in
`AGENTS.md` or a hooks configuration) can drift when several agents are
selected or when files are edited by hand.

**What to do.**

```bash
repertoire doctor          # see what is wrong
repertoire doctor --fix    # repair it, discarding hand edits
repertoire doctor --reset --yes   # last resort: reinstall everything for this project
```

## `--project requires a Git worktree`

**What it means.** You passed `--project` outside a Git repository.

**What to do.** Run the command from inside the repository, or drop
`--project` to install globally.

## `no repertoire.yaml and no SKILL.md directories found under <root>`

**What it means.** You registered a catalog source that has no
`repertoire.yaml` catalog section, and Repertoire did not find any valid
`SKILL.md` directories in the bounded search (skills trees, agent skill dirs,
and marketplace layouts such as `plugins/<plugin>/skills/<skill>`).

**What to do.** Point `catalog add` at a repository that contains skills, or
add a `catalog:` section to `repertoire.yaml` that names each skill path.

## `duplicate skill name "<name>" at <path> and <path>`

**What it means.** Two discovered `SKILL.md` directories use the same
frontmatter `name`. Loose catalogs key skills by that name, so the clash is
fatal. Marketplaces that repeat short names across plugins (for example
several `access` skills) hit this until a real catalog manifest maps each
path to a unique key.

**What to do.** Give each skill a unique frontmatter name, or write a
`repertoire.yaml` catalog section that lists the paths under distinct skill
keys.
