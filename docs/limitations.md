---
title: Limitations
description: What Repertoire does not do, the lock pin and digest edge cases, and where manual repair or another workflow is the better fit.
---

# Limitations

Repertoire installs and tracks `SKILL.md` packages and refuses to overwrite copies it manages. It does not host, run or judge a skill. This page names the product boundaries and the limits found while fixing lock integrity in waves 1 to 3.

## Product limits

| Area | Limit | What to do |
| --- | --- | --- |
| Hosting and registry | There is no hosted registry, search index or package download. A catalog is a Git repository you register. | Register a catalog with `repertoire catalog add` or declare it in `repertoire.yaml`. |
| Running skills | Repertoire copies files and never executes or sandboxes them. A skill is instructions an agent will follow with your credentials. | Review a skill before installing it; see [Targets and security](concepts/targets-security.md). |
| Other agent files | Repertoire manages skill directories, their optional hooks and artifacts, and files a skill ships. It does not manage `CLAUDE.md`, `AGENTS.md` or settings files otherwise. | Keep those files in your own templates, or use a skill's `markdown-section` and hook support. |
| Signatures | Trust blocks are opt-in per catalog and verification needs `gpg`. Without a trust block, a digest detects change but does not name a publisher. | Add a trust block and sign the commit and digest file; see [Skill digest signatures](concepts/targets-security.md#skill-digest-signatures). |
| Skill content | Repertoire validates frontmatter and filesystem shape. It does not judge whether the instructions are safe or useful. | Keep catalogs you trust and review changes before you run `sync` or `update`. |

## Pin and scope limits

| Area | Limit | What to do |
| --- | --- | --- |
| Global scope | Only project-scope skills are pinned by the committed `repertoire.lock.json`. A `scope: global` skill lives in the per-machine global lock, so a fresh machine resolves the catalog's current ref once and records it there. | Put skills every contributor and CI job must pin in project scope. See [Set up a project or team](automation.md). |
| Local catalogs | A local path catalog and a `--override` path resolve their working tree, because there is no Git commit to check out. | Register a Git remote when you need a pinned commit. |
| Removed commit | `bootstrap` and `install` install at the locked commit. If that commit was deleted or rewritten upstream, they fail naming the commit. | Run `repertoire sync` to resolve the current catalog ref, review the lock diff, then commit it. |
| Lock paths | The lock schema stays at version 1 and writes absolute project paths so v1.13.0 can still read it. Repertoire reads relative paths and rebases foreign absolute paths onto the current Git root. | A destination that escapes the checkout or traverses a symlink is refused; `repertoire doctor --reset --yes` rebuilds a lock that cannot be rebased. |
| Global lock loss | Files on disk become unmanaged once the global lock is gone, and `doctor --reset --global` cannot clean paths it never recorded. | Reinstall over them with `repertoire add <skill> --force` or remove them by hand. |

## Digest and repair limits

| Area | Limit | What to do |
| --- | --- | --- |
| Legacy digests | Locks from older releases hashed raw permission bits. Repertoire still accepts that value when comparing an installed copy, and signatures verify only against the canonical digest. | Run `repertoire install` or `update` to write the canonical digest back into the lock. |
| Windows modes | Windows does not store an executable bit, so executable files hash differently there than on Linux or macOS. | Keep executable scripts out of skills that must share a digest across operating systems, or set the mode in the catalog. |
| Dropped target edits | Reinstalling with fewer targets removes unedited copies of the dropped targets. An edited dropped copy stops the command before anything changes unless `--force` is passed, and a directory shared with a kept target is kept. | Review the named path; save the edit, then rerun with `--force` or move the edit into your own catalog. |
| Editor or installer conflict | A managed hook, artifact or command file conflict is detected before writing. A failure partway through a write, such as a read-only directory or full disk, records the files already written in the lock. | Fix the cause and rerun the same command without `--force`; the lock recognises what was written and the retry completes. |
| Leftover target copies | A copy at a target the lock no longer lists is reported by `repertoire doctor` when its digest matches, but `--fix` never deletes it. | Reinstall with that target to record it again, or delete the directory by hand if no agent uses it. |
| `doctor --fix` edits | `doctor --fix` discards hand edits in managed copies without needing `--force`. It verifies signatures and restores the locked commit, and refuses a skill whose signature is invalid without changing files or the lock. | Run plain `repertoire doctor` first and move edits you want to keep into your own catalog. |
| `doctor --reset --global` | The reset lists every project directory it will change. A recorded directory that is gone or cannot be written is reported with its path and skipped. | Recreate or clean that project directory by hand and rerun. |

## Self-update limits

`repertoire --self-update` offers a release only when it is newer than the running version. It cannot downgrade: a binary ahead of the newest compatible release reports that and exits without prompting, and dev or unparseable builds are offered the latest release. To pin an older version, install it by tag with the install script or your package manager.
