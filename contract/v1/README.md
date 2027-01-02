# Kumonosu Contract v1

This directory is the language-neutral source of truth for Kumonosu's documents, keywords, graph,
search responses and CLI envelopes.

## Layout

```text
contract/v1/
├── schema/
│   ├── defs.schema.json          # authoritative definitions
│   ├── bundle.schema.json
│   ├── concept.schema.json
│   ├── graph.schema.json
│   ├── search.schema.json
│   ├── list-results.schema.json
│   ├── navigation.schema.json
│   ├── show.schema.json
│   ├── backlinks.schema.json
│   ├── path.schema.json
│   ├── audit.schema.json
│   ├── relate.schema.json
│   ├── explain.schema.json
│   ├── ingest.schema.json
│   ├── store.schema.json
│   ├── sync.schema.json
│   ├── export.schema.json
│   ├── extensions.schema.json
│   ├── extension-data-list.schema.json
│   ├── extension-data-get.schema.json
│   ├── extension-ipc.schema.json  # kumonosu.cli/v1 subprocess envelopes
│   ├── config.schema.json
│   ├── watch-event.schema.json
│   ├── multi.schema.json
│   ├── error.schema.json
│   ├── envelope.schema.json
│   └── cli.schema.json
├── types.go                      # hand-written Go structs, schema-tested
└── golden/
    ├── manifest.json             # cases, search queries and nav operations
    ├── bundles/                  # input OKF fixtures with keywords
    ├── expected/                 # generated expected JSON
    ├── config/                   # CLI config output goldens
    ├── watch/                    # JSONL watch-event golden
    ├── extension-ipc/            # canonical request and response envelopes per role
    └── schema-baseline.json      # additive-only schema snapshot
```

`defs.schema.json` is authoritative. The other schema files are entrypoint references for
validators and reviewers.

## Source Order

1. Update `schema/defs.schema.json`.
2. Update `types.go`.
3. Update or add golden fixtures with `keywords`.
4. Run `go run ./cmd/contract-export`.
5. Review the golden diff.
6. Run `go test ./contract/v1`.

Never hand-edit files under `golden/expected`; they are generated. Extension IPC examples under
`golden/extension-ipc/` are hand-written contract fixtures, not generated output; update them with
the schema and mirror them into `kumonosu-ai`.

## Commands

```sh
go run ./cmd/contract-export   # regenerate expected JSON from fixtures
go run ./cmd/schema-diff       # check additive-only schemas against the baseline
go run ./cmd/schema-diff -write # regenerate the baseline after a reviewed addition
go test ./contract/v1          # schema validation and struct round-trips
go test ./engine/...           # conformance, search and calibration
```

## Adding a Golden Case

1. Add a fixture under `golden/bundles/<case>` with `type` and `keywords`.
2. Add the case to `golden/manifest.json`, including search and navigation operations.
3. Run `go run ./cmd/contract-export`.
4. Review `golden/expected/<case>.*.json`.
5. Run `go test ./contract/v1`.

Golden updates are reviewed like code. CI fails on drift.

## Extension IPC Fixtures

`schema/extension-ipc.schema.json` is the entrypoint for the `kumonosu.cli/v1` enrichment, rerank, scorer,
embedding and project-analysis envelopes, and the `kumonosu.source/v1` source-provider envelopes. Definitions
live in `schema/defs.schema.json`. Canonical request and response examples for each role live in
`golden/extension-ipc/` and are validated by `TestExtensionIPCFixturesValidate`. Codec extensions use raw
byte pipes and are not covered by these JSON fixtures. `kumonosu-ai` mirrors these fixtures for its own
conformance tests; that mirror is not updated by this change.

## Normalization

- `Bundle.root` is written as `<root>`.
- Concepts, graph nodes, edges and search results are sorted deterministically.
- Scores are rounded to four decimals.
- Path separators are POSIX.
- `kumonosu parse` includes bodies; graph/search/list/backlinks/path do not; `show` does.

## Fixture Notes

- `symlinked-dirs` uses committed symlinks (`linked -> real`, `loop -> .`); Windows checkouts may
  need Developer Mode.
- `invalid-utf8` contains a deliberately invalid byte sequence.
- `empty` contains only `.gitkeep`.
- `nested-index` verifies root-only index metadata.
- `verified-frontmatter` verifies list-of-mappings YAML.
- `reference-links` and `code-links` pin link extraction.

## Compatibility

`kumonosu.cli/v1` output is additive inside the v1 contract:

- no result field is removed and no field changes JSON type;
- new fields are optional;
- enum values may be added but not removed;
- every `--json` success result validates against its schema, and every failure validates against
  the envelope schema;
- `kumonosu sync --watch --events --json` writes one initial success envelope followed by JSONL
  `WatchEvent` objects;
- stdout contains only the envelope or JSONL stream; diagnostics go to stderr.

`golden/schema-baseline.json` records definitions, properties and entrypoint variants.
`cmd/schema-diff` rejects removals, changed property shapes and newly required properties, while
allowing optional additions and new enum values. See
[ADR 0002](https://github.com/prulloac/kumonosu-docs/blob/main/architecture/adr/0002-config-paths-and-db-location.md).

## Contract Version

- Domain: `kumonosu.contract/v1` (new in-place v1 with keywords and search).
- CLI envelope: `kumonosu.cli/v1`.
- Until 1.0.0, `contract/v1` may evolve in place. After 1.0.0, breaking changes require
  `contract/v2` or `cli/v2`.
