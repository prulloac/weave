package operations_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	contractv1 "github.com/prulloac/weave/contract/v1"
	sqlitestore "github.com/prulloac/weave/storage/sqlite"
)

func strPtr(value string) *string { return &value }

func storeReq(root, db, storeType string, keywords []string, content string) contractv1.OperationRequest {
	return contractv1.OperationRequest{
		Op:       contractv1.OpStore,
		Path:     root,
		DB:       db,
		Type:     storeType,
		Keywords: keywords,
		Content:  &content,
	}
}

func writeOperationFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func ingestFileBundle(t *testing.T, root, db string) {
	t.Helper()
	writeOperationFile(t, root, "file.md", "---\ntype: Concept\ntitle: \"File\"\nkeywords:\n  - \"file\"\n---\n\n# File\n\nSee [Inline](inline.md).\n")
	result := successResult(t, executor().Execute(context.Background(), contractv1.OperationRequest{
		Op: contractv1.OpIngest, Path: root, DB: db, Strict: true,
	}))
	if _, ok := result.(contractv1.IngestReport); !ok {
		t.Fatalf("expected IngestReport, got %T", result)
	}
}

func TestStoreCreatesInlineDocumentWithoutRoot(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "missing", "notes")
	dbPath := filepath.Join(t.TempDir(), "index.db")
	exec := executor()
	request := storeReq(root, dbPath, "note", []string{"alpha", "beta"}, "# Alpha\n\nSee [Beta](beta.md).\n")
	request.Title = strPtr("Alpha note")
	request.Description = strPtr("A stored note")
	request.Tags = []string{"topic"}
	request.Status = "draft"
	request.Frontmatter = json.RawMessage(`{"owner":"team"}`)

	result := successResult(t, exec.Execute(ctx, request))
	stored, ok := result.(contractv1.StoreResult)
	if !ok {
		t.Fatalf("expected StoreResult, got %T", result)
	}
	if stored.Bundle != root || stored.DB != dbPath || stored.ID == "" || stored.Path != stored.ID+".md" ||
		stored.Origin != "inline" || !stored.Created || stored.Updated {
		t.Fatalf("unexpected store result: %+v", stored)
	}
	sum := sha256.Sum256([]byte(*request.Content))
	if stored.ContentHash != hex.EncodeToString(sum[:]) {
		t.Fatalf("content hash = %q", stored.ContentHash)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("store must not create bundle root: %v", err)
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("store must create database: %v", err)
	}

	parseResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpParse, Path: root, DB: dbPath,
	}))
	bundle, ok := parseResult.(*contractv1.Bundle)
	if !ok {
		t.Fatalf("expected *Bundle, got %T", parseResult)
	}
	if len(bundle.Concepts) != 1 {
		t.Fatalf("concepts = %d, want 1", len(bundle.Concepts))
	}
	concept := bundle.Concepts[0]
	if concept.ID != stored.ID || concept.Origin != "inline" || concept.Type != "note" ||
		concept.Title == nil || *concept.Title != "Alpha note" ||
		concept.Description == nil || *concept.Description != "A stored note" ||
		concept.Status == nil || *concept.Status != contractv1.StatusDraft ||
		len(concept.Tags) != 1 || concept.Tags[0] != "topic" ||
		concept.Frontmatter["owner"] != "team" || concept.Body != *request.Content ||
		len(concept.Links) != 1 || concept.Links[0].Target != "beta.md" {
		t.Fatalf("unexpected parsed concept: %+v", concept)
	}

	showResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: root, DB: dbPath, Target: stored.ID,
	}))
	show, ok := showResult.(*contractv1.ShowResult)
	if !ok {
		t.Fatalf("expected *ShowResult, got %T", showResult)
	}
	if show.Origin != "inline" || show.Frontmatter["owner"] != "team" || show.Body != *request.Content ||
		show.Title == nil || *show.Title != "Alpha note" || len(show.Keywords) != 2 ||
		len(show.Links) != 1 || len(show.Backlinks) != 0 {
		t.Fatalf("unexpected show: %+v", show)
	}

	listResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpList, Path: root, DB: dbPath, Types: []string{"note"}, Tags: []string{"topic"}, Status: "draft",
	}))
	listed, ok := listResult.([]contractv1.ListResult)
	if !ok {
		t.Fatalf("expected []ListResult, got %T", listResult)
	}
	if len(listed) != 1 || listed[0].ID != stored.ID || listed[0].Origin != "inline" {
		t.Fatalf("unexpected list: %+v", listed)
	}

	for _, mode := range []contractv1.SearchMode{
		contractv1.SearchKeyword, contractv1.SearchFuzzy, contractv1.SearchHybrid, contractv1.SearchBM25,
	} {
		query := "alpha"
		if mode == contractv1.SearchBM25 {
			query = "alpha"
		}
		searchResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
			Op: contractv1.OpSearch, Path: root, DB: dbPath, Query: query, Mode: mode,
		}))
		response, ok := searchResult.(contractv1.SearchResponse)
		if !ok {
			t.Fatalf("expected SearchResponse, got %T", searchResult)
		}
		found := false
		switch mode {
		case contractv1.SearchKeyword:
			for _, hit := range response.Keyword {
				if hit.ID == stored.ID {
					found = true
				}
			}
		case contractv1.SearchFuzzy:
			for _, hit := range response.Fuzzy {
				if hit.ID == stored.ID {
					found = true
				}
			}
		case contractv1.SearchHybrid:
			for _, hit := range response.Hybrid {
				if hit.ID == stored.ID {
					found = true
				}
			}
		case contractv1.SearchBM25:
			for _, hit := range response.Lexical {
				if hit.ID == stored.ID {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("mode %s did not find inline document: %+v", mode, response)
		}
	}

	auditResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpAudit, Path: root, DB: dbPath,
	}))
	audit, ok := auditResult.(contractv1.AuditReport)
	if !ok {
		t.Fatalf("expected AuditReport, got %T", auditResult)
	}
	if audit.Summary.Concepts != 1 {
		t.Fatalf("audit concepts = %d, want 1", audit.Summary.Concepts)
	}
}

