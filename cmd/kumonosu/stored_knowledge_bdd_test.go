package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

// Behavior-level tests for docs/bdd/stored-knowledge.md.

func storedWriteFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func storedReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func storedSnapshotFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return files
	}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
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
		files[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return files
}

func storedRequireAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected %s not to exist, got %v", path, err)
	}
}

func storedStoreJSON(t *testing.T, args ...string) contractv1.StoreResult {
	t.Helper()
	code, stdout, stderr := Invoke(t, append([]string{"store"}, args...)...)
	if code != 0 || stderr != "" {
		t.Fatalf("store %v exit=%d stderr=%q stdout=%s", args, code, stderr, stdout)
	}
	envelope := validateCLIJSON(t, stdout, "store.schema.json")
	if !envelope.OK {
		t.Fatalf("store failed: %+v", envelope.Error)
	}
	var result contractv1.StoreResult
	if err := json.Unmarshal(envelope.Result, &result); err != nil {
		t.Fatalf("decode store result: %v", err)
	}
	return result
}

func storedStoreFailureJSON(t *testing.T, args ...string) (int, contractv1.OperationError) {
	t.Helper()
	code, stdout, stderr := Invoke(t, append([]string{"store"}, args...)...)
	_ = stderr
	if stdout == "" {
		t.Fatalf("store %v exit=%d: expected JSON failure envelope, stderr=%q", args, code, stderr)
	}
	envelope := validateCLIJSON(t, stdout, "")
	if envelope.OK || envelope.Error == nil {
		t.Fatalf("store %v exit=%d: expected failure envelope, got %+v", args, code, envelope)
	}
	return code, *envelope.Error
}

func storedInvokeJSON(t *testing.T, result any, args ...string) (int, testEnvelope) {
	t.Helper()
	code, stdout, stderr := Invoke(t, args...)
	if stdout == "" {
		t.Fatalf("%v exit=%d: no JSON output, stderr=%q", args, code, stderr)
	}
	envelope := decodeEnvelope(t, stdout)
	if result != nil && envelope.OK {
		if err := json.Unmarshal(envelope.Result, result); err != nil {
			t.Fatalf("%v decode result: %v\n%s", args, err, envelope.Result)
		}
	}
	return code, envelope
}

func storedMustJSON(t *testing.T, result any, args ...string) testEnvelope {
	t.Helper()
	code, stdout, stderr := Invoke(t, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("%v exit=%d stderr=%q stdout=%s", args, code, stderr, stdout)
	}
	envelope := decodeEnvelope(t, stdout)
	if !envelope.OK {
		t.Fatalf("%v failed: %+v", args, envelope.Error)
	}
	if result != nil {
		if err := json.Unmarshal(envelope.Result, result); err != nil {
			t.Fatalf("%v decode result: %v\n%s", args, err, envelope.Result)
		}
	}
	return envelope
}

func storedShow(t *testing.T, root, id, db string) contractv1.ShowResult {
	t.Helper()
	var view contractv1.ShowResult
	storedMustJSON(t, &view, "show", root, id, "--db", db, "--json")
	return view
}

func storedList(t *testing.T, root, db string, extra ...string) contractv1.ListResults {
	t.Helper()
	args := append([]string{"list", root, "--db", db, "--json"}, extra...)
	var listed contractv1.ListResults
	storedMustJSON(t, &listed, args...)
	return listed
}

func storedSearch(t *testing.T, root, query, mode, db string) (int, contractv1.SearchResponse) {
	t.Helper()
	var response contractv1.SearchResponse
	code, _ := storedInvokeJSON(t, &response, "search", root, query, "--mode", mode, "--db", db, "--json")
	return code, response
}

func storedKeywordHit(response contractv1.SearchResponse, id string) bool {
	for _, hit := range response.Keyword {
		if hit.ID == id {
			return true
		}
	}
	return false
}

func storedNormalizeRoot(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(abs)
}

