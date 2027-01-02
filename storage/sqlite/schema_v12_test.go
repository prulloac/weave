package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func TestSchemaV12OriginMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(path)
	if err != nil {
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
	var column, columnType, notNull string
	var defaultValue sql.NullString
	rows, err := db.Query("PRAGMA table_info(documents)")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for rows.Next() {
		var (
			cid        int
			name       string
			kind       string
			required   int
			defaultVal sql.NullString
			primaryKey int
		)
		if err := rows.Scan(&cid, &name, &kind, &required, &defaultVal, &primaryKey); err != nil {
			t.Fatal(err)
		}
		if name == "origin" {
			found = true
			column, columnType, notNull, defaultValue = name, kind, "not null", defaultVal
			if required == 0 {
				notNull = ""
			}
		}
	}
	rows.Close()
	if !found || column != "origin" || columnType != "TEXT" || notNull != "not null" ||
		!defaultValue.Valid || defaultValue.String != "'file'" {
		t.Fatalf("origin column = %q %q %q default=%v", column, columnType, notNull, defaultValue)
	}

	root := t.TempDir()
	if _, err := store.Ingest(context.Background(), sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("ALTER TABLE documents DROP COLUMN origin"); err != nil {
		t.Fatalf("drop origin for v11 fixture: %v", err)
	}
	if _, err := raw.Exec("ALTER TABLE bundles DROP COLUMN derived_index_version"); err != nil {
		t.Fatalf("drop derived_index_version for v11 fixture: %v", err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 11"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = sqlitestore.Open(path)
	if err != nil {
		t.Fatalf("migrate v11 to v12: %v", err)
	}
	defer store.Close()
	db = storeTestDB(t, path)
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 16 {
		t.Fatalf("user_version = %d, want 16", version)
	}
	originRows, err := db.Query("SELECT origin FROM documents")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for originRows.Next() {
		var origin string
		if err := originRows.Scan(&origin); err != nil {
			t.Fatal(err)
		}
		count++
		if origin != "file" {
			t.Fatalf("backfilled origin = %q, want file", origin)
		}
	}
	originRows.Close()
	if count != 2 {
		t.Fatalf("documents = %d, want 2", count)
	}

	if _, err := store.LoadBundle(context.Background(), root); !errors.Is(err, sqlitestore.ErrIndexIncomplete) {
		t.Fatalf("expected ErrIndexIncomplete after legacy migration, got %v", err)
	}
	if _, err := store.Rebuild(context.Background(), sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 2 {
		t.Fatalf("concepts = %d, want 2", len(loaded.Concepts))
	}
	for _, concept := range loaded.Concepts {
		if concept.Origin != "" {
			t.Fatalf("file-backed concept origin = %q, want empty", concept.Origin)
		}
	}

	if _, err := db.Exec("PRAGMA user_version = 17"); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlitestore.Open(path); err == nil || !strings.Contains(err.Error(), "unsupported database schema version") {
		t.Fatalf("expected newer schema rejection, got %v", err)
	}
}
