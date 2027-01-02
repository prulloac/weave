package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func embeddingBundle(root string) *contractv1.Bundle {
	concepts := make([]contractv1.OkfConcept, 0, 3)
	validations := make([]contractv1.ConceptValidation, 0, 3)
	for _, id := range []string{"alpha", "beta", "gamma"} {
		title := id
		concepts = append(concepts, contractv1.OkfConcept{
			ID: id, Path: id + ".md", Type: "Concept", Title: &title,
			Keywords:    []string{id},
			Frontmatter: map[string]any{"type": "Concept", "keywords": []any{id}},
			Body:        "# " + id,
		})
		validations = append(validations, contractv1.ConceptValidation{
			ID: id, HasFrontmatter: true, HasType: true, HasKeywords: true,
		})
	}
	return &contractv1.Bundle{
		Root:       root,
		Concepts:   concepts,
		Validation: contractv1.Validation{Valid: true, Concepts: validations},
	}
}

func fakeEmbedder(text, _ string) (sqlitestore.Embedding, error) {
	vector := []float32{0, 0, 1}
	switch {
	case strings.Contains(text, "alpha"):
		vector = []float32{1, 0, 0}
	case strings.Contains(text, "beta"):
		vector = []float32{0, 1, 0}
	}
	return sqlitestore.Embedding{Model: "test-model", Dim: 3, Vector: vector}, nil
}