func storedConflictFixture(t *testing.T) (root, db string) {
	t.Helper()
	root = t.TempDir()
	storedWriteFile(t, root, "file.md", "original file bytes\n")
	storedWriteFile(t, root, "symbol.go", "package symbol\n")
	storedWriteFile(t, root, "blob.bin", string([]byte{1, 2, 3}))
	db = filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	bundle := &contractv1.Bundle{
		Root: root,
		Concepts: []contractv1.OkfConcept{
			{
				ID: "file", Path: "file.md", Type: "Concept", Keywords: []string{"file"},
				Body: "# File\n", Frontmatter: map[string]any{"type": "Concept", "keywords": []string{"file"}},
			},
			{
				ID: "blob", Path: "blob.bin", ContentKind: "blob", MediaType: "application/octet-stream",
				BodyBytes: []byte{1, 2, 3}, BodyText: true, Body: "\x01\x02\x03",
			},
			{
				ID: "symbol", Path: "symbol.go", ContentKind: "symbol", MediaType: "text/plain",
				Type: "Symbol", Keywords: []string{"symbol"}, Body: "symbol",
				Frontmatter: map[string]any{"type": "Symbol", "keywords": []string{"symbol"}},
			},
		},
		Validation: contractv1.Validation{Valid: true},
	}
	if _, err := store.Ingest(context.Background(), bundle, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		store.Close()
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	return root, db
}

func TestStoredKnowledgeCreateStructuredDocument(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "missing", "notes")
	db := filepath.Join(t.TempDir(), "index.db")
	result := storedStoreJSON(t, root,
		"--type", "note",
		"--keyword", "alpha", "--keyword", "beta",
		"--content", `# Alpha`,
		"--title", "Alpha note",
		"--description", "A stored note",
		"--tag", "topic",
		"--status", "draft",
		"--frontmatter", `{"owner":"team","nested":{"enabled":true},"count":3}`,
		"--db", db, "--json")
	if !result.Created || result.Updated || result.Origin != "inline" || result.ID == "" ||
		result.Path != result.ID+".md" || result.Bundle != root || result.DB != db {
		t.Fatalf("unexpected store result: %+v", result)
	}
	if result.ContentHash == "" {
		t.Fatal("missing content hash")
	}
	storedRequireAbsent(t, root)

	show := storedShow(t, root, result.ID, db)
	if show.Type != "note" || show.Origin != "inline" ||
		show.Title == nil || *show.Title != "Alpha note" ||
		show.Description == nil || *show.Description != "A stored note" ||
		show.Status == nil || *show.Status != contractv1.StatusDraft ||
		!reflect.DeepEqual(show.Keywords, []string{"alpha", "beta"}) ||
		!reflect.DeepEqual(show.Tags, []string{"topic"}) ||
		!reflect.DeepEqual(show.Frontmatter["owner"], "team") ||
		!reflect.DeepEqual(show.Frontmatter["nested"], map[string]any{"enabled": true}) ||
		show.Frontmatter["count"] != float64(3) ||
		show.Body != "# Alpha" {
		t.Fatalf("unexpected show result: %+v", show)
	}
	storedRequireAbsent(t, root)
}

func TestStoredKnowledgeOptionalFieldsAndEmptyContent(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "missing")
	db := filepath.Join(t.TempDir(), "index.db")
	result := storedStoreJSON(t, root,
		"--type", "note", "--keyword", "required", "--content", "body",
		"--db", db, "--json")
	if !result.Created || result.ID == "" {
		t.Fatalf("unexpected store result: %+v", result)
	}
	show := storedShow(t, root, result.ID, db)
	if show.Type != "note" || !reflect.DeepEqual(show.Keywords, []string{"required"}) ||
		show.Title != nil || show.Description != nil || show.Status != nil ||
		len(show.Tags) != 0 || show.Body != "body" {
		t.Fatalf("unexpected show for omitted optional fields: %+v", show)
	}
	if owner, exists := show.Frontmatter["owner"]; exists {
		t.Fatalf("unexpected extra frontmatter: %v", owner)
	}

	empty := storedStoreJSON(t, root,
		"--type", "note", "--keyword", "empty", "--content", "",
		"--title", "", "--description", "", "--id", "empty-body",
		"--db", db, "--json")
	if !empty.Created || empty.ID != "empty-body" {
		t.Fatalf("unexpected empty-content store result: %+v", empty)
	}
	if body := storedShow(t, root, "empty-body", db).Body; body != "" {
		t.Fatalf("empty content body = %q", body)
	}
}

func TestStoredKnowledgeRejectsMissingOrInvalidType(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "notes")
	cases := []struct {
		name string
		args []string
	}{
		{"missing", []string{"--keyword", "alpha", "--content", "body"}},
		{"empty", []string{"--type", "", "--keyword", "alpha", "--content", "body"}},
		{"repeated", []string{"--type", "note", "--type", "other", "--keyword", "alpha", "--content", "body"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "index.db")
			args := append(append([]string{root}, testCase.args...), "--db", db, "--json")
			code, failure := storedStoreFailureJSON(t, args...)
			if code != 2 || failure.Code != contractv1.ErrInvalidRequest {
				t.Fatalf("exit=%d code=%s, want exit 2 INVALID_REQUEST", code, failure.Code)
			}
			storedRequireAbsent(t, db)
		})
	}
}

