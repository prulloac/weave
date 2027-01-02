package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func bundleDerivedIndexVersion(t *testing.T, db *sql.DB, root string) int {
	t.Helper()
	var version int
	if err := db.QueryRow(
		"SELECT derived_index_version FROM bundles WHERE bundle_root = ?", root).Scan(&version); err != nil {
		t.Fatalf("derived_index_version: %v", err)
	}
	return version
}

func assertBundlesDerivedColumn(t *testing.T, db *sql.DB, wantDefault string) {
	t.Helper()
	rows, err := db.Query("PRAGMA table_info(bundles)")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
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
		if name != "derived_index_version" {
			continue
		}
		found = true
		if kind != "INTEGER" || required == 0 || !defaultVal.Valid || defaultVal.String != wantDefault {
			t.Fatalf("derived_index_version column = %q %q notnull=%d default=%v",
				kind, name, required, defaultVal)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("missing derived_index_version column on bundles")
	}
}

func TestSchemaV14DerivedIndexMarkerColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := storeTestDB(t, path)
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 16 {
		t.Fatalf("user_version = %d, want 16", version)
	}
	assertBundlesDerivedColumn(t, db, "0")

	root := t.TempDir()
	if _, err := store.Ingest(context.Background(), sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	if got := bundleDerivedIndexVersion(t, db, root); got != sqlitestore.DerivedIndexVersion {
		t.Fatalf("derived_index_version = %d, want %d", got, sqlitestore.DerivedIndexVersion)
	}
}

func TestMigrateV13ToV14MarksBundlesIncomplete(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "index.db")
	root := t.TempDir()
	store, err := sqlitestore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Ingest(ctx, sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("ALTER TABLE bundles DROP COLUMN derived_index_version"); err != nil {
		t.Fatalf("simulate v13 schema: %v", err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 13"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = sqlitestore.Open(path)
	if err != nil {
		t.Fatalf("migrate v13 to v14: %v", err)
	}
	defer store.Close()
	db := storeTestDB(t, path)
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 16 {
		t.Fatalf("migrated user_version = %d, want 16", version)
	}
	assertBundlesDerivedColumn(t, db, "0")
	if got := bundleDerivedIndexVersion(t, db, root); got != 0 {
		t.Fatalf("migrated derived_index_version = %d, want 0", got)
	}
	if err := store.CheckDerivedIndex(ctx, root); !errors.Is(err, sqlitestore.ErrIndexIncomplete) {
		t.Fatalf("CheckDerivedIndex = %v, want ErrIndexIncomplete", err)
	}
	if _, err := store.LoadBundle(ctx, root); !errors.Is(err, sqlitestore.ErrIndexIncomplete) {
		t.Fatalf("LoadBundle = %v, want ErrIndexIncomplete", err)
	}

	if _, err := store.Rebuild(ctx, sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	if got := bundleDerivedIndexVersion(t, db, root); got != sqlitestore.DerivedIndexVersion {
		t.Fatalf("rebuilt derived_index_version = %d, want %d", got, sqlitestore.DerivedIndexVersion)
	}
	loaded, err := store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 2 {
		t.Fatalf("concepts = %d, want 2", len(loaded.Concepts))
	}
}

func TestDerivedIndexWritePathsSetMarker(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "index.db")
	root := t.TempDir()
	writeSampleFiles(t, root)
	store, err := sqlitestore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := storeTestDB(t, path)
	tamper := func() {
		t.Helper()
		if _, err := db.Exec("UPDATE bundles SET derived_index_version = 0 WHERE bundle_root = ?", root); err != nil {
			t.Fatal(err)
		}
		if err := store.CheckDerivedIndex(ctx, root); !errors.Is(err, sqlitestore.ErrIndexIncomplete) {
			t.Fatalf("CheckDerivedIndex = %v, want ErrIndexIncomplete", err)
		}
	}
	assertCurrent := func(label string) {
		t.Helper()
		if got := bundleDerivedIndexVersion(t, db, root); got != sqlitestore.DerivedIndexVersion {
			t.Fatalf("%s: derived_index_version = %d, want %d", label, got, sqlitestore.DerivedIndexVersion)
		}
		if err := store.CheckDerivedIndex(ctx, root); err != nil {
			t.Fatalf("%s: CheckDerivedIndex = %v", label, err)
		}
	}

	if _, err := store.Ingest(ctx, sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	assertCurrent("ingest")

	tamper()
	if _, err := store.Rebuild(ctx, sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	assertCurrent("rebuild")

	tamper()
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte(`---
type: Concept
title: "B Updated"
keywords:
  - "beta"
---

# B Updated
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if report, err := store.Sync(ctx, root, sqlitestore.SyncOptions{}); err != nil {
		t.Fatal(err)
	} else if report.Updated != 1 {
		t.Fatalf("sync report = %+v, want updated=1", report)
	}
	assertCurrent("sync")

	tamper()
	if _, err := store.StoreInline(ctx, root, inlineConcept("inl", "inlinebody", []string{"inl"})); err != nil {
		t.Fatal(err)
	}
	assertCurrent("inline create")

	tamper()
	if _, err := store.StoreInline(ctx, root, inlineConcept("inl", "inlinebody updated", []string{"inl"})); err != nil {
		t.Fatal(err)
	}
	assertCurrent("inline update")
}

func TestDerivedIndexIncompleteRejectsReads(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "index.db")
	root := t.TempDir()
	store, err := sqlitestore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Ingest(ctx, sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	db := storeTestDB(t, path)
	if _, err := db.Exec("UPDATE bundles SET derived_index_version = 0 WHERE bundle_root = ?", root); err != nil {
		t.Fatal(err)
	}

	checks := []struct {
		name string
		run  func() error
	}{
		{"CheckDerivedIndex", func() error { return store.CheckDerivedIndex(ctx, root) }},
		{"LoadBundle", func() error { _, err := store.LoadBundle(ctx, root); return err }},
		{"FuzzyHits", func() error { _, err := store.FuzzyHits(ctx, root, "alpha", 10); return err }},
		{"FuzzyHitsEmptyQuery", func() error { _, err := store.FuzzyHits(ctx, root, "", 10); return err }},
		{"KeywordHits", func() error { _, err := store.KeywordHits(ctx, root, "alpha", 10); return err }},
		{"SearchBM25", func() error { _, err := store.SearchBM25(ctx, root, "alpha", 10); return err }},
		{"ExplainFuzzy", func() error { _, err := store.ExplainFuzzy(ctx, root, "alpha", "a"); return err }},
		{"ExplainBM25", func() error { _, err := store.ExplainBM25(ctx, root, "alpha", 10, "a"); return err }},
		{"ExplainHybrid", func() error { _, err := store.ExplainHybrid(ctx, root, "alpha", 10, "a"); return err }},
		{"SemanticHits", func() error { _, err := store.SemanticHits(ctx, root, "model", []float32{1}, 10); return err }},
	}
	for _, check := range checks {
		err := check.run()
		if !errors.Is(err, sqlitestore.ErrIndexIncomplete) {
			t.Fatalf("%s = %v, want ErrIndexIncomplete", check.name, err)
		}
		if check.name == "CheckDerivedIndex" && !strings.Contains(err.Error(), root) {
			t.Fatalf("error must name bundle path: %v", err)
		}
	}
	if err := store.CheckDerivedIndex(ctx, filepath.Join(t.TempDir(), "missing")); !errors.Is(err, sqlitestore.ErrBundleNotIndexed) {
		t.Fatalf("missing bundle CheckDerivedIndex = %v, want ErrBundleNotIndexed", err)
	}
}