func TestStoreDefaultDatabaseDirectoryPermissions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, "notes")
	request := storeReq(root, "", "note", []string{"alpha"}, "body")
	result := successResult(t, executor().Execute(context.Background(), request))
	stored := result.(contractv1.StoreResult)
	wantDB := filepath.Join(home, ".weave", "index.db")
	if stored.DB != wantDB {
		t.Fatalf("db = %q, want %q", stored.DB, wantDB)
	}
	info, err := os.Stat(filepath.Join(home, ".weave"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf(".weave mode = %o, want 700", info.Mode().Perm())
	}
	if _, err := os.Stat(wantDB); err != nil {
		t.Fatalf("default database missing: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("store created bundle root: %v", err)
	}
}

func TestStoreGeneratedIDRules(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "notes")
	dbPath := filepath.Join(t.TempDir(), "index.db")
	exec := executor()

	request := storeReq(root, dbPath, "note", []string{"oauth", "rotation"}, "Rotate signing keys every 30 days.")
	request.Title = strPtr("OAuth token rotation")
	result := successResult(t, exec.Execute(ctx, request)).(contractv1.StoreResult)
	if result.ID != "knowledge-oauth-token-rotation-ca25c2e0d6a0" {
		t.Fatalf("generated id = %q", result.ID)
	}
	if result.ContentHash != "6868c7c63d4a8ed35efa4d07a5d66a22b28cb2748098ae90cff60eba16b2271e" {
		t.Fatalf("content hash = %q", result.ContentHash)
	}
	if !result.Created || result.Updated {
		t.Fatalf("first result: %+v", result)
	}

	// Same type/title/content with different metadata updates in place.
	second := request
	second.Keywords = []string{"other"}
	second.Tags = []string{"tag"}
	second.Status = "stable"
	second.Frontmatter = json.RawMessage(`{"extra":true}`)
	secondResult := successResult(t, exec.Execute(ctx, second)).(contractv1.StoreResult)
	if secondResult.ID != result.ID || secondResult.Created || !secondResult.Updated {
		t.Fatalf("second result = %+v, want same id updated", secondResult)
	}
	parseResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpParse, Path: root, DB: dbPath,
	})).(*contractv1.Bundle)
	if len(parseResult.Concepts) != 1 {
		t.Fatalf("concepts = %d, want 1", len(parseResult.Concepts))
	}

	// Changed content generates a new id.
	changed := request
	changedContent := "Rotate signing keys every 60 days."
	changed.Content = &changedContent
	changedResult := successResult(t, exec.Execute(ctx, changed)).(contractv1.StoreResult)
	if changedResult.ID == result.ID || !changedResult.Created || changedResult.Updated {
		t.Fatalf("changed content result = %+v", changedResult)
	}

	// Slug fallback and normalization.
	cases := []struct {
		storeType string
		title     *string
		wantSlug  string
	}{
		{"My Type!!", nil, "my-type"},
		{"note", strPtr("   "), "note"},
		{"note", strPtr("***"), "note"},
		{"note", strPtr("Hello, World! 2026"), "hello-world-2026"},
		{"note", strPtr("Über Café"), "ber-caf"},
		{"note", strPtr(strings.Repeat("A", 60)), strings.Repeat("a", 48)},
	}
	for _, testCase := range cases {
		req := storeReq(root, dbPath, testCase.storeType, []string{"kw"}, "body")
		req.Title = testCase.title
		got := successResult(t, exec.Execute(ctx, req)).(contractv1.StoreResult)
		if !strings.HasPrefix(got.ID, "knowledge-"+testCase.wantSlug+"-") {
			t.Fatalf("slug for %q/%v: id=%q, want prefix %q", testCase.storeType, testCase.title, got.ID, "knowledge-"+testCase.wantSlug+"-")
		}
	}
}

