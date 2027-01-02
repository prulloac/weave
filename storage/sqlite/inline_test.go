package sqlite_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func stringPointer(value string) *string { return &value }

func writeBundleFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func openRawDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func inlineConcept(id, body string, keywords []string) contractv1.OkfConcept {
	title := "Title " + id
	status := contractv1.StatusDraft
	frontmatter := map[string]any{
		"type":     "note",
		"keywords": keywords,
		"title":    title,
		"status":   string(status),
	}
	return contractv1.OkfConcept{
		ID:          id,
		Path:        id + ".md",
		Origin:      "inline",
		Frontmatter: frontmatter,
		Type:        "note",
		Keywords:    keywords,
		Title:       &title,
		Status:      &status,
		Body:        body,
		Links:       []contractv1.OkfLink{},
	}
}

func link(raw, target, resolved string) contractv1.OkfLink {
	return contractv1.OkfLink{
		Raw: raw, Target: target, Resolved: &resolved, ResolvesInBundle: false,
	}
}

func TestStoreInlineCreatesBundleAndReads(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "missing", "notes")
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	description := "A stored note"
	status := contractv1.StatusDraft
	concept := contractv1.OkfConcept{
		ID:          "alpha",
		Path:        "alpha.md",
		Origin:      "inline",
		Type:        "note",
		Title:       stringPointer("Alpha note"),
		Description: &description,
		Keywords:    []string{"alpha", "beta"},
		Tags:        []string{"topic"},
		Status:      &status,
		Frontmatter: map[string]any{
			"type": "note", "keywords": []string{"alpha", "beta"}, "title": "Alpha note",
			"description": description, "tags": []string{"topic"}, "status": "draft", "owner": "team",
		},
		Body:  "# Alpha\n\nSee [Beta](beta.md).\n",
		Links: []contractv1.OkfLink{link("[Beta](beta.md)", "beta.md", "beta.md")},
	}
	result, err := store.StoreInline(ctx, root, concept)
	if err != nil {
		t.Fatal(err)
	}
	if result.Bundle != root || result.DB != dbPath || result.ID != "alpha" || result.Path != "alpha.md" ||
		result.Origin != "inline" || !result.Created || result.Updated {
		t.Fatalf("unexpected result: %+v", result)
	}
	sum := sha256.Sum256([]byte(concept.Body))
	if result.ContentHash != hex.EncodeToString(sum[:]) {
		t.Fatalf("unexpected content hash: %q", result.ContentHash)
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store must not create the bundle root: %v", err)
	}

	raw := openRawDB(t, dbPath)
	var mode, indexJSON, assetJSON, tokenizerName, tokenizerVersion, tokenizerCache, tokenizerID, validationJSON string
	if err := raw.QueryRow(`
		SELECT mode, index_json, asset_types_json, tokenizer_name, tokenizer_version,
		       tokenizer_cache_key, tokenizer_id, validation_json
		FROM bundles WHERE bundle_root = ?`, root).Scan(
		&mode, &indexJSON, &assetJSON, &tokenizerName, &tokenizerVersion,
		&tokenizerCache, &tokenizerID, &validationJSON); err != nil {
		t.Fatal(err)
	}
	if mode != "strict" || indexJSON != "[]" || assetJSON != "[]" ||
		tokenizerName != "" || tokenizerVersion != "" || tokenizerCache != "" || tokenizerID != "" {
		t.Fatalf("unexpected bundle row: %q %q %q %q %q %q %q",
			mode, indexJSON, assetJSON, tokenizerName, tokenizerVersion, tokenizerCache, tokenizerID)
	}
	if !strings.Contains(validationJSON, `"id":"alpha"`) || !strings.Contains(validationJSON, `"has_keywords":true`) {
		t.Fatalf("unexpected validation: %s", validationJSON)
	}

	var origin, filePath, docType, kind, mediaType, metadata, policy, bodyRaw string
	var size, storedSize int64
	var compressed []byte
	var codec sql.NullString
	var updatedAt int64
	if err := raw.QueryRow(`
		SELECT origin, file_path, doc_type, content_kind, media_type, content_metadata,
		       privacy_policy, body_raw, body_compressed, body_codec, size, stored_size, updated_at
		FROM documents WHERE bundle_root = ? AND id = 'alpha'`, root).Scan(
		&origin, &filePath, &docType, &kind, &mediaType, &metadata, &policy,
		&bodyRaw, &compressed, &codec, &size, &storedSize, &updatedAt); err != nil {
		t.Fatal(err)
	}
	if origin != "inline" || filePath != "alpha.md" || docType != "note" || kind != "document" ||
		mediaType != "text/markdown" || metadata != `{"v":1}` || policy != "none" ||
		bodyRaw != concept.Body || compressed != nil || codec.Valid ||
		size != int64(len(concept.Body)) || storedSize != size || updatedAt <= 0 {
		t.Fatalf("unexpected inline row: origin=%q path=%q type=%q kind=%q media=%q meta=%q policy=%q codec=%v size=%d/%d updated=%d body=%q",
			origin, filePath, docType, kind, mediaType, metadata, policy, codec, size, storedSize, updatedAt, bodyRaw)
	}

	loaded, err := store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 1 {
		t.Fatalf("concepts = %d, want 1", len(loaded.Concepts))
	}
	loadedConcept := loaded.Concepts[0]
	if loadedConcept.Origin != "inline" || loadedConcept.Body != concept.Body ||
		loadedConcept.Title == nil || *loadedConcept.Title != "Alpha note" ||
		loadedConcept.Description == nil || *loadedConcept.Description != description ||
		loadedConcept.Status == nil || *loadedConcept.Status != contractv1.StatusDraft ||
		len(loadedConcept.Tags) != 1 || loadedConcept.Tags[0] != "topic" ||
		loadedConcept.Frontmatter["owner"] != "team" ||
		len(loadedConcept.Links) != 1 || loadedConcept.Links[0].ResolvesInBundle {
		t.Fatalf("unexpected loaded concept: %+v", loadedConcept)
	}

	beta := inlineConcept("beta", "# Beta\n\nBack to [Alpha](alpha.md).\n", []string{"gamma"})
	beta.Links = []contractv1.OkfLink{link("[Alpha](alpha.md)", "alpha.md", "alpha.md")}
	betaResult, err := store.StoreInline(ctx, root, beta)
	if err != nil {
		t.Fatal(err)
	}
	if !betaResult.Created || betaResult.Updated {
		t.Fatalf("unexpected beta result: %+v", betaResult)
	}
	loaded, err = store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 2 {
		t.Fatalf("concepts = %d, want 2", len(loaded.Concepts))
	}
	for _, concept := range loaded.Concepts {
		if len(concept.Links) != 1 || !concept.Links[0].ResolvesInBundle {
			t.Fatalf("link did not resolve for %s: %+v", concept.ID, concept.Links)
		}
	}
	edgeRows, err := raw.Query(`SELECT source_id, target_id, edge_type, dangling FROM edges WHERE bundle_root = ? ORDER BY source_id`, root)
	if err != nil {
		t.Fatal(err)
	}
	edgeCount := 0
	for edgeRows.Next() {
		var source, target, kind string
		var dangling int
		if err := edgeRows.Scan(&source, &target, &kind, &dangling); err != nil {
			t.Fatal(err)
		}
		edgeCount++
		if kind != "link" || dangling != 0 {
			t.Fatalf("unexpected edge: %s -> %s %s dangling=%d", source, target, kind, dangling)
		}
	}
	edgeRows.Close()
	if edgeCount != 2 {
		t.Fatalf("edges = %d, want 2", edgeCount)
	}
}

