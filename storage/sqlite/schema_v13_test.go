package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func TestSchemaV13DropsVocabularyAndAddsIndexes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if _, err := store.Ingest(context.Background(), sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	db := storeTestDB(t, path)
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 16 {
		t.Fatalf("user_version = %d, want 16", version)
	}
	assertV13Schema(t, db)

	// Simulate a v12 database with the duplicate vocabulary table present.
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS search_vocabulary (
    bundle_root TEXT NOT NULL,
    field TEXT NOT NULL,
    token TEXT NOT NULL,
    PRIMARY KEY (bundle_root, field, token)
);
INSERT INTO search_vocabulary (bundle_root, field, token) VALUES ('legacy', 'body', 'legacy');
UPDATE bundles SET derived_index_version = 0;
PRAGMA user_version = 12;`); err != nil {
		t.Fatal(err)
	}
	reopened, err := sqlitestore.Open(path)
	if err != nil {
		t.Fatalf("migrate v12 to v13: %v", err)
	}
	defer reopened.Close()
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 16 {
		t.Fatalf("migrated user_version = %d, want 16", version)
	}
	assertV13Schema(t, db)
	if _, err := reopened.LoadBundle(context.Background(), root); !errors.Is(err, sqlitestore.ErrIndexIncomplete) {
		t.Fatalf("expected ErrIndexIncomplete after legacy migration, got %v", err)
	}
	if _, err := reopened.Rebuild(context.Background(), sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	loaded, err := reopened.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 2 {
		t.Fatalf("concepts = %d, want 2", len(loaded.Concepts))
	}
}

func assertV13Schema(t *testing.T, db *sql.DB) {
	t.Helper()
	var vocabulary int
	if err := db.QueryRow(
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'search_vocabulary'",
	).Scan(&vocabulary); err != nil {
		t.Fatal(err)
	}
	if vocabulary != 0 {
		t.Fatal("search_vocabulary table should be removed")
	}
	for _, index := range []string{"idx_documents_search_ids", "idx_documents_privacy_refs"} {
		var count int
		if err := db.QueryRow(
			"SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?", index,
		).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("missing index %s", index)
		}
	}
}
