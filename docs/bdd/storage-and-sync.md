# BDD: SQLite Storage Foundation

Human-readable behavior cases for the mandatory SQLite storage foundation.

**Spec reference:** [storage-and-sync.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/storage-and-sync.md)
**Go tests:** `cmd/kumonosu/storage_bdd_test.go`, `storage/sqlite/schema_v15_test.go`,
`storage/sqlite/schema_v14_test.go`, `storage/sqlite/schema_v13_test.go`,
`engine/operations/operations_test.go`, `engine/operations/read_cache_test.go`

Incremental `sync` and watch mode are out of scope for this slice.

All scenarios use `--strict`; permissive mode is covered by its own BDD suite. Every knowledge read
and write uses SQLite; there is no transient or in-memory mode.

---

## Feature: Ingest Into the Default Database

As a knowledge worker, I want my bundle indexed once so that reads do not reparse Markdown.

### Scenario: Ingest creates the default database

- **Given** an OKF bundle with three concepts and three edges
- **When** I run `kumonosu ingest <bundle> --json`
- **Then** the process exits `0`
- **And** the report names `$HOME/.kumonosu/index.db`
- **And** the report names the absolute bundle root
- **And** the report contains `documents: 3`, `edges: 3`
- **And** the default database file exists

### Scenario: Repeated ingest is idempotent

- **Given** a bundle already ingested into the default database
- **When** I run `kumonosu ingest <bundle> --json` again
- **Then** the document and edge counts are unchanged
- **And** a database-backed `parse` still returns exactly three concepts

### Scenario: Ingest never writes into the source bundle

- **Given** a copied bundle with known file contents
- **When** I run `kumonosu ingest <bundle> --json`
- **Then** every source file remains byte-identical
- **And** no `.kumonosu` directory is created inside the bundle

---

## Feature: SQLite Is Mandatory

As a CLI user, I want every read to use the database so that reads never reparse Markdown.

### Scenario: A read uses the database after the sources are removed

- **Given** a bundle ingested into the default database
- **When** I delete the source directory
- **And** I run `kumonosu parse <bundle> --json`
- **Then** the process exits `0`
- **And** the result still contains three concepts
- **And** the command does not reparse Markdown sources

### Scenario: Removed `--no-db` is rejected with migration guidance

- **When** I run `kumonosu parse <bundle> --no-db --json`
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** the message says `--no-db was removed` and names SQLite and `kumonosu ingest`
- **And** no database is opened or created

Executable coverage: `TestNoDBFlagRejectedAcrossCommands`, `TestStorageBehavior`.

### Scenario: `--db` overrides the default path

- **Given** a custom database path
- **When** I run `kumonosu ingest <bundle> --db <custom> --json`
- **Then** the report names the custom path
- **And** the custom database exists
- **And** the default database does not exist
- **When** I run `kumonosu parse <bundle> --db <custom> --json`
- **Then** the result contains three concepts

### Scenario: Rebuild preserves database-backed search results

- **Given** a bundle ingested into the default database
- **When** I run `kumonosu search <bundle> alpha --json`
- **And** I run `kumonosu rebuild <bundle> --strict --json`
- **And** I run `kumonosu search <bundle> alpha --json` again
- **Then** both search responses are identical

---

## Feature: The Database Can Hold Multiple Bundles

As a user with several projects, I want one index database without projects overwriting each other.

### Scenario: Two bundles coexist

- **Given** bundle A with three concepts and bundle B with two concepts
- **When** I ingest both into the default database
- **Then** a database-backed `parse` of A returns three concepts
- **And** a database-backed `parse` of B returns two concepts

### Scenario: Re-ingesting one bundle leaves the other intact

- **Given** bundles A and B already ingested
- **When** I ingest A again
- **Then** a database-backed `parse` of B still returns two concepts

### Scenario: Rebuild only affects its bundle

- **Given** bundles A and B already ingested
- **When** I run `kumonosu rebuild <bundle A> --json`
- **Then** the rebuild report contains three documents and three edges
- **And** a database-backed `parse` of B still returns two concepts

---

## Feature: Schema Migration and Derived Index

### Scenario: New databases use schema v15 with derived-index marker and generation

- **Given** a new SQLite database
- **Then** `PRAGMA user_version` is `15`
- **When** I ingest a bundle
- **Then** its `derived_index_version` equals the current derived-index version
- **And** its `generation` is at least `1`

Executable coverage: `TestSchemaV14DerivedIndexMarkerColumn`,
`TestSchemaV15BundleGenerationColumn`.

### Scenario: Migrated v13 databases require a rebuild before serving

- **Given** a schema v13 database containing an indexed bundle
- **When** the current binary opens it
- **Then** the schema migrates through v14 to v15
- **And** the existing bundle records `derived_index_version` `0`
- **And** bundle reads fail with an incomplete derived-index error naming the bundle and `kumonosu rebuild`
- **When** I run `kumonosu rebuild <bundle> --strict`
- **Then** the marker is current and reads return the bundle

Executable coverage: `TestMigrateV13ToV14MarksBundlesIncomplete`,
`TestMigrateV14ToV15AddsGeneration`, `TestSchemaV13DropsVocabularyAndAddsIndexes`,
`TestSchemaV12OriginMigration`.

### Scenario: Every write path sets the marker and increments generation

- **Given** an indexed bundle whose marker was reset to `0`
- **When** `ingest`, `rebuild`, `sync` or inline `store` writes the bundle
- **Then** the bundle records the current derived-index version
- **And** the completeness check succeeds
- **And** committed bundle writes advance the generation

Executable coverage: `TestDerivedIndexWritePathsSetMarker`,
`TestBundleGenerationWritePaths`.

### Scenario: Incomplete derived indexes fail reads with a rebuild hint

- **Given** an indexed bundle whose derived-index marker is outdated
- **When** I run search or explain against it
- **Then** the failure reports `INVALID_REQUEST` naming the bundle and `kumonosu rebuild`
- **And** no in-memory or transient search fallback runs

Executable coverage: `TestSearchIndexUnavailableReturnsRebuildHint`,
`TestDerivedIndexIncompleteRejectsReads`.

### Scenario: Newer database schema versions are refused

- **Given** a database whose schema version is newer than the binary supports
- **When** the binary opens it
- **Then** it fails with an unsupported database schema version error
- **And** it does not downgrade or rewrite the database

Executable coverage: `TestSchemaV12OriginMigration`.

---

## Feature: Explicit Persistence Errors

### Scenario: Missing database is a usage error

- **Given** a database path that does not exist
- **When** I run `kumonosu parse <bundle> --db <missing> --json`
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** no database file is created

Executable coverage: `TestStorageBehavior`, `TestMissingDatabaseFailsReads`.

### Scenario: Unindexed bundle is reported explicitly

- **Given** bundle A ingested into the default database
- **And** bundle B not ingested
- **When** I run `kumonosu parse <bundle B> --json`
- **Then** the process exits `1`
- **And** the failure envelope reports `BUNDLE_NOT_INDEXED`

### Scenario: `--no-db` is rejected even with `--db`

- **Given** a custom database path
- **When** I run `kumonosu parse <bundle> --db <file> --no-db --json`
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** stderr says `--no-db was removed` and names SQLite

Executable coverage: `TestStorageBehavior`.

### Scenario: Ingest rejects `--no-db`

- **When** I run `kumonosu ingest <bundle> --no-db --json`
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** stderr says `--no-db was removed` and names SQLite

Executable coverage: `TestStorageBehavior`.

### Scenario: Invalid root is rejected

- **When** I run `kumonosu ingest <missing-root> --json`
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_ROOT`
