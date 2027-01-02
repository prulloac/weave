# BDD: Watch-Based Reload

Human-readable behavior cases for the watch loop and MCP reload.

**Spec reference:** [watch-mode.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/watch-mode.md)
**Go tests:** `watch/watcher_test.go`, `cmd/kumonosu/mcp_test.go`

Event-driven delivery and its polling fallback are specified in
[Watch events](watch-events.md).

---

## Feature: Polling Watch Loop

### Scenario: Initial sync runs before watching

- **Given** an indexed bundle and a watcher
- **When** the watcher starts
- **Then** it runs one incremental sync
- **And** reports the sync result

### Scenario: A change during startup is not lost

- **Given** an indexed bundle
- **When** a document changes while the initial sync runs
- **Then** the next poll detects the change
- **And** the stored bundle reflects it without a restart

### Scenario: Modified files update the database

- **Given** a running watcher
- **When** I change a document body
- **Then** the stored bundle eventually reflects the new body
- **And** the search index sees the new keyword

### Scenario: Deleted files are removed

- **Given** a running watcher
- **When** I delete a Markdown file
- **Then** the stored bundle no longer contains that concept

### Scenario: Burst edits are coalesced

- **Given** a running watcher
- **When** I write several files in quick succession
- **Then** the watcher reaches a consistent final snapshot
- **And** does not require one sync per write

### Scenario: Ignored directories do not trigger sync

- **Given** a running watcher
- **When** I create a Markdown file under `.git/`
- **Then** no sync event is emitted
- **And** the file never becomes a concept

### Scenario: Shutdown is clean

- **Given** a running watcher
- **When** I cancel its context
- **Then** `Run` returns without error
- **And** in-flight sync completes before exit

---

## Feature: MCP Reload

### Scenario: MCP search sees watch updates

- **Given** an indexed bundle, a running watcher and an MCP server
- **When** I change a document to include a new keyword
- **And** the watcher syncs it
- **Then** an MCP `kumonosu_search` call for the new keyword returns the document

### Scenario: Queries remain available during reindex

- **Given** a watcher is syncing changes
- **When** MCP clients query the server concurrently
- **Then** queries use the last committed snapshot
- **And** no race is reported

---

## Feature: Watch Configuration

### Scenario: Watch requires an explicit database for bundles

- **When** I run `kumonosu mcp --bundle <path> --watch` without `--db`
- **Then** the process exits `2`
- **And** the error says `--watch requires --db`
- **And** `kumonosu mcp --workspace <dir> --watch` uses the manifest index without an explicit `--db`

Executable coverage: `TestParseMCPOptions`, `TestWorkspaceMCPWatchReportsIndexLocked`.

### Scenario: Watch requires an indexed bundle

- **Given** a database without the bundle
- **When** the watcher starts
- **Then** it returns `BUNDLE_NOT_INDEXED`

### Scenario: Watch interval is configurable

- **Given** a watcher with a short interval
- **When** it runs
- **Then** it polls at that interval