func TestStoreInlineUpsertUpdatesIndexesAndCleansStaleRows(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	writeBundleFile(t, root, "file.md", "---\ntype: Concept\ntitle: \"File\"\nkeywords:\n  - \"file\"\n---\n\n# File\n")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	fileBundle := &contractv1.Bundle{
		Root: root,
		Concepts: []contractv1.OkfConcept{{
			ID: "file", Path: "file.md", Type: "Concept", Title: stringPointer("File"),
			Keywords: []string{"file"}, Frontmatter: map[string]any{"type": "Concept", "keywords": []any{"file"}},
			Body: "# File\n", Links: []contractv1.OkfLink{link("[Target](target.md)", "target.md", "target.md")},
		}},
		Validation: contractv1.Validation{Valid: true, Concepts: []contractv1.ConceptValidation{
			{ID: "file", HasFrontmatter: true, HasType: true, HasKeywords: true, Warnings: []string{}},
		}},
	}
	if _, err := store.Ingest(ctx, fileBundle, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}

	old := inlineConcept("target", "oldbody token", []string{"oldword"})
	old.Links = []contractv1.OkfLink{link("[Old](old.md)", "old.md", "old.md")}
	result, err := store.StoreInline(ctx, root, old)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Created {
		t.Fatalf("first store must create: %+v", result)
	}

	raw := openRawDB(t, dbPath)
	if _, err := raw.Exec(`
		INSERT INTO enrichments (bundle_root, doc_id, enricher_id, data_json)
		VALUES (?, 'target', 'test', '{"inferred_keywords":["stale"]}')`, root); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`
		INSERT INTO document_embeddings (bundle_root, doc_id, model, dim, vector, content_hash, created_at)
		VALUES (?, 'target', 'model', 1, ?, 'stalehash', 1)`, root, []byte{0}); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`
		CREATE VIRTUAL TABLE vec_inline_probe USING vec0(
			bundle_root TEXT PARTITION KEY,
			doc_key TEXT PRIMARY KEY,
			doc_id TEXT,
			content_hash TEXT,
			embedding float[1] distance_metric=cosine)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`
		INSERT INTO embedding_indexes (model, dim, metric, element_type, table_name, active, created_at)
		VALUES ('model', 1, 'cosine', 'float32', 'vec_inline_probe', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`
		INSERT INTO vec_inline_probe (doc_key, bundle_root, doc_id, content_hash, embedding)
		VALUES (?, ?, 'target', 'stalehash', vec_f32(?))`,
		root+"/target", root, []byte{0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}

	updated := inlineConcept("target", "newbody token", []string{"newword"})
	updated.Links = []contractv1.OkfLink{link("[File](file.md)", "file.md", "file.md")}
	result, err = store.StoreInline(ctx, root, updated)
	if err != nil {
		t.Fatal(err)
	}
	if result.Created || !result.Updated {
		t.Fatalf("second store must update: %+v", result)
	}

	var count int
	if err := raw.QueryRow("SELECT COUNT(*) FROM enrichments WHERE bundle_root = ? AND doc_id = 'target'", root).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("stale enrichments = %d, want 0", count)
	}
	if err := raw.QueryRow("SELECT COUNT(*) FROM document_embeddings WHERE bundle_root = ? AND doc_id = 'target'", root).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("stale embeddings = %d, want 0", count)
	}
	if err := raw.QueryRow(
		"SELECT COUNT(*) FROM vec_inline_probe WHERE bundle_root = ? AND doc_id = 'target'", root).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("stale vec0 rows = %d, want 0", count)
	}
	if err := raw.QueryRow("SELECT COUNT(*) FROM documents WHERE bundle_root = ?", root).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("documents = %d, want 2", count)
	}

	keywordOld, err := store.KeywordHits(ctx, root, "oldword", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keywordOld) != 0 {
		t.Fatalf("old keyword still matches: %+v", keywordOld)
	}
	keywordNew, err := store.KeywordHits(ctx, root, "newword", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keywordNew) != 1 || keywordNew[0].ID != "target" {
		t.Fatalf("new keyword missing: %+v", keywordNew)
	}
	bm25Old, err := store.SearchBM25(ctx, root, "oldbody", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(bm25Old) != 0 {
		t.Fatalf("old body still matches: %+v", bm25Old)
	}
	bm25New, err := store.SearchBM25(ctx, root, "newbody", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(bm25New) != 1 || bm25New[0].ID != "target" {
		t.Fatalf("new body missing from BM25: %+v", bm25New)
	}

	var outgoing, oldEdges int
	if err := raw.QueryRow("SELECT COUNT(*) FROM edges WHERE bundle_root = ? AND source_id = 'target' AND target_id = 'file' AND dangling = 0", root).Scan(&outgoing); err != nil {
		t.Fatal(err)
	}
	if outgoing != 1 {
		t.Fatalf("new outgoing edge count = %d, want 1", outgoing)
	}
	if err := raw.QueryRow("SELECT COUNT(*) FROM edges WHERE bundle_root = ? AND source_id = 'target' AND target_id = 'old'", root).Scan(&oldEdges); err != nil {
		t.Fatal(err)
	}
	if oldEdges != 0 {
		t.Fatalf("old outgoing edge count = %d, want 0", oldEdges)
	}
	var incomingDangling int
	if err := raw.QueryRow("SELECT dangling FROM edges WHERE bundle_root = ? AND source_id = 'file' AND target_id = 'target'", root).Scan(&incomingDangling); err != nil {
		t.Fatal(err)
	}
	if incomingDangling != 0 {
		t.Fatalf("incoming edge dangling = %d, want 0", incomingDangling)
	}
	loaded, err := store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 2 {
		t.Fatalf("concepts = %d, want 2", len(loaded.Concepts))
	}
	for _, concept := range loaded.Concepts {
		if len(concept.Links) != 1 || !concept.Links[0].ResolvesInBundle {
			t.Fatalf("links did not resolve for %s: %+v", concept.ID, concept.Links)
		}
	}
}

func TestStoreInlineConflicts(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	writeBundleFile(t, root, "file.md", "---\ntype: Concept\nkeywords:\n  - \"file\"\n---\n\n# File\n")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	bundle := &contractv1.Bundle{
		Root: root,
		Concepts: []contractv1.OkfConcept{
			{ID: "file", Path: "file.md", Type: "Concept", Keywords: []string{"file"}, Body: "# File\n"},
			{ID: "blob", Path: "blob.bin", ContentKind: "blob", MediaType: "application/octet-stream",
				BodyBytes: []byte{1, 2, 3}, BodyText: true, Body: "\x01\x02\x03"},
			{ID: "symbol", Path: "symbol.go", ContentKind: "symbol", MediaType: "text/plain",
				Type: "Symbol", Keywords: []string{"symbol"}, Body: "symbol"},
		},
		Validation: contractv1.Validation{Valid: true},
	}
	if _, err := store.Ingest(ctx, bundle, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	before, err := store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}

	for _, testCase := range []struct {
		id   string
		kind string
	}{
		{"file", "document"},
		{"blob", "blob"},
		{"symbol", "symbol"},
	} {
		_, err := store.StoreInline(ctx, root, inlineConcept(testCase.id, "new", []string{"new"}))
		var conflict *sqlitestore.DocumentIDConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("%s: expected conflict, got %v", testCase.id, err)
		}
		if conflict.ID != testCase.id || conflict.Origin != "file" || conflict.ContentKind != testCase.kind ||
			conflict.Physical || conflict.Path == "" {
			t.Fatalf("%s: unexpected conflict: %+v", testCase.id, conflict)
		}
	}
	after, err := store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Concepts) != len(before.Concepts) {
		t.Fatalf("conflict changed documents: %d -> %d", len(before.Concepts), len(after.Concepts))
	}
	for index := range after.Concepts {
		if after.Concepts[index].Body != before.Concepts[index].Body ||
			after.Concepts[index].Path != before.Concepts[index].Path {
			t.Fatalf("conflict changed existing document %s", after.Concepts[index].ID)
		}
	}

	writeBundleFile(t, root, "physical.md", "existing source\n")
	if _, err := store.StoreInline(ctx, root, inlineConcept("physical", "new", []string{"new"})); err == nil {
		t.Fatal("expected physical file conflict")
	} else {
		var conflict *sqlitestore.DocumentIDConflictError
		if !errors.As(err, &conflict) || !conflict.Physical || conflict.Origin != "file" || conflict.Path != "physical.md" {
			t.Fatalf("unexpected physical conflict: %v", err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "missing-target"), filepath.Join(root, "linked.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.StoreInline(ctx, root, inlineConcept("linked", "new", []string{"new"})); err == nil {
		t.Fatal("expected symlink conflict")
	} else {
		var conflict *sqlitestore.DocumentIDConflictError
		if !errors.As(err, &conflict) || !conflict.Physical || conflict.Path != "linked.md" {
			t.Fatalf("unexpected symlink conflict: %v", err)
		}
	}

	ghost := inlineConcept("ghost", "first", []string{"ghost"})
	if _, err := store.StoreInline(ctx, root, ghost); err != nil {
		t.Fatal(err)
	}
	writeBundleFile(t, root, "ghost.md", "source file appeared\n")
	if _, err := store.StoreInline(ctx, root, inlineConcept("ghost", "second", []string{"ghost"})); err == nil {
		t.Fatal("expected update physical conflict")
	}
	loaded, err := store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	for _, concept := range loaded.Concepts {
		if concept.ID == "ghost" && concept.Body != "first" {
			t.Fatalf("ghost was modified: %+v", concept)
		}
	}
}

func TestStoreInlineRollbackOnFailure(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "missing")
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	first := inlineConcept("roll", "firstbody", []string{"firstword"})
	first.Links = []contractv1.OkfLink{link("[One](one.md)", "one.md", "one.md")}
	if _, err := store.StoreInline(ctx, root, first); err != nil {
		t.Fatal(err)
	}

	raw := openRawDB(t, dbPath)
	if _, err := raw.Exec(`
		CREATE TRIGGER fail_search_tokens BEFORE INSERT ON search_tokens
		BEGIN
			SELECT RAISE(ABORT, 'boom');
		END;`); err != nil {
		t.Fatal(err)
	}

	second := inlineConcept("roll", "secondbody", []string{"secondword"})
	second.Links = []contractv1.OkfLink{link("[Two](two.md)", "two.md", "two.md")}
	if _, err := store.StoreInline(ctx, root, second); err == nil {
		t.Fatal("expected storage failure")
	}
	if _, err := raw.Exec("DROP TRIGGER fail_search_tokens"); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 1 || loaded.Concepts[0].Body != "firstbody" {
		t.Fatalf("failed update was not rolled back: %+v", loaded.Concepts)
	}
	keywordSecond, err := store.KeywordHits(ctx, root, "secondword", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keywordSecond) != 0 {
		t.Fatalf("failed update left keyword rows: %+v", keywordSecond)
	}
	keywordFirst, err := store.KeywordHits(ctx, root, "firstword", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keywordFirst) != 1 || keywordFirst[0].ID != "roll" {
		t.Fatalf("failed update removed old keyword: %+v", keywordFirst)
	}
	var oldEdges, newEdges int
	if err := raw.QueryRow("SELECT COUNT(*) FROM edges WHERE bundle_root = ? AND source_id = 'roll' AND target_id = 'one'", root).Scan(&oldEdges); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRow("SELECT COUNT(*) FROM edges WHERE bundle_root = ? AND source_id = 'roll' AND target_id = 'two'", root).Scan(&newEdges); err != nil {
		t.Fatal(err)
	}
	if oldEdges != 1 || newEdges != 0 {
		t.Fatalf("failed update left edges old=%d new=%d", oldEdges, newEdges)
	}
}