func TestStoreExplicitIDValidationAndUpsert(t *testing.T) {
	ctx := context.Background()
	exec := executor()
	invalidIDs := []string{
		"/a", "a/", "a//b", "a/./b", "a/../b", "../a", ".hidden", "a/.hidden",
		"a\\b", "a\x01b", "a\x7fb", "index", "a.md", "a.MD", ".weave/x", ".git/x",
		"node_modules/x", "_code/x", "_extensions/x", "_repo/x", strings.Repeat("a", 256),
		"a b", "a?b", "caf\xc3", "\u00e9",
	}
	for _, id := range invalidIDs {
		root := filepath.Join(t.TempDir(), "missing")
		dbPath := filepath.Join(t.TempDir(), "index.db")
		req := storeReq(root, dbPath, "note", []string{"kw"}, "body")
		req.ID = id
		failure := failureResult(t, exec.Execute(ctx, req))
		if failure.Code != contractv1.ErrInvalidRequest {
			t.Fatalf("id %q: code = %s, want INVALID_REQUEST", id, failure.Code)
		}
		if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
			t.Fatalf("id %q created database on validation failure", id)
		}
	}

	root := filepath.Join(t.TempDir(), "missing")
	dbPath := filepath.Join(t.TempDir(), "index.db")
	req := storeReq(root, dbPath, "note", []string{"alpha"}, "first body")
	req.ID = "stored-alpha"
	first := successResult(t, exec.Execute(ctx, req)).(contractv1.StoreResult)
	if first.ID != "stored-alpha" || first.Path != "stored-alpha.md" || !first.Created || first.Updated {
		t.Fatalf("first explicit store = %+v", first)
	}
	req.Content = strPtr("second body")
	req.Keywords = []string{"beta"}
	second := successResult(t, exec.Execute(ctx, req)).(contractv1.StoreResult)
	if second.ID != "stored-alpha" || second.Created || !second.Updated {
		t.Fatalf("update explicit store = %+v", second)
	}
	show := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: root, DB: dbPath, Target: "stored-alpha",
	})).(*contractv1.ShowResult)
	if show.Body != "second body" || len(show.Keywords) != 1 || show.Keywords[0] != "beta" {
		t.Fatalf("show after upsert = %+v", show)
	}

	nested := storeReq(root, dbPath, "note", []string{"alpha"}, "nested body")
	nested.ID = "notes/sub/alpha"
	nestedResult := successResult(t, exec.Execute(ctx, nested)).(contractv1.StoreResult)
	if nestedResult.Path != "notes/sub/alpha.md" || nestedResult.ID != "notes/sub/alpha" {
		t.Fatalf("nested explicit store = %+v", nestedResult)
	}
}

func TestStoreValidationErrors(t *testing.T) {
	ctx := context.Background()
	exec := executor()
	root := filepath.Join(t.TempDir(), "missing")
	base := func() contractv1.OperationRequest {
		return storeReq(root, filepath.Join(t.TempDir(), "index.db"), "note", []string{"kw"}, "body")
	}
	cases := []struct {
		name   string
		mutate func(*contractv1.OperationRequest)
	}{
		{"missing content", func(r *contractv1.OperationRequest) { r.Content = nil }},
		{"invalid utf8", func(r *contractv1.OperationRequest) { r.Content = strPtr("bad\xff") }},
		{"content too large", func(r *contractv1.OperationRequest) {
			r.Content = strPtr(strings.Repeat("x", (1<<20)+1))
		}},
		{"missing type", func(r *contractv1.OperationRequest) { r.Type = "" }},
		{"blank type", func(r *contractv1.OperationRequest) { r.Type = "   " }},
		{"missing keywords", func(r *contractv1.OperationRequest) { r.Keywords = nil }},
		{"empty keywords", func(r *contractv1.OperationRequest) { r.Keywords = []string{} }},
		{"blank keyword", func(r *contractv1.OperationRequest) { r.Keywords = []string{""} }},
		{"blank tag", func(r *contractv1.OperationRequest) { r.Tags = []string{""} }},
		{"invalid status", func(r *contractv1.OperationRequest) { r.Status = "shipped" }},
		{"malformed frontmatter", func(r *contractv1.OperationRequest) { r.Frontmatter = json.RawMessage(`{`) }},
		{"array frontmatter", func(r *contractv1.OperationRequest) { r.Frontmatter = json.RawMessage(`[]`) }},
		{"string frontmatter", func(r *contractv1.OperationRequest) { r.Frontmatter = json.RawMessage(`"x"`) }},
		{"null frontmatter", func(r *contractv1.OperationRequest) { r.Frontmatter = json.RawMessage(`null`) }},
		{"empty frontmatter", func(r *contractv1.OperationRequest) { r.Frontmatter = json.RawMessage(`  `) }},
		{"oversized frontmatter", func(r *contractv1.OperationRequest) {
			r.Frontmatter = json.RawMessage(`{"pad":"` + strings.Repeat("x", 65536) + `"}`)
		}},
		{"no db", func(r *contractv1.OperationRequest) { r.NoDB = true }},
		{"source target", func(r *contractv1.OperationRequest) {
			r.Sources = []contractv1.SourceSpec{{Alias: "x", Path: "/x"}}
		}},
		{"workspace target", func(r *contractv1.OperationRequest) { r.WorkspaceRoot = "/workspace" }},
		{"missing path", func(r *contractv1.OperationRequest) { r.Path = "" }},
	}
	for _, reserved := range []string{
		"type", "keywords", "title", "description", "tags", "status", "id", "path", "file_path", "origin", "privacy",
	} {
		reserved := reserved
		cases = append(cases, struct {
			name   string
			mutate func(*contractv1.OperationRequest)
		}{
			name: "reserved " + reserved,
			mutate: func(r *contractv1.OperationRequest) {
				r.Frontmatter = json.RawMessage(`{"` + reserved + `":"value"}`)
			},
		})
	}
	for _, testCase := range cases {
		req := base()
		testCase.mutate(&req)
		failure := failureResult(t, exec.Execute(ctx, req))
		if failure.Code != contractv1.ErrInvalidRequest {
			t.Fatalf("%s: code = %s, want INVALID_REQUEST (%s)", testCase.name, failure.Code, failure.Message)
		}
		if req.DB != "" {
			if _, err := os.Stat(req.DB); !os.IsNotExist(err) {
				t.Fatalf("%s: validation failure created database", testCase.name)
			}
		}
	}

	rootFile := filepath.Join(t.TempDir(), "root-file")
	if err := os.WriteFile(rootFile, []byte("file"), 0o644); err != nil {
		t.Fatal(err)
	}
	req := storeReq(rootFile, filepath.Join(t.TempDir(), "index.db"), "note", []string{"kw"}, "body")
	failure := failureResult(t, exec.Execute(ctx, req))
	if failure.Code != contractv1.ErrInvalidRoot {
		t.Fatalf("non-directory root code = %s, want INVALID_ROOT", failure.Code)
	}
}

