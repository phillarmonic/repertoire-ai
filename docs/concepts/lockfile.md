---
description: What Repertoire records in repertoire.lock.json, exactly what the content digest covers, and why an update refuses a copy you edited by hand.
---

# The skill lockfile

Copying a `SKILL.md` folder into an agent directory works once. It does not tell
you what you installed, where it came from, or whether the copy on this machine
is still the copy that was approved. A lockfile is the file that answers those
three questions, and it is the part of Repertoire that a copier does not have.

## What is recorded

`repertoire add` writes one entry per skill into a lock file, next to the
manifest. The entry holds:

| Field | What it is |
| --- | --- |
| `catalog` | The name the catalog was registered under |
| `version` | The skill's own version from `metadata.version` in its `SKILL.md`, omitted when it declares none |
| `source` | The catalog's Git URL or local path |
| `commit` | The catalog commit the skill came from, empty for a loose local directory |
| `digest` | The content digest of the skill as published |
| `target_digests` | One digest per target directory the skill was installed into |
| `targets` | The target names, for example `claude`, `codex` |
| `locations` | The absolute path of every installed copy |
| `origin` | `declared` when the manifest asked for it |

A shortened entry, from a project that installed two targets:

```json
{
  "schema": 1,
  "skills": {
    "demo": {
      "catalog": "catalog",
      "source": "/home/me/skills/catalog",
      "commit": "",
      "digest": "9adc7193d0142804d23edca8240ab16c…",
      "target_digests": {
        "claude": "9adc7193d0142804d23edca8240ab16c…",
        "codex": "9adc7193d0142804d23edca8240ab16c…"
      },
      "targets": ["claude", "codex"],
      "locations": [
        "/home/me/project/.claude/skills/demo",
        "/home/me/project/.codex/skills/demo"
      ],
      "origin": "declared",
      "declared": true
    }
  }
}
```

Paths shortened and hashes truncated for readability. Commit the file. It is the
record of what the team agreed to run.

## The commit is a pin

For a Git catalog, the `commit` field is more than provenance. `bootstrap` and
`install` check out that exact catalog commit instead of resolving the current
tip of the catalog's `ref`. A fresh machine or CI job therefore installs the
same content the lock records, even after the catalog branch has moved. If the
cached clone does not contain that commit, Repertoire fetches once; if the
commit is still unavailable it refuses with an error naming the commit and
`repertoire sync`. The resolved skill digest is also checked against `digest`
before writing, and a mismatch fails naming both digests.

Only three commands move a locked commit to a newer one:

- `sync` refreshes the tracking catalogs and records their current commits;
- `update` refreshes the tracking catalogs and moves the skills it updates;
- `add` resolves the current ref for a newly added requirement and records it.

`bootstrap` and `install` reproduce the lock instead. An entry with no lock
record resolves the manifest's current catalog ref and is then locked.
Changing a catalog's `source` or `ref` in the manifest means the lock entry no
longer describes that registration, so the next `bootstrap` or `install`
resolves the new source or ref and records it. Local catalogs and `--override`
paths always resolve their current content because Repertoire cannot check out
a commit from a working tree.

```mermaid
flowchart TD
    L["repertoire.lock.json"] --> R["Read as a pin"]
    R --> B["bootstrap"]
    R --> I["install"]
    R --> D["doctor --fix"]
    B --> K["resolve the recorded commit; a new or changed entry resolves the current ref"]
    I --> K
    D --> K
    L --> M["Record a newer commit"]
    M --> S["sync: refresh catalogs, record current commits"]
    M --> U["update: refresh catalogs, move updated skills"]
    M --> A["add: resolve the ref and record it"]
```

The lock is a pin for `bootstrap`, `install` and `doctor --fix`; only `sync`,
`update` and `add` record a newer commit.

A `scope: global` skill is different: its entry lives in the per-machine global
lock, never in the committed project lock. The project lock therefore cannot
pin that skill on another machine. A fresh machine has no global-lock entry for
it, resolves the catalog's current ref on its first `bootstrap`, and records
that commit in its own global lock. Use project scope for skills that every
contributor and CI job must install at the same commit.

## Editor schema

The lock has a published JSON Schema at
`https://phillarmonic.github.io/repertoire-ai/schema/repertoire-lock.v1.json`.
Repertoire writes the lock, so it carries no `$schema` key and every document is
treated as version `1`. Validate it with `check-jsonschema`:

```bash
uvx check-jsonschema \
  --schemafile https://phillarmonic.github.io/repertoire-ai/schema/repertoire-lock.v1.json \
  repertoire.lock.json
```

The schema is stricter than the binary: it rejects unknown keys so a typo is
visible, while the loader reads the fields it knows and keeps the file at
version `1`. A reader refuses a lock whose `schema` is any other value.

## What the digest covers

The digest is a SHA-256 over the skill directory, computed the same way on every
platform and under any umask:

1. Walk the skill directory and collect every path below it.
2. Skip `REPERTOIRE.digest.asc`, the detached signature file, so a signature does
   not change the hash of the thing it signs.
