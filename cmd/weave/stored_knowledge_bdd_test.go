package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	contractv1 "github.com/prulloac/weave/contract/v1"
	sqlitestore "github.com/prulloac/weave/storage/sqlite"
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
		".git/config", ".weave/x", "_repo/x", "_code/x", "_extensions/x",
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

func storedBacklinkContains(result contractv1.BacklinksResult, from string) bool {
	for _, link := range result.Backlinks {
		if link.From == from {
			return true
		}
	}
	return false
}

func TestStoredKnowledgeCannotOverwriteNonInlineDocument(t *testing.T) {
	clearConfigEnv(t)
	root, db := storedConflictFixture(t)
	filesBefore := storedSnapshotFiles(t, root)
	capture := func(args ...string) string {
		code, stdout, stderr := Invoke(t, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("%v exit=%d stderr=%q stdout=%s", args, code, stderr, stdout)
		}
		return stdout
	}
	listBefore := capture("list", root, "--db", db, "--json")
	graphBefore := capture("graph", root, "--db", db, "--json")
	searchBefore := capture("search", root, "file", "--mode", "keyword", "--db", db, "--json")
	showBefore := map[string]string{}
	for _, id := range []string{"file", "blob", "symbol"} {
		showBefore[id] = capture("show", root, id, "--db", db, "--json")
	}

	for _, testCase := range []struct {
		id   string
		kind string
	}{
		{"file", "document"},
		{"blob", "blob"},
		{"symbol", "symbol"},
	} {
		code, stdout, stderr := Invoke(t, "store", root,
			"--id", testCase.id, "--type", "note", "--keyword", "replacement",
			"--content", "replacement body", "--db", db, "--json")
		_ = stderr
		envelope := decodeEnvelope(t, stdout)
		if code != 1 || envelope.OK || envelope.Error == nil ||
			envelope.Error.Code != contractv1.ErrDocumentIDConflict {
			t.Fatalf("%s conflict exit=%d envelope=%+v", testCase.id, code, envelope)
		}
		if envelope.Error.Details["id"] != testCase.id ||
			envelope.Error.Details["origin"] != "file" ||
			envelope.Error.Details["content_kind"] != testCase.kind ||
			envelope.Error.Details["path"] == "" {
			t.Fatalf("%s conflict details: %+v", testCase.id, envelope.Error.Details)
		}
	}

	storedWriteFile(t, root, "physical.md", "existing physical source\n")
	filesBefore = storedSnapshotFiles(t, root)
	code, failure := storedStoreFailureJSON(t, root,
		"--id", "physical", "--type", "note", "--keyword", "replacement",
		"--content", "replacement body", "--db", db, "--json")
	if code != 1 || failure.Code != contractv1.ErrDocumentIDConflict ||
		failure.Details["physical"] != true || failure.Details["path"] != "physical.md" {
		t.Fatalf("physical conflict exit=%d failure=%+v", code, failure)
	}

	if got := capture("list", root, "--db", db, "--json"); got != listBefore {
		t.Fatalf("list changed after conflicts:\nbefore=%s\nafter=%s", listBefore, got)
	}
	if got := capture("graph", root, "--db", db, "--json"); got != graphBefore {
		t.Fatalf("graph changed after conflicts:\nbefore=%s\nafter=%s", graphBefore, got)
	}
	if got := capture("search", root, "file", "--mode", "keyword", "--db", db, "--json"); got != searchBefore {
		t.Fatalf("search changed after conflicts:\nbefore=%s\nafter=%s", searchBefore, got)
	}
	for _, id := range []string{"file", "blob", "symbol"} {
		if got := capture("show", root, id, "--db", db, "--json"); got != showBefore[id] {
			t.Fatalf("document %s changed after conflicts:\nbefore=%s\nafter=%s", id, showBefore[id], got)
		}
	}
	if filesAfter := storedSnapshotFiles(t, root); !reflect.DeepEqual(filesAfter, filesBefore) {
		t.Fatalf("source files changed after conflicts:\nbefore=%v\nafter=%v", filesBefore, filesAfter)
	}
}

