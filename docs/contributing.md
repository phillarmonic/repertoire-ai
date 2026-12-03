---
description: "How to build, test and verify Repertoire locally: Go 1.27, Drun tasks, golangci-lint, gosec and the strict Zensical docs gate."
---

# Contributing

Repertoire requires Go 1.27, Drun, `golangci-lint`, `gosec`, and the
Zensical development environment captured by `uv.lock`.

```bash
xdrun ci
uv run zensical build --clean --strict
```

`xdrun dogfood` builds the working-tree binary, validates the sibling
`../ai-skills` catalog against `docs/schema/repertoire.v1.json`, and installs
the `repertoire` skill into a throwaway home for the `claude` and `codex`
targets. It fails unless `show` reports the skill's `metadata.version` and both
copies are intact. The harness writes only inside its temporary directory and
removes it on exit, so it does not touch your real skill roots. It is not part
of `xdrun ci` because CI does not check out the catalog; set `DOGFOOD_CATALOG`
to point it at another checkout.

Keep command behavior in `internal/cli`, state contracts in `internal/state`,
catalog transport in `internal/catalog`, and filesystem installation in
`internal/install`. Tests must isolate user configuration with temporary
directories and must not require live credentials or mutate the real user
profile.

When adding source files, update the explicit `.graphifyignore` whitelist and
run `graphify update .`.