3. Sort the paths.
4. For each path write the relative path, a NUL, a normalized mode string, and
   another NUL. A regular file is normalized to `0644`, or `0755` when its owner
   execute bit is set. A directory is normalized to `0755`, and a symlink to the
   fixed string `Lrwxr-xr-x` (the value Go reports for a umask 022 checkout on
   macOS). For a symlink, then write its target. For a regular file, then write
   its bytes. Directories contribute their path and normalized mode only.
5. Hash the whole stream.

So a renamed file, an edited line, a flipped owner execute bit and a swapped
symlink all produce a different digest. The permission bits a umask changes on
newly created files and directories do not. The signature file is the one
exception to what is hashed, and it is the only one.

Locks written by older releases may carry the previous digest, which hashed raw
permission strings. Repertoire still accepts that legacy value when it compares
an installed copy with the digest already recorded in a lock, so a copy locked
under umask 002 is not reported as locally modified. The next lock write records
the canonical digest. Signatures are verified only against the canonical digest;
see [Targets and security](targets-security.md#skill-digest-signatures).

## Why the digest is per target

Two agents hold two copies, and one of them may have been edited. A single
digest would have to pick which copy it means. Instead the lock keeps one digest
per target, and `show` reports each copy separately:

```text
$ repertoire show demo --project
name	demo
catalog	catalog
digest	9adc7193d0142804d23edca8240ab16ce5fa00d183063fce5b4fd8e97664dd8e
origin	declared
target	claude	/home/me/project/.claude/skills/demo	modified
target	codex	/home/me/project/.codex/skills/demo	intact
```

The same skill is intact in Codex and modified in Claude. That distinction is
what a single lock cannot express and what a folder of copies cannot tell you at
all.

## What an update does

Two outcomes, and the second one is the point.

```mermaid
flowchart TD
    A["repertoire update"] --> B["hash the files on disk"]
    B --> C{"matches the digest in the lock?"}
    C -->|"yes"| D["refresh the copy"]
    C -->|"no"| E["refuse and name the target"]
    E --> F{"--force given?"}
    F -->|"yes"| D
    F -->|"no"| G["exit 1, the copy is untouched"]
```

**Updated.** Nothing was edited, so the copy is refreshed:

```text
$ repertoire update
updated demo
```

**Refused.** A copy no longer matches its recorded digest, so Repertoire stops
and names the target:

```text
$ repertoire update
error: install "demo" to claude: target is unmanaged or locally modified; use --force to replace it
$ echo $?
1
```

The exit code is 1, so a CI job fails rather than shipping a local edit. Pass
`--force` when replacing the copy is what you mean:

```text
$ repertoire update --force
updated demo
```

`--force` overwrites the copy. The edit is gone, which is what force means.

## Where the files live

| Scope | Manifest | Lock |
| --- | --- | --- |
| `--project` | `<git root>/repertoire.yaml` | `<git root>/repertoire.lock.json` |
| default | `<user config dir>/repertoire/repertoire.yaml` | `<user config dir>/repertoire/repertoire.lock.json` |

`--project` requires a Git worktree and refuses to run outside one. The user
config directory is `~/Library/Application Support` on macOS and `~/.config` on
Linux. The project lock is the one to commit; it is what a teammate and a CI job
read.

## Reading a lock in another checkout

`locations` and artifact `destination` values are absolute paths, so a lock
written in one checkout names that checkout. Repertoire reads them against the
checkout it is running in: when a recorded location ends with a target's
relative install path, it derives the former project root and rebases every
location and project artifact destination onto the current Git root. Relative
paths in a lock are read as relative to the current checkout. Command entries
and global skill locations are user-level paths and are not rebased.

A lock written at another path therefore works for `bootstrap`,
`install --project`, `update`, `remove` and `doctor` without `--force`.
Repertoire keeps writing absolute paths so an older release can still read the
lock. A destination that escapes the current checkout, traverses a symlink, or
cannot be traced to a former root is refused, and the error names the lock
entry.

## What it does not prove

A digest detects change. It does not establish who published the change. That
needs a signature, and signatures are opt-in per catalog: a catalog can require
signed commits, and a trusted skill can ship `REPERTOIRE.digest.asc`, a detached
signature over its content digest. Verification runs locally in a temporary
keyring, imports only the keys named in the trust block, and never contacts a
keyserver. Without a trust block, the digest still catches drift, and the lock
still refuses to overwrite your edit.

What none of it does is tell you whether the instructions are safe. A skill is
text an agent will follow with your credentials. The lock answers "is this the
version we approved", not "is this version good".

See [Targets and security](targets-security.md) for the trust block and the
verification rules.

## Reproduce it

```bash
# install into two targets and write the lock
repertoire add zensical --target claude --target codex --project

# what the lock recorded, per target
repertoire show zensical --project

# edit one copy, then watch the update refuse
echo "local note" >> .claude/skills/zensical/SKILL.md
repertoire update --project

# replace it anyway
repertoire update --force --project
```
