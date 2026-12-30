package sqlite

import (
	"database/sql"
)

const (
	schemaVersion = 16

	// DerivedIndexVersion is the current persisted derived-index version.
	// Every bundle write records this value in bundles.derived_index_version;
	// reads reject bundles whose marker does not match.
	DerivedIndexVersion = 1
)

var migrations = []struct {
	version int
	apply   func(*sql.DB) error
}{
	{2, migrateV1toV2},
	{3, migrateV2toV3},
	{4, migrateV3toV4},
	{5, migrateV4toV5},
	{6, migrateV5toV6},
	{7, migrateV6toV7},
	{8, migrateV7toV8},
	{9, migrateV8toV9},
	{10, migrateV9toV10},
	{11, migrateV10toV11},
	{12, migrateV11toV12},
	{13, migrateV12toV13},
	{14, migrateV13toV14},
	{15, migrateV14toV15},
	{16, migrateV15toV16},
}

func userVersion(db *sql.DB) (int, error) {
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return 0, err
	}
	return version, nil
}

func createEmbeddingTables(tx *sql.Tx) error {
	_, err := tx.Exec(`
CREATE TABLE IF NOT EXISTS document_embeddings (
    bundle_root TEXT NOT NULL,
    doc_id TEXT NOT NULL,
    model TEXT NOT NULL,
    dim INTEGER NOT NULL,
    vector BLOB NOT NULL,
    content_hash TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (bundle_root, doc_id, model, dim),
    FOREIGN KEY (bundle_root, doc_id)
        REFERENCES documents(bundle_root, id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS embedding_indexes (
    model TEXT NOT NULL,
    dim INTEGER NOT NULL,
    metric TEXT NOT NULL,
    element_type TEXT NOT NULL,
    table_name TEXT NOT NULL,
    active INTEGER NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (model, dim, metric, element_type)
);`)
	return err
}

func bundleRoots(tx *sql.Tx) ([]string, error) {
	rows, err := tx.Query("SELECT bundle_root FROM bundles ORDER BY bundle_root")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roots := make([]string, 0)
	for rows.Next() {
		var root string
		if err := rows.Scan(&root); err != nil {
			return nil, err
		}
		roots = append(roots, root)
	}
	return roots, rows.Err()
}

