package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func TestMigrateV3AddsSearchTokens(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("DROP TABLE search_tokens"); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 3"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatalf("migrate v3: %v", err)
	}
	defer store.Close()
	var version int
	if err := storeTestDB(t, dbPath).QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 16 {
		t.Fatalf("user_version = %d, want 16", version)
	}
	var count int
	if err := storeTestDB(t, dbPath).QueryRow("SELECT COUNT(*) FROM search_tokens").Scan(&count); err != nil {
		t.Fatalf("search_tokens missing: %v", err)
	}
	if _, err := storeTestDB(t, dbPath).Exec("SELECT COUNT(*) FROM search_vocabulary"); err == nil {
		t.Fatal("search_vocabulary should be removed by v13 migration")
	}
	if err := storeTestDB(t, dbPath).QueryRow("SELECT COUNT(*) FROM extension_data").Scan(&count); err != nil {
		t.Fatalf("extension_data missing: %v", err)
	}
}

func storeTestDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestIngestLoadBundleRoundTrip(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	bundle := sampleBundle(root)
	report, err := store.Ingest(ctx, bundle, sqlitestore.IngestOptions{Mode: "strict"})
	if err != nil {
		t.Fatal(err)
	}
	if report.DB != dbPath || report.Bundle != root || report.Mode != "strict" {
		t.Fatalf("unexpected report: %+v", report)
	}
	if report.Documents != 2 || report.Edges != 1 {
		t.Fatalf("unexpected counts: %+v", report)
	}

	has, err := store.HasBundle(ctx, root)
	if err != nil || !has {
		t.Fatalf("HasBundle=%t err=%v", has, err)
	}
	loaded, err := store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Root != root || len(loaded.Concepts) != 2 || len(loaded.Index) != 2 {
		t.Fatalf("unexpected loaded bundle: %+v", loaded)
	}
	if loaded.Concepts[0].ID != "a" || loaded.Concepts[0].Title == nil || *loaded.Concepts[0].Title != "A" {
		t.Fatalf("concept a was not preserved: %+v", loaded.Concepts[0])
	}
	if loaded.Concepts[0].Body != "# A\n\nSee [B](b.md).\n" {
		t.Fatalf("body was not preserved: %q", loaded.Concepts[0].Body)
	}
	if len(loaded.Concepts[0].Links) != 1 || !loaded.Concepts[0].Links[0].ResolvesInBundle {
		t.Fatalf("links were not preserved: %+v", loaded.Concepts[0].Links)
	}
	if !loaded.Validation.Valid {
		t.Fatal("validation was not preserved")
	}
}

func TestIngestReplacesOnlyTargetBundle(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitestore.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	rootA := t.TempDir()
	rootB := t.TempDir()
	bundleA := sampleBundle(rootA)
	bundleB := sampleBundle(rootB)
	bundleB.Concepts = []contractv1.OkfConcept{{
		ID: "b", Path: "b.md", Type: "Concept", Keywords: []string{"b"}, Body: "# B",
	}}
	bundleB.Index = []contractv1.IndexEntry{{Title: "B", Target: "b.md"}}

	if _, err := store.Ingest(ctx, bundleA, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Ingest(ctx, bundleB, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Ingest(ctx, bundleA, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}

	loadedA, err := store.LoadBundle(ctx, rootA)
	if err != nil {
		t.Fatal(err)
	}
	if len(loadedA.Concepts) != 2 {
		t.Fatalf("bundle A concepts=%d, want 2", len(loadedA.Concepts))
	}
	loadedB, err := store.LoadBundle(ctx, rootB)
	if err != nil {
		t.Fatal(err)
	}
	if len(loadedB.Concepts) != 1 {
		t.Fatalf("bundle B concepts=%d, want 1", len(loadedB.Concepts))
	}
}

func TestSync(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	writeSampleFiles(t, root)
	store, err := sqlitestore.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if _, err := store.Ingest(ctx, sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}

	report, err := store.Sync(ctx, root, sqlitestore.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Skipped != 2 || report.Added != 0 || report.Updated != 0 || report.Removed != 0 {
		t.Fatalf("unexpected no-op sync: %+v", report)
	}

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
	report, err = store.Sync(ctx, root, sqlitestore.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Updated != 1 || report.Skipped != 1 {
		t.Fatalf("unexpected update sync: %+v", report)
	}

	if err := os.Remove(filepath.Join(root, "b.md")); err != nil {
		t.Fatal(err)
	}
	report, err = store.Sync(ctx, root, sqlitestore.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Removed != 1 || report.Skipped != 1 {
		t.Fatalf("unexpected remove sync: %+v", report)
	}
	loaded, err := store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 1 || len(loaded.Concepts[0].Links) != 1 {
		t.Fatalf("unexpected loaded bundle: %+v", loaded)
	}
	if loaded.Concepts[0].Links[0].ResolvesInBundle {
		t.Fatal("expected a's link to b to be dangling")
	}
}

func TestMissingBundle(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitestore.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	has, err := store.HasBundle(ctx, "/missing")
	if err != nil || has {
		t.Fatalf("HasBundle=%t err=%v", has, err)
	}
	if _, err := store.LoadBundle(ctx, "/missing"); !errors.Is(err, sqlitestore.ErrBundleNotIndexed) {
		t.Fatalf("expected ErrBundleNotIndexed, got %v", err)
	}
}

func TestSchemaVersionMismatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	if _, err := sqlitestore.Open(path); err == nil {
		t.Fatal("expected schema version error")
	}
}

func TestDefaultPathUsesHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	path, err := sqlitestore.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".kumonosu", "index.db"); path != want {
		t.Fatalf("path=%q, want %q", path, want)
	}
}

func writeSampleFiles(t *testing.T, root string) {
	t.Helper()
	files := map[string]string{
		"a.md": `---
type: Concept
title: "A"
keywords:
  - "alpha"
---

# A

See [B](b.md).
`,
		"b.md": `---
type: Concept
title: "B"
keywords:
  - "beta"
---

# B
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func sampleBundle(root string) *contractv1.Bundle {
	titleA := "A"
	titleB := "B"
	resolved := "b.md"
	return &contractv1.Bundle{
		Root: root,
		Concepts: []contractv1.OkfConcept{
			{
				ID: "a", Path: "a.md", Type: "Concept", Title: &titleA,
				Keywords: []string{"alpha"}, Tags: []string{"tag"},
				Frontmatter: map[string]any{"type": "Concept", "keywords": []any{"alpha"}},
				Body:        "# A\n\nSee [B](b.md).\n",
				Links: []contractv1.OkfLink{{
					Raw: "[B](b.md)", Target: "b.md", Resolved: &resolved, ResolvesInBundle: true,
				}},
			},
			{
				ID: "b", Path: "b.md", Type: "Concept", Title: &titleB,
				Keywords:    []string{"beta"},
				Frontmatter: map[string]any{"type": "Concept", "keywords": []any{"beta"}},
				Body:        "# B",
			},
		},
		Index: []contractv1.IndexEntry{
			{Title: "A", Target: "a.md"},
			{Title: "B", Target: "b.md"},
		},
		Validation: contractv1.Validation{
			Valid: true,
			Concepts: []contractv1.ConceptValidation{
				{ID: "a", HasFrontmatter: true, HasType: true, HasKeywords: true},
				{ID: "b", HasFrontmatter: true, HasType: true, HasKeywords: true},
			},
		},
	}
}
