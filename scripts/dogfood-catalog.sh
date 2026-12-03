#!/usr/bin/env bash
# Install the phillarmonic catalog's repertoire skill into a throwaway home and
# prove that the working-tree binary reports the skill's metadata.version and
# leaves both selected targets intact. Every path the harness and Repertoire
# write lives under one temporary directory, and the trap removes it on exit.
#
# DOGFOOD_CATALOG overrides the catalog to install from (default: the sibling
# ../ai-skills checkout). Point it at a catalog whose skill has no version to
# exercise the failure path.

set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
catalog=${DOGFOOD_CATALOG:-$repo_root/../ai-skills}

# Resolve the module cache before HOME, GOPATH, and GOMODCACHE are redirected so
# the build reads the modules this checkout already has instead of fetching
# them into the temporary tree.
module_cache=$(go env GOMODCACHE)

if [[ ! -f "$catalog/repertoire.yaml" ]]; then
  echo "dogfood: $catalog/repertoire.yaml not found; check out ../ai-skills next to this repository" >&2
  exit 1
fi
catalog=$(cd "$catalog" && pwd)

tmp=$(mktemp -d "${TMPDIR:-/tmp}/repertoire-dogfood.XXXXXX")
# Canonicalize so a trailing slash in TMPDIR cannot make the home prefix differ
# from the paths Repertoire prints.
tmp=$(cd "$tmp" && pwd -P)
cleanup() { rm -rf "$tmp"; }
trap cleanup EXIT

export HOME="$tmp/home"
export XDG_CONFIG_HOME="$tmp/config"
export XDG_CACHE_HOME="$tmp/cache"
export GOPATH="$tmp/gopath"
export GOMODCACHE="$module_cache"
export GOCACHE="$tmp/gocache"
export GOTOOLCHAIN=local
export GOFLAGS=-mod=readonly
export UV_CACHE_DIR="$tmp/uv-cache"
mkdir -p "$HOME" "$XDG_CONFIG_HOME" "$XDG_CACHE_HOME" "$GOCACHE" "$UV_CACHE_DIR" "$tmp/bin"

echo "dogfood: validating $catalog/repertoire.yaml"
PYTHONWARNINGS=ignore uvx check-jsonschema \
  --schemafile "$repo_root/docs/schema/repertoire.v1.json" \
  "$catalog/repertoire.yaml"

echo "dogfood: building the working-tree binary"
(cd "$repo_root" && go build -tags sqlite_fts5 -o "$tmp/bin/repertoire" ./cmd/repertoire)

echo "dogfood: installing repertoire from $catalog"
"$tmp/bin/repertoire" --override "phillarmonic=$catalog" add repertoire \
  --target claude --target codex

show=$("$tmp/bin/repertoire" show repertoire --format tsv)

version=$(printf '%s\n' "$show" | awk -F '\t' '$1 == "version" { print $2; exit }')
if [[ -z "$version" ]]; then
  printf 'dogfood: repertoire declares no metadata.version\n' >&2
  printf '%s\n' "$show" >&2
  exit 1
fi

targets=$(printf '%s\n' "$show" | awk -F '\t' '$1 == "target" { print $2 "\t" $3 "\t" $4 }')
if [[ -z "$targets" ]]; then
  printf 'dogfood: show reported no installed targets\n' >&2
  printf '%s\n' "$show" >&2
  exit 1
fi

for target in claude codex; do
  if ! printf '%s\n' "$targets" | awk -F '\t' -v name="$target" '$1 == name && $3 == "intact" { found = 1 } END { exit !found }'; then
    printf 'dogfood: %s is not installed and intact\n' "$target" >&2
    printf '%s\n' "$show" >&2
    exit 1
  fi
done

not_intact=$(printf '%s\n' "$targets" | awk -F '\t' '$3 != "intact" { print $1 }')
if [[ -n "$not_intact" ]]; then
  printf 'dogfood: targets not intact: %s\n' "$not_intact" >&2
  exit 1
fi

escaped=$(printf '%s\n' "$targets" | awk -F '\t' -v home="$HOME" 'index($2, home "/") != 1 { print $2 }')
if [[ -n "$escaped" ]]; then
  printf 'dogfood: installed copies outside the temporary home:\n%s\n' "$escaped" >&2
  exit 1
fi

printf 'dogfood: repertoire %s installed intact in claude and codex\n' "$version"
