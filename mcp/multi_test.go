package mcp_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/operations"
	"github.com/prulloac/kumonosu/mcp"
)

func multiFixture(t *testing.T) (string, string, []contractv1.SourceSpec) {
	t.Helper()
	base := t.TempDir()
	rootA := filepath.Join(base, "team-a")
	rootB := filepath.Join(base, "team-b")
	for _, root := range []string{rootA, rootB} {
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeDoc := func(root, name, keyword string) {
		content := "---\ntype: Concept\ntitle: \"" + name + "\"\nkeywords:\n  - \"" + keyword + "\"\n---\n\n# " + name + "\n\nbody " + name + "\n"
		if err := os.WriteFile(filepath.Join(root, name+".md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeDoc(rootA, "common", "common")
	writeDoc(rootA, "shared", "shared")
	writeDoc(rootB, "common", "common")
	writeDoc(rootB, "shared", "shared")
	writeDoc(rootB, "only-b", "only-b")
	return rootA, rootB, []contractv1.SourceSpec{
		{Alias: "team-a", Path: rootA},
		{Alias: "b", Path: rootB},
	}
}

func multiServer(t *testing.T, rootA string, sources []contractv1.SourceSpec) *mcp.Server {
	t.Helper()
	roots := []string{rootA}
	for _, source := range sources {
		if source.Path != rootA {
			roots = append(roots, source.Path)
		}
	}
	server, err := mcp.New(operations.New("test", engine.Options{}), mcp.Options{
		Bundle:  rootA,
		Sources: sources,
		DB:      indexedDB(t, roots...),
	})
	if err != nil {
		t.Fatalf("server: %v", err)
	}
	return server
}

func TestMCPMultiSourceSearch(t *testing.T) {
	rootA, _, sources := multiFixture(t)
	server := multiServer(t, rootA, sources)
	value, err := server.Call(context.Background(), "kumonosu_search", map[string]any{
		"query": "common", "mode": "keyword",
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	response, ok := value.(contractv1.SearchResponse)
	if !ok {
		t.Fatalf("unexpected payload: %T", value)
	}
	if len(response.Keyword) != 2 {
		t.Fatalf("expected hits from both sources, got %+v", response.Keyword)
	}
	seen := map[string]string{}
	for _, hit := range response.Keyword {
		seen[hit.ID] = hit.Source
	}
	if seen["common"] != "team-a" && seen["common"] != "b" {
		t.Fatalf("missing source annotation: %+v", seen)
	}
}

func TestMCPMultiSourceShowAmbiguityAndScope(t *testing.T) {
	rootA, _, sources := multiFixture(t)
	server := multiServer(t, rootA, sources)

	if _, err := server.Call(context.Background(), "kumonosu_show", map[string]any{"id": "shared"}); err == nil {
		t.Fatal("ambiguous show must fail")
	} else if mcpErr, ok := err.(*mcp.Error); !ok || mcpErr.Code != contractv1.ErrInvalidRequest {
		t.Fatalf("expected INVALID_REQUEST, got %v", err)
	}

	value, err := server.Call(context.Background(), "kumonosu_show", map[string]any{"id": "shared", "source": "b"})
	if err != nil {
		t.Fatalf("scoped show: %v", err)
	}
	view, ok := value.(*contractv1.ShowResult)
	if !ok {
		t.Fatalf("unexpected payload: %T", value)
	}
	if view.Source != "b" || view.ID != "shared" {
		t.Fatalf("unexpected scoped show: %+v", view)
	}
}

func TestMCPMultiSourceListAndAudit(t *testing.T) {
	rootA, _, sources := multiFixture(t)
	server := multiServer(t, rootA, sources)

	value, err := server.Call(context.Background(), "kumonosu_list", map[string]any{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	payload, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("unexpected payload: %T", value)
	}
	listed, ok := payload["items"].([]contractv1.ListResult)
	if !ok {
		t.Fatalf("unexpected items payload: %T", payload["items"])
	}
	if len(listed) != 5 {
		t.Fatalf("expected 5 entries, got %d", len(listed))
	}

	value, err = server.Call(context.Background(), "kumonosu_audit", map[string]any{"fail_on": "none"})
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	report, ok := value.(contractv1.AuditReport)
	if !ok {
		t.Fatalf("unexpected payload: %T", value)
	}
	if report.Summary.Concepts != 5 {
		t.Fatalf("audit concepts = %d, want 5", report.Summary.Concepts)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Source == "b" {
			found = true
		}
	}
	if !found {
		t.Fatal("audit findings must carry sources")
	}
}

func TestMCPMultiSourceResources(t *testing.T) {
	rootA, _, sources := multiFixture(t)
	server := multiServer(t, rootA, sources)

	content, err := server.ReadResource(context.Background(), "kumonosu://source/b/concept/common")
	if err != nil {
		t.Fatalf("source resource: %v", err)
	}
	var view contractv1.ShowResult
	if err := json.Unmarshal([]byte(content.Text), &view); err != nil {
		t.Fatalf("decode resource: %v", err)
	}
	if view.Source != "b" || view.ID != "common" {
		t.Fatalf("unexpected source resource: %+v", view)
	}

	if _, err := server.ReadResource(context.Background(), "kumonosu://source/missing/concept/common"); err == nil {
		t.Fatal("unknown source resource must fail")
	}
}

func TestMCPMultiSourceToolSchema(t *testing.T) {
	rootA, _, sources := multiFixture(t)
	server := multiServer(t, rootA, sources)
	for _, tool := range server.Tools() {
		if tool.Name == "kumonosu_store" {
			t.Fatal("multi-source server must not advertise kumonosu_store")
		}
		for _, legacy := range []string{"kumonosu_sources", "kumonosu_contract", "kumonosu_relate", "kumonosu_path", "kumonosu_backlinks"} {
			if tool.Name == legacy {
				t.Fatalf("multi-source server must not advertise legacy tool %s", legacy)
			}
		}
		properties, _ := tool.InputSchema["properties"].(map[string]any)
		if _, ok := properties["source"]; !ok {
			t.Fatalf("tool %s must accept a source argument", tool.Name)
		}
	}
	if _, err := server.Call(context.Background(), "kumonosu_store", map[string]any{
		"type": "note", "keywords": []any{"alpha"}, "content": "Body",
	}); err == nil {
		t.Fatal("multi-source server must reject kumonosu_store")
	} else if failure, ok := err.(*mcp.Error); !ok || failure.Code != contractv1.ErrInvalidRequest ||
		failure.Message != "unknown tool: kumonosu_store" {
		t.Fatalf("unexpected multi-source kumonosu_store error: %v", err)
	}
}

func TestMCPMultiSourceSearchExplain(t *testing.T) {
	rootA, _, sources := multiFixture(t)
	server := multiServer(t, rootA, sources)

	value, err := server.Call(context.Background(), "kumonosu_explain", map[string]any{
		"query": "common", "mode": "keyword", "source": "b",
	})
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	result, ok := value.(contractv1.ExplainResult)
	if !ok {
		t.Fatalf("unexpected payload: %T", value)
	}
	if result.Source != "b" {
		t.Fatalf("explain source = %q, want b", result.Source)
	}
	if result.Found && !strings.HasPrefix(result.ID, "common") {
		t.Fatalf("unexpected explain target: %+v", result)
	}
}
