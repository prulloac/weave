# Behavior Scenarios

Each document is a human-readable behavior contract. The executable coverage column names the test
or check; a scenario without one is a documentation gap.

| Behavior | Spec | Executable coverage |
| --- | --- | --- |
| [AI extension core behavior](ai-plugin.md) | [kumonosu-ai-plugin.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/kumonosu-ai-plugin.md) | `cmd/kumonosu/ai_bdd_test.go`, `engine/privacy/redact_test.go`, `engine/extensions/schema_test.go` |
| [BM25 calibration](bm25-calibration.md) | [bm25-ranking.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/bm25-ranking.md) | `engine/search/bm25_calibration_test.go` |
| [BM25 explain](bm25-explain.md) | [kumonosu-explain.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/kumonosu-explain.md) | `cmd/kumonosu/bm25_explain_bdd_test.go` |
| [BM25 ranking](bm25-ranking.md) | [bm25-ranking.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/bm25-ranking.md) | `storage/sqlite/fts.go`, `engine/search/hybrid_bm25.go` |
| [Blob assets](blob-assets.md) | [blob-assets.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/blob-assets.md) | `cmd/kumonosu/blob_assets_bdd_test.go`, `engine/assets/assets_test.go`, `storage/sqlite/schema_v7_test.go`, `mcp/blob_test.go` |
| [Bundle export](bundle-export.md) | [bundle-export.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/bundle-export.md) | `cmd/kumonosu/export_bdd_test.go` |
| [Codec extensions](codec-extensions.md) | [codec-extensions.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/codec-extensions.md) | `cmd/kumonosu/codecs_bdd_test.go`, `engine/codecs/codecs_test.go`, `storage/sqlite/schema_v7_test.go` |
| [Compression](compression.md) | [compression.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/compression.md) | `cmd/kumonosu/compression_bdd_test.go`, `engine/compression/compression_test.go`, `engine/codecs/codecs_test.go` |
| [Configuration](configuration.md) | [configuration.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/configuration.md) | `cmd/kumonosu/config_bdd_test.go` |
| [Document move](document-move.md) | [document-move.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/document-move.md) | `cmd/kumonosu/document_move_bdd_test.go`, `engine/move/rewrite_test.go`, `engine/operations/store_test.go` |
| [Dry run](dryrun.md) | [configuration.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/configuration.md) | `cmd/kumonosu/dryrun_bdd_test.go` |
| [Embeddings](embeddings.md) | [embeddings.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/embeddings.md) | `cmd/kumonosu/embeddings_bdd_test.go`, `storage/sqlite/embeddings_test.go`, `storage/sqlite/vec_test.go` |
| [Enrichment caching](enrichment-caching.md) | [enrichment-caching.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/enrichment-caching.md) | `cmd/kumonosu/enrichment_caching_bdd_test.go` |
| [Error contract](error-contract.md) | [configuration.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/configuration.md) | `cmd/kumonosu/error_contract_bdd_test.go` |
| [Extension IPC](extension-ipc.md) | [extension-ipc.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-ipc.md) | `engine/extensions/extensions_test.go`, `cmd/kumonosu/extensions_bdd_test.go` |
| [Extension requirements](extension-requirements.md) | [extension-ipc.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-ipc.md) | `cmd/kumonosu/extension_requirements_bdd_test.go`, `engine/extensions/requirements_test.go` |
| [Extension trust](extension-trust.md) | [extension-ipc.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-ipc.md) | `cmd/kumonosu/extension_trust_bdd_test.go`, `engine/extensions/trust_test.go` |
| [Extension batching](extension-batching.md) | [extension-ipc.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-ipc.md) | `cmd/kumonosu/extension_batching_bdd_test.go`, `engine/extensions/batch_test.go` |
| [Extension parallelism](extension-parallelism.md) | [extension-ipc.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-ipc.md) | `cmd/kumonosu/extension_parallelism_bdd_test.go`, `engine/operations/parallel_test.go` |
| [Extension roles](extension-roles.md) | [extension-ipc.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-ipc.md) | `cmd/kumonosu/extension_roles_bdd_test.go`, `engine/extensions/check_test.go` |
| [Extension conformance check](extension-conformance.md) | [extension-ipc.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-ipc.md) | `cmd/kumonosu/extension_check_bdd_test.go`, `engine/extensions/check_test.go` |
| [Extension scaffold](extension-scaffold.md) | [extension-ipc.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-ipc.md) | `cmd/kumonosu/extension_scaffold_bdd_test.go` |
| [Extension output boundary](extension-output-boundary.md) | [extension-output-boundary.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-output-boundary.md) | `cmd/kumonosu/extension_boundary_bdd_test.go`, `engine/operations/source_boundary_test.go`, `storage/sqlite/schema_v10_test.go`; extension producer tests live in `kumonosu-git` and `kumonosu-code` |
| [Extension data](extension-data.md) | [extension-data.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-data.md) | `cmd/kumonosu/extension_data_bdd_test.go`, `cmd/kumonosu/export_bdd_test.go`, `engine/extensions/data_test.go`, `engine/operations/extension_data_test.go`, `storage/sqlite/extension_data_test.go`, `mcp/extension_data_test.go` |
| [External crypto](external-crypto.md) | [external-crypto-providers.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/external-crypto-providers.md) | `cmd/kumonosu/crypto_provider_bdd_test.go` |
| [Feedback](feedback.md) | [configuration.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/configuration.md) | `cmd/kumonosu/feedback_bdd_test.go` |
| [Graph export](graph-export.md) | [graph-export.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/graph-export.md) | `cmd/kumonosu/graph_export_bdd_test.go`, `engine/graph/export_test.go` |
| [Help](help.md) | [configuration.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/configuration.md) | `cmd/kumonosu/help_bdd_test.go` |
| [Incremental sync](incremental-sync.md) | [storage-and-sync.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/storage-and-sync.md) | `cmd/kumonosu/keyword_store_bdd_test.go`, `cmd/kumonosu/sync_bdd_test.go` |
| [Local-first](local-first.md) | [configuration.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/configuration.md) | `cmd/kumonosu/config_bdd_test.go` |
| [Machine output](machine-output.md) | [configuration.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/configuration.md) | `cmd/kumonosu/output_schema_bdd_test.go` |
| [MCP multi-source](mcp-multi-source.md) | [multi-bundle.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/multi-bundle.md) | `mcp/multi_test.go` |
| [MCP resources](mcp-resources.md) | [mcp-server.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/mcp-server.md) | `mcp/resource_test.go` |
| [MCP sensitive](mcp-sensitive.md) | [mcp-sensitive.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/mcp-sensitive.md) | `mcp/sensitive_test.go`, `cmd/kumonosu/privacy_bdd_test.go` |
| [MCP server](mcp-server.md) | [mcp-server.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/mcp-server.md) | `mcp/server_test.go`, `mcp/sensitive_test.go`, `cmd/kumonosu/mcp_test.go`, `cmd/kumonosu/mcp_watch_bdd_test.go` |
| [MCP transport](mcp-transport.md) | [mcp-server.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/mcp-server.md) | `mcp/transport_test.go` |
| [Multi-bundle](multi-bundle.md) | [multi-bundle.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/multi-bundle.md) | `cmd/kumonosu/multi_bundle_bdd_test.go` |
| [Node graph engine](node-graph-engine.md) | [node-graph-engine.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/node-graph-engine.md) | `engine/conformance_test.go`, `engine/graph` tests |
| [Onboarding](onboarding.md) | [configuration.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/configuration.md) | `cmd/kumonosu/help_bdd_test.go`, `cmd/kumonosu/feedback_bdd_test.go` |
| [Per-type frontmatter schemas](per-type-schemas.md) | [per-type-schemas.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/per-type-schemas.md) | `cmd/kumonosu/per_type_schemas_bdd_test.go`, `engine/typeschema/typeschema_test.go` |
| [Permissive ingestion](permissive-ingestion.md) | [permissive-ingestion.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/permissive-ingestion.md) | `cmd/kumonosu/permissive_bdd_test.go`, `cmd/kumonosu/sync_bdd_test.go` |
| [Pluggable scoring](extension-scoring.md) | [extension-scoring.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/extension-scoring.md) | `cmd/kumonosu/scoring_bdd_test.go`, `engine/extensions/scoring_test.go` |
| [Privacy directives](privacy-directives.md) | [privacy-directives.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/privacy-directives.md) | `cmd/kumonosu/privacy_bdd_test.go`, `engine/privacy/privacy_test.go`, `mcp/sensitive_test.go` |
| [Release automation](release-automation.md) | [release-automation.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/release-automation.md) | `release/release_test.go`, `cmd/kumonosu/release_bdd_test.go` |
| [Release readiness](release-readiness.md) | [release-readiness.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/release-readiness.md) | `cmd/docs-lint/main_test.go`, `cmd/kumonosu/smoke_test.go`, `release/release_test.go`, `kumonosu-docs/scripts/check-links.py`, `Docs` workflow |
| [SARIF audit output](sarif-output.md) | [sarif-output.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/sarif-output.md) | `cmd/kumonosu/sarif_bdd_test.go`, `engine/audit/sarif_test.go` |
| [Search field filters](search-field-filters.md) | [search-field-filters.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/search-field-filters.md) | `cmd/kumonosu/search_filters_bdd_test.go`, `engine/search/filter_test.go` |
| [Stability gate](stability-gate.md) | [stability-gate.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/stability-gate.md) | `cmd/kumonosu/stability_gate_bdd_test.go` |
| [Source snapshot diff](source-diff.md) | [source-diff.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/source-diff.md) | `cmd/kumonosu/source_diff_bdd_test.go`, `engine/extensions/source_diff_test.go`; provider tests live in `kumonosu-git` |
| [Storage and sync](storage-and-sync.md) | [storage-and-sync.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/storage-and-sync.md) | `cmd/kumonosu/storage_bdd_test.go`, `storage/sqlite/schema_v15_test.go`, `storage/sqlite/schema_v14_test.go`, `storage/sqlite/schema_v13_test.go`, `engine/operations/operations_test.go`, `engine/operations/read_cache_test.go` |
| [Stored knowledge](stored-knowledge.md) | [stored-knowledge.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/stored-knowledge.md) | `cmd/kumonosu/stored_knowledge_bdd_test.go`, `cmd/kumonosu/output_schema_bdd_test.go`, `mcp/stored_knowledge_test.go` |
| [Sync watch](sync-watch.md) | [watch-mode.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/watch-mode.md) | `cmd/kumonosu/sync_watch_bdd_test.go` |
| [Tokenizer](tokenizer.md) | [tokenizer.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/tokenizer.md) | `cmd/kumonosu/tokenizer_bdd_test.go` |
| [Watch events](watch-events.md) | [watch-mode.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/watch-mode.md) | `watch/watch_events_test.go`, `watch/events_internal_test.go`, `cmd/kumonosu/sync_watch_bdd_test.go` |
| [Watch mode](watch-mode.md) | [watch-mode.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/watch-mode.md) | `watch/watcher_test.go` |
| [Kumonosu explain](kumonosu-explain.md) | [kumonosu-explain.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/kumonosu-explain.md) | `cmd/kumonosu/explain_bdd_test.go` |
| [Kumonosu image](kumonosu-image.md) | [kumonosu-image.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/kumonosu-image.md) | `cmd/kumonosu/blob_assets_bdd_test.go`, `cmd/kumonosu/kumonosu_image_bdd_test.go`, `kumonosu-image/main_test.go` |
| [Kumonosu code](kumonosu-code.md) | [kumonosu-code.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/kumonosu-code.md) | `cmd/kumonosu/kumonosu_code_bdd_test.go`, `cmd/kumonosu/code_relations_bdd_test.go`, `engine/assets/code_test.go`, `engine/graph/relations_test.go`, `engine/extensions/project_test.go`, `storage/sqlite/relations_test.go`; extension tests live in `kumonosu-code` |
| [Kumonosu git source](kumonosu-git.md) | [kumonosu-git.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/kumonosu-git.md) | `cmd/kumonosu/kumonosu_git_bdd_test.go`, `engine/extensions/source_test.go`, `engine/operations/source_test.go`, `storage/sqlite/schema_v9_test.go`; provider tests live in `kumonosu-git` |
| [Workspace and source registry](workspace.md) | [workspace.md](https://github.com/prulloac/kumonosu-docs/blob/main/specs/workspace.md) | `cmd/kumonosu/workspace_bdd_test.go`, `storage/sqlite/schema_v8_test.go`, `mcp/workspace_test.go` |

Extension-side protocol and provider scenarios live in
[`kumonosu-ai`](https://github.com/prulloac/kumonosu-ai/blob/main/docs/bdd/ai-plugin.md). Image provider,
OCR and installer scenarios live in
[`kumonosu-image`](https://github.com/prulloac/kumonosu-image/blob/main/docs/bdd/image.md); codec
scenarios live in
[`kumonosu-codec-lz4`](https://github.com/prulloac/kumonosu-codec-lz4/blob/main/docs/bdd/codec.md).
