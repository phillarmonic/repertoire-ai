# Contributing

Repertoire welcomes fixes to the target registry, lockfile integrity, catalog
handling, the CLI, and the documentation.

## Setup

Part of the documentation site and the checks use `uv` and `xdrun`; `xdrun ci`
expects `golangci-lint` and `gosec` on `PATH`. Clone the repository and sync the
documentation environment:

```bash
git clone https://github.com/phillarmonic/repertoire-ai.git
cd repertoire-ai
uv sync
go mod download
```

See [Contributing to the docs](docs/contributing.md) for the package layout,
the local tasks, and the requirements for tests.

## Run the checks

Run the same gate CI runs before opening a pull request:

```bash
xdrun ci
```

It runs formatting and lint, `go vet`, unit tests, `go build ./...`, source
security checks, and the strict Zensical documentation build.
`go test -tags sqlite_fts5 ./...` is enough for a quick pass while you work, and
`uv run zensical build --clean --strict` checks the docs alone.

Tests and manual checks must never read or write a real agent configuration.
Use a temporary directory for `HOME`, `XDG_CONFIG_HOME`, and the host
relocation variables named in [Get started](docs/get-started.md) before
resolving any user-level path.

## Change guidance

- Keep command behavior in `internal/cli`, state contracts in `internal/state`,
  catalog transport in `internal/catalog`, and filesystem installation in
  `internal/install`.
- Update `CHANGELOG.md` and its mirror `docs/changelog.md`, plus the
  documentation, when behavior, CLI flags, targets, or the development workflow
  change.
- Never paste API keys, bearer tokens, cookies, or other credentials into an
  issue, pull request, or test fixture.
- Do not report vulnerabilities in a public issue. Follow
  [SECURITY.md](SECURITY.md) instead.

### Adding or correcting a target

Target definitions live in [`internal/install/targets.go`](internal/install/targets.go):
`supportedTargetNames` lists the target ids, and `targetRoot` or
`targetCommandRoot` decides where it installs. A client that lists user-invoked
entries apart from skills needs a verified command layout before
`targetCommandRoot` names one.

The tests to update live in
[`internal/install/install_test.go`](internal/install/install_test.go).
`TestExplicitTargetRoots` pins the project and global roots for every target,
`TestResolveAllTargets` pins `--target all`, and a target with a home override
or extra detection path needs its own test there as well. The target table in
`README.md` is checked by `TestREADMETargetTableMatchesRegistry` in
[`internal/cli/readme_test.go`](internal/cli/readme_test.go).

A new or corrected target also needs its row in the table in
[`docs/concepts/targets-security.md`](docs/concepts/targets-security.md), with
the project root and global root written exactly as the client reads them.

If you cannot add a target yourself, open the issue form that matches the
problem:

- [Wrong target report](.github/ISSUE_TEMPLATE/wrong-target-report.yml) when
  Repertoire writes to a path the client does not read. Include the product
  version, operating system, and a documentation link when one exists.
- [New target request](.github/ISSUE_TEMPLATE/new-target-request.yml) to ask
  for a client that is not supported yet. Include a documentation link or the
  exact product version you inspected.

Both forms ask only for paths and version details. Do not paste the contents of
files from your real home directory or any credentials.
