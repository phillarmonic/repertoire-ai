---
description: "What a catalog is in Repertoire: a Git repository with a repertoire.yaml catalog section, how the built-in phillarmonic catalog resolves, and what a loose catalog gives up."
---

# Catalogs

A catalog is a Git repository with a `repertoire.yaml` catalog section. The
built-in `phillarmonic` registration points to
`https://github.com/phillarmonic/ai-skills.git`.

The built-in catalog does not need to be declared separately. Because
`phillarmonic` is the official mainline catalog, these commands select the same
`zensical` definition even when another visible catalog uses that short name:

```bash
repertoire add zensical
repertoire add zensical --catalog phillarmonic
repertoire add github.com/phillarmonic/ai-skills/zensical
```

Source-qualified IDs are `{catalog-host-and-path}/{skill-name}` and always select
one catalog source. An unqualified name prefers `phillarmonic` when the
mainline catalog defines it. If several non-mainline catalogs define the same
short name, Repertoire lists every match instead of choosing one. Repeat with
`--catalog <name>` or a source-qualified ID.

Use owner-prefixed kebab-case skill names whenever a short name is generic. A
skill named `code` may look fine inside one personal catalog, but agents and
UIs can become ambiguous once several catalogs are enabled. Prefer
`phillarmonkey-code` as the skill package name, and use a source-qualified ID
such as `github.com/company/agent-skills/phillarmonkey-code` when the command
or manifest also needs to pin the catalog source.

```bash
repertoire catalog list
repertoire catalog add /path/to/ai-skills
repertoire catalog add git@github.com:example/private-skills.git --name company
repertoire catalog add github.com/example/public-skills --name public --ref main
repertoire catalog update
```

Local paths are read directly. Remote catalogs are cloned into the operating
system's user cache and refreshed with system Git. HTTPS credential helpers,
SSH agents, and provider CLI integrations therefore work without Repertoire
storing credentials.

Each cached clone lives in a directory named after the catalog plus a short
hash of the normalized source, such as `team-1a2b3c4d5e6f`. Two projects that
use the same catalog name for different repositories therefore get separate
clones instead of reading each other's content. The directory name never
contains a source URL or its credentials. A name-only clone left in the cache
by an older release is reused when its Git origin matches the registered
source and left untouched otherwise.

```mermaid
flowchart TD
    S["Catalog: Git URL, local path or override"] --> R{"Remote Git source?"}
    R -->|"no"| L["Read the checkout directly"]
    R -->|"yes"| C["Cache clone: name plus short source hash"]
    C --> G["git clone on first use; git fetch on refresh"]
    G --> P["Check out the resolved ref, or the locked commit when pinned and fetch once if it is missing"]
    P --> V["Verify commit signature when the catalog has a trust block"]
    L --> V
    V --> D["Resolve the skill and verify its digest signature when trusted"]
    D --> T["Stage beside the destination and rename into each target copy"]
    T --> W["Write catalog, commit, digest and per-target digests to the lock"]
```

One resolved catalog commit feeds both outputs: Repertoire stages and renames
each target copy, then writes the commit, digest and per-target digests to the
lock.

## Local overrides for testing

While developing a catalog, redirect any catalog to a local checkout so you do
not have to push before testing. Set the `REPERTOIRE_OVERRIDES` environment
variable to a comma-separated list of `name=path` or `source=path` pairs, or
pass a repeatable `--override name=path` flag:

```bash
REPERTOIRE_OVERRIDES="phillarmonic=/path/to/ai-skills" repertoire add zensical --target codex
repertoire --override company=/path/to/company-skills add code-reviewer --catalog company
repertoire catalog list   # marks overridden sources
```

An override matches a catalog by its registered name or by its normalized
source URL, and flag values win over environment values. The local path is read
directly instead of the remote, so `add`, `install`, `update`, `bootstrap`,
`sync`, `list --available`, and shell completion all resolve from the local
checkout. Remove the override to return to the registered remote source.

An omitted ref tracks the remote default branch. Named branches advance during
updates; tags and full commit hashes remain immutable. Registering an explicit
catalog named `phillarmonic` overrides the built-in source, which is useful for
local development.

## Loose catalogs

A source with no `repertoire.yaml`, or with a file that has no `catalog:`
section, is still usable. Repertoire walks the checkout for directories that
contain a valid `SKILL.md` (YAML frontmatter with a kebab-case `name` and a
non-empty `description`) and synthesizes a catalog in memory. The search is
bounded to four directory levels, which covers:

- the repository root
- `skills/`, `skills/<category>/`, and `skills/<category>/<category>/`
- marketplace trees such as `plugins/<plugin>/skills/<skill>` and
  `external_plugins/<plugin>/skills/<skill>`
- `.agents/skills`, `.claude/skills`, `.cursor/skills`, `.codex/skills`,
  and `.github/skills`

Hidden directories other than those agent roots are skipped, as are `.git`
and `node_modules`. Symlinks that leave the checkout are not followed.

The skill key is the frontmatter `name`. Duplicate names across discovered
directories are an error that lists both paths. A marketplace repository that
repeats names such as `access` in several plugins needs a real
`repertoire.yaml` before it can be registered.

The synthesized catalog is read-only: you cannot declare variants,
instructions, hooks, or stubs without writing a real `repertoire.yaml`. Lock
entries still record the Git source and commit, so `update` and `install` work
the same way. The catalog name comes from `catalog add --name` (or from a
kebab-case directory basename when you omit `--name` on a local path).
`repertoire catalog list` and `repertoire list --available` mark these
sources as `(loose)`.

## Versioning a skill

A skill can declare its own version in the `metadata` map of its `SKILL.md`
frontmatter. The value is a string, and Repertoire reads it without requiring
one:

```yaml
---
name: code-reviewer
description: Review a change for correctness and clarity.
metadata:
  version: "1.4.0"
---
```

Bump `metadata.version` when the guidance an agent follows changes in a way
someone would notice: a new rule, a changed default, a removed step. A typo
fix or a formatting change that leaves the guidance identical does not need a
bump, and neither does a change to a file the skill only ships for reference.
Semantic versioning gives the number meaning: a change that removes or reverses
guidance is a major bump, a new rule or step is a minor bump, and a correction
is a patch bump.

`repertoire install` records the version in the lock file, and
`repertoire show` and `repertoire list` print it. The version is read from the
default package's `SKILL.md`, so a platform variant does not carry one of its
own, and the catalog manifest does not repeat it.

The field is optional, and a skill without it behaves exactly as it did before
versions existed: the lock entry has no `version` key and the commands print
no version. An older Repertoire release that does not read `metadata.version`
ignores it and installs the skill normally, so adding a version does not break
an existing install.

`metadata.version` is not a pin. It reports what was installed and does not
constrain what `update` may fetch. Selecting a specific upstream release line
is future work for version channels.

## Platform variants and project artifacts

A catalog can keep one logical skill name while selecting a different package
for individual targets. The default `path` remains required and is used when a
target has no override:

```yaml
schema: 1
tool: https://github.com/phillarmonic/repertoire-ai
catalog:
  name: graphify
  skills:
    graphify:
      path: skills/graphify
      variants:
        codex: platforms/codex
        claude: platforms/claude
      instructions:
        codex:
          - id: guidance
            source: pointers/agents.md
            destination: AGENTS.md
            mode: markdown-section
      artifacts:
        codex:
          - id: hooks
            source: project-files/codex-hooks.json
            destination: .codex/hooks.json
            mode: json-merge
```

`instructions` are always-on, lightweight project pointers or rules.
`artifacts` are optional hooks, plugins, and integration configuration.
Project installs always apply matching instructions; optional artifacts retain
the interactive prompt and `--with-hooks`/`--no-hooks` controls.

Variant directories may have any directory name, but their `SKILL.md`
frontmatter name must match the logical catalog skill. Variant and artifact
source paths must remain inside the catalog. Artifact destinations must be
contained relative project paths.

Artifact modes are:

- `copy` manages a whole file. Set `executable: true` for a copied hook script.
  Because copy owns the whole file, two skills copying different content to
  the same destination conflict; use `markdown-section` for shared
  instruction files.
- `markdown-section` inserts a marked section and preserves text outside it.
- `json-merge` adds object keys and array entries while preserving unrelated
  configuration.

The special target `all` applies to every selected target in either section.

Identical `markdown-section` entries repeated across selected targets — the
same id, destination, and source content — are installed once under the `all`
marker rather than inlined once per target. This keeps shared instruction
files such as `AGENTS.md` small when many AGENTS.md-reading agents are
selected. Entries whose source content differs keep separate per-target
sections. Existing per-target sections migrate to the shared
`repertoire:<skill>:all:<id>` marker on the next install or sync.
Repertoire copies artifact data and updates configuration; it does not execute
hook scripts during installation.

Command-bearing project artifacts should invoke installed tools by binary name
and rely on `PATH`, for example `graphify hook-check`. Do not package an
installer-resolved path such as `/Users/name/.local/bin/graphify`; it will not
be portable to another contributor or machine.
