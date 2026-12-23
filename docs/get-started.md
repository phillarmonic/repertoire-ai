---
title: Get started
description: Install Repertoire on Linux, macOS, Windows or with Go, make a first lockfile in five minutes, and check the numbers on the home page.
---

# Get started

This walkthrough installs Repertoire, installs one skill into every supported agent, checks the lockfile and proves that an edited copy is refused. Every command works in a Git worktree, and nothing touches a catalog you do not register.

## Install

Repertoire ships as a single self-contained binary. Choose the method that fits your platform.

=== "Linux and macOS"

    Install the latest prebuilt binary:

    ```bash
    curl -fsSL https://raw.githubusercontent.com/phillarmonic/repertoire-ai/master/install.sh | bash
    ```

    Set `INSTALL_DIR` to change the target directory (default `~/.local/bin`), or pass a tag to pin the version:

    ```bash
    curl -fsSL https://raw.githubusercontent.com/phillarmonic/repertoire-ai/master/install.sh | bash -s -- v1.13.0
    ```

=== "Windows"

    Install for the current user, no administrator rights required.

    **Installer (recommended)**

    Download `repertoire-setup-<version>.exe` from the [latest release](https://github.com/phillarmonic/repertoire-ai/releases/latest) and run it. The setup installs `repertoire.exe` under `%LOCALAPPDATA%\Programs\Repertoire`, automatically selects the build for your architecture (x64 or ARM64), and adds it to your user `PATH`. Open a new terminal afterwards so the `repertoire` command resolves.

    **PowerShell script**

    Prefer the command line? Run the installer script in PowerShell:

    ```powershell
    irm https://raw.githubusercontent.com/phillarmonic/repertoire-ai/master/install.ps1 | iex
    ```

    It downloads the binary for your architecture, verifies its SHA-256 checksum, installs it to the same per-user location, and updates your `PATH`. Pin a specific version by setting an environment variable first:

    ```powershell
    $env:REPERTOIRE_VERSION = "v1.13.0"; irm https://raw.githubusercontent.com/phillarmonic/repertoire-ai/master/install.ps1 | iex
    ```

=== "Go"

    Build and install from source with Go 1.27 or newer:

    ```bash
    go install github.com/phillarmonic/repertoire-ai/cmd/repertoire@latest
    ```

Check the version that resolved:

```bash
repertoire --version
```

`repertoire --self-update` checks for a newer release and replaces the running binary after you confirm. It offers only a version newer than the one you run.

## First five minutes

To try the walkthrough without touching your real agent directories, use a scratch home first:

```bash
scratch="$(mktemp -d)"
mkdir -p "$scratch/home"
export HOME="$scratch/home"
unset XDG_CONFIG_HOME XDG_CACHE_HOME CODEX_HOME DSH_HOME KIMI_CODE_HOME OPENCLAW_STATE_DIR APPDATA LOCALAPPDATA USERPROFILE
```

If you have used a Linux package manager, the model is familiar: a catalog is a repository, `add` installs a package, and `repertoire.yaml` is the manifest you commit so others get the same set. Underlined terms link to the [glossary](glossary.md); hover one for a short definition.

See what the built-in `phillarmonic` catalog offers:

```bash
repertoire list --available
```

Install `zensical` into every supported agent:

```bash
repertoire add zensical --target all
```

Drop `--target all` to install only into agents Repertoire detects on your machine, or name agents explicitly with `--target codex --target claude`. On a machine with no agent installed nothing is detected, so the first install names `--target all`.

Show where the copy came from and whether it is intact:

```bash
repertoire show zensical
```

`show` prints the catalog, resolved commit, digest and one row per target. Now edit one installed copy and ask Repertoire to update:

```bash
echo "my local note" >> ~/.claude/skills/zensical/SKILL.md
repertoire update
```

`update` stops, names the `claude` target and exits 1. Replace the edit deliberately with `--force` when you mean to discard it:

```bash
repertoire update --force
```

To install from a repository you have not registered yet, pass the path or URL:

```bash
repertoire add /path/to/agent-skills --target all
```

That registers a catalog named after the directory and installs every skill it offers. Pass `--name` and `--skill` (or a `/<skill>` tail) to choose the catalog name and a subset.

## Put the lock in a project

A global install writes a lock under your home directory, which is right for one machine. A team commits the pair instead:

```bash
git init -q example
cd example
repertoire --project add zensical --target all
```

That writes `repertoire.yaml` and `repertoire.lock.json` inside the worktree. Commit both. A teammate clones the repository and runs:

```bash
repertoire bootstrap
```

`bootstrap` installs each project-scope skill at the catalog commit recorded in the lock, so a moved catalog branch does not change what a fresh checkout gets. `sync` and `update` are the commands that accept newer commits and move the lock. See [Set up a project or team](automation.md) and [The skill lockfile](concepts/lockfile.md) for the full rules.

## Check the numbers

The home page states three numbers. Run these from the repository checkout after the commands above.

```bash
grep -c '^| `' docs/concepts/targets-security.md
```

It prints `30`, the number of agent target directories that `--target all` expands to. The same count is visible per installed skill:

```bash
repertoire show zensical --format json | grep -o '"status":' | wc -l
```

It prints one status line per target after the `--target all` install in the first five minutes.

```bash
ls repertoire.yaml repertoire.lock.json | wc -l
```

It prints `2`, the manifest and the lock a project commits.

```bash
grep -rniE 'authorization|telemetry' internal --include='*.go' | wc -l
```

It prints `0`: Repertoire stores no credentials of its own and sends no telemetry. Git supplies catalog credentials through your normal agent or credential helper.

## Clean up

If you tried the walkthrough in a scratch home, remove it and the example project:

```bash
rm -rf "$scratch"
```

## Next steps

- [Set up a project or team](automation.md): commit a manifest and lock for every contributor and CI job.
- [The skill lockfile](concepts/lockfile.md): every field, what the digest covers, and what update refuses.
- [FAQ](faq.md) and [Limitations](limitations.md): short answers and the cases Repertoire does not cover.
- [Command reference](commands.md): every command, flag and edge case.
