package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func bundleGeneration(t *testing.T, db *sql.DB, root string) int64 {
	t.Helper()
	var generation int64
	if err := db.QueryRow(
		"SELECT generation FROM bundles WHERE bundle_root = ?", root).Scan(&generation); err != nil {
		t.Fatalf("generation: %v", err)
	}
	return generation
}

func assertBundlesGenerationColumn(t *testing.T, db *sql.DB, wantDefault string) {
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
		if name != "generation" {
			continue
		}
		found = true
		if kind != "INTEGER" || required == 0 || !defaultVal.Valid || defaultVal.String != wantDefault {
			t.Fatalf("generation column = %q %q notnull=%d default=%v",
				kind, name, required, defaultVal)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("missing generation column on bundles")
	}
}

func TestSchemaV15BundleGenerationColumn(t *testing.T) {
	ctx := context.Background()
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
	assertBundlesGenerationColumn(t, db, "1")

	root := t.TempDir()
	if _, err := store.Ingest(ctx, sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	if got := bundleGeneration(t, db, root); got != 1 {
		t.Fatalf("generation = %d, want 1", got)
	}
	state, err := store.BundleState(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if state.Root != root || state.Generation != 1 ||
		state.DerivedIndexVersion != sqlitestore.DerivedIndexVersion ||
		state.SchemaVersion != 16 || !state.Tokenizer.Builtin() {
		t.Fatalf("unexpected bundle state: %+v", state)
	}
	bundle, snapshotState, err := store.LoadBundleSnapshot(ctx, root, sqlitestore.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Concepts) != 2 || snapshotState != state {
		t.Fatalf("snapshot bundle=%d state=%+v, want state=%+v", len(bundle.Concepts), snapshotState, state)
	}
	if _, err := store.BundleState(ctx, filepath.Join(t.TempDir(), "missing")); !errors.Is(err, sqlitestore.ErrBundleNotIndexed) {
		t.Fatalf("missing BundleState = %v, want ErrBundleNotIndexed", err)
	}
}

func TestMigrateV14ToV15AddsGeneration(t *testing.T) {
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
	if _, err := raw.Exec("ALTER TABLE bundles DROP COLUMN generation"); err != nil {
		t.Fatalf("simulate v14 schema: %v", err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 14"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = sqlitestore.Open(path)
	if err != nil {
		t.Fatalf("migrate v14 to v15: %v", err)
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
	assertBundlesGenerationColumn(t, db, "1")
	if got := bundleGeneration(t, db, root); got != 1 {
		t.Fatalf("migrated generation = %d, want 1", got)
	}
	if got := bundleDerivedIndexVersion(t, db, root); got != sqlitestore.DerivedIndexVersion {
		t.Fatalf("migrated derived_index_version = %d, want %d", got, sqlitestore.DerivedIndexVersion)
	}
	if err := store.CheckDerivedIndex(ctx, root); err != nil {
		t.Fatalf("migrated CheckDerivedIndex = %v", err)
	}
	loaded, state, err := store.LoadBundleSnapshot(ctx, root, sqlitestore.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 2 || state.Generation != 1 {
		t.Fatalf("migrated bundle=%d state=%+v", len(loaded.Concepts), state)
	}
}

func TestBundleGenerationWritePaths(t *testing.T) {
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

	assertGeneration := func(label string, want int64) {
		t.Helper()
		if got := bundleGeneration(t, db, root); got != want {
			t.Fatalf("%s generation = %d, want %d", label, got, want)
		}
		state, err := store.BundleState(ctx, root)
		if err != nil {
			t.Fatalf("%s BundleState: %v", label, err)
		}
		if state.Generation != want {
			t.Fatalf("%s BundleState generation = %d, want %d", label, state.Generation, want)
		}
	}

	if _, err := store.Ingest(ctx, sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	assertGeneration("ingest", 1)

	if _, err := store.Ingest(ctx, sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	assertGeneration("re-ingest", 2)

	if _, err := store.Rebuild(ctx, sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	assertGeneration("rebuild", 3)

	if report, err := store.Sync(ctx, root, sqlitestore.SyncOptions{}); err != nil {
		t.Fatal(err)
	} else if report.Added != 0 || report.Updated != 0 || report.Removed != 0 {
		t.Fatalf("no-op sync report = %+v", report)
	}
	assertGeneration("no-op sync", 3)

	// A sync with identical artifact/relation options is also a no-op.
	if _, err := store.Sync(ctx, root, sqlitestore.SyncOptions{
		ArtifactsSet: true, RelationDefaultsSet: true,
	}); err != nil {
		t.Fatal(err)
	}
	assertGeneration("no-op sync options", 3)

	if _, err := store.Sync(ctx, root, sqlitestore.SyncOptions{
		ArtifactsSet: true,
		Artifacts:    []sqlitestore.ArtifactRecord{{Path: "out.json", Content: []byte("{}")}},
	}); err != nil {
		t.Fatal(err)
	}
	assertGeneration("artifact sync", 4)

	if _, err := store.Sync(ctx, root, sqlitestore.SyncOptions{
		ArtifactsSet: true,
		Artifacts:    []sqlitestore.ArtifactRecord{{Path: "out.json", Content: []byte("{}")}},
	}); err != nil {
		t.Fatal(err)
	}
	assertGeneration("identical artifact sync", 4)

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
	assertGeneration("sync change", 5)

	if _, err := store.StoreInline(ctx, root, inlineConcept("inl", "inlinebody", []string{"inl"})); err != nil {
		t.Fatal(err)
	}
	assertGeneration("inline create", 6)

	if _, err := store.StoreInline(ctx, root, inlineConcept("inl", "inlinebody updated", []string{"inl"})); err != nil {
		t.Fatal(err)
	}
	assertGeneration("inline update", 7)

	// A new inline-only bundle starts at generation 1.
	newRoot := filepath.Join(t.TempDir(), "missing", "notes")
	if _, err := store.StoreInline(ctx, newRoot, inlineConcept("only", "body", []string{"only"})); err != nil {
		t.Fatal(err)
	}
	if got := bundleGeneration(t, db, newRoot); got != 1 {
		t.Fatalf("inline-only generation = %d, want 1", got)
	}

	// Tokenizer and derived marker changes are reflected in BundleState.
	tokenizer := &sqlitestore.Tokenizer{Name: "custom", Version: "1.0.0", CacheKey: "ck", ID: "sha256:test"}
	if _, err := store.Sync(ctx, root, sqlitestore.SyncOptions{Tokenizer: tokenizer}); err != nil {
		t.Fatal(err)
	}
	state, err := store.BundleState(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if state.Tokenizer.Name != "custom" || state.Tokenizer.Version != "1.0.0" ||
		state.Tokenizer.CacheKey != "ck" || state.Tokenizer.ID != "sha256:test" {
		t.Fatalf("tokenizer state = %+v", state.Tokenizer)
	}
	assertGeneration("tokenizer sync", 8)

	if _, err := store.ReembedBundle(ctx, root, "model", func(_ context.Context, _, _ string) (sqlitestore.Embedding, error) {
		return sqlitestore.Embedding{Model: "model", Dim: 2, Vector: []float32{1, 0}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	assertGeneration("reembed", 9)

	if err := store.DropEmbeddingSpace(ctx, root, "model", 2, false); err != nil {
		t.Fatal(err)
	}
	assertGeneration("drop embedding", 10)

	if err := store.ReplaceExtensionData(ctx, root, "test", "a", nil); err != nil {
		t.Fatal(err)
	}
	assertGeneration("extension data", 11)
	if err := store.DeleteExtensionDataForBundle(ctx, root); err != nil {
		t.Fatal(err)
	}
	assertGeneration("delete extension data", 12)

	// The derived incomplete marker is still enforced on snapshot loads.
	if _, err := db.Exec("UPDATE bundles SET derived_index_version = 0 WHERE bundle_root = ?", root); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.LoadBundleSnapshot(ctx, root, sqlitestore.LoadOptions{}); !errors.Is(err, sqlitestore.ErrIndexIncomplete) {
		t.Fatalf("incomplete snapshot = %v, want ErrIndexIncomplete", err)
	}
}