func TestStoreInlinePreservesExistingBundleMetadata(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	writeBundleFile(t, root, "file.md", "---\ntype: Concept\nkeywords:\n  - \"file\"\n---\n\n# File\n")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	bundle := &contractv1.Bundle{
		Root: root,
		Concepts: []contractv1.OkfConcept{{
			ID: "file", Path: "file.md", Type: "Concept", Keywords: []string{"file"}, Body: "# File\n",
		}},
		Index: []contractv1.IndexEntry{{Title: "File", Target: "file.md"}},
		Validation: contractv1.Validation{Valid: true, Concepts: []contractv1.ConceptValidation{
			{ID: "file", HasFrontmatter: true, HasType: true, HasKeywords: true, Warnings: []string{}},
		}},
	}
	tokenizer := &sqlitestore.Tokenizer{
		Name: "custom", Version: "v1", CacheKey: "cache", ID: "custom-id",
		Terms: func(_ context.Context, text, _ string) ([]string, map[string][]string, error) {
			if strings.TrimSpace(text) == "" {
				return []string{}, map[string][]string{}, nil
			}
			return []string{strings.ToLower(strings.TrimSpace(text))}, map[string][]string{}, nil
		},
	}
	if _, err := store.Ingest(ctx, bundle, sqlitestore.IngestOptions{
		Mode: "permissive", AssetTypes: []string{"image/png"}, Tokenizer: tokenizer,
	}); err != nil {
		t.Fatal(err)
	}
	raw := openRawDB(t, dbPath)
	var beforeIndex, beforeMode, beforeAssets, beforeName, beforeVersion, beforeCache, beforeID string
	if err := raw.QueryRow(`
		SELECT mode, index_json, asset_types_json, tokenizer_name, tokenizer_version,
		       tokenizer_cache_key, tokenizer_id
		FROM bundles WHERE bundle_root = ?`, root).Scan(
		&beforeMode, &beforeIndex, &beforeAssets, &beforeName, &beforeVersion, &beforeCache, &beforeID); err != nil {
		t.Fatal(err)
	}
	if beforeMode != "permissive" || beforeName != "custom" || beforeID != "custom-id" {
		t.Fatalf("unexpected initial metadata: %q %q %q", beforeMode, beforeName, beforeID)
	}
	if _, err := store.StoreInline(ctx, root, inlineConcept("inline", "body", []string{"inline"})); err != nil {
		t.Fatal(err)
	}
	var afterIndex, afterMode, afterAssets, afterName, afterVersion, afterCache, afterID, validationJSON string
	if err := raw.QueryRow(`
		SELECT mode, index_json, asset_types_json, tokenizer_name, tokenizer_version,
		       tokenizer_cache_key, tokenizer_id, validation_json
		FROM bundles WHERE bundle_root = ?`, root).Scan(
		&afterMode, &afterIndex, &afterAssets, &afterName, &afterVersion, &afterCache, &afterID, &validationJSON); err != nil {
		t.Fatal(err)
	}
	if afterMode != beforeMode || afterIndex != beforeIndex || afterAssets != beforeAssets ||
		afterName != beforeName || afterVersion != beforeVersion || afterCache != beforeCache || afterID != beforeID {
		t.Fatalf("store changed bundle metadata: before=%q/%q/%q/%q/%q/%q/%q after=%q/%q/%q/%q/%q/%q/%q",
			beforeMode, beforeIndex, beforeAssets, beforeName, beforeVersion, beforeCache, beforeID,
			afterMode, afterIndex, afterAssets, afterName, afterVersion, afterCache, afterID)
	}
	if !strings.Contains(validationJSON, `"id":"file"`) || !strings.Contains(validationJSON, `"id":"inline"`) {
		t.Fatalf("validation did not merge inline concept: %s", validationJSON)
	}
}