func TestStoreConflictsAndRollback(t *testing.T) {
	ctx := context.Background()
	exec := executor()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	ingestFileBundle(t, root, dbPath)
	filePath := filepath.Join(root, "file.md")
	fileBefore, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatal(err)
	}
	req := storeReq(root, dbPath, "note", []string{"new"}, "replacement")
	req.ID = "file"
	failure := failureResult(t, exec.Execute(ctx, req))
	if failure.Code != contractv1.ErrDocumentIDConflict {
		t.Fatalf("file conflict code = %s, want DOCUMENT_ID_CONFLICT", failure.Code)
	}
	if failure.Details["id"] != "file" || failure.Details["path"] != "file.md" ||
		failure.Details["origin"] != "file" || failure.Details["content_kind"] != "document" {
		t.Fatalf("conflict details = %+v", failure.Details)
	}
	show := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: root, DB: dbPath, Target: "file",
	})).(*contractv1.ShowResult)
	if show.Body != "\n# File\n\nSee [Inline](inline.md).\n" {
		t.Fatalf("file document changed: %+v", show)
	}
	after, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(fileBefore) {
		t.Fatal("source file changed after conflict")
	}

	writeOperationFile(t, root, "taken.md", "source file\n")
	req = storeReq(root, dbPath, "note", []string{"new"}, "body")
	req.ID = "taken"
	failure = failureResult(t, exec.Execute(ctx, req))
	if failure.Code != contractv1.ErrDocumentIDConflict || failure.Details["physical"] != true ||
		failure.Details["path"] != "taken.md" {
		t.Fatalf("physical conflict = %+v", failure)
	}
	if data, err := os.ReadFile(filepath.Join(root, "taken.md")); err != nil || string(data) != "source file\n" {
		t.Fatalf("physical file changed: %q %v", data, err)
	}

	// A failed validation update leaves the prior inline document intact.
	keepRoot := filepath.Join(t.TempDir(), "missing")
	keepDB := filepath.Join(t.TempDir(), "index.db")
	first := storeReq(keepRoot, keepDB, "note", []string{"first"}, "first body")
	first.ID = "keep"
	successResult(t, exec.Execute(ctx, first))
	invalid := storeReq(keepRoot, keepDB, "note", []string{"second"}, "second body")
	invalid.ID = "keep"
	invalid.Frontmatter = json.RawMessage(`{"origin":"file"}`)
	if code := failureResult(t, exec.Execute(ctx, invalid)).Code; code != contractv1.ErrInvalidRequest {
		t.Fatalf("invalid update code = %s", code)
	}
	show = successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: keepRoot, DB: keepDB, Target: "keep",
	})).(*contractv1.ShowResult)
	if show.Body != "first body" || len(show.Keywords) != 1 || show.Keywords[0] != "first" {
		t.Fatalf("failed validation changed document: %+v", show)
	}

	// A storage failure rolls back the entire update and reports INTERNAL.
	raw, err := sql.Open("sqlite", keepDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`
		CREATE TRIGGER fail_search_tokens BEFORE INSERT ON search_tokens
		BEGIN
			SELECT RAISE(ABORT, 'boom');
		END;`); err != nil {
		t.Fatal(err)
	}
	failing := storeReq(keepRoot, keepDB, "note", []string{"second"}, "second body")
	failing.ID = "keep"
	failure = failureResult(t, exec.Execute(ctx, failing))
	if failure.Code != contractv1.ErrInternal {
		t.Fatalf("storage failure code = %s, want INTERNAL (%s)", failure.Code, failure.Message)
	}
	if _, err := raw.Exec("DROP TRIGGER fail_search_tokens"); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	show = successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: keepRoot, DB: keepDB, Target: "keep",
	})).(*contractv1.ShowResult)
	if show.Body != "first body" || len(show.Keywords) != 1 || show.Keywords[0] != "first" {
		t.Fatalf("storage failure was not rolled back: %+v", show)
	}

	// A newer database schema is rejected with INVALID_REQUEST.
	schemaPath := filepath.Join(t.TempDir(), "newer.db")
	store, err := sqlitestore.Open(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	store.Close()
	raw, err = sql.Open("sqlite", schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 14"); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	newerReq := storeReq(keepRoot, schemaPath, "note", []string{"kw"}, "body")
	if code := failureResult(t, exec.Execute(ctx, newerReq)).Code; code != contractv1.ErrInvalidRequest {
		t.Fatalf("newer schema code = %s, want INVALID_REQUEST", code)
	}
}

func TestStoreLinksGraphAndMissingRootReads(t *testing.T) {
	ctx := context.Background()
	exec := executor()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	ingestFileBundle(t, root, dbPath)

	inlineReq := storeReq(root, dbPath, "note", []string{"inlineword"}, "# Inline\n\nBack to [File](file.md).\n")
	inlineReq.ID = "inline"
	inlineReq.Title = strPtr("Inline")
	inlineReq.Frontmatter = json.RawMessage(`{"related":["file"]}`)
	inlineResult := successResult(t, exec.Execute(ctx, inlineReq)).(contractv1.StoreResult)
	if !inlineResult.Created {
		t.Fatalf("expected created: %+v", inlineResult)
	}

	otherReq := storeReq(root, dbPath, "note", []string{"otherword"}, "Other body linking [Inline](inline.md).")
	otherReq.ID = "other"
	successResult(t, exec.Execute(ctx, otherReq))

	graphResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpGraph, Path: root, DB: dbPath,
	})).(contractv1.Graph)
	foundLink, foundRelated, foundIncoming := false, false, false
	for _, edge := range graphResult.Edges {
		if edge.From == "inline" && edge.To == "file" && edge.Source == "link" {
			foundLink = true
		}
		if edge.From == "inline" && edge.To == "file" && edge.Source == "related" {
			foundRelated = true
		}
		if edge.From == "file" && edge.To == "inline" && edge.Source == "link" {
			foundIncoming = true
		}
	}
	if !foundLink || !foundRelated || !foundIncoming {
		t.Fatalf("missing graph edges: %+v", graphResult.Edges)
	}

	backlinks := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpBacklinks, Path: root, DB: dbPath, Target: "inline",
	})).(*contractv1.BacklinksResult)
	if len(backlinks.Backlinks) < 2 {
		t.Fatalf("unexpected backlinks: %+v", backlinks)
	}
	relate := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpRelate, Path: root, DB: dbPath, Target: "inline",
	})).(contractv1.RelateResult)
	if relate.Root != "inline" || len(relate.Nodes) < 3 {
		t.Fatalf("unexpected relate: %+v", relate)
	}
	pathResult := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpPath, Path: root, DB: dbPath, From: "other", To: "file",
	})).(*contractv1.PathResult)
	if len(pathResult.Path) == 0 {
		t.Fatalf("expected path through inline: %+v", pathResult)
	}
	explain := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpExplain, Path: root, DB: dbPath, Query: "inlineword", Target: "inline",
	})).(contractv1.ExplainResult)
	if !explain.Found || explain.ID != "inline" {
		t.Fatalf("unexpected explain: %+v", explain)
	}

	// Remove all source files and the bundle directory; persistent reads still work.
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	parse := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpParse, Path: root, DB: dbPath,
	})).(*contractv1.Bundle)
	if len(parse.Concepts) != 3 {
		t.Fatalf("parse concepts = %d, want 3", len(parse.Concepts))
	}
	show := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: root, DB: dbPath, Target: "inline",
	})).(*contractv1.ShowResult)
	if show.Body != "# Inline\n\nBack to [File](file.md).\n" || show.Origin != "inline" {
		t.Fatalf("show missing root: %+v", show)
	}
	list := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpList, Path: root, DB: dbPath,
	})).([]contractv1.ListResult)
	if len(list) != 3 {
		t.Fatalf("list = %+v", list)
	}
	for _, mode := range []contractv1.SearchMode{
		contractv1.SearchKeyword, contractv1.SearchFuzzy, contractv1.SearchHybrid, contractv1.SearchBM25,
	} {
		query := "inlineword"
		response := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
			Op: contractv1.OpSearch, Path: root, DB: dbPath, Query: query, Mode: mode,
		})).(contractv1.SearchResponse)
		found := false
		switch mode {
		case contractv1.SearchKeyword:
			for _, hit := range response.Keyword {
				found = found || hit.ID == "inline"
			}
		case contractv1.SearchFuzzy:
			for _, hit := range response.Fuzzy {
				found = found || hit.ID == "inline"
			}
		case contractv1.SearchHybrid:
			for _, hit := range response.Hybrid {
				found = found || hit.ID == "inline"
			}
		case contractv1.SearchBM25:
			for _, hit := range response.Lexical {
				found = found || hit.ID == "inline"
			}
		}
		if !found {
			t.Fatalf("search %s missing root did not find inline: %+v", mode, response)
		}
	}
	audit := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpAudit, Path: root, DB: dbPath,
	})).(contractv1.AuditReport)
	if audit.Summary.Concepts != 3 {
		t.Fatalf("audit concepts = %d, want 3", audit.Summary.Concepts)
	}
}

