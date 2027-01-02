# AGENTS.md

Kumonosu is a local-first related-document database for OKF bundles: a Go CLI, mandatory physical
SQLite persistence and a bounded in-memory read cache/build pipeline. There is no browser UI or HTTP
API; `cmd/kumonosu` is the integration boundary, and MCP is an additional foreground transport. Go 1.27.5+ (see `go.mod`); the
`.devcontainer/` pins Go 1.27. Project documentation (roadmap, backlog, specs, architecture, ADRs,
knowledge and style) lives in the sibling `../kumonosu-docs/` repository; this repo keeps end-user docs,
BDD scenarios and tests.

## Commands

- Build: `go build -o kumonosu ./cmd/kumonosu`
- All tests: `go test ./...`
- One test (example): `go test ./cmd/kumonosu -run TestVersionJSON -v`
- Race: `go test -race ./...`
- Import-direction check: `go test ./internal/archcheck -run TestDependencyDirection -v`
- Vet / format: `go vet ./...`; `gofmt -l .` must print nothing
- Contract package: `go test ./contract/v1`
- Regenerate contract goldens: `go run ./cmd/contract-export`
- Additive schema check: `go run ./cmd/schema-diff` (`-write` only after a reviewed addition)
- Calibration: `go test ./engine/search -run 'TestCalibration|TestBM25Calibration' -v`
- Docs gate (this repo): `go run ./cmd/docs-lint`
- Project docs: see `../kumonosu-docs/AGENTS.md`; run its link and Markdown checks there
- Built-binary smoke: `go test ./cmd/kumonosu -run '^TestSmoke$'`
  (`KUMONOSU_SMOKE_BINARY` reuses a prebuilt binary; `KUMONOSU_SMOKE_VERSION` sets the expected version)
- Parser fuzz smoke: `go test ./engine/okf -run '^$' -fuzz '^FuzzExtractFrontmatter$' -fuzztime=5s`
- Corpus: `go run ./benchmarks/corpus/gen -out benchmarks/corpus`
- Benchmark binary: `go build -o /tmp/kumonosu ./cmd/kumonosu`
- Benchmarks: `go run ./cmd/bench -corpus benchmarks/corpus/10k -scenario all -samples 1 -kumonosu /tmp/kumonosu -baseline= -json`
- Full gate: `./scripts/verify.sh`
- User-level install: `./scripts/install.sh --help` (or `./scripts/install.ps1` on Windows)

`verify.sh` is the CI and release gate. It runs `go mod tidy` and fails on `go.mod`/`go.sum` drift,
regenerates contract goldens and fails on drift, checks schemas, runs the race suite with
`-count=1 -shuffle=on`, vet, staticcheck/govulncheck/actionlint (pinned versions downloaded on
demand), three fuzzers, docs-lint and gofmt. It needs bash and network: use WSL or the
`.devcontainer/` on Windows, and run it before pushing rather than after every edit.

## Layout and generated files

- `contract/v1/schema/defs.schema.json` is authoritative; `contract/v1/types.go` is hand-written and
  schema-tested. Change schema → types → fixtures → `contract-export` → review the diff →
  `go test ./contract/v1`.
- `contract/v1/golden/expected/` is generated; never hand-edit it. `golden/schema-baseline.json` is
  also generated (use `go run ./cmd/schema-diff -write` after a reviewed additive change).
- Contract changes are additive inside the v1 contract. Until 1.0.0, `contract/v1` may evolve in
  place; after 1.0.0, breaking changes need `contract/v2` / `cli/v2`.
- Golden output is deterministic: POSIX separators, sorted nodes/edges/results, scores rounded to
  four decimals.
- Core: `engine/` (parse, graph, search, nav, audit, relate, privacy, compression, extensions).
  `storage/sqlite/` is the persistent adapter; `engine/operations/` is the transport-neutral layer
  shared by `cmd/kumonosu` and `mcp/`. `watch/` polls incremental sync.
- `docs/` holds end-user documentation and BDD scenarios. Project docs live in `../kumonosu-docs/`
  (`specs/`, `architecture/`, `knowledge/`, `ROADMAP.md`, `backlog.md`, `STYLE.md`,
  `release-checklist.md`).
- Import direction is enforced by `internal/archcheck` (`TestDependencyDirection`): `contract` is a
  leaf; `engine/*` (except `engine/operations`) must not import `storage`, `internal` or transports
  (`cmd`, `mcp`, `watch`); `storage` must not import `operations` or transports; `operations` must
  not import transports; `mcp` must not import `storage`, `watch` or `cmd`; `watch` must not import
  `mcp` or `cmd`. `cmd/kumonosu` composes them.
- Dependencies are deliberately small: stdlib first, plus `yaml.v3`, `jsonschema/v6`,
  `klauspost/compress` and pure-Go `modernc.org/sqlite` plus its `vec` subpackage; releases are static
  `CGO_ENABLED=0` builds.
  LZ4 and other codecs are `kumonosu-codec-<name>` extensions. No UI, HTTP framework or CGO dependency.

## Invariants

1. **Pipeline order:** SDD → BDD → TDD. Write the spec in `../kumonosu-docs/specs/`, get explicit user
   approval, write Given/When/Then scenarios in `docs/bdd/`, get explicit user approval, then write
   failing Go tests, then implement. Never write implementation before tests or tests before the spec.
2. **CLI-first:** no HTTP API, daemon, mount or browser UI. MCP is an additional transport over
   `engine/operations`, not a second product surface.