func TestSyncAndIngestPreserveInlineDocuments(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	writeBundleFile(t, root, "a.md", "---\ntype: Concept\ntitle: \"A\"\nkeywords:\n  - \"alpha\"\n---\n\n# A\n\nSee [Inline](inline.md).\n")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	fileBundle := &contractv1.Bundle{
		Root: root,
		Concepts: []contractv1.OkfConcept{{
			ID: "a", Path: "a.md", Type: "Concept", Title: stringPointer("A"),
			Keywords: []string{"alpha"}, Frontmatter: map[string]any{"type": "Concept", "keywords": []any{"alpha"}},
			Body:  "# A\n\nSee [Inline](inline.md).\n",
			Links: []contractv1.OkfLink{link("[Inline](inline.md)", "inline.md", "inline.md")},
		}},
		Validation: contractv1.Validation{Valid: true, Concepts: []contractv1.ConceptValidation{
			{ID: "a", HasFrontmatter: true, HasType: true, HasKeywords: true, Warnings: []string{}},
		}},
	}
	if _, err := store.Ingest(ctx, fileBundle, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	inline := inlineConcept("inline", "inlinebody", []string{"inlineword"})
	inline.Links = []contractv1.OkfLink{link("[A](a.md)", "a.md", "a.md")}
	if _, err := store.StoreInline(ctx, root, inline); err != nil {
		t.Fatal(err)
	}
	raw := openRawDB(t, dbPath)
	var inlineUpdated int64
	if err := raw.QueryRow("SELECT updated_at FROM documents WHERE bundle_root = ? AND id = 'inline'", root).Scan(&inlineUpdated); err != nil {
		t.Fatal(err)
	}

	report, err := store.Sync(ctx, root, sqlitestore.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Documents != 2 || report.Added != 0 || report.Updated != 0 || report.Removed != 0 || report.Skipped != 1 {
		t.Fatalf("unexpected no-op sync report: %+v", report)
	}
	loaded, err := store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 2 {
		t.Fatalf("concepts = %d, want 2", len(loaded.Concepts))
	}
	for _, concept := range loaded.Concepts {
		if concept.ID == "inline" {
			if concept.Origin != "inline" || concept.Body != "inlinebody" ||
				len(concept.Links) != 1 || !concept.Links[0].ResolvesInBundle {
				t.Fatalf("inline changed after sync: %+v", concept)
			}
		} else if concept.Origin != "" {
			t.Fatalf("file origin = %q, want empty", concept.Origin)
		}
	}
	var afterUpdated int64
	if err := raw.QueryRow("SELECT updated_at FROM documents WHERE bundle_root = ? AND id = 'inline'", root).Scan(&afterUpdated); err != nil {
		t.Fatal(err)
	}
	if afterUpdated != inlineUpdated {
		t.Fatalf("sync changed inline updated_at: %d -> %d", inlineUpdated, afterUpdated)
	}

	writeBundleFile(t, root, "a.md", "---\ntype: Concept\ntitle: \"A Updated\"\nkeywords:\n  - \"alpha2\"\n---\n\n# A\n\nSee [Inline](inline.md).\n")
	report, err = store.Sync(ctx, root, sqlitestore.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Documents != 2 || report.Updated != 1 || report.Skipped != 0 || report.Added != 0 || report.Removed != 0 {
		t.Fatalf("unexpected update sync report: %+v", report)
	}
	keywordHits, err := store.KeywordHits(ctx, root, "inlineword", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keywordHits) != 1 || keywordHits[0].ID != "inline" {
		t.Fatalf("inline keyword lost after sync update: %+v", keywordHits)
	}

	if err := os.Remove(filepath.Join(root, "a.md")); err != nil {
		t.Fatal(err)
	}
	report, err = store.Sync(ctx, root, sqlitestore.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Documents != 1 || report.Removed != 1 || report.Skipped != 0 {
		t.Fatalf("unexpected remove sync report: %+v", report)
	}
	loaded, err = store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 1 || loaded.Concepts[0].ID != "inline" ||
		loaded.Concepts[0].Origin != "inline" || loaded.Concepts[0].Body != "inlinebody" ||
		len(loaded.Concepts[0].Links) != 1 || loaded.Concepts[0].Links[0].ResolvesInBundle {
		t.Fatalf("unexpected inline after file removal: %+v", loaded.Concepts)
	}

	// Ingest preserves the inline row and removes stale file rows.
	if _, err := store.Ingest(ctx, &contractv1.Bundle{Root: root}, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	loaded, err = store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 1 || loaded.Concepts[0].ID != "inline" || loaded.Concepts[0].Origin != "inline" {
		t.Fatalf("ingest did not preserve inline: %+v", loaded.Concepts)
	}

	// Missing bundle directory with inline documents acts as an empty source tree.
	writeBundleFile(t, root, "b.md", "---\ntype: Concept\nkeywords:\n  - \"beta\"\n---\n\n# B\n")
	if _, err := store.Sync(ctx, root, sqlitestore.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	report, err = store.Sync(ctx, root, sqlitestore.SyncOptions{})
	if err != nil {
		t.Fatalf("missing root sync with inline: %v", err)
	}
	if report.Documents != 1 || report.Removed != 1 || report.Skipped != 0 {
		t.Fatalf("unexpected missing-root sync report: %+v", report)
	}
	loaded, err = store.LoadBundle(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Concepts) != 1 || loaded.Concepts[0].ID != "inline" || loaded.Concepts[0].Body != "inlinebody" {
		t.Fatalf("missing-root sync lost inline: %+v", loaded.Concepts)
	}
	if _, err := store.Ingest(ctx, &contractv1.Bundle{Root: root}, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatalf("missing root ingest with inline: %v", err)
	}
	if _, err := store.Rebuild(ctx, &contractv1.Bundle{Root: root}, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatalf("missing root rebuild with inline: %v", err)
	}
}

func TestSyncAndIngestRejectInlinePathCollision(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	inline := inlineConcept("clash", "inlinebody", []string{"clash"})
	if _, err := store.StoreInline(ctx, root, inline); err != nil {
		t.Fatal(err)
	}
	writeBundleFile(t, root, "clash.md", "---\ntype: Concept\nkeywords:\n  - \"clash\"\n---\n\n# Clash\n")
	beforeFile, err := os.ReadFile(filepath.Join(root, "clash.md"))
	if err != nil {
		t.Fatal(err)
	}
	for name, run := range map[string]func() error{
		"ingest": func() error {
			_, err := store.Ingest(ctx, &contractv1.Bundle{Root: root, Concepts: []contractv1.OkfConcept{{
				ID: "clash", Path: "clash.md", Type: "Concept", Keywords: []string{"clash"}, Body: "# Clash\n",
			}}}, sqlitestore.IngestOptions{Mode: "strict"})
			return err
		},
		"rebuild": func() error {
			_, err := store.Rebuild(ctx, &contractv1.Bundle{Root: root, Concepts: []contractv1.OkfConcept{{
				ID: "clash", Path: "clash.md", Type: "Concept", Keywords: []string{"clash"}, Body: "# Clash\n",
			}}}, sqlitestore.IngestOptions{Mode: "strict"})
			return err
		},
		"sync": func() error {
			_, err := store.Sync(ctx, root, sqlitestore.SyncOptions{})
			return err
		},
	} {
		err := run()
		var conflict *sqlitestore.DocumentIDConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("%s: expected conflict, got %v", name, err)
		}
		if conflict.ID != "clash" || conflict.Path != "clash.md" || conflict.Origin != "inline" {
			t.Fatalf("%s: unexpected conflict: %+v", name, conflict)
		}
		loaded, loadErr := store.LoadBundle(ctx, root)
		if loadErr != nil {
			t.Fatal(loadErr)
		}
		if len(loaded.Concepts) != 1 || loaded.Concepts[0].ID != "clash" || loaded.Concepts[0].Body != "inlinebody" {
			t.Fatalf("%s: inline changed after conflict: %+v", name, loaded.Concepts)
		}
		afterFile, readErr := os.ReadFile(filepath.Join(root, "clash.md"))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if string(afterFile) != string(beforeFile) {
			t.Fatalf("%s: source file changed", name)
		}
	}
}
