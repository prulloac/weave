# BDD: Stored Knowledge

Human-readable behavior cases for direct writes of internally stored Markdown knowledge through the
CLI and MCP.

**Spec reference:** [stored-knowledge.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/stored-knowledge.md)
**Go tests:** `cmd/kumonosu/stored_knowledge_bdd_test.go`, `cmd/kumonosu/output_schema_bdd_test.go`, `mcp/stored_knowledge_test.go`

Stored documents live only in SQLite. Storing always requires a SQLite database, never creates or
edits bundle files, and has no non-persistent mode. Delete, workspace/git sources and binary
knowledge blobs are out of scope.

---

## Feature: Storing Structured Knowledge

### Scenario: Storing structured fields creates an inline document

- **Given** an empty database and a bundle root that does not exist on disk
- **When** I run `kumonosu store <bundle> --type note --keyword alpha --keyword beta --content "# Alpha" --title "Alpha note" --description "A stored note" --tag topic --status draft --frontmatter '{"owner":"team"}' --db <file> --json`
- **Then** the process exits `0`
- **And** the result reports `created`
- **And** the result contains a non-empty generated `id`
- **And** `show` returns the stored `type`, `keywords`, `title`, `description`, `tags`, `status`,
  extra `frontmatter` and body
- **And** no bundle directory or document file is created on disk

Executable coverage: `TestStoredKnowledgeCreateStructuredDocument`, `TestStoredKnowledgeHumanOutput`, `TestJSONOutputValidatesSchemas`.

### Scenario: Optional fields may be omitted

- **Given** a valid `--type`, at least one `--keyword` and `--content`
- **When** I run `kumonosu store` without `--id`, `--title`, `--description`, `--tag`, `--status` or
  `--frontmatter`
- **Then** the process exits `0`
- **And** the document is stored and created with the required fields intact

Executable coverage: `TestStoredKnowledgeOptionalFieldsAndEmptyContent`.

### Scenario: Missing or invalid type is rejected

- **When** I run `kumonosu store` without `--type` or with an empty `--type`
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** no document, keyword, link or edge is written

Executable coverage: `TestStoredKnowledgeRejectsMissingOrInvalidType`.

### Scenario: Missing or empty keywords are rejected

- **When** I run `kumonosu store` without `--keyword` or with an empty keyword
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** nothing is written

Executable coverage: `TestStoredKnowledgeRejectsMissingOrEmptyKeywords`.

### Scenario: Invalid id is rejected

- **When** I run `kumonosu store` with an `--id` that contains traversal or path-unsafe characters
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** nothing is written

Executable coverage: `TestStoredKnowledgeRejectsInvalidID`.

### Scenario: Reserved frontmatter fields cannot be overridden

- **When** I run `kumonosu store` with extra `--frontmatter` that conflicts with a reserved document
  field
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** nothing is written

Executable coverage: `TestStoredKnowledgeRejectsReservedFrontmatter`.

### Scenario: Malformed frontmatter JSON is rejected

- **Given** malformed `--frontmatter` JSON or a non-object `--frontmatter` value
- **When** I run `kumonosu store`
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** nothing is written

Executable coverage: `TestStoredKnowledgeRejectsMalformedFrontmatter`.

### Scenario: Content is stored verbatim

- **Given** a valid store request whose `--content` begins with `---` or contains Markdown links
- **When** I run `kumonosu store`
- **Then** the process exits `0`
- **And** `show` returns the exact body bytes without treating them as frontmatter
- **And** Markdown links in the body resolve to graph edges like any file-backed document

Executable coverage: `TestStoredKnowledgeContentStoredVerbatim`.

### Scenario: Store requires SQLite and rejects removed or unrelated flags

- **When** I run `kumonosu store <bundle> --type note --keyword alpha --content "Body" --no-db --json`
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** the message says `--no-db was removed` and names SQLite
- **And** nothing is written
- **When** I pass `--workspace`, `--source`, `--mode`, `--strict`, `--permissive`, `--format`,
  `--limit`, `--out`, `--with-enricher`, `--codec`, `--assets` or `--top-k`
- **Then** the process exits `2`
- **And** the failure envelope reports `INVALID_REQUEST`
- **And** no document or database is written

Executable coverage: `TestStoredKnowledgeRejectsNonPersistentAndUnrelatedFlags`,
`TestStoredKnowledgeRejectsDuplicateSingleUseFlags`, `TestNoDBFlagRejectedAcrossCommands`.

