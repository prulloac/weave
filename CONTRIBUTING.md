# Contributing to Kumonosu

Kumonosu is a Go engine and CLI for local-first related-document search over OKF bundles, with optional
SQLite persistence, privacy directives, subprocess extensions and an MCP server. There is no browser
UI.

## Prerequisites

- Go 1.27+
- Optional: [GitHub CLI](https://cli.github.com/) with the
  [`gh stack`](https://github.com/dolmen/gh-stack) extension when using stacked PRs; PRs are not
  required.

## Getting Started

```sh
git clone https://github.com/prulloac/kumonosu.git
cd kumonosu
go build -o kumonosu ./cmd/kumonosu
./kumonosu --help
```

## Development Pipeline

We follow a strict **SDD → BDD → TDD** pipeline. Never write implementation code before tests, and
never write tests before the specification.

Specs, ADRs, architecture, roadmap and backlog live in the sibling
[`kumonosu-docs`](https://github.com/prulloac/kumonosu-docs) repository; BDD scenarios and end-user docs
stay in this repository.

### Phase 1: Specification (SDD)

1. Write a markdown spec in the `kumonosu-docs` repository at `specs/<feature-name>.md`.
2. Get the spec approved before proceeding.

### Phase 2: Behavior Testing (BDD)

1. Write Given/When/Then scenarios in `docs/bdd/<feature-name>.md`.
2. Get the BDD cases approved.
3. Encode them as Go tests (contract, engine, or CLI process tests) and confirm they fail.

### Phase 3: Unit Testing and Implementation (TDD)

1. Add Go tests under the relevant package.
2. Implement the minimal code to pass.
3. Refactor with the full suite green.

### Working across the two repositories

- Spec, ADR, architecture, roadmap and backlog changes go in `kumonosu-docs`.
- BDD scenarios, implementation and unit tests go in this repository after the spec is approved.
- A feature may span commits in both repositories. PRs are optional; when used, link the spec from
  the code PR and link the code PR from the docs PR.
- In `kumonosu-docs`, run `python3 scripts/check-links.py` and
  `npx --yes markdownlint-cli2 "**/*.md"`.
- In this repository, run `go run ./cmd/docs-lint` and `./scripts/verify.sh`.

## Commands

| Command | Action |
| --- | --- |
| `go test ./...` | Unit, contract, conformance and CLI tests |
| `go test -race ./...` | Race suite |
| `go vet ./...` | Static checks |
| `go test ./cmd/kumonosu -run '^TestSmoke$'` | Built-binary end-to-end smoke suite |
| `go test ./engine/okf -run '^$' -fuzz FuzzExtractFrontmatter -fuzztime=5s` | Parser fuzzing |
| `go build ./cmd/kumonosu` | Build the CLI |
| `go run ./cmd/contract-export` | Regenerate golden output |
| `go test ./engine/search -run TestCalibration -v` | Ranking calibration |
| `go run ./cmd/docs-lint` | Documentation links and cross-reference gate for this repo |
| `./scripts/verify.sh` | Full local gate used by CI and release |

Documentation rules are in the [documentation style guide](https://github.com/prulloac/kumonosu-docs/blob/main/STYLE.md).

## Reporting Issues

Only [`prulloac/kumonosu`](https://github.com/prulloac/kumonosu/issues/new/choose) accepts issues. The
other repositories (`kumonosu-ai`, `kumonosu-codec-lz4`, `kumonosu-image`, `kumonosu-skills`, `kumonosu-docs`)
disable issues and point here.

Supported:

- **Defects and regressions** in a first-party product, with version, revision, environment,
  command, expected behavior and a minimal reproduction.
- **Documentation defects** with the file and a suggested correction.
- **Packaging or install defects** for archives, installers, checksums or version floors.
- **Security defects** only through
  [private vulnerability reporting](https://github.com/prulloac/kumonosu/security/advisories/new).

Not supported as issues: usage questions, feature requests, third-party extension bugs and reports
without a reproducible command.

Triage targets: acknowledge within 3 business days, reproduce within 7 days, confirm or close within
14 days. Confirmed defects get `confirmed-defect`; a fix on `main` restarts the 30-day 1.0 stability
window. The full policy is the
[1.0 Stability Gate and Issue Policy](https://github.com/prulloac/kumonosu-docs/blob/main/specs/stability-gate.md).

## Code Style

- `gofmt` and `goimports` formatting; tabs.
- Conventional commits: `feat:`, `fix:`, `test:`, `docs:`, `perf:`, `build:`.
- Keep packages one-directional: `contract` → `okf`/`graph` → `search`/`nav` → `operations` →
  `cmd/kumonosu`.
- Do not reintroduce UI, HTTP, Astro, Preact or Playwright dependencies.

## Tests and Calibration

- Golden corpus: `contract/v1/golden`.
- Conformance: `engine/conformance_test.go`.
- Calibration: `engine/search/testdata/calibration.json` and
  `engine/search/calibration_test.go`.
- CLI process tests: `cmd/kumonosu/main_test.go`.

Ranking changes must include a calibration diff. Never lower the baseline to make a failing test
pass without an explicit review.

## Pull Requests

Pull requests are optional; direct commits to `main` are acceptable. When using PRs:

- Keep changes atomic.
- Update the relevant docs and the `kumonosu-docs` backlog (`kumonosu-docs/backlog.md`).
- Run `./scripts/verify.sh` before pushing.
- Stacked PRs are available for multi-phase work but not required.