func TestStoredKnowledgeFailedUpdateLeavesPriorDocumentIntact(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "missing")
	db := filepath.Join(t.TempDir(), "index.db")
	initial := storedStoreJSON(t, root,
		"--id", "keep", "--type", "note", "--keyword", "first",
		"--content", "first body", "--title", "First",
		"--frontmatter", `{"owner":"team"}`, "--db", db, "--json")
	if !initial.Created {
		t.Fatalf("unexpected initial result: %+v", initial)
	}
	before := storedShow(t, root, "keep", db)

	code, failure := storedStoreFailureJSON(t, root,
		"--id", "keep", "--type", "note", "--keyword", "second",
		"--content", "second body", "--frontmatter", `{"origin":"file"}`,
		"--db", db, "--json")
	if code != 2 || failure.Code != contractv1.ErrInvalidRequest {
		t.Fatalf("invalid update exit=%d failure=%+v", code, failure)
	}
	if after := storedShow(t, root, "keep", db); !reflect.DeepEqual(after, before) {
		t.Fatalf("failed validation changed document:\nbefore=%+v\nafter=%+v", before, after)
	}

	raw := OpenDB(t, db)
	if _, err := raw.Exec(`
		CREATE TRIGGER fail_search_tokens BEFORE INSERT ON search_tokens
		BEGIN
			SELECT RAISE(ABORT, 'boom');
		END;`); err != nil {
		t.Fatal(err)
	}
	code, failure = storedStoreFailureJSON(t, root,
		"--id", "keep", "--type", "note", "--keyword", "second",
		"--content", "second body", "--db", db, "--json")
	if code != 1 || failure.Code != contractv1.ErrInternal {
		t.Fatalf("storage update exit=%d failure=%+v, want INTERNAL", code, failure)
	}
	if _, err := raw.Exec("DROP TRIGGER fail_search_tokens"); err != nil {
		t.Fatal(err)
	}
	if after := storedShow(t, root, "keep", db); !reflect.DeepEqual(after, before) {
		t.Fatalf("failed storage changed document:\nbefore=%+v\nafter=%+v", before, after)
	}
	_, oldHits := storedSearch(t, root, "first", "keyword", db)
	if !storedKeywordHit(oldHits, "keep") {
		t.Fatalf("prior keyword lost after failed update: %+v", oldHits.Keyword)
	}
}

func TestStoredKnowledgeInitializesBundleWithoutSourceFiles(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "does", "not", "exist")
	db := filepath.Join(t.TempDir(), "index.db")
	result := storedStoreJSON(t, root,
		"--id", "standalone", "--type", "note", "--keyword", "standalone",
		"--content", "Standalone body", "--title", "Standalone",
		"--db", db, "--json")
	if !result.Created {
		t.Fatalf("unexpected store result: %+v", result)
	}
	storedRequireAbsent(t, root)
	raw := OpenDB(t, db)
	var count int
	if err := raw.QueryRow("SELECT COUNT(*) FROM bundles WHERE bundle_root = ?", storedNormalizeRoot(t, root)).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("bundle rows = %d, want 1", count)
	}

	listed := storedList(t, root, db)
	if len(listed) != 1 || listed[0].ID != "standalone" || listed[0].Origin != "inline" {
		t.Fatalf("unexpected list: %+v", listed)
	}
	hitCode, response := storedSearch(t, root, "standalone", "keyword", db)
	if hitCode != 0 || !storedKeywordHit(response, "standalone") {
		t.Fatalf("search exit=%d response=%+v", hitCode, response)
	}
	show := storedShow(t, root, "standalone", db)
	if show.Body != "Standalone body" || show.Origin != "inline" {
		t.Fatalf("unexpected show: %+v", show)
	}
	var related contractv1.RelateResult
	storedMustJSON(t, &related, "relate", root, "standalone", "--db", db, "--json")
	if related.Root != "standalone" {
		t.Fatalf("unexpected relate: %+v", related)
	}
	storedRequireAbsent(t, root)
}