---

## Feature: Inline Document Identity and Upsert

### Scenario: Omitted id generates a deterministic safe id

- **Given** a store request without `--id`
- **When** I run the same request twice against a persistent database
- **Then** both results contain the same non-empty id
- **And** the id has no path traversal or path separators
- **And** the first result reports `created` and the second reports `updated`

Executable coverage: `TestStoredKnowledgeGeneratedIDIsDeterministic`.

### Scenario: Explicit id is stored and returned

- **Given** a store request with `--id stored-alpha`
- **When** I run `kumonosu store` with that explicit id
- **Then** the process exits `0`
- **And** the result reports `created` and `id` `stored-alpha`
- **And** `kumonosu show <bundle> stored-alpha --db <file> --json` returns the document

Executable coverage: `TestStoredKnowledgeExplicitIDStoredAndReturned`.

### Scenario: Re-storing an inline id updates in place

- **Given** an inline document stored under a known id, with a body linking to an old target and an
  old search keyword
- **When** I run `kumonosu store` again with the same id, a new body linking to a new target, new
  frontmatter and a new keyword
- **Then** the process exits `0`
- **And** the result reports `updated`
- **And** the document count is unchanged
- **And** `show` returns the new body and frontmatter
- **And** search returns the new keyword and not the old keyword
- **And** graph edges and backlinks reflect the new link and not the old link

Executable coverage: `TestStoredKnowledgeUpsertUpdatesInPlace`.

### Scenario: A non-inline document id cannot be overwritten

- **Given** a bundle with a file-backed document, a blob document and a synthetic document
- **When** I run `kumonosu store` with an id belonging to any of them
- **Then** the command exits `1`
- **And** the failure envelope reports `DOCUMENT_ID_CONFLICT`
- **And** the existing document body, frontmatter, graph edges and search keywords are unchanged
- **And** every source file remains byte-identical

Executable coverage: `TestStoredKnowledgeCannotOverwriteNonInlineDocument`.

### Scenario: A failed update leaves the prior document intact

- **Given** an existing inline document with a body, frontmatter, keywords and links
- **When** I attempt an update with the same id that fails validation or storage
- **Then** the failure is reported
- **And** the stored body, frontmatter, search keywords, links and edges remain unchanged

Executable coverage: `TestStoredKnowledgeFailedUpdateLeavesPriorDocumentIntact`.

---

## Feature: Storage Without Source Files

### Scenario: A store can initialize a bundle without a bundle directory

- **Given** a database with no bundle record and a bundle root path that does not exist
- **When** I store a document into that bundle root with `--db <file>`
- **Then** the process exits `0`
- **And** the bundle record exists in SQLite
- **And** the bundle root still does not exist on disk
- **And** `list`, `search`, `show` and `relate` read the stored document from SQLite with no source
  files

Executable coverage: `TestStoredKnowledgeInitializesBundleWithoutSourceFiles`.

### Scenario: Stored documents survive sync, ingest and rebuild

- **Given** a bundle root with no file at the logical path of a stored inline document
- **And** the inline document is stored in the database
- **When** I run `kumonosu sync`, `kumonosu ingest` and `kumonosu rebuild` against that database
- **Then** each command reports the bundle successfully
- **And** the inline document remains readable, listable and searchable after each command
- **And** its body, frontmatter, keywords and edges are unchanged

Executable coverage: `TestStoredKnowledgeSurvivesSyncIngestAndRebuild`.

### Scenario: Stored links and related ids resolve in the graph

- **Given** a stored inline document whose body links to another stored document
- **And** whose frontmatter `related` names a file-backed document
- **When** I run `kumonosu graph`, `kumonosu relate` and `kumonosu backlinks` with `--db <file>`
- **Then** both stored and file-backed targets resolve
- **And** the graph contains the Markdown link edge and the related edge
- **And** backlinks include the stored document

Executable coverage: `TestStoredKnowledgeLinksAndRelatedResolveInGraph`.

### Scenario: Stored documents are visible alongside file-backed documents

- **Given** an indexed bundle with one file-backed document and one stored inline document
- **When** I run `kumonosu list`, `kumonosu search` and `kumonosu show` with `--db <file>`
- **Then** both documents appear in reads
- **And** the stored document retains its stored metadata and body

Executable coverage: `TestStoredKnowledgeVisibleAlongsideFileBacked`.

---

## Feature: Exporting Stored Documents

### Scenario: Raw export writes stored documents as Markdown