func TestStoreSyncIngestRebuildAndMissingRootBehavior(t *testing.T) {
	ctx := context.Background()
	exec := executor()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	ingestFileBundle(t, root, dbPath)
	inlineReq := storeReq(root, dbPath, "note", []string{"inlineword"}, "inline body")
	inlineReq.ID = "inline"
	successResult(t, exec.Execute(ctx, inlineReq))

	writeOperationFile(t, root, "file.md", "---\ntype: Concept\ntitle: \"File Updated\"\nkeywords:\n  - \"file2\"\n---\n\n# File Updated\n\nSee [Inline](inline.md).\n")
	syncReport := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpSync, Path: root, DB: dbPath,
	})).(contractv1.SyncReport)
	if syncReport.Documents != 2 || syncReport.Updated != 1 || syncReport.Skipped != 0 ||
		syncReport.Added != 0 || syncReport.Removed != 0 {
		t.Fatalf("unexpected sync report: %+v", syncReport)
	}
	show := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: root, DB: dbPath, Target: "inline",
	})).(*contractv1.ShowResult)
	if show.Body != "inline body" || show.Origin != "inline" {
		t.Fatalf("inline changed after sync: %+v", show)
	}

	ingestReport := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpIngest, Path: root, DB: dbPath, Strict: true,
	})).(contractv1.IngestReport)
	if ingestReport.Documents != 2 {
		t.Fatalf("ingest report = %+v", ingestReport)
	}
	rebuildReport := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpRebuild, Path: root, DB: dbPath, Strict: true,
	})).(contractv1.IngestReport)
	if rebuildReport.Documents != 2 {
		t.Fatalf("rebuild report = %+v", rebuildReport)
	}
	show = successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: root, DB: dbPath, Target: "inline",
	})).(*contractv1.ShowResult)
	if show.Body != "inline body" || show.Origin != "inline" {
		t.Fatalf("inline changed after ingest/rebuild: %+v", show)
	}

	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	syncReport = successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpSync, Path: root, DB: dbPath,
	})).(contractv1.SyncReport)
	if syncReport.Documents != 1 || syncReport.Removed != 1 || syncReport.Skipped != 0 {
		t.Fatalf("missing root sync report = %+v", syncReport)
	}
	for _, op := range []contractv1.OperationName{contractv1.OpIngest, contractv1.OpRebuild} {
		report := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
			Op: op, Path: root, DB: dbPath, Strict: true,
		})).(contractv1.IngestReport)
		if report.Documents != 1 {
			t.Fatalf("%s missing root report = %+v", op, report)
		}
	}
	show = successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: root, DB: dbPath, Target: "inline",
	})).(*contractv1.ShowResult)
	if show.Body != "inline body" || show.Origin != "inline" {
		t.Fatalf("inline lost after missing root operations: %+v", show)
	}

	// Missing root without inline documents remains INVALID_ROOT.
	plainRoot := t.TempDir()
	plainDB := filepath.Join(t.TempDir(), "index.db")
	ingestFileBundle(t, plainRoot, plainDB)
	if err := os.RemoveAll(plainRoot); err != nil {
		t.Fatal(err)
	}
	for _, op := range []contractv1.OperationName{contractv1.OpSync, contractv1.OpIngest, contractv1.OpRebuild} {
		code := failureResult(t, exec.Execute(ctx, contractv1.OperationRequest{
			Op: op, Path: plainRoot, DB: plainDB, Strict: true,
		})).Code
		if code != contractv1.ErrInvalidRoot {
			t.Fatalf("%s missing root without inline code = %s, want INVALID_ROOT", op, code)
		}
	}

	// Non-directory root is INVALID_ROOT even with inline documents.
	fileRoot := filepath.Join(t.TempDir(), "root-file")
	if err := os.WriteFile(fileRoot, []byte("file"), 0o644); err != nil {
		t.Fatal(err)
	}
	fileRootDB := filepath.Join(t.TempDir(), "index.db")
	storeReqInline := storeReq(fileRoot, fileRootDB, "note", []string{"kw"}, "body")
	// Store rejects the non-directory root up front.
	if code := failureResult(t, exec.Execute(ctx, storeReqInline)).Code; code != contractv1.ErrInvalidRoot {
		t.Fatalf("store non-directory root code = %s, want INVALID_ROOT", code)
	}

	// Collision between a scanned file and an inline document fails with conflict and rolls back.
	clashRoot := t.TempDir()
	clashDB := filepath.Join(t.TempDir(), "index.db")
	ingestFileBundle(t, clashRoot, clashDB)
	clashReq := storeReq(clashRoot, clashDB, "note", []string{"clash"}, "inline clash body")
	clashReq.ID = "clash"
	successResult(t, exec.Execute(ctx, clashReq))
	writeOperationFile(t, clashRoot, "clash.md", "---\ntype: Concept\nkeywords:\n  - \"clash\"\n---\n\n# Clash\n")
	clashBytes, err := os.ReadFile(filepath.Join(clashRoot, "clash.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []contractv1.OperationName{contractv1.OpSync, contractv1.OpIngest, contractv1.OpRebuild} {
		failure := failureResult(t, exec.Execute(ctx, contractv1.OperationRequest{
			Op: op, Path: clashRoot, DB: clashDB, Strict: true,
		}))
		if failure.Code != contractv1.ErrDocumentIDConflict {
			t.Fatalf("%s clash code = %s, want DOCUMENT_ID_CONFLICT", op, failure.Code)
		}
		if failure.Details["id"] != "clash" || failure.Details["path"] != "clash.md" ||
			failure.Details["origin"] != "inline" {
			t.Fatalf("%s clash details = %+v", op, failure.Details)
		}
		show = successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
			Op: contractv1.OpShow, Path: clashRoot, DB: clashDB, Target: "clash",
		})).(*contractv1.ShowResult)
		if show.Body != "inline clash body" || show.Origin != "inline" {
			t.Fatalf("%s clash changed inline: %+v", op, show)
		}
		after, err := os.ReadFile(filepath.Join(clashRoot, "clash.md"))
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(clashBytes) {
			t.Fatalf("%s clash changed source file", op)
		}
	}
}