func createSchema(db *sql.DB) error {
	_, err := db.Exec(`
CREATE TABLE IF NOT EXISTS bundles (
    bundle_root TEXT PRIMARY KEY,
    mode TEXT NOT NULL DEFAULT 'strict',
    okf_version TEXT,
    index_json TEXT NOT NULL,
    validation_json TEXT NOT NULL,
    asset_types_json TEXT NOT NULL DEFAULT '[]',
    tokenizer_name TEXT NOT NULL DEFAULT '',
    tokenizer_version TEXT NOT NULL DEFAULT '',
    tokenizer_cache_key TEXT NOT NULL DEFAULT '',
    tokenizer_id TEXT NOT NULL DEFAULT '',
    derived_index_version INTEGER NOT NULL DEFAULT 0,
    generation INTEGER NOT NULL DEFAULT 1,
    updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS documents (
    bundle_root TEXT NOT NULL,
    id TEXT NOT NULL,
    file_path TEXT NOT NULL,
    origin TEXT NOT NULL DEFAULT 'file',
    content_hash TEXT NOT NULL,
    title TEXT NOT NULL,
    description TEXT,
    doc_type TEXT,
    keywords_json TEXT NOT NULL,
    search_keywords_json TEXT NOT NULL DEFAULT '[]',
    frontmatter_json TEXT NOT NULL,
    tags_json TEXT NOT NULL,
    status TEXT,
    links_json TEXT NOT NULL,
    content_kind TEXT NOT NULL DEFAULT 'document',
    media_type TEXT NOT NULL DEFAULT 'text/markdown',
    content_metadata TEXT NOT NULL DEFAULT '{}',
    body_raw TEXT,
    body_compressed BLOB,
    body_codec TEXT,
    size INTEGER NOT NULL DEFAULT 0,
    stored_size INTEGER NOT NULL DEFAULT 0,
    privacy_policy TEXT DEFAULT 'none',
    privacy_provider TEXT DEFAULT '',
    privacy_key_id TEXT DEFAULT '',
    privacy_provider_name TEXT DEFAULT '',
    privacy_key_version INTEGER DEFAULT 0,
    redacted INTEGER DEFAULT 0,
    privacy_spans_json TEXT DEFAULT '[]',
    scope TEXT NOT NULL DEFAULT 'global',
    workspace_root TEXT NOT NULL DEFAULT '',
    source_type TEXT NOT NULL DEFAULT '',
    source_uri TEXT NOT NULL DEFAULT '',
    sensitive INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL DEFAULT 0,
    deleted_at INTEGER,
    deleted_scope TEXT NOT NULL DEFAULT '',
    deleted_session_id TEXT NOT NULL DEFAULT '',
    revision INTEGER NOT NULL DEFAULT 0,
    updated_at INTEGER NOT NULL,
    CHECK ((body_raw IS NULL) != (body_compressed IS NULL)),
    CHECK ((body_raw IS NOT NULL AND body_codec IS NULL)
        OR (body_compressed IS NOT NULL AND body_codec IS NOT NULL)),
    PRIMARY KEY (bundle_root, id),
    UNIQUE (bundle_root, file_path),
    FOREIGN KEY (bundle_root) REFERENCES bundles(bundle_root) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS edges (
    bundle_root TEXT NOT NULL,
    source_id TEXT NOT NULL,
    target_id TEXT NOT NULL,
    edge_type TEXT NOT NULL,
    dangling INTEGER DEFAULT 0,
    PRIMARY KEY (bundle_root, source_id, target_id, edge_type),
    FOREIGN KEY (bundle_root, source_id)
        REFERENCES documents(bundle_root, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_edges_bundle_target
    ON edges(bundle_root, target_id);
CREATE VIRTUAL TABLE IF NOT EXISTS fts_documents USING fts5 (
    bundle_root UNINDEXED,
    id UNINDEXED,
    title,
    keywords,
    description,
    body,
    tokenize = 'porter unicode61'
);
CREATE VIRTUAL TABLE IF NOT EXISTS fts_trigrams USING fts5 (
    bundle_root UNINDEXED,
    id UNINDEXED,
    field UNINDEXED,
    token,
    tokenize = 'trigram'
);
CREATE TABLE IF NOT EXISTS search_tokens (
    bundle_root TEXT NOT NULL,
    field TEXT NOT NULL,
    token TEXT NOT NULL,
    postings BLOB NOT NULL,
    PRIMARY KEY (bundle_root, field, token)
);
CREATE TABLE IF NOT EXISTS extension_data (
    bundle_root TEXT NOT NULL,
    extension TEXT NOT NULL,
    doc_id TEXT NOT NULL,
    key TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    size INTEGER NOT NULL,
    media_type TEXT,
    metadata_json TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (bundle_root, extension, doc_id, key)
);
CREATE INDEX IF NOT EXISTS idx_extension_data_doc
    ON extension_data(bundle_root, doc_id);
CREATE INDEX IF NOT EXISTS idx_extension_data_blob
    ON extension_data(bundle_root, sha256);
CREATE TABLE IF NOT EXISTS enrichments (
    bundle_root TEXT NOT NULL,
    doc_id TEXT NOT NULL,
    enricher_id TEXT NOT NULL,
    data_json TEXT NOT NULL,
    PRIMARY KEY (bundle_root, doc_id, enricher_id),
    FOREIGN KEY (bundle_root, doc_id)
        REFERENCES documents(bundle_root, id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS document_embeddings (
    bundle_root TEXT NOT NULL,
    doc_id TEXT NOT NULL,
    model TEXT NOT NULL,
    dim INTEGER NOT NULL,
    vector BLOB NOT NULL,
    content_hash TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (bundle_root, doc_id, model, dim),
    FOREIGN KEY (bundle_root, doc_id)
        REFERENCES documents(bundle_root, id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS embedding_indexes (
    model TEXT NOT NULL,
    dim INTEGER NOT NULL,
    metric TEXT NOT NULL,
    element_type TEXT NOT NULL,
    table_name TEXT NOT NULL,
    active INTEGER NOT NULL DEFAULT 1,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (model, dim, metric, element_type)
);
CREATE TABLE IF NOT EXISTS sources (
    alias TEXT PRIMARY KEY,
    path TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL DEFAULT 'indexing',
    generation INTEGER NOT NULL DEFAULT 0,
    last_synced INTEGER NOT NULL DEFAULT 0,
    content_hash TEXT NOT NULL DEFAULT '',
    provider TEXT NOT NULL DEFAULT 'path',
    metadata_json TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE IF NOT EXISTS extension_artifacts (
    bundle_root TEXT NOT NULL,
    path TEXT NOT NULL,
    media_type TEXT NOT NULL DEFAULT 'application/json',
    content_json TEXT NOT NULL DEFAULT 'null',
    PRIMARY KEY (bundle_root, path)
);
CREATE TABLE IF NOT EXISTS extension_relations (
    bundle_root TEXT NOT NULL,
    kind TEXT NOT NULL,
    is_default INTEGER NOT NULL DEFAULT 0,
    extension TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (bundle_root, kind)
);
CREATE INDEX IF NOT EXISTS idx_documents_search_ids
    ON documents(bundle_root, id) WHERE privacy_policy = 'none';
CREATE INDEX IF NOT EXISTS idx_documents_privacy_refs
    ON documents(bundle_root, privacy_policy)
    WHERE privacy_policy IN ('tokenize', 'hash', 'mixed');
CREATE TABLE IF NOT EXISTS document_chunks (
    id TEXT NOT NULL,
    bundle_root TEXT NOT NULL,
    doc_id TEXT NOT NULL,
    chunk_index INTEGER NOT NULL,
    heading TEXT NOT NULL DEFAULT '',
    content TEXT NOT NULL,
    PRIMARY KEY (bundle_root, id),
    FOREIGN KEY (bundle_root, doc_id)
        REFERENCES documents(bundle_root, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_document_chunks_doc
    ON document_chunks(bundle_root, doc_id, chunk_index);
CREATE TABLE IF NOT EXISTS audit_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    bundle_root TEXT NOT NULL,
    action TEXT NOT NULL,
    doc_id TEXT NOT NULL,
    actor TEXT NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_audit_log_bundle_id
    ON audit_log(bundle_root, id DESC);
CREATE TABLE IF NOT EXISTS bundle_revisions (
    bundle_root TEXT PRIMARY KEY,
    revision INTEGER NOT NULL DEFAULT 0,
    updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_documents_revision
    ON documents(bundle_root, revision);
CREATE INDEX IF NOT EXISTS idx_documents_deleted
    ON documents(bundle_root, deleted_at);
`)
	return err
}
