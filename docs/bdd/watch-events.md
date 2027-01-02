# BDD: Watch Event Delivery

Human-readable behavior cases for event-driven watch delivery and its polling fallback. The contract
is the [Watch Mode Specification](https://github.com/prulloac/kumonosu-docs/blob/main/specs/watch-mode.md).

These scenarios describe observable behavior only. Executable tests are listed after each scenario.

---

## Scenario: A created document is indexed

- **Given** an indexed bundle and a running event-driven watcher
- **When** I create a Markdown document under the bundle root
- **Then** the watcher syncs the change
- **And** the stored bundle contains the new concept
- **And** the sync report includes `added: 1`

Executable coverage: `TestWatchEventCreateIndexesDocument`.

## Scenario: A modified document updates the index

- **Given** an indexed bundle and a running event-driven watcher
- **When** I change a document body to include a new keyword
- **Then** the watcher syncs the change
- **And** the stored bundle reflects the new body
- **And** database-backed search for the new keyword finds the document

Executable coverage: `TestWatchEventModifyUpdatesSearch`.

## Scenario: A deleted document is removed from the index

- **Given** an indexed bundle and a running event-driven watcher
- **When** I delete a Markdown document
- **Then** the watcher syncs the change
- **And** the stored bundle no longer contains that concept
- **And** edges originating from the deleted document are removed

Executable coverage: `TestWatchEventDeleteRemovesDocumentAndEdges`.

## Scenario: New subdirectories are watched

- **Given** an indexed bundle and a running event-driven watcher
- **When** I create a new subdirectory under the bundle root
- **And** I create a Markdown document inside that subdirectory
- **Then** the watcher syncs the document without a restart
- **And** a later edit to that document is also synced

Executable coverage: `TestWatchNewSubdirectoriesWatchedRecursively`.

## Scenario: Changes outside the bundle root are ignored

- **Given** an indexed bundle and a running event-driven watcher for its root
- **When** a Markdown file changes in a directory outside that root
- **Then** no sync event is emitted
- **And** the stored bundle is unchanged

Executable coverage: `TestWatchIgnoresChangesOutsideBundleRoot`.

## Scenario: Ignored directories never trigger sync

- **Given** an indexed bundle and a running event-driven watcher
- **When** I create or modify a Markdown file under `.git/`, `node_modules/`, `.kumonosu/` or another dot-directory
- **Then** no sync event is emitted
- **And** those files never become concepts

Executable coverage: `TestWatchIgnoresIgnoredDirectories`.

## Scenario: Editor temp and swap files never trigger sync

- **Given** an indexed bundle and a running event-driven watcher
- **When** I create or modify dot-files, files ending in `~`, `.tmp` or `.swp`
- **Then** no sync event is emitted
- **And** the stored bundle is unchanged

Executable coverage: `TestWatchIgnoresTempAndSwapFiles`.

## Scenario: Non-participating files never trigger sync

- **Given** an indexed bundle with no asset filter and a running event-driven watcher
- **When** I create or modify a non-Markdown file such as `image.png`
- **Then** no sync event is emitted
- **And** the stored bundle is unchanged

Executable coverage: `TestWatchIgnoresNonParticipatingFiles`.

## Scenario: Assets matched by the bundle filter trigger sync

- **Given** an indexed bundle whose stored asset filter matches `.png` and a running event-driven watcher
- **When** I create or modify a matching `.png` asset
- **Then** the watcher syncs the change
- **And** the stored bundle reflects the asset

Executable coverage: `TestWatchAssetFilterTriggersSyncForMatchingAssets`.

## Scenario: An atomic save is treated as a modification

- **Given** an indexed bundle with `note.md` and a running event-driven watcher
- **When** an editor writes a temporary file and atomically renames it over `note.md`
- **Then** the watcher treats the result as a modification of `note.md`
- **And** the stored bundle contains the updated content
- **And** the document is never reported as removed
- **And** the temporary file does not trigger a separate sync

Executable coverage: `TestWatchAtomicSaveUpdatesDestinationOnly`.

## Scenario: A rename is handled as a delete plus a create

- **Given** an indexed bundle with `old.md` and a running event-driven watcher
- **When** I rename `old.md` to `new.md`
- **Then** the watcher syncs the change
- **And** the old concept ID is gone and the new path is indexed
- **And** the sync report counts one addition and one removal

Executable coverage: `TestWatchRenameIsDeletePlusCreate`.

## Scenario: A burst of edits settles into one sync

- **Given** an indexed bundle and a running event-driven watcher
- **When** I create, modify, rename and delete several documents in quick succession
- **Then** the watcher eventually syncs the settled change set once
- **And** the stored bundle matches a fresh sync of the resulting files
- **And** search results reflect the final content

Executable coverage: `TestWatchBurstEditsCoalesceIntoSingleSync`.

## Scenario: A change during the initial sync is not lost

- **Given** an indexed bundle and a watcher that is starting
- **When** a document changes while the initial sync runs
- **Then** the watcher detects the change after the initial sync without a restart
- **And** the stored bundle reflects it

Executable coverage: `TestWatchChangeDuringInitialSyncIsNotLost`.

## Scenario: Queries remain readable during a sync

- **Given** an indexed bundle, a running watcher and concurrent readers
- **When** the watcher syncs a batch of changes
- **Then** queries read the last committed snapshot
- **And** a query never observes a partially applied sync
- **And** no race is reported

Executable coverage: `TestWatchQueriesRemainReadableDuringSync`, `TestWatchMCPReload`.

## Scenario: A parse failure keeps the previous good document and reports an error

- **Given** an indexed bundle with a valid `note.md` and a running event-driven watcher
- **When** I save `note.md` with content that fails parsing
- **Then** the watcher reports the parse error
- **And** the stored bundle still returns the previous good content
- **When** I fix `note.md` with valid content
- **Then** the next sync updates the document

Executable coverage: `TestWatchParseFailureRetainsPreviousDocument`.

## Scenario: An unrecoverable runtime watcher error falls back to polling

- **Given** an indexed bundle and a running event-driven watcher
- **When** the event backend reports an unrecoverable runtime error
- **Then** the watcher reports a warning to stderr
- **And** the watcher continues watching through polling snapshots
- **And** a later document change is still synced without a restart

Executable coverage: `TestWatchRuntimeBackendErrorFallsBackToPolling`, `TestWatchOverflowReconcilesAndRepeatedOverflowFallsBack`, `TestWatchRecoverableBackendErrorReconcilesSnapshot`.

## Scenario: Polling fallback is used when the event backend is unavailable

- **Given** an environment where the event backend is unavailable
- **When** the watcher starts for an indexed bundle
- **Then** the watcher writes one warning to stderr
- **And** the watcher uses polling snapshots
- **And** a document change is detected on a later poll without a restart

Executable coverage: `TestWatchBackendUnavailableFallsBackToPolling`.

## Scenario: Polling fallback preserves `kumonosu sync --watch` behavior

- **Given** `kumonosu sync <path> --watch --db <file> --json --events` running through polling fallback
- **When** the watcher starts
- **Then** stdout begins with one `kumonosu.cli/v1` success envelope
- **When** I change a document
- **Then** stdout receives a `{"event":"sync", ...}` line with update counts
- **And** the database reflects the new content
- **And** SIGINT exits `0`

Executable coverage: `TestSyncWatchPollingFallbackJSONEvents`.

## Scenario: Shutdown finishes an in-flight sync

- **Given** a running watcher with a sync in progress
- **When** I send SIGINT or cancel its context
- **Then** the watcher stops accepting new work
- **And** the in-flight sync completes and commits
- **And** `Run` returns without error
- **And** the stored bundle reflects the in-flight change

Executable coverage: `TestWatchShutdownFinishesInFlightSync`.

---

**Deferred behavior:** `--fail-fast` and database-backoff retry scenarios follow the separate contract
decision and are intentionally not specified here.
