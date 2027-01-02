# BDD: MCP Tool Harness

Human-readable behavior cases for the M1 in-process MCP tool layer.

**Spec reference:** [mcp-server.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/mcp-server.md)
**Go tests:** `mcp/server_test.go`, `mcp/sensitive_test.go`, `cmd/kumonosu/mcp_test.go`,
`cmd/kumonosu/mcp_watch_bdd_test.go`

TCP, stdio, auth, resources and watch mode are transport-slice features. Every server binds to a
SQLite database; there is no in-memory server mode.

---

## Feature: Tool Discovery

### Scenario: Target MCP tools are advertised

- **Given** an in-process MCP server bound to a bundle and its SQLite database
- **When** I list its tools
- **Then** the names are `kumonosu_search`, `kumonosu_explain`, `kumonosu_show`, `kumonosu_list`,
  `kumonosu_graph`, `kumonosu_audit` and (for default single-bundle write-enabled servers) `kumonosu_store`
- **And** each descriptor has an input schema and `Use when` / `Do not use` / `Returns` guidance
- **And** required fields match the tool contract
- **And** legacy tools `kumonosu_relate`, `kumonosu_path`, `kumonosu_backlinks`, `kumonosu_sources` and
  `kumonosu_contract` are not advertised but remain callable aliases

### Scenario: Tool descriptors use MCP wire names

- **Given** the `tools/list` response
- **When** I inspect a tool descriptor
- **Then** it carries `name`, `description` and `inputSchema`
- **And** it does not use the non-MCP `input_schema` key

### Scenario: Search requires a query

- **Given** the tool descriptors
- **When** I inspect `kumonosu_search`
- **Then** `query` is required and `mode`, `top_k` are optional

### Scenario: Graph requires operation-specific fields

- **When** I inspect `kumonosu_graph`
- **Then** `operation` is optional and defaults to `neighbors`
- **And** `neighbors` and `backlinks` require `id`
- **And** `path` requires `from` and `to`
- **And** `depth`, `direction`, `relations` and `source` are optional

---

## Feature: SQLite Requirement

### Scenario: Bundle MCP startup requires a database

- **Given** no `--db`, no configured `db` in the config file and no `KUMONOSU_DB`
- **When** I start `kumonosu mcp --bundle <root> --stdio`
- **Then** the process exits `2`
- **And** the error reports `INVALID_REQUEST`
- **And** it names `--db`, `KUMONOSU_DB` and `kumonosu ingest`
- **And** no server session starts

Executable coverage: `TestMCPBundleStartupRequiresDatabase`.

### Scenario: Configured database is resolved and removed no_db fails

- **Given** a config file with `db: <file>`
- **When** I resolve bundle MCP options
- **Then** the configured database is used
- **When** the config file also contains `no_db`
- **Then** startup exits `2` with `CONFIG_INVALID` naming `no_db` as removed

Executable coverage: `TestMCPConfiguredDBLoadsConfigAndRejectsNoDB`,
`TestResolveMCPDatabasePolicy`.

### Scenario: In-memory server construction is rejected

- **When** server construction is attempted without a database
- **Then** it fails with `database is required`
- **And** no tokenized or sensitive document can be served from an in-memory mode

Executable coverage: `TestMCPRequiresDatabase`,
`TestMCPRequiresDatabaseForTokenizedBodies`.

### Scenario: Missing database fails reads without creating one

- **Given** a database path that does not exist
- **When** an MCP client calls a read tool
- **Then** the call fails with `INVALID_REQUEST`
- **And** no database file is created

Executable coverage: `TestMCPMissingDatabaseFailsReads`.

---

## Feature: Tool Dispatch Matches Operations

### Scenario: Search matches the operations layer

- **Given** an in-process server over the standard fixture bundle and its database
- **When** I call `kumonosu_search` with `graph`
- **Then** the result equals the direct search operation payload
- **And** the default top-K is used

### Scenario: Each read tool matches operations

- **Given** an in-process server over the standard fixture bundle
- **When** I call each read tool
- **Then** each result equals the corresponding operations payload

### Scenario: Audit findings are a successful call

- **Given** a bundle with audit findings
- **When** I call `kumonosu_audit`
- **Then** the call succeeds
- **And** the result contains the findings report

### Scenario: Graph dispatch matches operations and legacy aliases

- **When** I call `kumonosu_graph` with `operation` `neighbors`, `path` or `backlinks`
- **Then** each payload equals the corresponding `relate`, `path` or `backlinks` operation
- **And** the legacy `kumonosu_relate`, `kumonosu_path` and `kumonosu_backlinks` aliases return the same payloads

### Scenario: Contract and source catalog are resources

- **When** I read `kumonosu://contract`
- **Then** the payload equals the operations contract (`ContractInfo`)
- **When** I read `kumonosu://workspace/sources`
- **Then** the payload is the source registry (or `[]` on a plain single-bundle server)
- **And** the legacy `kumonosu_contract` and `kumonosu_sources` tools remain callable aliases

---

## Feature: Validation and Errors

### Scenario: Unknown tool is rejected

- **When** I call `kumonosu_unknown`
- **Then** the call fails with `INVALID_REQUEST`

### Scenario: Missing required argument is rejected

- **When** I call `kumonosu_search` without `query`
- **Then** the call fails with `INVALID_REQUEST`

### Scenario: Wrong argument type is rejected

- **When** I call `kumonosu_search` with a string `top_k`
- **Then** the call fails with `INVALID_REQUEST`

### Scenario: Invalid mode is rejected

- **When** I call `kumonosu_search` with `mode: "semantic"`
- **Then** the call fails with `INVALID_REQUEST`

### Scenario: Unknown concept maps to CONCEPT_NOT_FOUND

- **When** I call `kumonosu_show` for a missing concept
- **Then** the call fails with `CONCEPT_NOT_FOUND`

### Scenario: Invalid graph arguments are rejected

- **When** I call `kumonosu_graph` with `depth: 6`, an unknown operation, a missing required field or
  path with depth/direction
- **Then** the call fails with `INVALID_REQUEST` and a targeted message

### Scenario: Tool calls are bundle-bound and writes stay inline

- **Given** an in-process server bound to one bundle
- **When** I call any read tool
- **Then** no tool accepts a bundle path argument
- **And** the source bundle remains unchanged
- **And** `kumonosu_store`, when enabled, writes inline SQLite documents only and never modifies
  Markdown files

### Scenario: Persistent binding reads and reloads the index

- **Given** an MCP server configured with a SQLite `--db`
- **When** the source changes without a sync
- **Then** tool reads still return the stored index snapshot
- **When** another process syncs the database
- **Then** the running server observes the new content

Executable coverage: `TestMCPPersistentBindingE2E`, `TestMCPWatchReloadE2E`.