func TestStoreExportRawAndEncrypted(t *testing.T) {
	ctx := context.Background()
	exec := executor()
	root := filepath.Join(t.TempDir(), "missing", "notes")
	dbPath := filepath.Join(t.TempDir(), "index.db")

	alphaReq := storeReq(root, dbPath, "note", []string{"alpha", "beta"}, "# Alpha\n\nSee [Beta](beta.md).\n")
	alphaReq.ID = "alpha"
	alphaReq.Title = strPtr("Alpha")
	alphaReq.Description = strPtr("Alpha description")
	alphaReq.Tags = []string{"topic"}
	alphaReq.Status = "stable"
	alphaReq.Frontmatter = json.RawMessage(`{"owner":"team","count":3,"flags":["a","b"],"nested":{"enabled":true,"items":[1,"two"]}}`)
	successResult(t, exec.Execute(ctx, alphaReq))

	betaReq := storeReq(root, dbPath, "note", []string{"gamma"}, "Beta body with [Alpha](alpha.md).")
	betaReq.ID = "beta"
	successResult(t, exec.Execute(ctx, betaReq))

	rawOut := filepath.Join(t.TempDir(), "raw-out")
	rawReport := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpExport, Path: root, DB: dbPath, Out: rawOut, Format: "raw", Confirmed: true,
	})).(contractv1.ExportReport)
	if rawReport.Documents != 2 {
		t.Fatalf("raw export report = %+v", rawReport)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("export created source root: %v", err)
	}
	alphaFile, err := os.ReadFile(filepath.Join(rawOut, "alpha.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(alphaFile), "type: \"note\"") ||
		!strings.Contains(string(alphaFile), "owner: \"team\"") ||
		!strings.Contains(string(alphaFile), "count: 3") ||
		!strings.Contains(string(alphaFile), "# Alpha") {
		t.Fatalf("unexpected raw export:\n%s", alphaFile)
	}
	if !strings.HasSuffix(string(alphaFile), "# Alpha\n\nSee [Beta](beta.md).\n") {
		t.Fatalf("raw export did not preserve body:\n%s", alphaFile)
	}
	manifest, err := os.ReadFile(filepath.Join(rawOut, "weave-export.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), `"documents": 2`) {
		t.Fatalf("unexpected export manifest: %s", manifest)
	}

	// Re-ingest raw export into a fresh database.
	reingestDB := filepath.Join(t.TempDir(), "reingest.db")
	reingestReport := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpIngest, Path: rawOut, DB: reingestDB, Strict: true,
	})).(contractv1.IngestReport)
	if reingestReport.Documents != 2 {
		t.Fatalf("re-ingest report = %+v", reingestReport)
	}
	parsed := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpParse, Path: rawOut, DB: reingestDB,
	})).(*contractv1.Bundle)
	if len(parsed.Concepts) != 2 {
		t.Fatalf("re-ingested concepts = %d", len(parsed.Concepts))
	}
	for _, concept := range parsed.Concepts {
		if concept.Origin != "" {
			t.Fatalf("re-ingested concept origin = %q, want empty", concept.Origin)
		}
		switch concept.ID {
		case "alpha":
			if concept.Type != "note" || len(concept.Keywords) != 2 ||
				concept.Title == nil || *concept.Title != "Alpha" ||
				concept.Description == nil || *concept.Description != "Alpha description" ||
				len(concept.Tags) != 1 || concept.Tags[0] != "topic" ||
				concept.Status == nil || *concept.Status != contractv1.StatusStable ||
				concept.Frontmatter["owner"] != "team" || concept.Frontmatter["count"] != float64(3) ||
				concept.Body != "\n# Alpha\n\nSee [Beta](beta.md).\n" ||
				len(concept.Links) != 1 || !concept.Links[0].ResolvesInBundle {
				t.Fatalf("unexpected re-ingested alpha: %+v", concept)
			}
		case "beta":
			if concept.Body != "\nBeta body with [Alpha](alpha.md)." ||
				len(concept.Links) != 1 || !concept.Links[0].ResolvesInBundle {
				t.Fatalf("unexpected re-ingested beta: %+v", concept)
			}
		default:
			t.Fatalf("unexpected concept %s", concept.ID)
		}
	}
	graph := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpGraph, Path: rawOut, DB: reingestDB,
	})).(contractv1.Graph)
	if len(graph.Edges) != 2 {
		t.Fatalf("re-ingested graph edges = %+v", graph.Edges)
	}

	// Encrypted export seals bodies, keeps frontmatter plaintext, and decrypts.
	t.Setenv("WEAVE_KEY_EXPORT_KEY", strings.Repeat("ef", 32))
	encOut := filepath.Join(t.TempDir(), "enc-out")
	encReport := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpExport, Path: root, DB: dbPath, Out: encOut, Format: "encrypted", KeyID: "export-key",
	})).(contractv1.ExportReport)
	if encReport.Documents != 2 {
		t.Fatalf("encrypted export report = %+v", encReport)
	}
	encFile, err := os.ReadFile(filepath.Join(encOut, "alpha.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encFile), "Rotate") || !strings.Contains(string(encFile), "enc:v1:") ||
		!strings.Contains(string(encFile), "encoded: true") ||
		!strings.Contains(string(encFile), "type: \"note\"") ||
		!strings.Contains(string(encFile), "owner: \"team\"") {
		t.Fatalf("unexpected encrypted export:\n%s", encFile)
	}
	encDB := filepath.Join(t.TempDir(), "enc.db")
	successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpIngest, Path: encOut, DB: encDB, Strict: true,
	}))
	decrypted := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: encOut, DB: encDB, Target: "alpha", Decrypt: true,
	})).(*contractv1.ShowResult)
	if decrypted.Body != "# Alpha\n\nSee [Beta](beta.md).\n" {
		t.Fatalf("decrypted body = %q", decrypted.Body)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("encrypted export created source root: %v", err)
	}
}

