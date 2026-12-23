#!/usr/bin/env bash
# Build the newest release tag in a temporary worktree and prove that release
# still works against the current catalog: it lists the available skills,
# installs the repertoire skill from ../ai-skills, and loads a project manifest
# carrying requires and a key it does not know. Every path the harness and the
# release binary write lives under one temporary directory, and the trap removes
# the worktree and that directory on exit.
#
# COMPAT_CATALOG overrides the catalog to install from (default: the sibling
# ../ai-skills checkout).

set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
catalog=${COMPAT_CATALOG:-$repo_root/../ai-skills}

tag=$(git -C "$repo_root" describe --tags --abbrev=0)
if [[ -z "$tag" ]]; then
  echo "compat: no release tag found; fetch tags before running this task" >&2
  exit 1
fi

if [[ ! -f "$catalog/repertoire.yaml" ]]; then
  echo "compat: $catalog/repertoire.yaml not found; check out ../ai-skills next to this repository" >&2
  exit 1
fi
catalog=$(cd "$catalog" && pwd)

# Resolve the module cache before HOME and GOPATH are redirected so the build
# reads the modules this checkout already has instead of fetching them into the
# temporary tree.
module_cache=$(go env GOMODCACHE)

tmp=$(mktemp -d "${TMPDIR:-/tmp}/repertoire-compat.XXXXXX")
tmp=$(cd "$tmp" && pwd -P)
tree="$tmp/tree"
cleanup() {
  if [[ -n "${tree:-}" ]]; then
    git -C "$repo_root" worktree remove --force "$tree" >/dev/null 2>&1 || true
    git -C "$repo_root" worktree prune >/dev/null 2>&1 || true
  fi
  rm -rf "$tmp"
}
trap cleanup EXIT

export HOME="$tmp/home"
export XDG_CONFIG_HOME="$tmp/config"
export XDG_CACHE_HOME="$tmp/cache"
export GOPATH="$tmp/gopath"
export GOMODCACHE="$module_cache"
export GOCACHE="$tmp/gocache"
export GOTOOLCHAIN=local
export GOFLAGS=-mod=readonly
mkdir -p "$HOME" "$XDG_CONFIG_HOME" "$XDG_CACHE_HOME" "$GOCACHE" "$tmp/bin"

echo "compat: building $tag in a temporary worktree"
git -C "$repo_root" worktree add --detach "$tree" "$tag"
(cd "$tree" && go build -tags sqlite_fts5 -o "$tmp/bin/repertoire" ./cmd/repertoire)
previous="$tmp/bin/repertoire"

echo "compat: listing skills from $catalog with $tag"
"$previous" --override "phillarmonic=$catalog" list --available >/dev/null

echo "compat: installing repertoire from $catalog with $tag"
"$previous" --override "phillarmonic=$catalog" add repertoire \
  --target claude --target codex

project="$tmp/project"
mkdir -p "$project"
git -C "$project" init --quiet
cat > "$project/repertoire.yaml" <<'YAML'
schema: 1
requires:
  repertoire: 99.0.0
future-key: keep-me
skills: {}
YAML

echo "compat: loading a manifest with requires and an unknown key"
(cd "$project" && "$previous" --project list >/dev/null)

echo "compat: building the working tree"
(cd "$repo_root" && go build -tags sqlite_fts5 -o "$tmp/bin/repertoire-current" ./cmd/repertoire)
current="$tmp/bin/repertoire-current"

lock_project="$tmp/lock-project"
mkdir -p "$lock_project"
git -C "$lock_project" init --quiet
echo "compat: writing a project lock with the working tree"
(cd "$lock_project" && "$current" --project catalog add "$catalog" --name company >/dev/null)
(cd "$lock_project" && "$current" --project add drun --catalog company --target agents >/dev/null)

echo "compat: reading the working-tree lock with $tag"
(cd "$lock_project" && "$previous" --project list >/dev/null)
(cd "$lock_project" && "$previous" --project show drun >/dev/null)
(cd "$lock_project" && "$previous" doctor >/dev/null)

printf 'compat: %s installs repertoire, loads unknown manifest keys and reads a working-tree lock\n' "$tag"