func TestStoredKnowledgeRejectsMissingOrEmptyKeywords(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "notes")
	cases := []struct {
		name string
		args []string
	}{
		{"missing", []string{"--type", "note", "--content", "body"}},
		{"empty", []string{"--type", "note", "--keyword", "", "--content", "body"}},
		{"second empty", []string{"--type", "note", "--keyword", "alpha", "--keyword", "", "--content", "body"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "index.db")
			args := append(append([]string{root}, testCase.args...), "--db", db, "--json")
			code, failure := storedStoreFailureJSON(t, args...)
			if code != 2 || failure.Code != contractv1.ErrInvalidRequest {
				t.Fatalf("exit=%d code=%s, want exit 2 INVALID_REQUEST", code, failure.Code)
			}
			storedRequireAbsent(t, db)
		})
	}
}

func TestStoredKnowledgeRejectsInvalidID(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "notes")
	badIDs := []string{
		"../escape", "a/../b", `a\\b`, "index", "notes.md", "notes.MD",
		".git/config", ".kumonosu/x", "_repo/x", "_code/x", "_extensions/x",
		"node_modules/x", "bad id", "/leading", "trailing/", "a//b", "",
	}
	for _, id := range badIDs {
		t.Run("id="+id, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "index.db")
			code, failure := storedStoreFailureJSON(t, root,
				"--type", "note", "--keyword", "alpha", "--content", "body",
				"--id", id, "--db", db, "--json")
			if code != 2 || failure.Code != contractv1.ErrInvalidRequest {
				t.Fatalf("id %q exit=%d code=%s, want exit 2 INVALID_REQUEST", id, code, failure.Code)
			}
			storedRequireAbsent(t, db)
		})
	}
}

func TestStoredKnowledgeRejectsReservedFrontmatter(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "notes")
	reserved := []string{"type", "keywords", "title", "description", "tags", "status", "id", "path", "file_path", "origin", "privacy"}
	for _, key := range reserved {
		t.Run(key, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "index.db")
			raw := `{"` + key + `":"override"}`
			code, failure := storedStoreFailureJSON(t, root,
				"--type", "note", "--keyword", "alpha", "--content", "body",
				"--frontmatter", raw, "--db", db, "--json")
			if code != 2 || failure.Code != contractv1.ErrInvalidRequest {
				t.Fatalf("reserved key %q exit=%d code=%s, want exit 2 INVALID_REQUEST", key, code, failure.Code)
			}
			storedRequireAbsent(t, db)
		})
	}
}