- **Given** a bundle stored only in SQLite with no original bundle directory on disk
- **And** the stored documents have frontmatter and bodies
- **When** I run `kumonosu export <bundle> --out <dir> --format raw --yes --db <file> --json`
- **Then** the process exits `0`
- **And** each stored document is written as a normal Markdown/OKF file at its logical `.md` path
- **And** each file contains the document frontmatter and body
- **And** `kumonosu-export.json` is written

Executable coverage: `TestStoredKnowledgeRawExportWritesMarkdown`.

### Scenario: Raw export round-trips through re-ingest

- **Given** a raw export of a bundle whose documents were stored inline
- **When** I re-ingest the exported directory into a fresh database
- **Then** the documents, metadata, keywords and links match the stored documents
- **And** the re-ingested documents are readable and searchable

Executable coverage: `TestStoredKnowledgeRawExportRoundTrips`.

### Scenario: Encrypted export seals stored document bodies

- **Given** a bundle with stored inline documents and a blob document
- **And** an export key is configured
- **When** I run `kumonosu export <bundle> --out <dir> --format encrypted --key-id <id> --db <file> --json`
- **Then** each stored inline body is written as an `enc:v1:` envelope with `privacy.encoded: true`
- **And** stored frontmatter and metadata remain plaintext
- **And** the blob document is skipped with one warning
- **And** no blob file is written

Executable coverage: `TestStoredKnowledgeEncryptedExportSealsInlineBodies`.

---

## Feature: MCP Store Tool

### Scenario: Default bundle server advertises kumonosu_store

- **Given** `kumonosu mcp --bundle <root> --db <file>` (writes enabled by default)
- **When** a client sends `tools/list`
- **Then** the tools include `kumonosu_store`
- **And** its input schema requires `content`, `type` and `keywords`
- **And** it accepts optional `id`, `title`, `description`, `tags`, `status` and `frontmatter`
- **And** no document path argument is required
- **And** the existing read tools and resources remain unchanged
- **And** `--allow-write` remains accepted as a deprecated compatibility no-op

Executable coverage: `TestMCPStoreToolDiscoveryAndStartupValidation`, `TestStoredKnowledgeMCPHelpAndUsage`.

### Scenario: Calling kumonosu_store creates and updates

- **Given** an initialized write-enabled MCP server with a database
- **When** a client calls `kumonosu_store` with `type`, `keywords` and `content`
- **Then** the call succeeds with `isError: false`
- **And** the result contains the generated `id` and status `created`
- **And** `kumonosu_show` and `kumonosu_search` return the stored document
- **When** the client calls `kumonosu_store` again with that id, changed content and changed frontmatter
- **Then** the result contains the same id and status `updated`
- **And** subsequent reads return the updated document

Executable coverage: `TestMCPStoreCreatesUpdatesAndReads`, `TestMCPStoreResultMatchesCLIRequestShape`, `TestMCPStoreStdioTransport`.

### Scenario: Read-only opt-out and workspace servers omit kumonosu_store

- **Given** `kumonosu mcp --bundle <root> --db <file> --read-only`, or a workspace/multi-source server
- **When** a client sends `tools/list`
- **Then** `kumonosu_store` is not listed
- **And** the existing read tools and resources remain unchanged
- **When** the client calls `kumonosu_store`
- **Then** the call fails with `INVALID_REQUEST` as an unknown tool
- **And** nothing is stored

Executable coverage: `TestMCPStoreUnavailableReadOnly`, `TestMCPStoreToolDiscoveryAndStartupValidation`, `TestMCPStoreStdioTransport`.

### Scenario: Bundle server startup requires a database

- **When** I start `kumonosu mcp --bundle <root> --stdio` without `--db`, configured `db` or
  `KUMONOSU_DB`
- **Then** startup fails with a usage error
- **And** the process exits `2`
- **And** no server session starts

Executable coverage: `TestStoredKnowledgeMCPStartupConstraints`, `TestMCPStoreToolDiscoveryAndStartupValidation`.

### Scenario: Bundle MCP requires a database before any read

- **When** I start `kumonosu mcp --bundle <root> --stdio` without `--db`, configured `db` or
  `KUMONOSU_DB`
- **Then** the process exits `2`
- **And** the error reports `INVALID_REQUEST` naming `--db`, `KUMONOSU_DB` and `kumonosu ingest`
- **And** the server does not enter an in-memory mode

Executable coverage: `TestMCPBundleStartupRequiresDatabase`.
