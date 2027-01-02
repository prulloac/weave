# BDD: Embeddings and Semantic Search

Human-readable behavior cases for durable embeddings, per-space `vec0` indexes and semantic search.

**Spec reference:** [embeddings.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/embeddings.md)
**Go tests:** `cmd/kumonosu/embeddings_bdd_test.go`, `storage/sqlite/embeddings_test.go`, `storage/sqlite/vec_test.go`

Embeddings are derived, durable data. `kumonosu-ai` provides vectors; core owns spaces, indexes, search
and lifecycle. Existing keyword, fuzzy, hybrid and BM25 behavior is unchanged.

---

## Feature: Embedding Generation

### Scenario: Text documents are embedded

- **Given** a Markdown document and an embedder returning a vector
- **When** I run `kumonosu ingest <path> --with-embedder ai`
- **Then** the document has a stored embedding for the returned model
- **And** the embedding has the returned dimension

### Scenario: Image OCR and description are embedded

- **Given** an indexed image with OCR text and a description
- **When** I ingest it with the image enricher and an embedder
- **Then** the embedder receives the searchable text
- **And** the image has an embedding in the same text space as Markdown documents

### Scenario: Sync re-embeds changed documents

- **Given** an indexed document with an embedding
- **When** the source changes and I run `kumonosu sync --with-embedder ai`
- **Then** the embedding is replaced for the new content hash
- **And** semantic search returns the updated document

### Scenario: Sync without an embedder marks embeddings stale

- **Given** an indexed document with an embedding
- **When** the source changes and I run `kumonosu sync` without `--with-embedder`
- **Then** the old embedding remains
- **And** `kumonosu audit` reports it as stale

### Scenario: Embedding failure does not fail the write

- **Given** an embedder that times out or returns malformed JSON
- **When** I ingest a document
- **Then** the document is stored
- **And** no embedding is stored
- **And** the report counts one warning

### Scenario: A document can belong to multiple models

- **Given** two embedders or two model runs for the same document
- **When** both complete
- **Then** the document has one embedding row per model
- **And** each model has its own embedding space

---

## Feature: Spaces and Indexes

### Scenario: A new model creates a new space

- **Given** no index for model `model-a`
- **When** the first `model-a` embedding is stored
- **Then** a registry entry exists for `model-a`
- **And** a `vec0` table exists for its dimension
- **And** a second model creates a separate table

### Scenario: Same document key in two bundles does not collide

- **Given** `notes/cat.png` and `work/cat.png` in two bundles
- **When** both are embedded in the same space
- **Then** both rows exist
- **And** semantic search scoped to one bundle returns only its document

### Scenario: Dynamic creation is idempotent

- **Given** two concurrent embed writes for the same new model
- **When** both create the space
- **Then** one registry row and one `vec0` table exist
- **And** both embeddings are stored

### Scenario: The source table is authoritative

- **Given** a populated embedding space
- **When** I remove its `vec0` table and rebuild
- **Then** the space is repopulated from `document_embeddings`
- **And** semantic results match the pre-rebuild results
- **And** rebuilding without source vectors fails with an actionable error

Executable coverage: `TestRebuildEmbeddingSpaceRecreatesMissingTable`, `TestEmbeddingRebuildRecreatesMissingTableCLI`,
`TestRebuildEmbeddingSpaceRequiresSources`.

---

## Feature: Semantic Search

### Scenario: Semantic search ranks by cosine similarity

- **Given** three documents with embeddings
- **When** I run `kumonosu search <path> "<query>" --mode semantic`
- **Then** results are ordered by descending semantic score
- **And** each result includes `semantic_score`, `embedding_model` and `embedding_dim`
- **And** the query is embedded by the same model

### Scenario: Missing embedder fails semantic mode only

- **Given** no embedder is installed
- **When** I run `--mode semantic`
- **Then** the command fails with an actionable error
- **And** `--mode keyword`, `fuzzy`, `hybrid` and `bm25` still work

### Scenario: Missing space fails semantic mode

- **Given** an embedder configured for a model with no documents
- **When** I run `--mode semantic`
- **Then** the command fails with a clear missing-index error

### Scenario: Removed `--no-db` is rejected for semantic search

- **When** I run `kumonosu search <path> alpha --mode semantic --no-db --json`
- **Then** the command exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** stderr says `--no-db was removed` and names SQLite

Executable coverage: `TestNoDBFlagRejectedAcrossCommands`.

Semantic search reads durable embeddings and `vec0` spaces stored in SQLite; it has no transient
fallback.

### Scenario: Scores are deterministic

- **Given** the same query, embeddings and model
- **When** I run the search twice
- **Then** both JSON responses are identical
- **And** scores are rounded consistently with other search modes

---

## Feature: Model Changes

### Scenario: Changing dimensions creates a new space

- **Given** an active model at dimension 768
- **When** I switch to a model at dimension 1536
- **Then** a new space is created
- **And** the old space is untouched
- **And** search uses the newly active model

### Scenario: Rebuild backfills a new model

- **Given** documents with existing embeddings
- **When** I run `kumonosu embeddings rebuild --model <new> --with-embedder ai`
- **Then** each document receives an embedding for the new model
- **And** the old model remains available until dropped
- **And** removed or empty documents leave no stale source or `vec0` rows

Executable coverage: `TestRebuildNewModelWithEmbedder`, `TestReembedBundleClearsStaleRows`.

### Scenario: Stale embeddings are reported

- **Given** a document whose content hash changed
- **When** I run `kumonosu audit`
- **Then** its embedding is reported as stale
- **And** rebuilding refreshes it

---

## Feature: Lifecycle and Consistency

### Scenario: Delete removes embedding and index rows

- **Given** a document with an embedding
- **When** the document is deleted through sync, ingest or inline removal
- **Then** its `document_embeddings` row is gone
- **And** its `vec0` row is gone
- **And** semantic search no longer returns it
- **When** a source is pruned
- **Then** its bundles, source embeddings and `vec0` rows are gone

Executable coverage: `TestEmbeddingSyncDeleteCleansVec0`, `TestEmbeddingCleanupOnIngestRemoval`,
`TestStoreInlineUpsertUpdatesIndexesAndCleansStaleRows`, `TestPruneSourceCleansVec0`.

### Scenario: A failed index write rolls back the document

- **Given** an index write failure
- **When** I ingest or sync the document
- **Then** the document write is rolled back
- **And** the source and index remain consistent

### Scenario: Rebuild and drop are explicit

- **When** I run `kumonosu embeddings list --json`
- **Then** each space reports model, dimension, metric, table and row count
- **When** I run `kumonosu embeddings rebuild --model <model>`
- **Then** the index is rebuilt from source
- **When** I run `kumonosu embeddings drop --model <model> --keep-source`
- **Then** the index is removed
- **And** the durable embeddings remain

### Scenario: One bundle's drop does not remove a shared space

- **Given** two bundles embedding the same model into one space
- **When** I run `kumonosu embeddings drop --model <model>` for one bundle
- **Then** only that bundle's source and index rows are removed
- **And** the other bundle's semantic search still works
- **And** the space table and registry row remain

### Scenario: Existing search modes are unaffected

- **Given** a bundle with and without embeddings
- **When** I run `--mode keyword`, `fuzzy`, `hybrid` or `bm25`
- **Then** results and calibration are unchanged