func TestStoredKnowledgeRejectsMalformedFrontmatter(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "notes")
	cases := []struct {
		name string
		raw  string
	}{
		{"malformed", `{`},
		{"array", `[]`},
		{"scalar", `"text"`},
		{"empty", ``},
		{"oversized", `{"blob":"` + strings.Repeat("a", 70<<10) + `"}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "index.db")
			code, failure := storedStoreFailureJSON(t, root,
				"--type", "note", "--keyword", "alpha", "--content", "body",
				"--frontmatter", testCase.raw, "--db", db, "--json")
			if code != 2 || failure.Code != contractv1.ErrInvalidRequest {
				t.Fatalf("frontmatter %s exit=%d code=%s, want exit 2 INVALID_REQUEST", testCase.name, code, failure.Code)
			}
			storedRequireAbsent(t, db)
		})
	}
}

func TestStoredKnowledgeContentStoredVerbatim(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	storedWriteFile(t, root, "target.md", "---\ntype: Concept\ntitle: Target\nkeywords:\n  - target\n---\n\n# Target\n")
	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	content := "---\nnot: frontmatter\nkeywords: [ignored]\n---\n\n# Body\n\nSee [Target](target.md).\n"
	result := storedStoreJSON(t, root,
		"--id", "verbatim", "--type", "note", "--keyword", "verbatim",
		"--content", content, "--db", db, "--json")
	if !result.Created {
		t.Fatalf("unexpected store result: %+v", result)
	}
	show := storedShow(t, root, "verbatim", db)
	if show.Body != content {
		t.Fatalf("body changed: got %q want %q", show.Body, content)
	}
	if len(show.Links) != 1 || show.Links[0].Target != "target.md" || !show.Links[0].ResolvesInBundle {
		t.Fatalf("unexpected links: %+v", show.Links)
	}
	var graph contractv1.Graph
	storedMustJSON(t, &graph, "graph", root, "--db", db, "--json")
	found := false
	for _, edge := range graph.Edges {
		if edge.From == "verbatim" && edge.To == "target" && edge.Source == "link" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing markdown link edge: %+v", graph.Edges)
	}
}

func TestStoredKnowledgeRejectsNonPersistentAndUnrelatedFlags(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "notes")
	workspace := t.TempDir()
	cases := []struct {
		name string
		args []string
	}{
		{"no-db", []string{"--no-db"}},
		{"workspace", []string{"--workspace", workspace}},
		{"source", []string{"--source", "other=" + workspace}},
		{"mode", []string{"--mode", "keyword"}},
		{"strict", []string{"--strict"}},
		{"permissive", []string{"--permissive"}},
		{"format", []string{"--format", "raw"}},
		{"limit", []string{"--limit", "1"}},
		{"out", []string{"--out", filepath.Join(t.TempDir(), "out")}},
		{"with-enricher", []string{"--with-enricher", "x"}},
		{"codec", []string{"--codec", "zstd"}},
		{"assets", []string{"--assets"}},
		{"top-k", []string{"--top-k", "1"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "index.db")
			args := []string{root, "--type", "note", "--keyword", "alpha", "--content", "body", "--db", db, "--json"}
			if testCase.name == "no-db" {
				args = []string{root, "--type", "note", "--keyword", "alpha", "--content", "body", "--json"}
			}
			args = append(args, testCase.args...)
			code, failure := storedStoreFailureJSON(t, args...)
			if code != 2 || failure.Code != contractv1.ErrInvalidRequest {
				t.Fatalf("%s exit=%d code=%s, want exit 2 INVALID_REQUEST", testCase.name, code, failure.Code)
			}
			storedRequireAbsent(t, db)
		})
	}
}

func TestStoredKnowledgeRejectsDuplicateSingleUseFlags(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "notes")
	base := []string{root, "--type", "note", "--keyword", "alpha", "--content", "body"}
	cases := [][]string{
		{"--content", "again"},
		{"--id", "one", "--id", "two"},
		{"--title", "one", "--title", "two"},
		{"--description", "one", "--description", "two"},
		{"--status", "draft", "--status", "stable"},
		{"--frontmatter", `{"a":1}`, "--frontmatter", `{"b":2}`},
		{"--status", ""},
	}
	for _, extra := range cases {
		db := filepath.Join(t.TempDir(), "index.db")
		args := append(append(append([]string{}, base...), extra...), "--db", db, "--json")
		code, failure := storedStoreFailureJSON(t, args...)
		if code != 2 || failure.Code != contractv1.ErrInvalidRequest {
			t.Fatalf("args %v exit=%d code=%s, want exit 2 INVALID_REQUEST", extra, code, failure.Code)
		}
		storedRequireAbsent(t, db)
	}
}

func TestStoredKnowledgeRejectsOversizedContent(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "notes")
	db := filepath.Join(t.TempDir(), "index.db")
	content := strings.Repeat("a", (1<<20)+1)
	code, failure := storedStoreFailureJSON(t, root,
		"--type", "note", "--keyword", "alpha", "--content", content,
		"--db", db, "--json")
	if code != 2 || failure.Code != contractv1.ErrInvalidRequest {
		t.Fatalf("oversized content exit=%d code=%s, want exit 2 INVALID_REQUEST", code, failure.Code)
	}
	storedRequireAbsent(t, db)
}

func TestStoredKnowledgeGeneratedIDIsDeterministic(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "missing", "notes")
	db := filepath.Join(t.TempDir(), "index.db")
	first := storedStoreJSON(t, root,
		"--type", "note", "--keyword", "first", "--content", "Stable body",
		"--title", "Alpha Note", "--db", db, "--json")
	second := storedStoreJSON(t, root,
		"--type", "note", "--keyword", "second", "--content", "Stable body",
		"--title", "Alpha Note", "--tag", "later", "--status", "stable",
		"--frontmatter", `{"owner":"team"}`, "--db", db, "--json")
	if first.ID == "" || first.ID != second.ID {
		t.Fatalf("generated ids differ: %q vs %q", first.ID, second.ID)
	}
	if !strings.HasPrefix(first.ID, "knowledge-alpha-note-") {
		t.Fatalf("unexpected generated id: %q", first.ID)
	}
	if strings.ContainsAny(first.ID, "/\\") || strings.Contains(first.ID, "..") {
		t.Fatalf("generated id is unsafe: %q", first.ID)
	}
	if !first.Created || first.Updated || second.Created || !second.Updated {
		t.Fatalf("unexpected created/updated: first=%+v second=%+v", first, second)
	}
	if storedList(t, root, db) == nil {
		t.Fatal("expected list result")
	}
	third := storedStoreJSON(t, root,
		"--type", "note", "--keyword", "third", "--content", "Changed body",
		"--title", "Alpha Note", "--db", db, "--json")
	if third.ID == first.ID || !third.Created {
		t.Fatalf("changed content must generate a new id: %+v", third)
	}
}

func TestStoredKnowledgeExplicitIDStoredAndReturned(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "missing")
	db := filepath.Join(t.TempDir(), "index.db")
	result := storedStoreJSON(t, root,
		"--id", "stored-alpha", "--type", "note", "--keyword", "alpha",
		"--content", "Body", "--db", db, "--json")
	if !result.Created || result.ID != "stored-alpha" || result.Path != "stored-alpha.md" {
		t.Fatalf("unexpected store result: %+v", result)
	}
	show := storedShow(t, root, "stored-alpha", db)
	if show.ID != "stored-alpha" || show.Body != "Body" || show.Type != "note" {
		t.Fatalf("unexpected show: %+v", show)
	}
}

func TestStoredKnowledgeUpsertUpdatesInPlace(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	storedWriteFile(t, root, "old.md", "---\ntype: Concept\ntitle: Old\nkeywords:\n  - old\n---\n\n# Old\n")
	storedWriteFile(t, root, "new.md", "---\ntype: Concept\ntitle: New\nkeywords:\n  - new\n---\n\n# New\n")
	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	initial := storedStoreJSON(t, root,
		"--id", "living", "--type", "note", "--keyword", "oldkeyword",
		"--content", "Old body linking [Old](old.md).",
		"--title", "Old title", "--tag", "oldtag", "--status", "draft",
		"--frontmatter", `{"owner":"old"}`, "--db", db, "--json")
	if !initial.Created {
		t.Fatalf("expected create: %+v", initial)
	}
	countBefore := len(storedList(t, root, db))
	updated := storedStoreJSON(t, root,
		"--id", "living", "--type", "note", "--keyword", "newkeyword",
		"--content", "New body linking [New](new.md).",
		"--title", "New title", "--tag", "newtag", "--status", "stable",
		"--frontmatter", `{"owner":"new"}`, "--db", db, "--json")
	if !updated.Updated || updated.Created || updated.ID != "living" {
		t.Fatalf("expected updated result: %+v", updated)
	}
	if countAfter := len(storedList(t, root, db)); countAfter != countBefore {
		t.Fatalf("document count changed: %d -> %d", countBefore, countAfter)
	}
	show := storedShow(t, root, "living", db)
	if show.Body != "New body linking [New](new.md)." ||
		!reflect.DeepEqual(show.Keywords, []string{"newkeyword"}) ||
		!reflect.DeepEqual(show.Tags, []string{"newtag"}) ||
		show.Status == nil || *show.Status != contractv1.StatusStable ||
		show.Frontmatter["owner"] != "new" ||
		show.Title == nil || *show.Title != "New title" {
		t.Fatalf("unexpected updated show: %+v", show)
	}
	_, newHits := storedSearch(t, root, "newkeyword", "keyword", db)
	if !storedKeywordHit(newHits, "living") {
		t.Fatalf("new keyword did not find updated document: %+v", newHits.Keyword)
	}
	_, oldHits := storedSearch(t, root, "oldkeyword", "keyword", db)
	if storedKeywordHit(oldHits, "living") {
		t.Fatalf("old keyword still matches updated document: %+v", oldHits.Keyword)
	}
	var graph contractv1.Graph
	storedMustJSON(t, &graph, "graph", root, "--db", db, "--json")
	hasNew, hasOld := false, false
	for _, edge := range graph.Edges {
		if edge.From == "living" && edge.To == "new" && edge.Source == "link" {
			hasNew = true
		}
		if edge.From == "living" && edge.To == "old" && edge.Source == "link" {
			hasOld = true
		}
	}
	if !hasNew || hasOld {
		t.Fatalf("graph edges did not update: new=%t old=%t edges=%+v", hasNew, hasOld, graph.Edges)
	}
	var newBacklinks, oldBacklinks contractv1.BacklinksResult
	storedMustJSON(t, &newBacklinks, "backlinks", root, "new", "--db", db, "--json")
	storedMustJSON(t, &oldBacklinks, "backlinks", root, "old", "--db", db, "--json")
	if !storedBacklinkContains(newBacklinks, "living") {
		t.Fatalf("new target missing backlink: %+v", newBacklinks)
	}
	if storedBacklinkContains(oldBacklinks, "living") {
		t.Fatalf("old target still has backlink: %+v", oldBacklinks)
	}
}