func TestIngestStoresEmbeddingsAndSemanticHits(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_, err = store.Ingest(ctx, embeddingBundle(root), sqlitestore.IngestOptions{
		Mode: "strict",
		Embedder: func(ctx context.Context, text, mediaType string) (sqlitestore.Embedding, error) {
			return fakeEmbedder(text, mediaType)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	spaces, err := store.EmbeddingSpaces(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(spaces) != 1 || spaces[0].Model != "test-model" || spaces[0].Dim != 3 || spaces[0].Rows != 3 {
		t.Fatalf("spaces = %+v", spaces)
	}
	hits, err := store.SemanticHits(ctx, root, "test-model", []float32{1, 0, 0}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 3 || hits[0].DocID != "alpha" {
		t.Fatalf("hits = %+v", hits)
	}
}

func TestEmbeddingFailureKeepsDocument(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	report, err := store.Ingest(ctx, embeddingBundle(root), sqlitestore.IngestOptions{
		Mode: "strict",
		Embedder: func(ctx context.Context, text, mediaType string) (sqlitestore.Embedding, error) {
			return sqlitestore.Embedding{}, errors.New("embedder down")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Documents != 3 || report.Warnings < 3 {
		t.Fatalf("report = %+v", report)
	}
	if _, err := store.SemanticHits(ctx, root, "test-model", []float32{1, 0, 0}, 3); err == nil {
		t.Fatal("expected missing space")
	}
}

func TestEmbeddingAuditFindings(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Ingest(ctx, embeddingBundle(root), sqlitestore.IngestOptions{
		Mode: "strict",
		Embedder: func(ctx context.Context, text, mediaType string) (sqlitestore.Embedding, error) {
			return fakeEmbedder(text, mediaType)
		},
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(
		"UPDATE documents SET content_hash = 'changed' WHERE bundle_root = ? AND id = 'alpha'",
		root); err != nil {
		t.Fatal(err)
	}
	findings, err := store.EmbeddingFindings(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	stale := 0
	for _, finding := range findings {
		if finding.Code == contractv1.AuditEmbeddingStale && finding.Concept == "alpha" {
			stale++
		}
	}
	if stale != 1 {
		t.Fatalf("stale findings = %+v", findings)
	}

	spaces, err := store.EmbeddingSpaces(ctx, root)
	if err != nil || len(spaces) != 1 {
		t.Fatalf("spaces=%+v err=%v", spaces, err)
	}
	if _, err := raw.Exec("DELETE FROM " + spaces[0].Table + " WHERE doc_id = 'beta'"); err != nil {
		t.Fatal(err)
	}
	findings, err = store.EmbeddingFindings(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	mismatch := false
	for _, finding := range findings {
		if finding.Code == contractv1.AuditEmbeddingIndexMismatch {
			mismatch = true
		}
	}
	if !mismatch {
		t.Fatalf("missing mismatch finding: %+v", findings)
	}
}

func TestEmbeddingCleanupOnIngestRemoval(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	bundle := embeddingBundle(root)
	if _, err := store.Ingest(ctx, bundle, sqlitestore.IngestOptions{
		Mode: "strict",
		Embedder: func(ctx context.Context, text, mediaType string) (sqlitestore.Embedding, error) {
			return fakeEmbedder(text, mediaType)
		},
	}); err != nil {
		t.Fatal(err)
	}
	spaces, err := store.EmbeddingSpaces(ctx, root)
	if err != nil || len(spaces) != 1 {
		t.Fatalf("spaces=%+v err=%v", spaces, err)
	}
	reduced := &contractv1.Bundle{
		Root:       root,
		Concepts:   bundle.Concepts[:2],
		Validation: contractv1.Validation{Valid: true, Concepts: bundle.Validation.Concepts[:2]},
	}
	if _, err := store.Ingest(ctx, reduced, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var sourceCount, indexCount int
	if err := raw.QueryRow(
		"SELECT COUNT(*) FROM document_embeddings WHERE bundle_root = ?", root).Scan(&sourceCount); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRow(
		"SELECT COUNT(*) FROM "+spaces[0].Table+" WHERE bundle_root = ?", root).Scan(&indexCount); err != nil {
		t.Fatal(err)
	}
	if sourceCount != 0 || indexCount != 0 {
		t.Fatalf("removed ingest left source=%d index=%d embedding rows", sourceCount, indexCount)
	}
}

func TestRebuildAndDropEmbeddingSpace(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Ingest(ctx, embeddingBundle(root), sqlitestore.IngestOptions{
		Mode: "strict",
		Embedder: func(ctx context.Context, text, mediaType string) (sqlitestore.Embedding, error) {
			return fakeEmbedder(text, mediaType)
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.RebuildEmbeddingSpace(ctx, root, "test-model", 3); err != nil {
		t.Fatal(err)
	}
	hits, err := store.SemanticHits(ctx, root, "test-model", []float32{0, 1, 0}, 1)
	if err != nil || len(hits) != 1 || hits[0].DocID != "beta" {
		t.Fatalf("hits=%+v err=%v", hits, err)
	}
	if err := store.DropEmbeddingSpace(ctx, root, "test-model", 3, false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SemanticHits(ctx, root, "test-model", []float32{0, 1, 0}, 1); err == nil {
		t.Fatal("expected dropped space to be missing")
	}
}

func TestRebuildEmbeddingSpaceRecreatesMissingTable(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Ingest(ctx, embeddingBundle(root), sqlitestore.IngestOptions{
		Mode: "strict",
		Embedder: func(ctx context.Context, text, mediaType string) (sqlitestore.Embedding, error) {
			return fakeEmbedder(text, mediaType)
		},
	}); err != nil {
		t.Fatal(err)
	}
	spaces, err := store.EmbeddingSpaces(ctx, root)
	if err != nil || len(spaces) != 1 {
		t.Fatalf("spaces=%+v err=%v", spaces, err)
	}
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec("DROP TABLE " + spaces[0].Table); err != nil {
		t.Fatal(err)
	}
	if err := store.RebuildEmbeddingSpace(ctx, root, "test-model", 3); err != nil {
		t.Fatalf("rebuild after table drop: %v", err)
	}
	hits, err := store.SemanticHits(ctx, root, "test-model", []float32{1, 0, 0}, 3)
	if err != nil || len(hits) != 3 || hits[0].DocID != "alpha" {
		t.Fatalf("hits=%+v err=%v", hits, err)
	}
}

func TestRebuildEmbeddingSpaceRequiresSources(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Ingest(ctx, embeddingBundle(root), sqlitestore.IngestOptions{
		Mode: "strict",
		Embedder: func(ctx context.Context, text, mediaType string) (sqlitestore.Embedding, error) {
			return fakeEmbedder(text, mediaType)
		},
	}); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := store.RebuildEmbeddingSpace(ctx, other, "test-model", 3); err == nil ||
		!strings.Contains(err.Error(), "with-embedder") {
		t.Fatalf("empty source rebuild error = %v", err)
	}
}

func TestReembedBundleClearsStaleRows(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Ingest(ctx, embeddingBundle(root), sqlitestore.IngestOptions{
		Mode: "strict",
		Embedder: func(ctx context.Context, text, mediaType string) (sqlitestore.Embedding, error) {
			return fakeEmbedder(text, mediaType)
		},
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec("DELETE FROM documents WHERE bundle_root = ? AND id = 'gamma'", root); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(
		"UPDATE documents SET title = '', description = NULL, body_raw = '' WHERE bundle_root = ? AND id = 'alpha'",
		root); err != nil {
		t.Fatal(err)
	}
	count, err := store.ReembedBundle(ctx, root, "test-model",
		func(ctx context.Context, text, mediaType string) (sqlitestore.Embedding, error) {
			return fakeEmbedder(text, mediaType)
		})
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("re-embedded count = %d, want 1", count)
	}
	var sourceCount, indexCount int
	if err := raw.QueryRow(
		"SELECT COUNT(*) FROM document_embeddings WHERE bundle_root = ?", root).Scan(&sourceCount); err != nil {
		t.Fatal(err)
	}
	spaces, err := store.EmbeddingSpaces(ctx, root)
	if err != nil || len(spaces) != 1 {
		t.Fatalf("spaces=%+v err=%v", spaces, err)
	}
	if err := raw.QueryRow(
		"SELECT COUNT(*) FROM "+spaces[0].Table+" WHERE bundle_root = ?", root).Scan(&indexCount); err != nil {
		t.Fatal(err)
	}
	if sourceCount != 1 || indexCount != 1 {
		t.Fatalf("stale rows after reembed: source=%d index=%d, want 1/1", sourceCount, indexCount)
	}
}

func TestPruneSourceCleansVec0(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Ingest(ctx, embeddingBundle(root), sqlitestore.IngestOptions{
		Mode: "strict",
		Embedder: func(ctx context.Context, text, mediaType string) (sqlitestore.Embedding, error) {
			return fakeEmbedder(text, mediaType)
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSource(ctx, sqlitestore.SourceRecord{
		Alias: "docs", Path: root, Status: sqlitestore.SourceActive,
	}); err != nil {
		t.Fatal(err)
	}
	spaces, err := store.EmbeddingSpaces(ctx, root)
	if err != nil || len(spaces) != 1 {
		t.Fatalf("spaces=%+v err=%v", spaces, err)
	}
	if err := store.PruneSource(ctx, "docs"); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, query := range []string{
		"SELECT COUNT(*) FROM " + spaces[0].Table + " WHERE bundle_root = ?",
		"SELECT COUNT(*) FROM document_embeddings WHERE bundle_root = ?",
		"SELECT COUNT(*) FROM bundles WHERE bundle_root = ?",
	} {
		var count int
		if err := raw.QueryRow(query, root).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("%s left %d rows", query, count)
		}
	}
}