func TestStoredKnowledgeSurvivesSyncIngestAndRebuild(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	storedWriteFile(t, root, "file.md", "---\ntype: Concept\ntitle: File\nkeywords:\n  - file\n---\n\n# File\n")
	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	storedStoreJSON(t, root,
		"--id", "note-a", "--type", "note", "--keyword", "alpha",
		"--content", "Body A\n\nSee [B](note-b.md).", "--title", "A",
		"--frontmatter", `{"owner":"team"}`, "--db", db, "--json")
	storedStoreJSON(t, root,
		"--id", "note-b", "--type", "note", "--keyword", "beta",
		"--content", "Body B", "--title", "B", "--db", db, "--json")
	showA := storedShow(t, root, "note-a", db)
	showB := storedShow(t, root, "note-b", db)
	var graphBefore contractv1.Graph
	storedMustJSON(t, &graphBefore, "graph", root, "--db", db, "--json")

	check := func(t *testing.T, expectedDocuments int) {
		t.Helper()
		if got := storedShow(t, root, "note-a", db); !reflect.DeepEqual(got, showA) {
			t.Fatalf("note-a changed:\nbefore=%+v\nafter=%+v", showA, got)
		}
		if got := storedShow(t, root, "note-b", db); !reflect.DeepEqual(got, showB) {
			t.Fatalf("note-b changed:\nbefore=%+v\nafter=%+v", showB, got)
		}
		listed := storedList(t, root, db)
		if len(listed) != expectedDocuments {
			t.Fatalf("listed %d documents, want %d: %+v", len(listed), expectedDocuments, listed)
		}
		_, response := storedSearch(t, root, "alpha", "keyword", db)
		if !storedKeywordHit(response, "note-a") {
			t.Fatalf("inline document not searchable: %+v", response.Keyword)
		}
		var graph contractv1.Graph
		storedMustJSON(t, &graph, "graph", root, "--db", db, "--json")
		found := false
		for _, edge := range graph.Edges {
			if edge.From == "note-a" && edge.To == "note-b" && edge.Source == "link" {
				found = true
			}
		}
		if !found {
			t.Fatalf("inline link edge lost: %+v", graph.Edges)
		}
	}

	var syncReport contractv1.SyncReport
	storedMustJSON(t, &syncReport, "sync", root, "--db", db, "--json")
	if syncReport.Errors != 0 || syncReport.Documents != 3 ||
		syncReport.Added != 0 || syncReport.Updated != 0 || syncReport.Removed != 0 {
		t.Fatalf("unexpected sync report: %+v", syncReport)
	}
	check(t, 3)

	var ingestReport contractv1.IngestReport
	storedMustJSON(t, &ingestReport, "ingest", root, "--db", db, "--strict", "--json")
	if ingestReport.Errors != 0 || ingestReport.Documents != 3 {
		t.Fatalf("unexpected ingest report: %+v", ingestReport)
	}
	check(t, 3)

	storedMustJSON(t, &ingestReport, "rebuild", root, "--db", db, "--json")
	if ingestReport.Errors != 0 || ingestReport.Documents != 3 {
		t.Fatalf("unexpected rebuild report: %+v", ingestReport)
	}
	check(t, 3)

	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	storedRequireAbsent(t, root)
	storedMustJSON(t, &syncReport, "sync", root, "--db", db, "--json")
	if syncReport.Errors != 0 || syncReport.Documents != 2 || syncReport.Removed != 1 {
		t.Fatalf("unexpected missing-root sync report: %+v", syncReport)
	}
	check(t, 2)
	storedMustJSON(t, &ingestReport, "ingest", root, "--db", db, "--strict", "--json")
	if ingestReport.Errors != 0 || ingestReport.Documents != 2 {
		t.Fatalf("unexpected missing-root ingest report: %+v", ingestReport)
	}
	check(t, 2)
	storedMustJSON(t, &ingestReport, "rebuild", root, "--db", db, "--json")
	if ingestReport.Errors != 0 || ingestReport.Documents != 2 {
		t.Fatalf("unexpected missing-root rebuild report: %+v", ingestReport)
	}
	check(t, 2)
	storedRequireAbsent(t, root)
}