3. **Documents:** the Kumonosu profile requires `type` and `keywords`; missing keywords invalidate the
   document for keyword search but it remains available for graph/fuzzy. `contract/v1` is
   authoritative; do not invent fields.
4. **Storage:** every knowledge read/write requires physical SQLite (`--db`, `KUMONOSU_DB`, config
   `db`, or the bundle-scoped `~/.kumonosu/index.db`); `--no-db`, `no_db` and `KUMONOSU_NO_DB` are
   removed and fail with explicit migration errors. In-memory structures are limited to the write
   build pipeline and a bounded, generation-validated read cache; SQLite is the only query backend.
5. **Search:** keyword is exact + prefix with AND semantics; fuzzy weights are title 1.00,
   description 0.60, body 0.30; default and explicit hybrid blend keyword 0.20 + normalized BM25
   0.40 + fuzzy 0.40; default K=10, max 100. `search` replaced `find`. BM25 requires the database. Privacy-bearing documents use
   privacy-safe persisted search tokens; there is no in-memory query fallback.
6. **Calibration:** ranking changes must pass the labeled corpus and must not lower the committed
   baseline without explicit review. See `engine/search/testdata/calibration.json`.
7. **Commits:** atomic conventional commits (`feat:`, `fix:`, `docs(spec):`, `test:`, `perf:`).
   PRs are optional; stacked PRs via `gh stack` may be used when review is requested.
8. **Backlog:** update `../kumonosu-docs/backlog.md` as phases advance (`backlog` → `in-progress` →
   `red` → `green` → `review` → `done`). A `review` row may be closed to `done` when at least 5
   different end-to-end tests have been run against real services and connections with no mocked
   services or connections (test data may be mocked); the cases must differ meaningfully and be
   designed to catch bugs; and no bugs are detected while the feature expectation and use case are
   met. A PR is not required.
9. **Installers:** `scripts/install.sh` and `scripts/install.ps1` default to a user-writable
   directory and must never require `sudo` or administrator rights. `--bin-dir`/`-BinDir` and
   `--no-modify-path`/`-NoPath` support managed machines.

## Documentation split

- This repo owns end-user docs (`README.md`, `docs/`) and BDD behavior scenarios (`docs/bdd/`).
  Project docs — roadmap, backlog, specifications, architecture, ADRs, knowledge, style and release
  checklist — live in `../kumonosu-docs/`.
- Commit project docs in `../kumonosu-docs/`, not here. A cross-repo change needs a commit in each
  repo; PRs are optional, and when used the code PR links its spec.
- `go run ./cmd/docs-lint` checks links, anchors and the remaining docs here. It no longer checks
  specs, ADRs or the roadmap; run the `kumonosu-docs` checks (`python3 scripts/check-links.py`,
  `npx --yes markdownlint-cli2 "**/*.md"`) from that repo.
- Specs use frontmatter `status: draft|stable|deprecated`; ADRs use
  `proposed|accepted|superseded|rejected`. Never add a body `Status:` line; delivery status belongs
  in `../kumonosu-docs/ROADMAP.md` and `../kumonosu-docs/backlog.md`.
- A new roadmap feature needs a Feature Register row in `../kumonosu-docs/ROADMAP.md` and a backlog row.
  Every spec needs a row in `../kumonosu-docs/specs/README.md`; every behavior set belongs in
  `docs/bdd/README.md`.
- Keep docs reachable from a documentation index; orphan docs fail the lint.
- Style rules: `../kumonosu-docs/STYLE.md`. CI also runs markdownlint
  (`.markdownlint-cli2.jsonc`); `docs-lint` does not cover Markdown style.
- Cross-repo links use absolute GitHub URLs: `https://github.com/prulloac/kumonosu-docs/blob/main/...`
  from here, and `https://github.com/prulloac/kumonosu/blob/main/...` from `kumonosu-docs`.

## Testing quirks

- Most CLI behavior tests run in-process via the shared harness in `cmd/kumonosu/harness_test.go`
  (`Invoke`, `InvokeRead`, `InvokePersistent`); release and smoke tests build the real binary.
  Reuse the harness instead of adding invokers or database openers.
- `TestSmoke` copies fixtures from `cmd/kumonosu/testdata/` and isolates HOME/XDG/KUMONOSU_* env, so it
  does not touch your real `~/.kumonosu/index.db`.
- `contract/v1/golden/bundles/symlinked-dirs` uses committed symlinks; Windows checkouts need
  Developer Mode (or use WSL).
- Benchmark corpora under `benchmarks/corpus/{100,1k,10k,dirty-10k}` are generated and gitignored.

## Repo skills

These are plain instruction files under `.agents/skills/`, not necessarily registered with the
`skill` tool. Read the matching file before starting.

| Trigger | Skill file |
| --- | --- |
| Feature specification (SDD) | `.agents/skills/spec-writer/SKILL.md` |
| BDD scenarios | `.agents/skills/bdd-tester/SKILL.md` |
| Unit tests / implementation (TDD), Go engine/search | `.agents/skills/tdd-coder/SKILL.md` |
| Commits, stacked PRs, worktrees | `.agents/skills/git-stack-reviewer/SKILL.md` |
| Architecture / data-model docs | `.agents/skills/okf-generator/SKILL.md` |
| Unexpected test failure or broken build | `.agents/skills/systematic-debugging/SKILL.md` |
