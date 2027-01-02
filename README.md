# Kumonosu

> To kumonosu flat files into a living universe of knowledge.

Kumonosu is a **local-first related-document database** for
[Open Knowledge Format (OKF)](#okf-bundles) bundles. It loads Markdown/YAML documents into a
required local SQLite database, builds concept nodes and link edges, and answers keyword, BM25
and weighted fuzzy searches with top-K results. Privacy directives, subprocess extensions and an
MCP server are part of the same CLI-first product.

Kumonosu is CLI-first, local and offline. It has **no browser UI**.

## Features

- **Keyword search** over mandatory frontmatter keywords.
- **Weighted fuzzy search** over title, description and body.
- **Hybrid top-K results** with component scores and match metadata.
- **BM25 lexical ranking** through SQLite FTS5 with field weights, phrases and negative terms.
- **Semantic search** over durable embeddings with per-space `vec0` KNN.
- **Calibrated hybrid ranking** using frontmatter keyword matches, normalized BM25 and fuzzy scores.
- **MCP tool harness** over operations, with stdio/TCP JSON-RPC transport, token auth and resources.
- **Graph navigation**: show, backlinks and shortest path.
- **Search explain**: per-token keyword and per-field fuzzy breakdowns.
- **Graph relate**: bounded depth/direction neighborhoods.
- **Bundle audit**: conformance, link, orphan and index-quality findings.
- **Mandatory SQLite persistence**: every knowledge command reads and writes a local SQLite
  database; the default is `~/.kumonosu/index.db`, selected with `--db`, `KUMONOSU_DB` or config `db`.
  There is no transient or in-memory mode. Reads use the committed snapshot and never parse
  Markdown. Older schemas migrate automatically; bundles indexed by an older derived-index version
  require `kumonosu rebuild <path>` before they are served again.
- **In-memory read cache**: long-lived processes reuse bounded, generation-validated SQLite read
  models (default 16 entries / 64 MiB); every hit checks committed generation, schema/derived marker
  and tokenizer identity, and writes invalidate affected roots. Query responses and decrypted
  projections are never cached.
- **Workspaces and multiple sources**: persisted source registry, `--workspace` writes and
  `kumonosu mcp --workspace` with runtime re-reconciliation.
- **Blob assets**: opaque documents with content metadata; `kumonosu-image` adds OCR, EXIF and vision.
- **Body compression**: text-readable bodies stored raw; binary blobs zstd by default, with per-row codecs, codec extensions and corruption recovery.
- **Codec extensions**: `kumonosu-codec-<name>` raw-byte codecs; LZ4 is the first-party extension.
- **Extension data**: list, read and garbage-collect extension-owned opaque artifacts.
- **Permissive ingestion**: index non-OKF Markdown with deterministic synthetic metadata and warnings.
- **Incremental sync**: SHA-256 add/update/remove/skip with cascade reconciliation.
- **Privacy directives**: declared encrypt, tokenize and hash policies with key resolution.
- **Extensions**: `kumonosu-<name>` enrichment during writes and reranking during search.
- **Pluggable scoring**: `--scorer` reorders a bounded candidate set with safe document context and
  a configurable blend weight.
- **AI extension**: optional [`kumonosu-ai`](https://github.com/prulloac/kumonosu-ai) with Ollama,
  OpenAI-compatible and Gemini providers.
- **Deterministic** JSON envelopes for machine integration.
- **Calibrated ranking** against a labeled query corpus.
- **Reproducible benchmarks**: deterministic 100/1K/10K corpus, `cmd/bench` and committed baselines.

## Requirements

- Go 1.27+ to build from source; released binaries do not need Go.

## Install

User-level installation, no admin or sudo required. Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/prulloac/kumonosu/main/scripts/install.sh | sh
```

Windows PowerShell:

```powershell
irm https://raw.githubusercontent.com/prulloac/kumonosu/main/scripts/install.ps1 | iex
```

The installer downloads the latest release, verifies its SHA-256 checksum and installs to
`~/.local/bin` (Linux/macOS) or `%LOCALAPPDATA%\Programs\kumonosu\bin` (Windows), then adds that
directory to your user PATH.

For a managed or non-standard environment, choose a user-writable directory and skip the profile
edit:

```sh
curl -fsSL https://raw.githubusercontent.com/prulloac/kumonosu/main/scripts/install.sh \
  | sh -s -- --bin-dir "$HOME/bin" --no-modify-path
```

Options: `--version <tag>`, `--bin-dir <dir>`, `--no-modify-path`; environment equivalents
`KUMONOSU_VERSION`, `KUMONOSU_BIN_DIR` and `KUMONOSU_NO_MODIFY_PATH=1`. The PowerShell script accepts
`-Version`, `-BinDir` and `-NoPath`.

`go install github.com/prulloac/kumonosu/cmd/kumonosu@latest` is also available for Go users, and every
release includes downloadable archives. The installer never requests administrator rights.

## Build

```sh
go build -o kumonosu ./cmd/kumonosu
```

Releases are produced by `.github/workflows/release.yml`: an annotated `v*` tag verifies the
repository, builds six static targets, writes sorted checksums and creates a draft GitHub Release.
`workflow_dispatch` performs a build-only dry run. See the
[release automation spec](https://github.com/prulloac/kumonosu-docs/blob/main/specs/release-automation.md).

## Quickstart

```sh
kumonosu ingest ~/notes --strict
kumonosu search ~/notes "token rotation"
```

That is the two-command path from a clean install to first results. `kumonosu ingest` writes the
bundle snapshot to `~/.kumonosu/index.db`; every read reads that SQLite snapshot, so run
`kumonosu sync` after source edits or `kumonosu rebuild` to refresh derived indexes. Pass `--db <file>`,
set `KUMONOSU_DB`, or configure `db` to use another database. `kumonosu config init` is optional and
writes the global defaults with a next-step hint without enabling or creating user state beyond
the config file.

## Usage

```sh
kumonosu <command> [arguments] [flags]
```

Global flags:

- `--json` emits one `kumonosu.cli/v1` envelope on stdout.
- `--quiet` prints errors only; `--verbose` adds bundle, source, database, cache and timing
  diagnostics to stderr. They are mutually exclusive.
- `--ascii` replaces `→` and `·` with ASCII; `NO_COLOR` is accepted even though Kumonosu is monochrome
  by default. Progress lines appear only on a TTY and never with `--json`.
- `--no-cache` disables the parse cache, which is enabled by default.
- `--db <file>` selects the SQLite database. Precedence is `--db` → `KUMONOSU_DB` → config `db` →
  `~/.kumonosu/index.db`. Every read and write uses that database; there is no transient or
  in-memory mode. Read commands require a bundle that was already ingested into the selected
  database.
- `--strict` / `--permissive` select ingest mode; ingest defaults to permissive.
- `--codec zstd|none|<name>` selects compression for binary blobs in ingest, rebuild and sync; default
  `zstd`. Text-readable content is always stored raw. LZ4 and other codecs require a
  `kumonosu-codec-<name>` extension; `kumonosu codecs list` reports installed codecs.
- `--assets` enables blob scanning; `--asset-types image/png,text/*` selects media types and is
  persisted for later sync/rebuild runs; `--no-assets` drops blob rows.
- `kumonosu show <id> --out <file>` writes exact document or blob bytes; add `--force` to replace.
- `--with-enricher <name>`, `--with-embedder <name>`, `--rerank <name>` and `--tokenizer <name>`
  enable `kumonosu-<name>` extensions; `--timeout` overrides the 5s default. `kumonosu search --mode
  semantic --embedder <name>` uses the matching embedding space.
- `--source <alias=path>` adds another bundle source; repeatable on read and write commands.
- `--provider <name>` selects a `kumonosu-crypto-<name>` provider for ingest/sync/show/audit/export.
- `--config <file>` selects a config file (`KUMONOSU_CONFIG` also works); `--no-config` ignores it;
  `--strict-config` rejects unknown keys. See [Configuration](#configuration).
- `--help` (or `-h`) prints the command summary; `--version` (or `-v`) prints the binary version.
- Diagnostics go to stderr.
- Exit codes: `0` success, `1` runtime error or no match, `2` usage or invalid parameters,
  `3` permission, privacy key or decryption failure.
- `--no-db`, the config key `no_db` and `KUMONOSU_NO_DB` were removed. They fail with explicit
  migration errors rather than being ignored; see [Troubleshooting](#troubleshooting).

Unless a command is documented as metadata-only, read examples below assume the bundle is already
indexed in the selected database (for example via `kumonosu ingest ~/notes --strict` or
`kumonosu sync ~/notes`).

### Configuration

Precedence: explicit CLI flag → `KUMONOSU_*` environment variable → config file → default.

```sh
kumonosu config init                 # platform config dir, 0600; prints the next command
kumonosu config show --json          # values, sources and origins
kumonosu config get top_k --json     # one resolved key
kumonosu config paths --json         # config, DB, cache, keys and extensions
kumonosu config path --json
kumonosu ingest ~/notes --config ./kumonosu.yaml --strict
kumonosu list ~/notes --config ./kumonosu.yaml
```

```yaml
db: ~/.kumonosu/index.db
cache_dir: ""            # empty uses the platform cache directory
codec: zstd
search_mode: hybrid
top_k: 10
ingest_mode: permissive
timeout: 5s
enricher: ""
rerank: ""
```

- Environment keys mirror the file: `KUMONOSU_DB`, `KUMONOSU_CACHE_DIR`, `KUMONOSU_CODEC`,
  `KUMONOSU_SEARCH_MODE`, `KUMONOSU_TOP_K`, `KUMONOSU_INGEST_MODE`, `KUMONOSU_TIMEOUT`, `KUMONOSU_ENRICHER`,
  `KUMONOSU_RERANK`; `KUMONOSU_CONFIG` selects the file and `KUMONOSU_STRICT_CONFIG` enables strict config
  parsing. Booleans accept `1`, `0`, `true`, `false`, `yes` and `no` case-insensitively.
- Config resolves through `os.UserConfigDir` (XDG on Linux, `%AppData%` on Windows, Application
  Support on macOS). The parse cache uses `os.UserCacheDir`.
- 0.7 keeps the database at `~/.kumonosu/index.db`; use `--db`, `KUMONOSU_DB` or the `db` key to move
  it. XDG state migration is deferred (see the
  [configuration-path decision](https://github.com/prulloac/kumonosu-docs/blob/main/architecture/adr/0002-config-paths-and-db-location.md)).
- `config show` and `config get` report every value with `source` and `origin`; `config paths`
  names the config, database, cache, key and extension locations. The removed `no_db` key is not
  listed and `config init` does not write it.
- Secrets are never read from configuration; keys stay in `KUMONOSU_KEY_*` or `.kumonosu/security.yaml`.
- Invalid or reserved keys exit `2`; unknown keys warn unless `--strict-config`.
- Removed settings fail explicitly instead of being ignored: a config file containing `no_db`
  (even `no_db: false`) or a set `KUMONOSU_NO_DB` exits `2` with `CONFIG_INVALID`, naming the removed
  key or variable and telling you to remove it and run `kumonosu ingest <path>` or `kumonosu sync <path>`
  before reading. `kumonosu config get no_db` is an unknown key.

Spec: [Configuration](https://github.com/prulloac/kumonosu-docs/blob/main/specs/configuration.md).

### Shell completion

```sh
kumonosu completion bash > ~/.local/share/bash-completion/completions/kumonosu
kumonosu completion zsh > "${fpath[1]}/_kumonosu"
kumonosu completion fish > ~/.config/fish/completions/kumonosu.fish
```

The scripts are generated from the command table; `kumonosu` with no arguments prints a short
start-here screen.

### Local-first guarantees

Kumonosu has **no telemetry and makes no network calls by default**. Core parsing, indexing, search,
navigation, persistence and export are local.

Network access is opt-in and isolated to extensions you install:

- `kumonosu-ai` calls the model endpoint you configure only when an AI enrichment or rerank is
  requested; documents are sent only when the `privacy.ai.send` directive opts in.
- Other `kumonosu-<name>` extensions run as local subprocesses; a third-party extension may make its
  own network calls, so review it before installation.
- `kumonosu config paths` lists the config, database, cache, key-search and extension paths.
- Privacy errors name the provider and key id when available; key material is never printed.
- SQLite is local state: back it up and protect it like your source documents. See
  [Backup and recovery](#backup-and-recovery).

### Backup and recovery

The SQLite database is the query and inline-document store; Markdown files remain the authoring
source for file-origin documents. The database contains indexed metadata, links and stored bodies
(plaintext where no privacy directive applies, and ciphertext or irreversible aliases where one
does). Key material is never stored in SQLite or config: keep `KUMONOSU_KEY_*` or
`.kumonosu/security.yaml` separately and back them up according to your secret policy.

- Stop watchers and other writers, then copy the database with SQLite's backup command, for example
  `sqlite3 ~/.kumonosu/index.db ".backup 'index-backup.db'"`. If you copy files manually, include the
  `-wal` and `-shm` sidecars or copy while no writer is active; a lone copy of an actively written
  WAL database can be inconsistent.
- To move or archive knowledge as portable files, run `kumonosu export <bundle> --out <dir> --format
  raw --yes` (or `--format encrypted --key-id <id>`), then re-ingest the exported bundle into a
  fresh database. Raw export includes inline documents and blobs and writes plaintext.
- Restoring an older database is safe for reads once its schema is supported. Databases created
  before schema v14 migrate through the v14 derived-index marker and v15 bundle-generation column;
  bundles with an outdated derived-index marker require `kumonosu rebuild <path>` before reads; see
  [Troubleshooting](#troubleshooting).

### Shipped commands

#### `kumonosu contract`

Print the contract version, the CLI version and the operation/result pairs this binary supports.

```sh
kumonosu contract
kumonosu contract --json
```

#### `kumonosu parse`

Read the persisted SQLite snapshot of an indexed OKF bundle into concepts, validation state and
the frontmatter index, then report the concept count, detected `okf_version` and whether the
bundle is valid. `parse` does not reparse source Markdown or mutate the database; run `ingest` or
`sync` first.

```sh
kumonosu ingest ~/notes --strict
kumonosu parse ~/notes
kumonosu parse ~/notes --json
kumonosu parse ~/notes --no-cache
```

#### `kumonosu graph`

Build the concept graph from Markdown links and `related` entries stored in the persisted bundle
snapshot, and report node and edge counts. `--relation` filters the edge list by relation kind.
Run `ingest` or `sync` before reading.

```sh
kumonosu graph ~/notes
kumonosu graph ~/notes --json
kumonosu graph ~/notes --relation imports,declares --json
```

#### `kumonosu search`

Rank matching concepts from the indexed SQLite snapshot with keyword, fuzzy, hybrid, BM25 or
semantic search. Keyword uses exact and prefix matching with AND semantics; fuzzy tolerates typos;
BM25 ranks multi-token lexical matches. Hybrid is the default everywhere and blends frontmatter
keyword matches (0.20), normalized BM25 lexical scores (0.40) and weighted fuzzy scores (0.40);
omitted mode and explicit `hybrid` use the same algorithm. Every search mode reads the SQLite
index, so run `ingest` or `sync` first; missing databases, unindexed bundles and outdated derived
indexes return explicit errors instead of falling back to in-memory parsing.

- `--mode hybrid|keyword|fuzzy|bm25|semantic` — default `hybrid`.
- Hybrid candidates are the union of keyword, BM25 and fuzzy top-K lists; ties break by total score
  descending then id ascending, and `kumonosu explain` reports keyword, lexical and fuzzy evidence.
- `--top-k <n>` — default `10`, valid range `1..100`.
- `--rerank <name>` — optional `kumonosu-<name>` reranker; failures fall back to core order.
- `--scorer <name>` — optional `kumonosu-<name>` scorer that receives the query and safe document
  context for up to `--candidate-k` candidates; `--scorer-weight` blends the result.
- `--scorer-weight <0..1>` — default `0.5`; `0` skips the scorer, `1` ranks by the scorer alone.
- `--candidate-k <n>` — candidate set to score, default `100`, valid range `1..100`, at least `--top-k`.
- `--scorer` and `--rerank` are mutually exclusive. A missing scorer exits `2`; a failed or
  timed-out scorer warns on stderr and returns the core result.
- `--tokenizer <name>` — use a `kumonosu-<name>` tokenizer for keyword and BM25 terms; the index records
  its identity and search reuses it automatically. A changed tokenizer exits `1` with
  `TOKENIZER_CHANGED` until `kumonosu rebuild --tokenizer <name>` rebuilds the index.
- `--timeout <duration>` — extension timeout, default `5s` (`10s` for a scorer).
- Fuzzy field weights: **title 1.00, description 0.60, body 0.30**.
- BM25 reads the persisted FTS index and semantic mode reads stored embedding spaces for the
  selected `--embedder`; neither has a transient fallback.
- In `--json` mode an empty result exits `1`.

```sh
kumonosu search ~/notes "token rotation"
kumonosu search ~/notes "oauth tokn" --mode fuzzy --top-k 5
kumonosu search ~/notes "security" --mode keyword --json
kumonosu search ~/notes "alpha beta" --mode bm25 --json
kumonosu search ~/notes "token rotation" --rerank keywords --timeout 2s --json
kumonosu search ~/notes "token rotation" --scorer semantic --scorer-weight 0.8 --candidate-k 50 --json
kumonosu search ~/notes "token rotation" --tokenizer stem --json
```

#### Multiple bundle sources

Add sources with a repeatable `--source <alias=path>`; the positional path is always the first
source. Aliases default to the directory name. Search, list and audit merge deterministically
(`score`, then source, then id), targets accept `alias:id`, and ambiguity is an error. Graph and
links stay bundle-scoped. Every source root must be indexed in the selected database; an
unindexed source fails with `BUNDLE_NOT_INDEXED` rather than being parsed transiently.

```sh
kumonosu ingest ~/notes --source work=~/work/notes --strict --db ~/.kumonosu/index.db
kumonosu search ~/notes --source work=~/work/notes "oauth" --db ~/.kumonosu/index.db
kumonosu show ~/notes --source work=~/work/notes work:runbook --db ~/.kumonosu/index.db
```

Spec: [Multiple Bundle Sources](https://github.com/prulloac/kumonosu-docs/blob/main/specs/multi-bundle.md).

#### `kumonosu list`

List concepts, optionally filtered by frontmatter `type`, `tags` and `status`. Filters are
repeatable for `--type` and `--tag`; `--limit` caps the output (default `20`).

```sh
kumonosu list ~/notes
kumonosu list ~/notes --type Concept --tag security
kumonosu list ~/notes --status draft --limit 5 --json
```

#### `kumonosu show`

Show one concept by bundle ID or file path, including type, status, tags, description, backlinks,
outgoing links and body. Encrypted bodies are redacted unless `--decrypt` resolves the key.

```sh
kumonosu show ~/notes concepts/oauth-token-rotation
kumonosu show ~/notes oauth-token-rotation.md --json
kumonosu show ~/notes oauth-token-rotation --decrypt --json
```

#### `kumonosu backlinks`

List the concepts that link to the given concept, showing the source ID and title.

```sh
kumonosu backlinks ~/notes concepts/token-storage
kumonosu backlinks ~/notes concepts/token-storage --json
```

#### `kumonosu path`

Find the shortest path between two concepts with breadth-first search and print the hop sequence.
`--relation` overrides the default traversal set. The default includes `link`, `related`, `imports`,
`declares`, `inherits` and `implements`; `calls` and `references` require an explicit flag.

```sh
kumonosu path ~/notes concepts/oauth-token-rotation concepts/token-storage
kumonosu path ~/notes concepts/oauth-token-rotation concepts/token-storage --json
kumonosu path ~/notes src/main.go src/server.go --relation imports,declares,calls --json
```

#### `kumonosu audit`

Audit the indexed snapshot of a bundle as a knowledge base: conformance failures, missing
keywords, broken links, orphan concepts and index gaps. Intended as a CI quality gate. Run
`ingest` or `sync` first; live working-tree validation happens during writes, not reads.

```sh
kumonosu audit ~/notes --fail-on error --json
kumonosu audit ~/notes --fail-on warning
kumonosu audit ~/notes --verify-keys --json
kumonosu audit ~/notes --format sarif --out audit.sarif
```

`--format sarif` writes a SARIF 2.1.0 log with one result per finding, deterministic ordering and the
same `--fail-on` exit status. `--format sarif` and `--json` are mutually exclusive.

Spec: [Kumonosu Audit](https://github.com/prulloac/kumonosu-docs/blob/main/specs/kumonosu-audit.md).

#### Per-type frontmatter schemas

Opt in to stricter frontmatter by adding `.kumonosu/types/<type>.schema.json`. The base `type` and
`keywords` profile still applies; the schema adds required fields and constraints for that type.

```text
<notes>/.kumonosu/types/
  adr.schema.json
  runbook.schema.json
```

- A strict ingest fails with `TYPE_SCHEMA_INVALID` and names the document and violation.
- `--permissive` downgrades violations to warnings and indexes the document.
- `kumonosu audit` reports the same violations with severity `error`.
- `$ref` may point at another file under `.kumonosu/types`; remote references fail with
  `TYPE_SCHEMA_UNSUPPORTED`.
- Bundles without `.kumonosu/types` behave exactly as before.

Spec: [Per-Type Frontmatter Schemas](https://github.com/prulloac/kumonosu-docs/blob/main/specs/per-type-schemas.md).

#### `kumonosu relate`

Return the bounded graph neighborhood of a concept by depth and direction, as a deterministic
subgraph. `--relation` overrides the default traversal set; `calls` and `references` must be named
explicitly.

```sh
kumonosu relate ~/notes concepts/okf-bundle --depth 2 --direction both --json
kumonosu relate ~/notes concepts/okf-bundle --depth 1 --direction out
kumonosu relate ~/notes src/main.go#main --depth 2 --relation imports,declares,calls --json
```

Spec: [Kumonosu Relate](https://github.com/prulloac/kumonosu-docs/blob/main/specs/kumonosu-relate.md).

#### `kumonosu explain`

Explain a search result: matched keywords, per-field fuzzy contributions, BM25 lexical evidence and
the hybrid score breakdown.

```sh
kumonosu explain ~/notes "oauth tokn" --json
kumonosu explain ~/notes oauth --id concepts/oauth-token-rotation --mode keyword
kumonosu explain ~/notes "alpha beta" --mode bm25 --id concepts/alpha --json
```

Spec: [Kumonosu Explain](https://github.com/prulloac/kumonosu-docs/blob/main/specs/kumonosu-explain.md).

#### `kumonosu ingest`

Load a bundle into the default bundle-scoped database at `~/.kumonosu/index.db`, or into `--db <file>`.
Ingest defaults to permissive; use `--strict` to reject invalid OKF documents. Text-readable bodies
are stored raw; binary blobs use zstd unless `--codec none|<name>` is given. One bundle transaction
writes documents, edges, FTS, search tokens, enrichments, embeddings and artifacts, and commit
makes the snapshot visible to every read and MCP surface. Run `ingest` or `sync` before reading.

```sh
kumonosu ingest ~/notes --permissive --json
kumonosu ingest ~/notes --strict --json
kumonosu ingest ~/notes --strict --db /tmp/notes.db --json
kumonosu ingest ~/notes --strict --with-enricher keywords --json
```

Enrichment results are cached by enricher name, version, optional manifest `cache_key` and the exact
document request. Unchanged documents reuse the stored result without invoking the extension;
`--force` bypasses the cache, and results that wrote workspace files are never reused.

`--dry-run` validates parsing and per-type frontmatter schemas without writing bundle rows, files
or the database file; an existing resolved database is left unchanged.

Specs: [Storage & Sync](https://github.com/prulloac/kumonosu-docs/blob/main/specs/storage-and-sync.md),
[Permissive Ingestion](https://github.com/prulloac/kumonosu-docs/blob/main/specs/permissive-ingestion.md), [Compression](https://github.com/prulloac/kumonosu-docs/blob/main/specs/compression.md).

#### `kumonosu rebuild`

Re-index one bundle's rows without touching other bundles in the shared database. `--codec`
re-encodes binary blobs, so it is also the codec migration path; text-readable bodies stay raw.
`rebuild` also refreshes every derived index (FTS, tokens, fuzzy/hybrid data, privacy predicates and
embeddings) to the current version. Run it when a migrated database reports an incomplete derived
index or after `TOKENIZER_CHANGED`.

```sh
kumonosu rebuild ~/notes --strict --json
kumonosu rebuild ~/notes --codec zstd --json
kumonosu rebuild ~/notes --db ~/.kumonosu/index.db --strict --json
```

Specs: [Storage & Sync](https://github.com/prulloac/kumonosu-docs/blob/main/specs/storage-and-sync.md), [Compression](https://github.com/prulloac/kumonosu-docs/blob/main/specs/compression.md).

#### `kumonosu store`

Store a Markdown knowledge document directly in persistent SQLite without creating a source file or
bundle directory. Supply structured frontmatter fields plus the body; Kumonosu assigns a deterministic
internal ID unless `--id` is given, preserves inline documents across sync/ingest/rebuild, and exports
them as ordinary OKF Markdown. Inline documents are updated by reusing their ID.

```sh
kumonosu store ~/notes --type note --keyword oauth --keyword rotation \
  --title "OAuth token rotation" --content "Rotate signing keys every 30 days." \
  --db ~/.kumonosu/index.db --json
kumonosu store ~/notes --type note --keyword memory --id notes/preference \
  --content "Prefer staging deploys on Tuesdays." --db ~/.kumonosu/index.db
kumonosu export ~/notes --out ./exported --format raw --yes --db ~/.kumonosu/index.db --json
```

- `--type` and at least one `--keyword` are required; `--title`, `--description`, repeatable `--tag`,
  `--status` and `--frontmatter <json>` are optional.
- Inline documents live only in SQLite and require a database. `--no-db` is rejected with the
  migration error; `--workspace` and `--source` are rejected as unrelated flags.
- ID collisions with file-backed, blob or synthetic documents fail with `DOCUMENT_ID_CONFLICT` (exit
  `1`); source-backed documents are never overwritten.
- MCP clients store through `kumonosu_store`, which is enabled by default on single-bundle SQLite
  servers. Start the server with `--read-only` to omit it; `--allow-write` is accepted as a
  deprecated no-op. Workspace and `--source` multi-source servers remain read-only.

Spec: [Stored Knowledge](https://github.com/prulloac/kumonosu-docs/blob/main/specs/stored-knowledge.md).

#### `kumonosu sync`

Incrementally update one bundle from SHA-256 content hashes: add, update, remove and skip documents,
with cascading edge reconciliation. The database must already exist and contain the bundle; a
missing database exits `2` with `INVALID_REQUEST` and an unindexed bundle exits `1` with
`BUNDLE_NOT_INDEXED`. Updated binary documents keep their stored body codec unless `--codec` is
given; text-readable bodies stay raw. Sync writes a fresh derived-index version and increments the
bundle generation with each committing change.

```sh
kumonosu sync ~/notes --json
kumonosu sync ~/notes --strict --json
kumonosu sync ~/notes --db /tmp/notes.db --json
kumonosu sync ~/notes --codec zstd --json
kumonosu sync ~/notes --with-enricher keywords --json
kumonosu sync ~/notes --db ~/.kumonosu/index.db --watch --json --events
```

`--watch` requires an indexed bundle and an explicit `--db`. The first sync prints one result, then
the process watches for changes with `fsnotify` and falls back to polling every 500 ms when the
event backend is unavailable or fails; with `--json --events`, later syncs are emitted as JSONL
events. SIGINT/SIGTERM exits cleanly.

Specs: [Storage & Sync](https://github.com/prulloac/kumonosu-docs/blob/main/specs/storage-and-sync.md), [Watch Mode](https://github.com/prulloac/kumonosu-docs/blob/main/specs/watch-mode.md).

#### `kumonosu mv`

Move or rename one Markdown document inside a bundle and rewrite the relative links, images and
`related` ids that name its old path. Link fragments, link titles, root-relative targets and
reference definitions are preserved. Fenced code, inline code, HTML comments, external URLs and
links that already point at the destination are untouched, as are prose, other frontmatter
(including Markdown-looking links inside frontmatter), asset bytes and encrypted bodies. Quoted
`related` entries keep their quoting style.

```sh
kumonosu mv ~/notes notes/old.md notes/archive/old.md --json
kumonosu mv ~/notes notes/old.md notes/archive/old.md --dry-run --json
```

Paths are bundle-relative POSIX paths ending in `.md`; directories, symlinks and cross-bundle paths
are refused. Inline documents stored in SQLite cannot be moved. An existing destination fails with
`DESTINATION_EXISTS`, and a missing source fails with `CONCEPT_NOT_FOUND`. `--dry-run` reports the
same rewrites without writing. When `--db` resolves to an existing index that contains the bundle,
the index updates in one transaction after the files move; an index failure restores every file and
reports `MOVE_FAILED`. Without an existing index the move still succeeds without creating a
database, and the next `ingest` or `sync` indexes the new path.

Spec: [Document Move](https://github.com/prulloac/kumonosu-docs/blob/main/specs/document-move.md).

#### `kumonosu export`

Reconstruct bundle files from the index.

```sh
kumonosu export ~/notes --out ./export --format raw --yes --json
kumonosu export ~/notes --out ./export --format encrypted --key-id export-2026 --json
```

- `raw` writes plaintext after confirmation (`--yes` for automation) and reports tokenized/hashed
  documents that cannot be reversed. Missing keys abort before writing.
- `encrypted` re-encrypts every body with `--key-id` and sets `privacy.encoded: true`; the result is a
  re-ingestable OKF bundle that never exposes plaintext.
- Targets may not overlap the source; non-empty targets require `--force`, and a foreign
  `kumonosu-export.json` marker is refused without `--force`.
- `kumonosu-export.json` is written last as the completion marker and records per-blob metadata in
  `blob_documents`.
- Missing or corrupt stored codecs abort export before writing any target or completion marker.

Spec: [Bundle Export](https://github.com/prulloac/kumonosu-docs/blob/main/specs/bundle-export.md).

#### `kumonosu embeddings`

Inspect, rebuild or drop the embedding spaces used by `--mode semantic`.

```sh
kumonosu embeddings list ~/notes --json
kumonosu embeddings rebuild ~/notes --model nomic-embed-text --with-embedder ai --db ~/.kumonosu/index.db
kumonosu embeddings drop ~/notes --model nomic-embed-text --keep-source --db ~/.kumonosu/index.db
```

- Embeddings are durable and scoped by model, dimension and metric.
- `--keep-source` drops only the `vec0` index; rebuild re-inserts from stored vectors.
- `ingest`, `sync` and `rebuild` write embeddings with `--with-embedder <name>`.

Spec: [Embeddings](https://github.com/prulloac/kumonosu-docs/blob/main/specs/embeddings.md).

#### `kumonosu codecs`

List built-in and extension-provided body codecs.

```sh
kumonosu codecs list ~/notes --json
```

- `zstd` is built in; `none` stores bytes unchanged.
- LZ4 and other algorithms come from `kumonosu-codec-<name>` extensions.

Spec: [Codec Extensions](https://github.com/prulloac/kumonosu-docs/blob/main/specs/codec-extensions.md).

#### `kumonosu workspace`

Create or inspect a durable workspace manifest and its index.

```sh
kumonosu workspace init ~/kumonosu-workspace
kumonosu workspace show --workspace ~/kumonosu-workspace --json
kumonosu workspace path --workspace ~/kumonosu-workspace
```

- The manifest is `kumonosu.workspace.yaml`; the default index is `<workspace>/.kumonosu/index.db`.
- `ingest`, `rebuild` and `sync` accept `--workspace` instead of a bundle path.
- Only one writer may hold the index; a second writer reports `INDEX_LOCKED`.

Spec: [Workspace and Source Registry](https://github.com/prulloac/kumonosu-docs/blob/main/specs/workspace.md).
Guide: [Connect an agent over MCP](docs/guides/workspace-mcp.md).

#### `kumonosu source`

Register, remove, inspect or compare workspace bundle sources.

```sh
kumonosu source add notes ~/notes --workspace ~/kumonosu-workspace
kumonosu source list --workspace ~/kumonosu-workspace --json
kumonosu source show notes --workspace ~/kumonosu-workspace --json
kumonosu source diff core --workspace ~/kumonosu-workspace --from v0.1.0 --to main --json
kumonosu source diff core --workspace ~/kumonosu-workspace --from v0.1.0 --to main --format patch
kumonosu source remove work --workspace ~/kumonosu-workspace --prune
```

- Aliases must match `[a-z0-9][a-z0-9-]*`; `contract`, `kumonosu` and `workspace` are reserved.
- `add` writes the manifest and indexes the source; `--prune` deletes index rows on remove.
- Source status is `active`, `indexing`, `degraded` or `removed`; only `active` and `degraded`
  sources are served.
- `diff` compares two provider-resolved refs. Providers declare the `diff` capability; a provider
  without it is `SOURCE_UNSUPPORTED`. `--format patch` writes unified hunks, `--path` filters
  changed paths, and `--out` writes the patch atomically. Binary changes carry no hunks.

Specs: [Workspace and Source Registry](https://github.com/prulloac/kumonosu-docs/blob/main/specs/workspace.md),
[Source Snapshot Diff](https://github.com/prulloac/kumonosu-docs/blob/main/specs/source-diff.md).

#### Privacy directives

Declare per-document policies in frontmatter or protect inline spans with HTML comments. Kumonosu
encrypts with AES-256-GCM, tokenizes with HMAC-SHA256 aliases or hashes normalized text; encrypted
documents are excluded from search, and tokenized/hashed content stays searchable through
deterministic aliases.

```markdown
---
type: runbook
keywords: [infra]
privacy:
  policy: encrypt
  provider: aes-256-gcm
  key_id: ops-prod-key
---
```

```markdown
Root token: <!-- kumonosu:encrypt key_id="ops-prod-key" -->sec_live_994821a8f9<!-- /kumonosu:encrypt -->
```

Keys resolve from `KUMONOSU_KEY_<KEY_ID>` then `.kumonosu/security.yaml`; key material is never stored.

```sh
KUMONOSU_KEY_OPS_PROD_KEY=... kumonosu ingest ~/notes --db ~/.kumonosu/index.db --strict
kumonosu show ~/notes secret --decrypt --json
kumonosu audit ~/notes --verify-keys --json
```

Spec: [Privacy Directives](https://github.com/prulloac/kumonosu-docs/blob/main/specs/privacy-directives.md).

#### External crypto providers

The built-in `local` provider reads keys from `KUMONOSU_KEY_*` and `.kumonosu/security.yaml`. External
providers are `kumonosu-crypto-<name>` extensions selected by `.kumonosu/crypto.yaml` or `--provider`:

```yaml
# .kumonosu/crypto.yaml
default_provider: vault
providers:
  vault:
    binary: kumonosu-crypto-vault
```

```sh
kumonosu ingest ~/notes --db ~/.kumonosu/index.db --provider vault
kumonosu show ~/notes secret --db ~/.kumonosu/index.db --decrypt --provider vault
kumonosu audit ~/notes --db ~/.kumonosu/index.db --verify-keys
```

Providers receive key ids only, return ciphertext and key versions, and are validated against their
`--capabilities` handshake. Failures abort writes with `PRIVACY_KEY_UNAVAILABLE` (exit `3`).

Spec: [External Crypto Providers](https://github.com/prulloac/kumonosu-docs/blob/main/specs/external-crypto-providers.md).

#### `kumonosu extensions`

List executable `kumonosu-<name>` extensions from `<path>/.kumonosu/bin/` and `$PATH`. Enrichers run
during writes with `--with-enricher`, rerankers during search with `--rerank`; both speak
`kumonosu.cli/v1` JSON over stdin/stdout. `kumonosu extensions new` scaffolds an extension with its
manifest and canonical fixtures, `kumonosu extensions check` validates one extension against the
protocol contract, `kumonosu extensions trust` manages bundle-local trust, and `kumonosu extensions data`
reads and garbage-collects opaque artifacts published by extensions.

```sh
kumonosu extensions list ~/notes --json
kumonosu extensions list ~/notes --short
kumonosu extensions new --role enrichment keywords
kumonosu extensions check ai ~/notes --json
kumonosu extensions check codec-lz4 ~/notes --timeout 30s
kumonosu extensions trust ai ~/notes
kumonosu extensions trusted --json
kumonosu extensions untrust ai
kumonosu extensions data list ~/notes --extension images --json
kumonosu extensions data get ~/notes images assets/architecture.png --out architecture.png --json
kumonosu extensions data gc ~/notes --dry-run --json
kumonosu ingest ~/notes --db ~/.kumonosu/index.db --with-enricher keywords --json
kumonosu search ~/notes "token rotation" --rerank keywords --json
```

- Bundle-local extensions win over `$PATH` entries with the same name.
- A bundle-local extension runs only after `kumonosu extensions trust <name> <path>` records its
  absolute path and SHA-256 in `~/.kumonosu/trust.yaml` (or `$KUMONOSU_HOME/trust.yaml`). Untrusted ones are skipped with a warning when
  discovered automatically; naming one explicitly fails with `EXTENSION_UNTRUSTED`, exit `1`.
  Replacing the executable requires trusting it again, and a bundle file cannot grant trust.
- `$PATH` extensions are not gated; installing them there is already a user action.
- An enricher that declares `batch` in `capabilities` receives up to 128 documents per process in a
  `batch_request`; per-item failures keep core behavior for that document and do not fail the batch.
  Extensions without the capability run once per document.
- `--extension-parallelism N` (1..8, default 1) overlaps batch chunks and per-document enrichment.
  Results and warnings merge in document order, so output is identical to the sequential run.
- `--tokenizer <name>` selects a tokenizer for index and query terms. The index records the
  tokenizer name, version and optional `cache_key`; search uses the recorded identity and refuses a
  mismatch with `TOKENIZER_CHANGED` (exit `1`) until the bundle is rebuilt. Encrypted bodies are
  skipped, and malformed or timed-out responses fail the write with `TOKENIZER_PROTOCOL` or
  `TOKENIZER_TIMEOUT`. Tokenization always applies to the persisted SQLite index with no transient
  fallback; a bundle indexed without a tokenizer records the built-in tokenizer.
- `--short` prints only extension names, one per line; it does not change `--json` output.
- Enrichment failures add a warning and keep core results; writes still succeed.
- [Build a Kumonosu extension](docs/guides/extension-authoring.md) covers the manifest, transport, roles,
  trust, requirements, conformance and a complete shell enricher.
- Rerank blends `0.5 * core + 0.5 * rerank` and falls back to core order on failure.
- Default timeout is `5s`; override with `--timeout`.
- `extensions new --role <role> <name>` creates `./<name>` (or `--out <dir>`) with an executable
  `kumonosu-<name>`, manifest, and canonical request/response fixtures. Existing targets are refused;
  `--force` is not supported. Codec scaffolding is out of scope for this command.
- `extensions check` reads the manifest, evaluates `requires`, then runs one canned request per
  declared role. It never reads or writes bundle documents. A failed check exits `1`; an unknown
  extension exits `2`. Codecs are checked as `codec-<name>` and round-trip fixed bytes.
- `extensions data get` writes exact bytes to `--out`; `--force` replaces an existing file.
- `extensions data gc` removes blobs with no metadata row; `--dry-run` reports only.

Specs: [Extension Subprocess IPC](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-ipc.md),
[Extension Data API](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-data.md).

#### `kumonosu-ai`

The reference AI extension lives in [`prulloac/kumonosu-ai`](https://github.com/prulloac/kumonosu-ai).
It enriches writes and reranks searches. Install it with
`go install github.com/prulloac/kumonosu-ai@latest` or a release archive, put it on `$PATH` or the
bundle's `.kumonosu/bin/`, then use it like any extension:

```sh
kumonosu-ai --describe              # provider, endpoint and consent; never the key
kumonosu ingest ~/notes --db ~/.kumonosu/index.db --with-enricher ai
kumonosu search ~/notes "token rotation" --rerank ai
```

- Providers: `ollama` (default, `http://127.0.0.1:11434`), `openai`, `gemini`.
- Config: `<bundle>/.kumonosu/ai.yaml` or `KUMONOSU_AI_CONFIG`; env overrides `KUMONOSU_AI_*`.
- Core redacts encrypted/tokenized/hashed bodies before IPC; `privacy.ai.send: true` opts a
  document in to sending its body.
- `kumonosu-ai --describe` prints the provider, model, endpoint and consent rule; it never prints the
  API key value.
- Model or provider failures degrade to core results with a warning.

Spec: [Kumonosu AI Extension](https://github.com/prulloac/kumonosu-docs/blob/main/specs/kumonosu-ai-plugin.md).

#### `kumonosu mcp`

Serve MCP tools and resources over stdio or TCP from SQLite. Bundle mode requires a SQLite
database: pass `--db <file>`, or configure `db` in the config file or `KUMONOSU_DB`. The built-in CLI
default `~/.kumonosu/index.db` does not implicitly enable bundle MCP persistence; if no database is
configured, startup exits `2` with `INVALID_REQUEST` telling you to pass `--db` or configure `db`,
and to ingest first. Workspace mode uses the workspace manifest `index` unless `--db` overrides it.
There is no in-memory server mode. `--watch` keeps the persisted index current so tool and resource
reads see edits without a restart; bundle `--watch` requires an explicit `--db`. Single-bundle
servers expose inline SQLite writes (`kumonosu_store`) by default; workspace and multi-source servers
remain read-only.

```sh
kumonosu ingest ~/notes --strict --db ~/.kumonosu/index.db
kumonosu mcp --bundle ~/notes --db ~/.kumonosu/index.db --stdio
kumonosu mcp --bundle ~/notes --db ~/.kumonosu/index.db --listen 127.0.0.1:7331 --token secret
kumonosu mcp --bundle ~/notes --source work=~/work/notes --db ~/.kumonosu/index.db --watch
kumonosu mcp --workspace ~/kumonosu-workspace --watch --stdio
```

Ingest every source into the selected database before serving it, for example
`kumonosu ingest ~/notes --source work=~/work/notes --strict --db ~/.kumonosu/index.db`.

- Without a database in bundle mode, startup fails before serving with exit `2`; there is no
  in-memory or transient fallback.
- `--source` adds bundle sources; every source must be indexed in the selected database and tools
  accept an optional `source` alias; resources expose `kumonosu://source/<alias>/...`.
- `--workspace` serves a workspace manifest read-only from the manifest index (or `--db` override);
  `--watch` acquires the writer lock, watches the manifest and every active source root, reconciles
  added and removed sources without restarting the server and keeps serving the previous healthy set
  on failure.
- `--watch` with a held writer lock reports `INDEX_LOCKED` and exits `1`; non-watch readers are
  unaffected. Manifest-removed aliases are marked `removed`; sources whose first index fails stay
  `indexing` and are not served.
- Encrypted bodies are redacted by default; `--allow-sensitive` decrypts `kumonosu_show` and concept
  and source resources without making encrypted documents searchable.
- Default tool surface: `kumonosu_search`, `kumonosu_explain`, `kumonosu_show`, `kumonosu_list`,
  `kumonosu_graph`, `kumonosu_audit`, plus `kumonosu_store` on write-enabled single-bundle servers.
  `kumonosu_graph` takes `operation` `neighbors` (default), `path` or `backlinks`. Legacy tools
  (`kumonosu_relate`, `kumonosu_path`, `kumonosu_backlinks`, `kumonosu_sources`, `kumonosu_contract`) remain
  callable aliases but are no longer advertised in `tools/list`.
- Resources include `kumonosu://bundle/{index,stats}`, `kumonosu://workspace/{sources,concepts,stats}`
  (`kumonosu://workspace/sources` returns `[]` on a plain bundle and source entries for `--source`),
  `kumonosu://contract`, and templates for concepts, blobs, graph neighborhoods, source-scoped
  variants and extension data.
- `--read-only` omits `kumonosu_store` and rejects store calls with `INVALID_REQUEST`;
  `--allow-write` is accepted as a deprecated compatibility no-op.
- `--no-db` is rejected with the migration error; `config` containing `no_db` or `KUMONOSU_NO_DB` set
  fails startup with `CONFIG_INVALID` (exit `2`).
- Without `source`, tools merge sources and reject ambiguous targets.

Specs: [MCP Server](https://github.com/prulloac/kumonosu-docs/blob/main/specs/mcp-server.md), [Watch Mode](https://github.com/prulloac/kumonosu-docs/blob/main/specs/watch-mode.md),
[Multiple Bundle Sources](https://github.com/prulloac/kumonosu-docs/blob/main/specs/multi-bundle.md),
[Workspace and Source Registry](https://github.com/prulloac/kumonosu-docs/blob/main/specs/workspace.md).

#### `kumonosu version`

Print the binary version and the contract it targets.

```sh
kumonosu version
kumonosu version --json
```

## Troubleshooting

| Symptom | Cause and fix |
| --- | --- |
| `INVALID_REQUEST: --no-db was removed; Kumonosu always uses SQLite...` (exit `2`) | `--no-db` is no longer accepted by any command. Pass `--db <file>` or use the configured/default database, and run `kumonosu ingest <path>` or `kumonosu sync <path>` before reading. |
| `CONFIG_INVALID: KUMONOSU_NO_DB was removed...` (exit `2`) | Unset `KUMONOSU_NO_DB` and ingest/sync the bundle before reading. `KUMONOSU_NO_DB` is no longer in the environment key set. |
| `CONFIG_INVALID: config key "no_db" was removed...` (exit `2`) | Remove `no_db` from your config file, including `no_db: false`; it is not silently ignored. `kumonosu config get no_db` is an unknown key, and `config init` no longer writes it. |
| `INVALID_REQUEST: database does not exist: ...` (exit `2`) | The selected database file is missing. Reads and `sync` never create it; run `kumonosu ingest <path>` (or point `--db`/`KUMONOSU_DB`/`db` at an existing database). |
| `BUNDLE_NOT_INDEXED` (exit `1`) | The database exists but the bundle (or one `--source` root) is not indexed. Run `kumonosu ingest <path>` for that bundle/root. |
| `INVALID_REQUEST: bundle derived index incomplete: bundle <path>; run: kumonosu rebuild <path>` (exit `2`) | The database was migrated from an older schema or its derived index marker is outdated/incomplete. Reads refuse to fall back; run `kumonosu rebuild <path>` (with the same `--db`) before serving. |
| `unsupported database schema version` (exit `2`) | The database schema is newer than this binary supports. Upgrade Kumonosu; older schema versions migrate forward automatically. |
| `TOKENIZER_CHANGED` (exit `1`) | The tokenizer identity recorded in SQLite differs from the installed extension version or `--tokenizer`. Run `kumonosu rebuild <path> --tokenizer <name>`. |
| MCP bundle startup exits `2` | Bundle MCP requires `--db`, configured `db` or `KUMONOSU_DB`; the built-in `~/.kumonosu/index.db` default does not implicitly enable it. Workspace MCP uses the manifest `index` unless `--db` overrides it. |
| `--watch requires --db` (exit `2`) | `kumonosu sync --watch` and bundle `kumonosu mcp --watch` require an explicit `--db`; workspace watch uses the manifest index. |

Migration examples:

```sh
# before (removed)
kumonosu search ~/notes "token rotation" --no-db

# now
kumonosu ingest ~/notes --strict --db ~/.kumonosu/index.db
kumonosu search ~/notes "token rotation" --db ~/.kumonosu/index.db
```

If a config file or CI environment still sets `no_db` or `KUMONOSU_NO_DB`, remove it first, then run
`kumonosu ingest <path>` (or `kumonosu sync <path>`) against the database you intend to read.

## OKF Bundles

Kumonosu consumes OKF v0.2 bundles. The Kumonosu profile requires:

```md
---
type: Concept
keywords:
  - authentication
  - oauth
  - token-rotation
title: "OAuth Token Rotation"
description: "How tokens rotate."
---

See [Token Storage](./token-storage.md).
```

- `type` and `keywords` are required.
- Missing keywords make the document invalid for keyword search, but it remains available for
  graph navigation and fuzzy search.
- Graph edges come from bundle-relative Markdown links and the `related` frontmatter array.

## Development

```sh
go test ./...
go test -race ./...
go vet ./...
go test ./cmd/kumonosu -run '^TestSmoke$'
go test ./engine/okf -run '^$' -fuzz FuzzExtractFrontmatter -fuzztime=5s
go build ./cmd/kumonosu
go run ./cmd/docs-lint
./scripts/verify.sh
```

Project documentation (roadmap, backlog, specs, architecture, ADRs) lives in the sibling
[kumonosu-docs](https://github.com/prulloac/kumonosu-docs) repository; run its
[documentation checks](https://github.com/prulloac/kumonosu-docs/blob/main/AGENTS.md) there.

Regenerate the contract goldens:

```sh
go run ./cmd/contract-export
```

Calibration corpus: `engine/search/testdata/calibration.json`.

Benchmarks:

```sh
go run ./benchmarks/corpus/gen -out benchmarks/corpus
go build -o /tmp/kumonosu ./cmd/kumonosu
go run ./cmd/bench -corpus benchmarks/corpus/10k -scenario all -kumonosu /tmp/kumonosu
```

See the [performance baseline](https://github.com/prulloac/kumonosu-docs/blob/main/architecture/performance.md) and
[benchmark harness](benchmarks/README.md).

## Project Structure

```text
cmd/kumonosu/              CLI
cmd/bench/              end-to-end benchmark harness
cmd/contract-export/    golden corpus generator
cmd/schema-diff/        additive-only schema check
cmd/release-package/    release archive and checksum builder
benchmarks/             corpus generator, registry, queries, baselines
contract/v1/            schemas, Go types, fixtures
engine/okf/             bundle parser, links, validation, cache
engine/graph/           nodes, edges, traversal
engine/search/          keyword, fuzzy and hybrid ranking
engine/audit/           bundle conformance, graph and index-quality findings
engine/relate/          bounded depth/direction graph neighborhoods
storage/sqlite/          bundle-scoped persistent storage and incremental sync
engine/privacy/          directive parsing, key resolution and crypto providers
engine/compression/      zstd body codec and per-row compression policy
engine/extensions/       kumonosu-<name> discovery and kumonosu.cli/v1 transport
release/                 release archives, checksums and build info
mcp/                    MCP tool descriptors, resources and in-process dispatch
watch/                  event-driven watcher with polling fallback over incremental sync
engine/nav/             list, show, backlinks, path
engine/operations/      transport-neutral envelopes
docs/                   user guides and BDD behavior scenarios
```

Project documentation (roadmap, backlog, specifications, architecture, ADRs, knowledge and style)
lives in the sibling `kumonosu-docs` repository.

## Documentation

User documentation lives in this repository; project documentation lives in
[kumonosu-docs](https://github.com/prulloac/kumonosu-docs).

- [Documentation index](docs/README.md)
- [Specifications](https://github.com/prulloac/kumonosu-docs/blob/main/specs/README.md)
- [Behavior scenarios](docs/bdd/README.md)
- [Architecture](https://github.com/prulloac/kumonosu-docs/blob/main/architecture/index.md)
- [Architecture decisions](https://github.com/prulloac/kumonosu-docs/blob/main/architecture/adr/README.md)
- [Roadmap](https://github.com/prulloac/kumonosu-docs/blob/main/ROADMAP.md)
- [Backlog](https://github.com/prulloac/kumonosu-docs/blob/main/backlog.md)

## Issues

This repository is the only issue tracker for Kumonosu. Report defects and documentation errors with
the issue forms; security reports use
[private vulnerability reporting](https://github.com/prulloac/kumonosu/security/advisories/new). Feature
requests are roadmap decisions, not issues. The triage policy and the 30-day 1.0 stability gate are
in [1.0 Stability Gate and Issue Policy](https://github.com/prulloac/kumonosu-docs/blob/main/specs/stability-gate.md).

## License

Kumonosu is released under the [MIT License](LICENSE). Third-party notices are in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
