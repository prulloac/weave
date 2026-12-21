# Weave

> To weave flat files into a living universe of knowledge.

Weave is a **local-first related-document database** for
[Open Knowledge Format (OKF)](#okf-bundles) bundles. It loads Markdown/YAML documents into a
required local SQLite database, builds concept nodes and link edges, and answers keyword, BM25
and weighted fuzzy searches with top-K results. Privacy directives, subprocess extensions and an
MCP server are part of the same CLI-first product.

Weave is CLI-first, local and offline. It has **no browser UI**.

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
  database; the default is `~/.weave/index.db`, selected with `--db`, `WEAVE_DB` or config `db`.
  There is no transient or in-memory mode. Reads use the committed snapshot and never parse
  Markdown. Older schemas migrate automatically; bundles indexed by an older derived-index version
  require `weave rebuild <path>` before they are served again.
- **In-memory read cache**: long-lived processes reuse bounded, generation-validated SQLite read
  models (default 16 entries / 64 MiB); every hit checks committed generation, schema/derived marker
  and tokenizer identity, and writes invalidate affected roots. Query responses and decrypted
  projections are never cached.
- **Workspaces and multiple sources**: persisted source registry, `--workspace` writes and
  `weave mcp --workspace` with runtime re-reconciliation.
- **Blob assets**: opaque documents with content metadata; `weave-image` adds OCR, EXIF and vision.
- **Body compression**: text-readable bodies stored raw; binary blobs zstd by default, with per-row codecs, codec extensions and corruption recovery.
- **Codec extensions**: `weave-codec-<name>` raw-byte codecs; LZ4 is the first-party extension.
- **Extension data**: list, read and garbage-collect extension-owned opaque artifacts.
- **Permissive ingestion**: index non-OKF Markdown with deterministic synthetic metadata and warnings.
- **Incremental sync**: SHA-256 add/update/remove/skip with cascade reconciliation.
- **Privacy directives**: declared encrypt, tokenize and hash policies with key resolution.
- **Extensions**: `weave-<name>` enrichment during writes and reranking during search.
- **Pluggable scoring**: `--scorer` reorders a bounded candidate set with safe document context and
  a configurable blend weight.
- **AI extension**: optional [`weave-ai`](https://github.com/prulloac/weave-ai) with Ollama,
  OpenAI-compatible and Gemini providers.
- **Deterministic** JSON envelopes for machine integration.
- **Calibrated ranking** against a labeled query corpus.
- **Reproducible benchmarks**: deterministic 100/1K/10K corpus, `cmd/bench` and committed baselines.

## Requirements

- Go 1.27+ to build from source; released binaries do not need Go.

## Install

User-level installation, no admin or sudo required. Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/prulloac/weave/main/scripts/install.sh | sh
```

Windows PowerShell:

```powershell
irm https://raw.githubusercontent.com/prulloac/weave/main/scripts/install.ps1 | iex
```

The installer downloads the latest release, verifies its SHA-256 checksum and installs to
`~/.local/bin` (Linux/macOS) or `%LOCALAPPDATA%\Programs\weave\bin` (Windows), then adds that
directory to your user PATH.

For a managed or non-standard environment, choose a user-writable directory and skip the profile
edit:

```sh
curl -fsSL https://raw.githubusercontent.com/prulloac/weave/main/scripts/install.sh \
  | sh -s -- --bin-dir "$HOME/bin" --no-modify-path
```

Options: `--version <tag>`, `--bin-dir <dir>`, `--no-modify-path`; environment equivalents
`WEAVE_VERSION`, `WEAVE_BIN_DIR` and `WEAVE_NO_MODIFY_PATH=1`. The PowerShell script accepts
`-Version`, `-BinDir` and `-NoPath`.

`go install github.com/prulloac/weave/cmd/weave@latest` is also available for Go users, and every
release includes downloadable archives. The installer never requests administrator rights.

## Build

```sh
go build -o weave ./cmd/weave
```

Releases are produced by `.github/workflows/release.yml`: an annotated `v*` tag verifies the
repository, builds six static targets, writes sorted checksums and creates a draft GitHub Release.
`workflow_dispatch` performs a build-only dry run. See the
[release automation spec](https://github.com/prulloac/weave-docs/blob/main/specs/release-automation.md).

## Quickstart

```sh
weave ingest ~/notes --strict
weave search ~/notes "token rotation"
```

That is the two-command path from a clean install to first results. `weave ingest` writes the
bundle snapshot to `~/.weave/index.db`; every read reads that SQLite snapshot, so run
`weave sync` after source edits or `weave rebuild` to refresh derived indexes. Pass `--db <file>`,
set `WEAVE_DB`, or configure `db` to use another database. `weave config init` is optional and
writes the global defaults with a next-step hint without enabling or creating user state beyond
the config file.

## Usage

```sh
weave <command> [arguments] [flags]
```

Global flags:

- `--json` emits one `weave.cli/v1` envelope on stdout.
- `--quiet` prints errors only; `--verbose` adds bundle, source, database, cache and timing
  diagnostics to stderr. They are mutually exclusive.
- `--ascii` replaces `→` and `·` with ASCII; `NO_COLOR` is accepted even though Weave is monochrome
  by default. Progress lines appear only on a TTY and never with `--json`.
- `--no-cache` disables the parse cache, which is enabled by default.
- `--db <file>` selects the SQLite database. Precedence is `--db` → `WEAVE_DB` → config `db` →
  `~/.weave/index.db`. Every read and write uses that database; there is no transient or
  in-memory mode. Read commands require a bundle that was already ingested into the selected
  database.
- `--strict` / `--permissive` select ingest mode; ingest defaults to permissive.
- `--codec zstd|none|<name>` selects compression for binary blobs in ingest, rebuild and sync; default
  `zstd`. Text-readable content is always stored raw. LZ4 and other codecs require a
  `weave-codec-<name>` extension; `weave codecs list` reports installed codecs.
- `--assets` enables blob scanning; `--asset-types image/png,text/*` selects media types and is
  persisted for later sync/rebuild runs; `--no-assets` drops blob rows.
- `weave show <id> --out <file>` writes exact document or blob bytes; add `--force` to replace.
- `--with-enricher <name>`, `--with-embedder <name>`, `--rerank <name>` and `--tokenizer <name>`
  enable `weave-<name>` extensions; `--timeout` overrides the 5s default. `weave search --mode
  semantic --embedder <name>` uses the matching embedding space.
- `--source <alias=path>` adds another bundle source; repeatable on read and write commands.
- `--provider <name>` selects a `weave-crypto-<name>` provider for ingest/sync/show/audit/export.
- `--config <file>` selects a config file (`WEAVE_CONFIG` also works); `--no-config` ignores it;
  `--strict-config` rejects unknown keys. See [Configuration](#configuration).
- `--help` (or `-h`) prints the command summary; `--version` (or `-v`) prints the binary version.
- Diagnostics go to stderr.
- Exit codes: `0` success, `1` runtime error or no match, `2` usage or invalid parameters,
  `3` permission, privacy key or decryption failure.
- `--no-db`, the config key `no_db` and `WEAVE_NO_DB` were removed. They fail with explicit
  migration errors rather than being ignored; see [Troubleshooting](#troubleshooting).

Unless a command is documented as metadata-only, read examples below assume the bundle is already
indexed in the selected database (for example via `weave ingest ~/notes --strict` or
`weave sync ~/notes`).

### Configuration

Precedence: explicit CLI flag → `WEAVE_*` environment variable → config file → default.

```sh
weave config init                 # platform config dir, 0600; prints the next command
weave config show --json          # values, sources and origins
weave config get top_k --json     # one resolved key
weave config paths --json         # config, DB, cache, keys and extensions
weave config path --json
weave ingest ~/notes --config ./weave.yaml --strict
weave list ~/notes --config ./weave.yaml
```

```yaml
db: ~/.weave/index.db
cache_dir: ""            # empty uses the platform cache directory
codec: zstd
search_mode: hybrid
top_k: 10
ingest_mode: permissive
timeout: 5s
enricher: ""
rerank: ""
```

- Environment keys mirror the file: `WEAVE_DB`, `WEAVE_CACHE_DIR`, `WEAVE_CODEC`,
  `WEAVE_SEARCH_MODE`, `WEAVE_TOP_K`, `WEAVE_INGEST_MODE`, `WEAVE_TIMEOUT`, `WEAVE_ENRICHER`,
  `WEAVE_RERANK`; `WEAVE_CONFIG` selects the file and `WEAVE_STRICT_CONFIG` enables strict config
  parsing. Booleans accept `1`, `0`, `true`, `false`, `yes` and `no` case-insensitively.
- Config resolves through `os.UserConfigDir` (XDG on Linux, `%AppData%` on Windows, Application
  Support on macOS). The parse cache uses `os.UserCacheDir`.
- 0.7 keeps the database at `~/.weave/index.db`; use `--db`, `WEAVE_DB` or the `db` key to move
  it. XDG state migration is deferred (see the
  [configuration-path decision](https://github.com/prulloac/weave-docs/blob/main/architecture/adr/0002-config-paths-and-db-location.md)).
- `config show` and `config get` report every value with `source` and `origin`; `config paths`
  names the config, database, cache, key and extension locations. The removed `no_db` key is not
  listed and `config init` does not write it.
- Secrets are never read from configuration; keys stay in `WEAVE_KEY_*` or `.weave/security.yaml`.
- Invalid or reserved keys exit `2`; unknown keys warn unless `--strict-config`.
- Removed settings fail explicitly instead of being ignored: a config file containing `no_db`
  (even `no_db: false`) or a set `WEAVE_NO_DB` exits `2` with `CONFIG_INVALID`, naming the removed
  key or variable and telling you to remove it and run `weave ingest <path>` or `weave sync <path>`
  before reading. `weave config get no_db` is an unknown key.

Spec: [Configuration](https://github.com/prulloac/weave-docs/blob/main/specs/configuration.md).

### Shell completion

```sh
weave completion bash > ~/.local/share/bash-completion/completions/weave
weave completion zsh > "${fpath[1]}/_weave"
weave completion fish > ~/.config/fish/completions/weave.fish
```

The scripts are generated from the command table; `weave` with no arguments prints a short
start-here screen.

### Local-first guarantees

Weave has **no telemetry and makes no network calls by default**. Core parsing, indexing, search,
navigation, persistence and export are local.

Network access is opt-in and isolated to extensions you install:

- `weave-ai` calls the model endpoint you configure only when an AI enrichment or rerank is
  requested; documents are sent only when the `privacy.ai.send` directive opts in.
- Other `weave-<name>` extensions run as local subprocesses; a third-party extension may make its
  own network calls, so review it before installation.
- `weave config paths` lists the config, database, cache, key-search and extension paths.
- Privacy errors name the provider and key id when available; key material is never printed.
- SQLite is local state: back it up and protect it like your source documents. See
  [Backup and recovery](#backup-and-recovery).

### Backup and recovery

The SQLite database is the query and inline-document store; Markdown files remain the authoring
source for file-origin documents. The database contains indexed metadata, links and stored bodies
(plaintext where no privacy directive applies, and ciphertext or irreversible aliases where one
does). Key material is never stored in SQLite or config: keep `WEAVE_KEY_*` or
`.weave/security.yaml` separately and back them up according to your secret policy.

- Stop watchers and other writers, then copy the database with SQLite's backup command, for example
  `sqlite3 ~/.weave/index.db ".backup 'index-backup.db'"`. If you copy files manually, include the
  `-wal` and `-shm` sidecars or copy while no writer is active; a lone copy of an actively written
  WAL database can be inconsistent.
- To move or archive knowledge as portable files, run `weave export <bundle> --out <dir> --format
  raw --yes` (or `--format encrypted --key-id <id>`), then re-ingest the exported bundle into a
  fresh database. Raw export includes inline documents and blobs and writes plaintext.
- Restoring an older database is safe for reads once its schema is supported. Databases created
  before schema v14 migrate through the v14 derived-index marker and v15 bundle-generation column;
  bundles with an outdated derived-index marker require `weave rebuild <path>` before reads; see
  [Troubleshooting](#troubleshooting).

### Shipped commands

#### `weave contract`

Print the contract version, the CLI version and the operation/result pairs this binary supports.

```sh
weave contract
weave contract --json
```

#### `weave parse`

Read the persisted SQLite snapshot of an indexed OKF bundle into concepts, validation state and
the frontmatter index, then report the concept count, detected `okf_version` and whether the
bundle is valid. `parse` does not reparse source Markdown or mutate the database; run `ingest` or
`sync` first.

```sh
weave ingest ~/notes --strict
weave parse ~/notes
weave parse ~/notes --json
weave parse ~/notes --no-cache
```

#### `weave graph`

Build the concept graph from Markdown links and `related` entries stored in the persisted bundle
snapshot, and report node and edge counts. `--relation` filters the edge list by relation kind.
Run `ingest` or `sync` before reading.

```sh
weave graph ~/notes
weave graph ~/notes --json
weave graph ~/notes --relation imports,declares --json
```

#### `weave search`

Rank matching concepts from the indexed SQLite snapshot with keyword, fuzzy, hybrid, BM25 or
semantic search. Keyword uses exact and prefix matching with AND semantics; fuzzy tolerates typos;
BM25 ranks multi-token lexical matches. Hybrid is the default everywhere and blends frontmatter
keyword matches (0.20), normalized BM25 lexical scores (0.40) and weighted fuzzy scores (0.40);
omitted mode and explicit `hybrid` use the same algorithm. Every search mode reads the SQLite
index, so run `ingest` or `sync` first; missing databases, unindexed bundles and outdated derived
indexes return explicit errors instead of falling back to in-memory parsing.

- `--mode hybrid|keyword|fuzzy|bm25|semantic` — default `hybrid`.
- Hybrid candidates are the union of keyword, BM25 and fuzzy top-K lists; ties break by total score
  descending then id ascending, and `weave explain` reports keyword, lexical and fuzzy evidence.
- `--top-k <n>` — default `10`, valid range `1..100`.
- `--rerank <name>` — optional `weave-<name>` reranker; failures fall back to core order.
- `--scorer <name>` — optional `weave-<name>` scorer that receives the query and safe document
  context for up to `--candidate-k` candidates; `--scorer-weight` blends the result.
- `--scorer-weight <0..1>` — default `0.5`; `0` skips the scorer, `1` ranks by the scorer alone.
- `--candidate-k <n>` — candidate set to score, default `100`, valid range `1..100`, at least `--top-k`.
- `--scorer` and `--rerank` are mutually exclusive. A missing scorer exits `2`; a failed or
  timed-out scorer warns on stderr and returns the core result.
- `--tokenizer <name>` — use a `weave-<name>` tokenizer for keyword and BM25 terms; the index records
  its identity and search reuses it automatically. A changed tokenizer exits `1` with
  `TOKENIZER_CHANGED` until `weave rebuild --tokenizer <name>` rebuilds the index.
- `--timeout <duration>` — extension timeout, default `5s` (`10s` for a scorer).
- Fuzzy field weights: **title 1.00, description 0.60, body 0.30**.
- BM25 reads the persisted FTS index and semantic mode reads stored embedding spaces for the
  selected `--embedder`; neither has a transient fallback.
- In `--json` mode an empty result exits `1`.

```sh
weave search ~/notes "token rotation"
weave search ~/notes "oauth tokn" --mode fuzzy --top-k 5
weave search ~/notes "security" --mode keyword --json
weave search ~/notes "alpha beta" --mode bm25 --json
weave search ~/notes "token rotation" --rerank keywords --timeout 2s --json
weave search ~/notes "token rotation" --scorer semantic --scorer-weight 0.8 --candidate-k 50 --json
weave search ~/notes "token rotation" --tokenizer stem --json
```

#### Multiple bundle sources

Add sources with a repeatable `--source <alias=path>`; the positional path is always the first
source. Aliases default to the directory name. Search, list and audit merge deterministically
(`score`, then source, then id), targets accept `alias:id`, and ambiguity is an error. Graph and
links stay bundle-scoped. Every source root must be indexed in the selected database; an
unindexed source fails with `BUNDLE_NOT_INDEXED` rather than being parsed transiently.

```sh
weave ingest ~/notes --source work=~/work/notes --strict --db ~/.weave/index.db
weave search ~/notes --source work=~/work/notes "oauth" --db ~/.weave/index.db
weave show ~/notes --source work=~/work/notes work:runbook --db ~/.weave/index.db
```

Spec: [Multiple Bundle Sources](https://github.com/prulloac/weave-docs/blob/main/specs/multi-bundle.md).

#### `weave list`

List concepts, optionally filtered by frontmatter `type`, `tags` and `status`. Filters are
repeatable for `--type` and `--tag`; `--limit` caps the output (default `20`).

```sh
weave list ~/notes
weave list ~/notes --type Concept --tag security
weave list ~/notes --status draft --limit 5 --json
```

#### `weave show`

Show one concept by bundle ID or file path, including type, status, tags, description, backlinks,
outgoing links and body. Encrypted bodies are redacted unless `--decrypt` resolves the key.

```sh
weave show ~/notes concepts/oauth-token-rotation
weave show ~/notes oauth-token-rotation.md --json
weave show ~/notes oauth-token-rotation --decrypt --json
```

#### `weave backlinks`

List the concepts that link to the given concept, showing the source ID and title.

```sh
weave backlinks ~/notes concepts/token-storage
weave backlinks ~/notes concepts/token-storage --json
```

#### `weave path`

Find the shortest path between two concepts with breadth-first search and print the hop sequence.
`--relation` overrides the default traversal set. The default includes `link`, `related`, `imports`,
`declares`, `inherits` and `implements`; `calls` and `references` require an explicit flag.

```sh
weave path ~/notes concepts/oauth-token-rotation concepts/token-storage
weave path ~/notes concepts/oauth-token-rotation concepts/token-storage --json
weave path ~/notes src/main.go src/server.go --relation imports,declares,calls --json
```

#### `weave audit`

Audit the indexed snapshot of a bundle as a knowledge base: conformance failures, missing
keywords, broken links, orphan concepts and index gaps. Intended as a CI quality gate. Run
`ingest` or `sync` first; live working-tree validation happens during writes, not reads.

```sh
weave audit ~/notes --fail-on error --json
weave audit ~/notes --fail-on warning
weave audit ~/notes --verify-keys --json
weave audit ~/notes --format sarif --out audit.sarif
```

`--format sarif` writes a SARIF 2.1.0 log with one result per finding, deterministic ordering and the
same `--fail-on` exit status. `--format sarif` and `--json` are mutually exclusive.

Spec: [Weave Audit](https://github.com/prulloac/weave-docs/blob/main/specs/weave-audit.md).

#### Per-type frontmatter schemas

Opt in to stricter frontmatter by adding `.weave/types/<type>.schema.json`. The base `type` and
`keywords` profile still applies; the schema adds required fields and constraints for that type.

```text
<notes>/.weave/types/
  adr.schema.json
  runbook.schema.json
```

- A strict ingest fails with `TYPE_SCHEMA_INVALID` and names the document and violation.
- `--permissive` downgrades violations to warnings and indexes the document.
- `weave audit` reports the same violations with severity `error`.
- `$ref` may point at another file under `.weave/types`; remote references fail with
  `TYPE_SCHEMA_UNSUPPORTED`.
- Bundles without `.weave/types` behave exactly as before.

Spec: [Per-Type Frontmatter Schemas](https://github.com/prulloac/weave-docs/blob/main/specs/per-type-schemas.md).

#### `weave relate`

Return the bounded graph neighborhood of a concept by depth and direction, as a deterministic
subgraph. `--relation` overrides the default traversal set; `calls` and `references` must be named
explicitly.

```sh
weave relate ~/notes concepts/okf-bundle --depth 2 --direction both --json
weave relate ~/notes concepts/okf-bundle --depth 1 --direction out
weave relate ~/notes src/main.go#main --depth 2 --relation imports,declares,calls --json
```

Spec: [Weave Relate](https://github.com/prulloac/weave-docs/blob/main/specs/weave-relate.md).

#### `weave explain`

Explain a search result: matched keywords, per-field fuzzy contributions, BM25 lexical evidence and
the hybrid score breakdown.

```sh
weave explain ~/notes "oauth tokn" --json
weave explain ~/notes oauth --id concepts/oauth-token-rotation --mode keyword
weave explain ~/notes "alpha beta" --mode bm25 --id concepts/alpha --json
```

Spec: [Weave Explain](https://github.com/prulloac/weave-docs/blob/main/specs/weave-explain.md).

#### `weave ingest`

Load a bundle into the default bundle-scoped database at `~/.weave/index.db`, or into `--db <file>`.
Ingest defaults to permissive; use `--strict` to reject invalid OKF documents. Text-readable bodies
are stored raw; binary blobs use zstd unless `--codec none|<name>` is given. One bundle transaction
writes documents, edges, FTS, search tokens, enrichments, embeddings and artifacts, and commit
makes the snapshot visible to every read and MCP surface. Run `ingest` or `sync` before reading.

```sh
weave ingest ~/notes --permissive --json
weave ingest ~/notes --strict --json
weave ingest ~/notes --strict --db /tmp/notes.db --json
weave ingest ~/notes --strict --with-enricher keywords --json
```

Enrichment results are cached by enricher name, version, optional manifest `cache_key` and the exact
document request. Unchanged documents reuse the stored result without invoking the extension;
`--force` bypasses the cache, and results that wrote workspace files are never reused.

`--dry-run` validates parsing and per-type frontmatter schemas without writing bundle rows, files
or the database file; an existing resolved database is left unchanged.

Specs: [Storage & Sync](https://github.com/prulloac/weave-docs/blob/main/specs/storage-and-sync.md),
[Permissive Ingestion](https://github.com/prulloac/weave-docs/blob/main/specs/permissive-ingestion.md), [Compression](https://github.com/prulloac/weave-docs/blob/main/specs/compression.md).

#### `weave rebuild`

Re-index one bundle's rows without touching other bundles in the shared database. `--codec`
re-encodes binary blobs, so it is also the codec migration path; text-readable bodies stay raw.
`rebuild` also refreshes every derived index (FTS, tokens, fuzzy/hybrid data, privacy predicates and
embeddings) to the current version. Run it when a migrated database reports an incomplete derived
index or after `TOKENIZER_CHANGED`.

```sh
weave rebuild ~/notes --strict --json
weave rebuild ~/notes --codec zstd --json
weave rebuild ~/notes --db ~/.weave/index.db --strict --json
```

Specs: [Storage & Sync](https://github.com/prulloac/weave-docs/blob/main/specs/storage-and-sync.md), [Compression](https://github.com/prulloac/weave-docs/blob/main/specs/compression.md).

#### `weave store`

Store a Markdown knowledge document directly in persistent SQLite without creating a source file or
bundle directory. Supply structured frontmatter fields plus the body; Weave assigns a deterministic
internal ID unless `--id` is given, preserves inline documents across sync/ingest/rebuild, and exports
them as ordinary OKF Markdown. Inline documents are updated by reusing their ID.

```sh
weave store ~/notes --type note --keyword oauth --keyword rotation \
  --title "OAuth token rotation" --content "Rotate signing keys every 30 days." \
  --db ~/.weave/index.db --json
weave store ~/notes --type note --keyword memory --id notes/preference \
  --content "Prefer staging deploys on Tuesdays." --db ~/.weave/index.db
weave export ~/notes --out ./exported --format raw --yes --db ~/.weave/index.db --json
```

- `--type` and at least one `--keyword` are required; `--title`, `--description`, repeatable `--tag`,
  `--status` and `--frontmatter <json>` are optional.
- Inline documents live only in SQLite and require a database. `--no-db` is rejected with the
  migration error; `--workspace` and `--source` are rejected as unrelated flags.
- ID collisions with file-backed, blob or synthetic documents fail with `DOCUMENT_ID_CONFLICT` (exit
  `1`); source-backed documents are never overwritten.
- MCP clients store through `weave_store`, which is enabled by default on single-bundle SQLite
  servers. Start the server with `--read-only` to omit it; `--allow-write` is accepted as a
  deprecated no-op. Workspace and `--source` multi-source servers remain read-only.

Spec: [Stored Knowledge](https://github.com/prulloac/weave-docs/blob/main/specs/stored-knowledge.md).

#### `weave sync`

Incrementally update one bundle from SHA-256 content hashes: add, update, remove and skip documents,
with cascading edge reconciliation. The database must already exist and contain the bundle; a
missing database exits `2` with `INVALID_REQUEST` and an unindexed bundle exits `1` with
`BUNDLE_NOT_INDEXED`. Updated binary documents keep their stored body codec unless `--codec` is
given; text-readable bodies stay raw. Sync writes a fresh derived-index version and increments the
bundle generation with each committing change.

```sh
weave sync ~/notes --json
weave sync ~/notes --strict --json
weave sync ~/notes --db /tmp/notes.db --json
weave sync ~/notes --codec zstd --json
weave sync ~/notes --with-enricher keywords --json
weave sync ~/notes --db ~/.weave/index.db --watch --json --events
```

`--watch` requires an indexed bundle and an explicit `--db`. The first sync prints one result, then
the process watches for changes with `fsnotify` and falls back to polling every 500 ms when the
event backend is unavailable or fails; with `--json --events`, later syncs are emitted as JSONL
events. SIGINT/SIGTERM exits cleanly.

Specs: [Storage & Sync](https://github.com/prulloac/weave-docs/blob/main/specs/storage-and-sync.md), [Watch Mode](https://github.com/prulloac/weave-docs/blob/main/specs/watch-mode.md).

#### `weave mv`

Move or rename one Markdown document inside a bundle and rewrite the relative links, images and
`related` ids that name its old path. Link fragments, link titles, root-relative targets and
reference definitions are preserved. Fenced code, inline code, HTML comments, external URLs and
links that already point at the destination are untouched, as are prose, other frontmatter
(including Markdown-looking links inside frontmatter), asset bytes and encrypted bodies. Quoted
`related` entries keep their quoting style.

```sh
weave mv ~/notes notes/old.md notes/archive/old.md --json
weave mv ~/notes notes/old.md notes/archive/old.md --dry-run --json
```

Paths are bundle-relative POSIX paths ending in `.md`; directories, symlinks and cross-bundle paths
are refused. Inline documents stored in SQLite cannot be moved. An existing destination fails with
`DESTINATION_EXISTS`, and a missing source fails with `CONCEPT_NOT_FOUND`. `--dry-run` reports the
same rewrites without writing. When `--db` resolves to an existing index that contains the bundle,
the index updates in one transaction after the files move; an index failure restores every file and
reports `MOVE_FAILED`. Without an existing index the move still succeeds without creating a
database, and the next `ingest` or `sync` indexes the new path.

Spec: [Document Move](https://github.com/prulloac/weave-docs/blob/main/specs/document-move.md).

#### `weave export`

Reconstruct bundle files from the index.

```sh
weave export ~/notes --out ./export --format raw --yes --json
weave export ~/notes --out ./export --format encrypted --key-id export-2026 --json
```

- `raw` writes plaintext after confirmation (`--yes` for automation) and reports tokenized/hashed
  documents that cannot be reversed. Missing keys abort before writing.
- `encrypted` re-encrypts every body with `--key-id` and sets `privacy.encoded: true`; the result is a
  re-ingestable OKF bundle that never exposes plaintext.
- Targets may not overlap the source; non-empty targets require `--force`, and a foreign
  `weave-export.json` marker is refused without `--force`.
- `weave-export.json` is written last as the completion marker and records per-blob metadata in
  `blob_documents`.
- Missing or corrupt stored codecs abort export before writing any target or completion marker.

Spec: [Bundle Export](https://github.com/prulloac/weave-docs/blob/main/specs/bundle-export.md).

#### `weave embeddings`

Inspect, rebuild or drop the embedding spaces used by `--mode semantic`.

```sh
weave embeddings list ~/notes --json
weave embeddings rebuild ~/notes --model nomic-embed-text --with-embedder ai --db ~/.weave/index.db
weave embeddings drop ~/notes --model nomic-embed-text --keep-source --db ~/.weave/index.db
```

- Embeddings are durable and scoped by model, dimension and metric.
- `--keep-source` drops only the `vec0` index; rebuild re-inserts from stored vectors.
- `ingest`, `sync` and `rebuild` write embeddings with `--with-embedder <name>`.

Spec: [Embeddings](https://github.com/prulloac/weave-docs/blob/main/specs/embeddings.md).

#### `weave codecs`

List built-in and extension-provided body codecs.

```sh
weave codecs list ~/notes --json
```

- `zstd` is built in; `none` stores bytes unchanged.
- LZ4 and other algorithms come from `weave-codec-<name>` extensions.

Spec: [Codec Extensions](https://github.com/prulloac/weave-docs/blob/main/specs/codec-extensions.md).

#### `weave workspace`

Create or inspect a durable workspace manifest and its index.

```sh
weave workspace init ~/weave-workspace
weave workspace show --workspace ~/weave-workspace --json
weave workspace path --workspace ~/weave-workspace
```

- The manifest is `weave.workspace.yaml`; the default index is `<workspace>/.weave/index.db`.
- `ingest`, `rebuild` and `sync` accept `--workspace` instead of a bundle path.
- Only one writer may hold the index; a second writer reports `INDEX_LOCKED`.

Spec: [Workspace and Source Registry](https://github.com/prulloac/weave-docs/blob/main/specs/workspace.md).
Guide: [Connect an agent over MCP](docs/guides/workspace-mcp.md).

#### `weave source`

Register, remove, inspect or compare workspace bundle sources.

```sh
weave source add notes ~/notes --workspace ~/weave-workspace
weave source list --workspace ~/weave-workspace --json
weave source show notes --workspace ~/weave-workspace --json
weave source diff core --workspace ~/weave-workspace --from v0.1.0 --to main --json
weave source diff core --workspace ~/weave-workspace --from v0.1.0 --to main --format patch
weave source remove work --workspace ~/weave-workspace --prune
```

- Aliases must match `[a-z0-9][a-z0-9-]*`; `contract`, `weave` and `workspace` are reserved.
- `add` writes the manifest and indexes the source; `--prune` deletes index rows on remove.
- Source status is `active`, `indexing`, `degraded` or `removed`; only `active` and `degraded`
  sources are served.
- `diff` compares two provider-resolved refs. Providers declare the `diff` capability; a provider
  without it is `SOURCE_UNSUPPORTED`. `--format patch` writes unified hunks, `--path` filters
  changed paths, and `--out` writes the patch atomically. Binary changes carry no hunks.

Specs: [Workspace and Source Registry](https://github.com/prulloac/weave-docs/blob/main/specs/workspace.md),
[Source Snapshot Diff](https://github.com/prulloac/weave-docs/blob/main/specs/source-diff.md).

#### Privacy directives

Declare per-document policies in frontmatter or protect inline spans with HTML comments. Weave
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
Root token: <!-- weave:encrypt key_id="ops-prod-key" -->sec_live_994821a8f9<!-- /weave:encrypt -->
```

Keys resolve from `WEAVE_KEY_<KEY_ID>` then `.weave/security.yaml`; key material is never stored.

```sh
WEAVE_KEY_OPS_PROD_KEY=... weave ingest ~/notes --db ~/.weave/index.db --strict
weave show ~/notes secret --decrypt --json
weave audit ~/notes --verify-keys --json
```

Spec: [Privacy Directives](https://github.com/prulloac/weave-docs/blob/main/specs/privacy-directives.md).

#### External crypto providers

The built-in `local` provider reads keys from `WEAVE_KEY_*` and `.weave/security.yaml`. External
providers are `weave-crypto-<name>` extensions selected by `.weave/crypto.yaml` or `--provider`:

```yaml
# .weave/crypto.yaml
default_provider: vault
providers:
  vault:
    binary: weave-crypto-vault
```

```sh
weave ingest ~/notes --db ~/.weave/index.db --provider vault
weave show ~/notes secret --db ~/.weave/index.db --decrypt --provider vault
weave audit ~/notes --db ~/.weave/index.db --verify-keys
```

Providers receive key ids only, return ciphertext and key versions, and are validated against their
`--capabilities` handshake. Failures abort writes with `PRIVACY_KEY_UNAVAILABLE` (exit `3`).

Spec: [External Crypto Providers](https://github.com/prulloac/weave-docs/blob/main/specs/external-crypto-providers.md).

#### `weave extensions`

List executable `weave-<name>` extensions from `<path>/.weave/bin/` and `$PATH`. Enrichers run
during writes with `--with-enricher`, rerankers during search with `--rerank`; both speak
`weave.cli/v1` JSON over stdin/stdout. `weave extensions new` scaffolds an extension with its
manifest and canonical fixtures, `weave extensions check` validates one extension against the
protocol contract, `weave extensions trust` manages bundle-local trust, and `weave extensions data`
reads and garbage-collects opaque artifacts published by extensions.

```sh
weave extensions list ~/notes --json
weave extensions list ~/notes --short
weave extensions new --role enrichment keywords
weave extensions check ai ~/notes --json
weave extensions check codec-lz4 ~/notes --timeout 30s
weave extensions trust ai ~/notes
weave extensions trusted --json
weave extensions untrust ai
weave extensions data list ~/notes --extension images --json
weave extensions data get ~/notes images assets/architecture.png --out architecture.png --json
weave extensions data gc ~/notes --dry-run --json
weave ingest ~/notes --db ~/.weave/index.db --with-enricher keywords --json
weave search ~/notes "token rotation" --rerank keywords --json
```

- Bundle-local extensions win over `$PATH` entries with the same name.
- A bundle-local extension runs only after `weave extensions trust <name> <path>` records its
  absolute path and SHA-256 in `~/.weave/trust.yaml` (or `$WEAVE_HOME/trust.yaml`). Untrusted ones are skipped with a warning when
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
- [Build a Weave extension](docs/guides/extension-authoring.md) covers the manifest, transport, roles,
  trust, requirements, conformance and a complete shell enricher.
- Rerank blends `0.5 * core + 0.5 * rerank` and falls back to core order on failure.
- Default timeout is `5s`; override with `--timeout`.
- `extensions new --role <role> <name>` creates `./<name>` (or `--out <dir>`) with an executable
  `weave-<name>`, manifest, and canonical request/response fixtures. Existing targets are refused;
  `--force` is not supported. Codec scaffolding is out of scope for this command.
- `extensions check` reads the manifest, evaluates `requires`, then runs one canned request per
  declared role. It never reads or writes bundle documents. A failed check exits `1`; an unknown
  extension exits `2`. Codecs are checked as `codec-<name>` and round-trip fixed bytes.
- `extensions data get` writes exact bytes to `--out`; `--force` replaces an existing file.
- `extensions data gc` removes blobs with no metadata row; `--dry-run` reports only.

Specs: [Extension Subprocess IPC](https://github.com/prulloac/weave-docs/blob/main/specs/extension-ipc.md),
[Extension Data API](https://github.com/prulloac/weave-docs/blob/main/specs/extension-data.md).

#### `weave-ai`

The reference AI extension lives in [`prulloac/weave-ai`](https://github.com/prulloac/weave-ai).
It enriches writes and reranks searches. Install it with
`go install github.com/prulloac/weave-ai@latest` or a release archive, put it on `$PATH` or the
bundle's `.weave/bin/`, then use it like any extension:

```sh
weave-ai --describe              # provider, endpoint and consent; never the key
weave ingest ~/notes --db ~/.weave/index.db --with-enricher ai
weave search ~/notes "token rotation" --rerank ai
```

- Providers: `ollama` (default, `http://127.0.0.1:11434`), `openai`, `gemini`.
- Config: `<bundle>/.weave/ai.yaml` or `WEAVE_AI_CONFIG`; env overrides `WEAVE_AI_*`.
- Core redacts encrypted/tokenized/hashed bodies before IPC; `privacy.ai.send: true` opts a
  document in to sending its body.
- `weave-ai --describe` prints the provider, model, endpoint and consent rule; it never prints the
  API key value.
- Model or provider failures degrade to core results with a warning.

Spec: [Weave AI Extension](https://github.com/prulloac/weave-docs/blob/main/specs/weave-ai-plugin.md).

#### `weave mcp`

Serve MCP tools and resources over stdio or TCP from SQLite. Bundle mode requires a SQLite
database: pass `--db <file>`, or configure `db` in the config file or `WEAVE_DB`. The built-in CLI
default `~/.weave/index.db` does not implicitly enable bundle MCP persistence; if no database is
configured, startup exits `2` with `INVALID_REQUEST` telling you to pass `--db` or configure `db`,
and to ingest first. Workspace mode uses the workspace manifest `index` unless `--db` overrides it.
There is no in-memory server mode. `--watch` keeps the persisted index current so tool and resource
reads see edits without a restart; bundle `--watch` requires an explicit `--db`. Single-bundle
servers expose inline SQLite writes (`weave_store`) by default; workspace and multi-source servers
remain read-only.

```sh
weave ingest ~/notes --strict --db ~/.weave/index.db
weave mcp --bundle ~/notes --db ~/.weave/index.db --stdio
weave mcp --bundle ~/notes --db ~/.weave/index.db --listen 127.0.0.1:7331 --token secret
weave mcp --bundle ~/notes --source work=~/work/notes --db ~/.weave/index.db --watch
weave mcp --workspace ~/weave-workspace --watch --stdio
```

Ingest every source into the selected database before serving it, for example
`weave ingest ~/notes --source work=~/work/notes --strict --db ~/.weave/index.db`.

- Without a database in bundle mode, startup fails before serving with exit `2`; there is no
  in-memory or transient fallback.
- `--source` adds bundle sources; every source must be indexed in the selected database and tools
  accept an optional `source` alias; resources expose `weave://source/<alias>/...`.
- `--workspace` serves a workspace manifest read-only from the manifest index (or `--db` override);
  `--watch` acquires the writer lock, watches the manifest and every active source root, reconciles
  added and removed sources without restarting the server and keeps serving the previous healthy set
  on failure.
- `--watch` with a held writer lock reports `INDEX_LOCKED` and exits `1`; non-watch readers are
  unaffected. Manifest-removed aliases are marked `removed`; sources whose first index fails stay
  `indexing` and are not served.
- Encrypted bodies are redacted by default; `--allow-sensitive` decrypts `weave_show` and concept
  and source resources without making encrypted documents searchable.
- Default tool surface: `weave_search`, `weave_explain`, `weave_show`, `weave_list`,
  `weave_graph`, `weave_audit`, plus `weave_store` on write-enabled single-bundle servers.
  `weave_graph` takes `operation` `neighbors` (default), `path` or `backlinks`. Legacy tools
  (`weave_relate`, `weave_path`, `weave_backlinks`, `weave_sources`, `weave_contract`) remain
  callable aliases but are no longer advertised in `tools/list`.
- Resources include `weave://bundle/{index,stats}`, `weave://workspace/{sources,concepts,stats}`
  (`weave://workspace/sources` returns `[]` on a plain bundle and source entries for `--source`),
  `weave://contract`, and templates for concepts, blobs, graph neighborhoods, source-scoped
  variants and extension data.
- `--read-only` omits `weave_store` and rejects store calls with `INVALID_REQUEST`;
  `--allow-write` is accepted as a deprecated compatibility no-op.
- `--no-db` is rejected with the migration error; `config` containing `no_db` or `WEAVE_NO_DB` set
  fails startup with `CONFIG_INVALID` (exit `2`).
- Without `source`, tools merge sources and reject ambiguous targets.

Specs: [MCP Server](https://github.com/prulloac/weave-docs/blob/main/specs/mcp-server.md), [Watch Mode](https://github.com/prulloac/weave-docs/blob/main/specs/watch-mode.md),
[Multiple Bundle Sources](https://github.com/prulloac/weave-docs/blob/main/specs/multi-bundle.md),
[Workspace and Source Registry](https://github.com/prulloac/weave-docs/blob/main/specs/workspace.md).

#### `weave version`

Print the binary version and the contract it targets.

```sh
weave version
weave version --json
```

## Troubleshooting

| Symptom | Cause and fix |
| --- | --- |
| `INVALID_REQUEST: --no-db was removed; Weave always uses SQLite...` (exit `2`) | `--no-db` is no longer accepted by any command. Pass `--db <file>` or use the configured/default database, and run `weave ingest <path>` or `weave sync <path>` before reading. |
| `CONFIG_INVALID: WEAVE_NO_DB was removed...` (exit `2`) | Unset `WEAVE_NO_DB` and ingest/sync the bundle before reading. `WEAVE_NO_DB` is no longer in the environment key set. |
| `CONFIG_INVALID: config key "no_db" was removed...` (exit `2`) | Remove `no_db` from your config file, including `no_db: false`; it is not silently ignored. `weave config get no_db` is an unknown key, and `config init` no longer writes it. |
| `INVALID_REQUEST: database does not exist: ...` (exit `2`) | The selected database file is missing. Reads and `sync` never create it; run `weave ingest <path>` (or point `--db`/`WEAVE_DB`/`db` at an existing database). |
| `BUNDLE_NOT_INDEXED` (exit `1`) | The database exists but the bundle (or one `--source` root) is not indexed. Run `weave ingest <path>` for that bundle/root. |
| `INVALID_REQUEST: bundle derived index incomplete: bundle <path>; run: weave rebuild <path>` (exit `2`) | The database was migrated from an older schema or its derived index marker is outdated/incomplete. Reads refuse to fall back; run `weave rebuild <path>` (with the same `--db`) before serving. |
| `unsupported database schema version` (exit `2`) | The database schema is newer than this binary supports. Upgrade Weave; older schema versions migrate forward automatically. |
| `TOKENIZER_CHANGED` (exit `1`) | The tokenizer identity recorded in SQLite differs from the installed extension version or `--tokenizer`. Run `weave rebuild <path> --tokenizer <name>`. |
| MCP bundle startup exits `2` | Bundle MCP requires `--db`, configured `db` or `WEAVE_DB`; the built-in `~/.weave/index.db` default does not implicitly enable it. Workspace MCP uses the manifest `index` unless `--db` overrides it. |
| `--watch requires --db` (exit `2`) | `weave sync --watch` and bundle `weave mcp --watch` require an explicit `--db`; workspace watch uses the manifest index. |

Migration examples:

```sh
# before (removed)
weave search ~/notes "token rotation" --no-db

# now
weave ingest ~/notes --strict --db ~/.weave/index.db
weave search ~/notes "token rotation" --db ~/.weave/index.db
```

If a config file or CI environment still sets `no_db` or `WEAVE_NO_DB`, remove it first, then run
`weave ingest <path>` (or `weave sync <path>`) against the database you intend to read.

## OKF Bundles

Weave consumes OKF v0.2 bundles. The Weave profile requires:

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
go test ./cmd/weave -run '^TestSmoke$'
go test ./engine/okf -run '^$' -fuzz FuzzExtractFrontmatter -fuzztime=5s
go build ./cmd/weave
go run ./cmd/docs-lint
./scripts/verify.sh
```

Project documentation (roadmap, backlog, specs, architecture, ADRs) lives in the sibling
[weave-docs](https://github.com/prulloac/weave-docs) repository; run its
[documentation checks](https://github.com/prulloac/weave-docs/blob/main/AGENTS.md) there.

Regenerate the contract goldens:

```sh
go run ./cmd/contract-export
```

Calibration corpus: `engine/search/testdata/calibration.json`.

Benchmarks:

```sh
go run ./benchmarks/corpus/gen -out benchmarks/corpus
go build -o /tmp/weave ./cmd/weave
go run ./cmd/bench -corpus benchmarks/corpus/10k -scenario all -weave /tmp/weave
```

See the [performance baseline](https://github.com/prulloac/weave-docs/blob/main/architecture/performance.md) and
[benchmark harness](benchmarks/README.md).

## Project Structure

```text
cmd/weave/              CLI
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
engine/extensions/       weave-<name> discovery and weave.cli/v1 transport
release/                 release archives, checksums and build info
mcp/                    MCP tool descriptors, resources and in-process dispatch
watch/                  event-driven watcher with polling fallback over incremental sync
engine/nav/             list, show, backlinks, path
engine/operations/      transport-neutral envelopes
docs/                   user guides and BDD behavior scenarios
```

Project documentation (roadmap, backlog, specifications, architecture, ADRs, knowledge and style)
lives in the sibling `weave-docs` repository.

## Documentation

User documentation lives in this repository; project documentation lives in
[weave-docs](https://github.com/prulloac/weave-docs).

- [Documentation index](docs/README.md)
- [Specifications](https://github.com/prulloac/weave-docs/blob/main/specs/README.md)
- [Behavior scenarios](docs/bdd/README.md)
- [Architecture](https://github.com/prulloac/weave-docs/blob/main/architecture/index.md)
- [Architecture decisions](https://github.com/prulloac/weave-docs/blob/main/architecture/adr/README.md)
- [Roadmap](https://github.com/prulloac/weave-docs/blob/main/ROADMAP.md)
- [Backlog](https://github.com/prulloac/weave-docs/blob/main/backlog.md)

## Issues

This repository is the only issue tracker for Weave. Report defects and documentation errors with
the issue forms; security reports use
[private vulnerability reporting](https://github.com/prulloac/weave/security/advisories/new). Feature
requests are roadmap decisions, not issues. The triage policy and the 30-day 1.0 stability gate are
in [1.0 Stability Gate and Issue Policy](https://github.com/prulloac/weave-docs/blob/main/specs/stability-gate.md).

## License

Weave is released under the [MIT License](LICENSE). Third-party notices are in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