func TestStoredKnowledgeLinksAndRelatedResolveInGraph(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	storedWriteFile(t, root, "file.md", "---\ntype: Concept\ntitle: File\nkeywords:\n  - file\n---\n\n# File\n")
	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	storedStoreJSON(t, root,
		"--id", "linked-b", "--type", "note", "--keyword", "b",
		"--content", "B body", "--db", db, "--json")
	storedStoreJSON(t, root,
		"--id", "linked-a", "--type", "note", "--keyword", "a",
		"--content", "See [B](linked-b.md).",
		"--frontmatter", `{"related":["file"]}`, "--db", db, "--json")

	var graph contractv1.Graph
	storedMustJSON(t, &graph, "graph", root, "--db", db, "--json")
	foundLink, foundRelated := false, false
	for _, edge := range graph.Edges {
		if edge.From == "linked-a" && edge.To == "linked-b" && edge.Source == "link" {
			foundLink = true
		}
		if edge.From == "linked-a" && edge.To == "file" && edge.Source == "related" {
			foundRelated = true
		}
	}
	if !foundLink || !foundRelated {
		t.Fatalf("missing stored link/related edges: %+v", graph.Edges)
	}
	if links, dangling := graph.Dangling["linked-a"]; dangling && len(links) > 0 {
		t.Fatalf("unexpected dangling endpoints: %+v", links)
	}

	var related contractv1.RelateResult
	storedMustJSON(t, &related, "relate", root, "linked-a", "--db", db, "--json")
	relateFoundB, relateFoundFile := false, false
	for _, edge := range related.Edges {
		if edge.From == "linked-a" && edge.To == "linked-b" {
			relateFoundB = true
		}
		if edge.From == "linked-a" && edge.To == "file" {
			relateFoundFile = true
		}
	}
	if !relateFoundB || !relateFoundFile {
		t.Fatalf("relate did not resolve stored and file targets: %+v", related)
	}

	var backlinksB, backlinksFile contractv1.BacklinksResult
	storedMustJSON(t, &backlinksB, "backlinks", root, "linked-b", "--db", db, "--json")
	storedMustJSON(t, &backlinksFile, "backlinks", root, "file", "--db", db, "--json")
	if !storedBacklinkContains(backlinksB, "linked-a") || !storedBacklinkContains(backlinksFile, "linked-a") {
		t.Fatalf("missing backlinks: b=%+v file=%+v", backlinksB, backlinksFile)
	}
}

func TestStoredKnowledgeVisibleAlongsideFileBacked(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	storedWriteFile(t, root, "file.md", "---\ntype: Concept\ntitle: File Doc\nkeywords:\n  - shared\n---\n\n# File Doc\n")
	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	storedStoreJSON(t, root,
		"--id", "inline-doc", "--type", "note", "--keyword", "shared",
		"--content", "Inline body", "--title", "Inline Doc",
		"--description", "Stored description", "--tag", "stored",
		"--status", "stable", "--frontmatter", `{"owner":"team"}`,
		"--db", db, "--json")

	listed := storedList(t, root, db)
	if len(listed) != 2 {
		t.Fatalf("expected two visible documents, got %+v", listed)
	}
	origins := map[string]string{}
	for _, item := range listed {
		origins[item.ID] = item.Origin
	}
	if origins["file"] != "" || origins["inline-doc"] != "inline" {
		t.Fatalf("unexpected list origins: %+v", origins)
	}
	_, response := storedSearch(t, root, "shared", "keyword", db)
	if !storedKeywordHit(response, "file") || !storedKeywordHit(response, "inline-doc") {
		t.Fatalf("shared search did not include both documents: %+v", response.Keyword)
	}
	show := storedShow(t, root, "inline-doc", db)
	if show.Title == nil || *show.Title != "Inline Doc" ||
		show.Description == nil || *show.Description != "Stored description" ||
		show.Body != "Inline body" || !reflect.DeepEqual(show.Keywords, []string{"shared"}) ||
		!reflect.DeepEqual(show.Tags, []string{"stored"}) ||
		show.Status == nil || *show.Status != contractv1.StatusStable ||
		show.Frontmatter["owner"] != "team" {
		t.Fatalf("stored metadata lost alongside file document: %+v", show)
	}
}

