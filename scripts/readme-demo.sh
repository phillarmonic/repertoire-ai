#!/usr/bin/env bash
# Reproduce the captured run in README.md. The working-tree binary is built
# into a throwaway directory, installed from a local Git catalog, and given an
# isolated HOME so the run never touches the caller's agent directories or
# network credentials. The output is the transcript shown in the README.

set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

# Resolve the module cache before HOME and GOPATH are redirected so the build
# uses the modules this checkout already has.
module_cache=$(go env GOMODCACHE)

tmp=$(mktemp -d "${TMPDIR:-/tmp}/repertoire-readme.XXXXXX")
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
unset CODEX_HOME DSH_HOME KIMI_CODE_HOME OPENCLAW_STATE_DIR \
  APPDATA LOCALAPPDATA USERPROFILE || true
mkdir -p "$HOME" "$XDG_CONFIG_HOME" "$XDG_CACHE_HOME" "$GOCACHE" \
  "$tmp/bin" "$tmp/catalog/skills/demo-brief"

cat > "$tmp/catalog/repertoire.yaml" <<'YAML'
schema: 1
catalog:
  name: demo
  description: Local catalog for the README demo
  skills:
    demo-brief:
      path: skills/demo-brief
YAML

cat > "$tmp/catalog/skills/demo-brief/SKILL.md" <<'MD'
---
name: demo-brief
description: Summarize a repository change in three short lines.
---

# Demo brief

Summarize the change in three short lines.
MD

git -c init.defaultBranch=main -C "$tmp/catalog" init -q
git -C "$tmp/catalog" add .
git -C "$tmp/catalog" -c user.name=Repertoire -c user.email=repertoire@example.com \
  commit -q -m "Add demo catalog"

(cd "$repo_root" && go build -tags sqlite_fts5 -o "$tmp/bin/repertoire" ./cmd/repertoire)

catalog="$tmp/catalog"
rep="$tmp/bin/repertoire"

echo '$ repertoire add "$catalog" --name demo --target all'
"$rep" add "$catalog" --name demo --target all

echo
echo '$ echo "my local note" >> ~/.claude/skills/demo-brief/SKILL.md'
echo "my local note" >> "$HOME/.claude/skills/demo-brief/SKILL.md"

echo '$ repertoire update demo-brief'
status=0
update_output=$("$rep" update demo-brief 2>&1) || status=$?
printf '%s\n' "$update_output"

echo '$ echo $?'
echo "$status"

if [[ "$status" -ne 1 ]]; then
  echo "readme-demo: update exited $status, want 1" >&2
  exit 1
fi
if [[ "$update_output" != *"locally modified"* || "$update_output" != *"claude"* ]]; then
  echo "readme-demo: update did not name the modified claude copy" >&2
  exit 1
fi