func TestMoveRefusesInlineDocument(t *testing.T) {
	ctx := context.Background()
	exec := executor()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	ingestFileBundle(t, root, dbPath)
	req := storeReq(root, dbPath, "note", []string{"kw"}, "inline body")
	req.ID = "inline"
	successResult(t, exec.Execute(ctx, req))
	before := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		before[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	failure := failureResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpMv, Path: root, DB: dbPath, From: "inline.md", To: "moved.md",
	}))
	if failure.Code != contractv1.ErrInvalidRequest {
		t.Fatalf("move inline code = %s, want INVALID_REQUEST", failure.Code)
	}
	if _, err := os.Stat(filepath.Join(root, "moved.md")); !os.IsNotExist(err) {
		t.Fatalf("move created destination: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "inline.md")); !os.IsNotExist(err) {
		t.Fatalf("move created source file: %v", err)
	}
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if before[filepath.ToSlash(rel)] != string(data) {
			t.Fatalf("file changed: %s", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	show := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: root, DB: dbPath, Target: "inline",
	})).(*contractv1.ShowResult)
	if show.Body != "inline body" || show.Origin != "inline" {
		t.Fatalf("inline changed after refused move: %+v", show)
	}
}

func TestStoreConcurrentCallsSerialize(t *testing.T) {
	ctx := context.Background()
	exec := executor()
	root := filepath.Join(t.TempDir(), "missing")
	dbPath := filepath.Join(t.TempDir(), "index.db")

	type outcome struct {
		result contractv1.StoreResult
		err    *contractv1.OperationError
	}
	results := make(chan outcome, 4)
	for index := 0; index < 4; index++ {
		index := index
		go func() {
			req := storeReq(root, dbPath, "note", []string{"kw"}, "body "+string(rune('a'+index)))
			req.ID = "id" + string(rune('a'+index))
			value := exec.Execute(ctx, req)
			switch envelope := value.(type) {
			case contractv1.SuccessEnvelope:
				results <- outcome{result: envelope.Result.(contractv1.StoreResult)}
			case contractv1.FailureEnvelope:
				results <- outcome{err: &envelope.Error}
			default:
				t.Errorf("unexpected envelope %T", value)
			}
		}()
	}
	for index := 0; index < 4; index++ {
		got := <-results
		if got.err != nil {
			t.Fatalf("concurrent store failed: %v", got.err)
		}
		if !got.result.Created || got.result.Updated {
			t.Fatalf("concurrent store result = %+v", got.result)
		}
	}
	list := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpList, Path: root, DB: dbPath, Limit: intPtrValue(10),
	})).([]contractv1.ListResult)
	if len(list) != 4 {
		t.Fatalf("concurrent documents = %d, want 4", len(list))
	}

	sameResults := make(chan outcome, 4)
	for index := 0; index < 4; index++ {
		index := index
		go func() {
			req := storeReq(root, dbPath, "note", []string{"same"}, "same body "+string(rune('a'+index)))
			req.ID = "same"
			value := exec.Execute(ctx, req)
			switch envelope := value.(type) {
			case contractv1.SuccessEnvelope:
				sameResults <- outcome{result: envelope.Result.(contractv1.StoreResult)}
			case contractv1.FailureEnvelope:
				sameResults <- outcome{err: &envelope.Error}
			default:
				t.Errorf("unexpected envelope %T", value)
			}
		}()
	}
	created, updated := 0, 0
	for index := 0; index < 4; index++ {
		got := <-sameResults
		if got.err != nil {
			t.Fatalf("concurrent same-id store failed: %v", got.err)
		}
		if got.result.Created {
			created++
		}
		if got.result.Updated {
			updated++
		}
	}
	if created != 1 || updated != 3 {
		t.Fatalf("same-id results created=%d updated=%d, want 1/3", created, updated)
	}
	list = successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpList, Path: root, DB: dbPath, Limit: intPtrValue(10),
	})).([]contractv1.ListResult)
	if len(list) != 5 {
		t.Fatalf("same-id documents = %d, want 5", len(list))
	}
	show := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: root, DB: dbPath, Target: "same",
	})).(*contractv1.ShowResult)
	if !strings.HasPrefix(show.Body, "same body ") {
		t.Fatalf("same-id final body = %q", show.Body)
	}
}

func intPtrValue(value int) *int { return &value }

func TestOriginOmittedForFileBackedDocuments(t *testing.T) {
	ctx := context.Background()
	exec := executor()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	ingestFileBundle(t, root, dbPath)

	parse := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpParse, Path: root, DB: dbPath,
	})).(*contractv1.Bundle)
	if len(parse.Concepts) != 1 || parse.Concepts[0].Origin != "" {
		t.Fatalf("file concept origin = %q", parse.Concepts[0].Origin)
	}
	show := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: root, DB: dbPath, Target: "file",
	})).(*contractv1.ShowResult)
	if show.Origin != "" || show.Frontmatter != nil {
		t.Fatalf("file show = %+v", show)
	}
	list := successResult(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpList, Path: root, DB: dbPath,
	})).([]contractv1.ListResult)
	if len(list) != 1 || list[0].Origin != "" {
		t.Fatalf("file list = %+v", list)
	}
	for name, value := range map[string]any{
		"concept": parse.Concepts[0],
		"show":    show,
		"list":    list[0],
	} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(encoded, []byte(`"origin"`)) {
			t.Fatalf("%s emitted origin for file-backed document: %s", name, encoded)
		}
	}
}