func storedRawExportFixture(t *testing.T) (root, db, out string, alpha, beta contractv1.StoreResult) {
	t.Helper()
	clearConfigEnv(t)
	root = filepath.Join(t.TempDir(), "missing", "notes")
	db = filepath.Join(t.TempDir(), "index.db")
	alpha = storedStoreJSON(t, root,
		"--id", "alpha", "--type", "note", "--keyword", "alpha", "--keyword", "shared",
		"--content", "# Alpha\n\nSee [Beta](beta.md).\n",
		"--title", "Alpha", "--description", "Alpha description",
		"--tag", "topic", "--status", "stable",
		"--frontmatter", `{"owner":"team","nested":{"enabled":true}}`,
		"--db", db, "--json")
	beta = storedStoreJSON(t, root,
		"--id", "beta", "--type", "note", "--keyword", "beta",
		"--content", "Beta body", "--title", "Beta",
		"--db", db, "--json")
	out = filepath.Join(t.TempDir(), "raw-export")
	code, stdout, stderr := Invoke(t, "export", root,
		"--out", out, "--format", "raw", "--yes", "--db", db, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("raw export exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	validateCLIJSON(t, stdout, "export.schema.json")
	var report contractv1.ExportReport
	if err := json.Unmarshal(decodeEnvelope(t, stdout).Result, &report); err != nil {
		t.Fatal(err)
	}
	if report.Documents != 2 {
		t.Fatalf("raw export report: %+v", report)
	}
	storedRequireAbsent(t, root)
	return root, db, out, alpha, beta
}

func TestStoredKnowledgeRawExportWritesMarkdown(t *testing.T) {
	root, db, out, alpha, beta := storedRawExportFixture(t)
	_ = root
	_ = db
	alphaFile := storedReadFile(t, filepath.Join(out, alpha.Path))
	if !strings.Contains(alphaFile, `type: "note"`) ||
		!strings.Contains(alphaFile, `title: "Alpha"`) ||
		!strings.Contains(alphaFile, `description: "Alpha description"`) ||
		!strings.Contains(alphaFile, `owner: "team"`) ||
		!strings.Contains(alphaFile, `status: "stable"`) ||
		!strings.Contains(alphaFile, "topic") ||
		!strings.HasSuffix(alphaFile, "# Alpha\n\nSee [Beta](beta.md).\n") {
		t.Fatalf("unexpected raw export alpha.md:\n%s", alphaFile)
	}
	if betaFile := storedReadFile(t, filepath.Join(out, beta.Path)); !strings.Contains(betaFile, "# Beta") && !strings.Contains(betaFile, "Beta body") {
		t.Fatalf("unexpected raw export beta.md:\n%s", betaFile)
	}
	if _, err := os.Stat(filepath.Join(out, "weave-export.json")); err != nil {
		t.Fatalf("missing weave-export.json: %v", err)
	}
}

func TestStoredKnowledgeRawExportRoundTrips(t *testing.T) {
	root, db, out, alpha, beta := storedRawExportFixture(t)
	reingestDB := filepath.Join(t.TempDir(), "reingest.db")
	code, stdout, stderr := Invoke(t, "ingest", out, "--db", reingestDB, "--strict", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("re-ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	var report contractv1.IngestReport
	if err := json.Unmarshal(decodeEnvelope(t, stdout).Result, &report); err != nil {
		t.Fatal(err)
	}
	if report.Documents != 2 || report.Errors != 0 {
		t.Fatalf("re-ingest report: %+v", report)
	}

	var originalBundle, reingestedBundle contractv1.Bundle
	storedMustJSON(t, &originalBundle, "parse", root, "--db", db, "--json")
	storedMustJSON(t, &reingestedBundle, "parse", out, "--db", reingestDB, "--json")
	if len(originalBundle.Concepts) != 2 || len(reingestedBundle.Concepts) != 2 {
		t.Fatalf("unexpected concept counts: original=%d reingested=%d", len(originalBundle.Concepts), len(reingestedBundle.Concepts))
	}
	originalByID := map[string]contractv1.OkfConcept{}
	for _, concept := range originalBundle.Concepts {
		originalByID[concept.ID] = concept
	}
	for _, reingested := range reingestedBundle.Concepts {
		if reingested.Origin != "" {
			t.Fatalf("re-ingested %s origin = %q, want empty", reingested.ID, reingested.Origin)
		}
		original, ok := originalByID[reingested.ID]
		if !ok {
			t.Fatalf("unexpected re-ingested concept %s", reingested.ID)
		}
		// File-backed parsing keeps the newline after the frontmatter delimiter.
		body := strings.TrimPrefix(reingested.Body, "\n")
		if original.ID != reingested.ID || original.Path != reingested.Path ||
			original.Type != reingested.Type ||
			!reflect.DeepEqual(original.Keywords, reingested.Keywords) ||
			!reflect.DeepEqual(original.Title, reingested.Title) ||
			!reflect.DeepEqual(original.Description, reingested.Description) ||
			!reflect.DeepEqual(original.Tags, reingested.Tags) ||
			!reflect.DeepEqual(original.Status, reingested.Status) ||
			!reflect.DeepEqual(original.Frontmatter, reingested.Frontmatter) ||
			original.Body != body ||
			!reflect.DeepEqual(original.Links, reingested.Links) {
			t.Fatalf("round-trip mismatch for %s:\noriginal=%+v\nreingested=%+v", reingested.ID, original, reingested)
		}
	}
	_ = alpha
	_ = beta

	if len(storedList(t, out, reingestDB)) != 2 {
		t.Fatalf("expected two re-ingested documents: %+v", storedList(t, out, reingestDB))
	}
	_, response := storedSearch(t, out, "shared", "keyword", reingestDB)
	if !storedKeywordHit(response, "alpha") {
		t.Fatalf("re-ingested document not searchable: %+v", response.Keyword)
	}
	var graph contractv1.Graph
	storedMustJSON(t, &graph, "graph", out, "--db", reingestDB, "--json")
	found := false
	for _, edge := range graph.Edges {
		if edge.From == "alpha" && edge.To == "beta" && edge.Source == "link" {
			found = true
		}
	}
	if !found {
		t.Fatalf("re-ingested links missing: %+v", graph.Edges)
	}
}

func TestStoredKnowledgeEncryptedExportSealsInlineBodies(t *testing.T) {
	clearConfigEnv(t)
	root := t.TempDir()
	// 1x1 transparent PNG used as the blob document.
	png, err := base64.StdEncoding.DecodeString(onePixelPNG)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "photo.png"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, stderr := Invoke(t, "ingest", root, "--db", db, "--strict",
		"--assets", "--asset-types", "image/png", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	alpha := storedStoreJSON(t, root,
		"--id", "alpha", "--type", "note", "--keyword", "alpha",
		"--content", "Alpha secret body", "--title", "Alpha",
		"--frontmatter", `{"owner":"team"}`, "--db", db, "--json")
	beta := storedStoreJSON(t, root,
		"--id", "beta", "--type", "note", "--keyword", "beta",
		"--content", "Beta secret body", "--title", "Beta",
		"--db", db, "--json")
	filesBefore := storedSnapshotFiles(t, root)
	t.Setenv("WEAVE_KEY_EXPORT_KEY", strings.Repeat("ef", 32))
	out := filepath.Join(t.TempDir(), "encrypted-export")
	code, stdout, stderr = Invoke(t, "export", root,
		"--out", out, "--format", "encrypted", "--key-id", "export-key",
		"--db", db, "--json")
	if code != 0 {
		t.Fatalf("encrypted export exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	envelope := validateCLIJSON(t, stdout, "export.schema.json")
	var report contractv1.ExportReport
	if err := json.Unmarshal(envelope.Result, &report); err != nil {
		t.Fatal(err)
	}
	if report.Documents != 2 || report.Blobs != 1 {
		t.Fatalf("unexpected encrypted export report: %+v", report)
	}
	if strings.Count(stderr, "blob skipped in encrypted export: photo.png") != 1 {
		t.Fatalf("expected one blob skip warning, got stderr=%q", stderr)
	}
	storedRequireAbsent(t, filepath.Join(out, "photo.png"))

	for _, doc := range []struct {
		result contractv1.StoreResult
		title  string
		body   string
	}{
		{alpha, "Alpha", "Alpha secret body"},
		{beta, "Beta", "Beta secret body"},
	} {
		sealed := storedReadFile(t, filepath.Join(out, doc.result.Path))
		if !strings.Contains(sealed, "enc:v1:") ||
			strings.Contains(sealed, doc.body) ||
			!strings.Contains(sealed, "encoded: true") ||
			!strings.Contains(sealed, `type: "note"`) ||
			!strings.Contains(sealed, `title: "`+doc.title+`"`) {
			t.Fatalf("unexpected encrypted export for %s:\n%s", doc.result.ID, sealed)
		}
	}
	if filesAfter := storedSnapshotFiles(t, root); !reflect.DeepEqual(filesAfter, filesBefore) {
		t.Fatalf("encrypted export changed source root:\nbefore=%v\nafter=%v", filesBefore, filesAfter)
	}

	freshDB := filepath.Join(t.TempDir(), "fresh.db")
	code, _, stderr = Invoke(t, "ingest", out, "--db", freshDB, "--strict", "--json")
	if code != 0 {
		t.Fatalf("re-ingest encrypted export exit=%d stderr=%q", code, stderr)
	}
	var decrypted contractv1.ShowResult
	storedMustJSON(t, &decrypted, "show", out, "alpha", "--db", freshDB, "--decrypt", "--json")
	if decrypted.Body != "Alpha secret body" {
		t.Fatalf("unexpected decrypted export show: %+v", decrypted)
	}
}

func TestStoredKnowledgeMCPHelpAndUsage(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("HOME", t.TempDir())
	code, stdout, stderr := Invoke(t, "help")
	if code != 0 || stderr != "" {
		t.Fatalf("help exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "store ingest rebuild sync export") {
		t.Fatalf("top-level help missing store:\n%s", stdout)
	}
	for _, args := range [][]string{{"help", "store"}, {"store", "--help"}} {
		code, stdout, stderr := Invoke(t, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("%v exit=%d stderr=%q", args, code, stderr)
		}
		for _, want := range []string{"weave store", "--type", "--keyword", "--content", "--frontmatter", "--db", "examples:"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("%v missing %q:\n%s", args, want, stdout)
			}
		}
	}
	for _, args := range [][]string{{"help", "mcp"}, {"mcp", "--help"}} {
		code, stdout, stderr := Invoke(t, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("%v exit=%d stderr=%q", args, code, stderr)
		}
		if !strings.Contains(stdout, "--allow-write") || !strings.Contains(stdout, "weave_store") {
			t.Fatalf("%v missing allow-write help:\n%s", args, stdout)
		}
	}
}

func TestStoredKnowledgeHumanOutput(t *testing.T) {
	clearConfigEnv(t)
	root := filepath.Join(t.TempDir(), "missing")
	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, stderr := Invoke(t, "store", root,
		"--id", "human-show", "--type", "note", "--keyword", "alpha",
		"--content", "Body", "--db", db)
	if code != 0 || stderr != "" || stdout != "stored human-show (created)\n" {
		t.Fatalf("create output exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	code, stdout, stderr = Invoke(t, "store", root,
		"--id", "human-show", "--type", "note", "--keyword", "alpha",
		"--content", "Updated", "--db", db)
	if code != 0 || stderr != "" || stdout != "stored human-show (updated)\n" {
		t.Fatalf("update output exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestStoredKnowledgeMCPStartupConstraints(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("HOME", t.TempDir())
	root := filepath.Join(t.TempDir(), "notes")
	db := filepath.Join(t.TempDir(), "index.db")
	options, err := parseMCPOptions([]string{"--bundle", root, "--db", db, "--allow-write"})
	if err != nil || !options.allowWrite {
		t.Fatalf("expected valid write options, got %+v err=%v", options, err)
	}
	for _, args := range [][]string{
		{"--bundle", root, "--allow-write"},
		{"--bundle", root, "--workspace", t.TempDir(), "--db", db, "--allow-write"},
		{"--bundle", root, "--source", "other=" + root, "--db", db, "--allow-write"},
	} {
		if _, err := parseMCPOptions(args); err == nil {
			t.Fatalf("expected option error for %v", args)
		}
	}
	cases := [][]string{
		{"--bundle", root, "--allow-write"},
		{"--bundle", root, "--db", db, "--source", "other=" + root, "--allow-write"},
		{"--bundle", root, "--db", db, "--workspace", t.TempDir(), "--allow-write"},
	}
	for _, args := range cases {
		code, stdout, stderr := Invoke(t, append([]string{"mcp"}, args...)...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, "weave mcp:") {
			t.Fatalf("mcp %v exit=%d stdout=%q stderr=%q, want exit 2 usage error", args, code, stdout, stderr)
		}
	}
}
