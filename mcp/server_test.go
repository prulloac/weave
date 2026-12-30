package mcp_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	contractv1 "github.com/prulloac/weave/contract/v1"
	"github.com/prulloac/weave/engine"
	"github.com/prulloac/weave/engine/operations"
	"github.com/prulloac/weave/mcp"
)

func fixture() string {
	return "../contract/v1/golden/bundles/okf-bundle"
}

func auditFixture() string {
	return "../cmd/weave/testdata/audit/graph-issues"
}

func indexedDB(t *testing.T, roots ...string) string {
	t.Helper()
	db := filepath.Join(t.TempDir(), "index.db")
	executor := operations.New("test", engine.Options{})
	for _, root := range roots {
		envelope := executor.Execute(context.Background(), contractv1.OperationRequest{
			Op: contractv1.OpIngest, Path: root, DB: db, Strict: true,
		})
		if _, ok := envelope.(contractv1.SuccessEnvelope); !ok {
			t.Fatalf("ingest %s: %+v", root, envelope)
		}
	}
	return db
}

func newServer(t *testing.T, bundle string) (*mcp.Server, *operations.Executor, string) {
	t.Helper()
	executor := operations.New("test", engine.Options{})
	db := indexedDB(t, bundle)
	server, err := mcp.New(executor, mcp.Options{Bundle: bundle, DB: db})
	if err != nil {
		t.Fatal(err)
	}
	return server, executor, db
}

func directResult(t *testing.T, executor *operations.Executor, request contractv1.OperationRequest) any {
	t.Helper()
	envelope, ok := executor.Execute(context.Background(), request).(contractv1.SuccessEnvelope)
	if !ok {
		t.Fatalf("expected success envelope for %s", request.Op)
	}
	return envelope.Result
}

func toolError(t *testing.T, err error) *mcp.Error {
	t.Helper()
	var failure *mcp.Error
	if !errors.As(err, &failure) {
		t.Fatalf("expected *mcp.Error, got %T: %v", err, err)
	}
	return failure
}

func TestMCPToolDiscovery(t *testing.T) {
	server, _, _ := newServer(t, fixture())
	tools := server.Tools()

	names := make([]string, len(tools))
	for index, tool := range tools {
		names[index] = tool.Name
	}
	want := []string{
		"weave_audit", "weave_audit_log", "weave_changes", "weave_delete",
		"weave_explain", "weave_graph", "weave_list", "weave_redact",
		"weave_restore", "weave_search", "weave_show", "weave_store",
		"weave_update",
	}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Fatalf("tools=%v, want %v", names, want)
	}

	for _, tool := range tools {
		if len(tool.InputSchema) == 0 {
			t.Fatalf("%s has no input schema", tool.Name)
		}
		if _, ok := tool.InputSchema["properties"].(map[string]any)["path"]; ok {
			t.Fatalf("%s must not accept a bundle path", tool.Name)
		}
		for _, want := range []string{"Use when", "Do not use", "Returns"} {
			if !strings.Contains(tool.Description, want) {
				t.Fatalf("%s description missing %q: %s", tool.Name, want, tool.Description)
			}
		}
	}

	assertRequired(t, tools, "weave_search", "query")
	assertRequired(t, tools, "weave_explain", "query")
	assertRequired(t, tools, "weave_show", "id")
	assertRequired(t, tools, "weave_store", "content", "type", "keywords")
}

func assertRequired(t *testing.T, tools []mcp.ToolDescriptor, name string, fields ...string) {
	t.Helper()
	for _, tool := range tools {
		if tool.Name != name {
			continue
		}
		required, _ := tool.InputSchema["required"].([]any)
		values := make([]string, 0, len(required))
		for _, value := range required {
			if text, ok := value.(string); ok {
				values = append(values, text)
			}
		}
		for _, field := range fields {
			if !slices.Contains(values, field) {
				t.Fatalf("%s required=%v, missing %s", name, values, field)
			}
		}
		return
	}
	t.Fatalf("tool %s not found", name)
}

func TestMCPToolDispatchMatchesOperations(t *testing.T) {
	bundle := fixture()
	server, executor, db := newServer(t, bundle)
	ctx := context.Background()

	depth := 2
	tests := []struct {
		name    string
		tool    string
		args    map[string]any
		request contractv1.OperationRequest
	}{
		{
			name: "weave_graph neighbors",
			tool: "weave_graph",
			args: map[string]any{
				"operation": "neighbors", "id": "concepts/okf-bundle",
				"depth": float64(2), "direction": "both", "relations": []any{"link"},
			},
			request: contractv1.OperationRequest{
				Op: contractv1.OpRelate, Path: bundle, DB: db, Target: "concepts/okf-bundle",
				Depth: &depth, Direction: contractv1.RelateBoth,
				Relations: []contractv1.RelationKind{"link"},
			},
		},
		{
			name: "weave_graph path",
			tool: "weave_graph",
			args: map[string]any{
				"operation": "path", "from": "concepts/okf-bundle", "to": "tables/users",
			},
			request: contractv1.OperationRequest{
				Op: contractv1.OpPath, Path: bundle, DB: db,
				From: "concepts/okf-bundle", To: "tables/users",
			},
		},
		{
			name: "weave_graph backlinks",
			tool: "weave_graph",
			args: map[string]any{
				"operation": "backlinks", "id": "concepts/search-index",
			},
			request: contractv1.OperationRequest{
				Op: contractv1.OpBacklinks, Path: bundle, DB: db, Target: "concepts/search-index",
			},
		},
		{
			name: "weave_search",
			args: map[string]any{"query": "graph"},
			request: contractv1.OperationRequest{
				Op: contractv1.OpSearch, Path: bundle, DB: db, Query: "graph",
			},
		},
		{
			name: "weave_explain",
			args: map[string]any{"query": "graph"},
			request: contractv1.OperationRequest{
				Op: contractv1.OpExplain, Path: bundle, DB: db, Query: "graph",
			},
		},
		{
			name: "weave_relate",
			args: map[string]any{"id": "concepts/okf-bundle"},
			request: contractv1.OperationRequest{
				Op: contractv1.OpRelate, Path: bundle, DB: db, Target: "concepts/okf-bundle",
			},
		},
		{
			name: "weave_audit",
			args: map[string]any{},
			request: contractv1.OperationRequest{
				Op: contractv1.OpAudit, Path: bundle, DB: db,
			},
		},
		{
			name: "weave_show",
			args: map[string]any{"id": "concepts/okf-bundle"},
			request: contractv1.OperationRequest{
				Op: contractv1.OpShow, Path: bundle, DB: db, Target: "concepts/okf-bundle",
			},
		},
		{
			name: "weave_backlinks",
			args: map[string]any{"id": "concepts/okf-bundle"},
			request: contractv1.OperationRequest{
				Op: contractv1.OpBacklinks, Path: bundle, DB: db, Target: "concepts/okf-bundle",
			},
		},
		{
			name: "weave_path",
			args: map[string]any{"from": "concepts/okf-bundle", "to": "tables/users"},
			request: contractv1.OperationRequest{
				Op: contractv1.OpPath, Path: bundle, DB: db,
				From: "concepts/okf-bundle", To: "tables/users",
			},
		},
		{
			name:    "weave_contract",
			args:    map[string]any{},
			request: contractv1.OperationRequest{Op: contractv1.OpContract},
		},
	}

	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			tool := test.tool
			if tool == "" {
				tool = test.name
			}
			result, err := server.Call(ctx, tool, test.args)
			if err != nil {
				t.Fatalf("call failed: %v", err)
			}
			want := directResult(t, executor, test.request)
			if !reflect.DeepEqual(result, want) {
				t.Fatalf("result mismatch:\n got: %+v\nwant: %+v", result, want)
			}
		})
	}
}

func TestMCPAuditFindingsAreSuccessful(t *testing.T) {
	server, _, _ := newServer(t, auditFixture())
	result, err := server.Call(context.Background(), "weave_audit", map[string]any{})
	if err != nil {
		t.Fatalf("audit call failed: %v", err)
	}
	report, ok := result.(contractv1.AuditReport)
	if !ok {
		t.Fatalf("expected AuditReport, got %T", result)
	}
	if len(report.Findings) == 0 {
		t.Fatal("expected audit findings")
	}
}

func TestMCPValidationAndErrors(t *testing.T) {
	server, _, _ := newServer(t, fixture())
	ctx := context.Background()

	tests := []struct {
		name string
		tool string
		args map[string]any
		code contractv1.ErrorCode
	}{
		{name: "unknown tool", tool: "weave_unknown", args: map[string]any{}, code: contractv1.ErrInvalidRequest},
		{name: "missing query", tool: "weave_search", args: map[string]any{}, code: contractv1.ErrInvalidRequest},
		{name: "wrong top-k type", tool: "weave_search", args: map[string]any{"query": "graph", "top_k": "ten"}, code: contractv1.ErrInvalidRequest},
		{name: "invalid mode", tool: "weave_search", args: map[string]any{"query": "graph", "mode": "semantic"}, code: contractv1.ErrInvalidRequest},
		{name: "unknown concept", tool: "weave_show", args: map[string]any{"id": "missing"}, code: contractv1.ErrConceptNotFound},
		{name: "invalid relate depth", tool: "weave_relate", args: map[string]any{"id": "concepts/okf-bundle", "depth": float64(6)}, code: contractv1.ErrInvalidRequest},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			_, err := server.Call(ctx, test.tool, test.args)
			if err == nil {
				t.Fatal("expected an error")
			}
			failure := toolError(t, err)
			if failure.Code != test.code {
				t.Fatalf("code=%s, want %s", failure.Code, test.code)
			}
		})
	}
}

func TestMCPDefaultTopK(t *testing.T) {
	server, _, _ := newServer(t, fixture())
	result, err := server.Call(context.Background(), "weave_search", map[string]any{"query": "graph"})
	if err != nil {
		t.Fatal(err)
	}
	response, ok := result.(contractv1.SearchResponse)
	if !ok {
		t.Fatalf("expected SearchResponse, got %T", result)
	}
	if response.TopK != 10 {
		t.Fatalf("top_k=%d, want 10", response.TopK)
	}
}

func TestMCPRelationSchemaIncludesAllKinds(t *testing.T) {
	server, _, _ := newServer(t, fixture())
	expected := []string{
		"link", "related", "imports", "declares", "references", "calls", "inherits", "implements",
		"contains", "depends_on", "parent_of",
	}
	tools := server.Tools()
	for _, toolName := range []string{"weave_graph"} {
		var schema map[string]any
		for _, tool := range tools {
			if tool.Name == toolName {
				schema = tool.InputSchema
				break
			}
		}
		if schema == nil {
			t.Fatalf("missing tool %s", toolName)
		}
		properties, _ := schema["properties"].(map[string]any)
		relations, _ := properties["relations"].(map[string]any)
		items, _ := relations["items"].(map[string]any)
		rawEnum, _ := items["enum"].([]any)
		actual := make([]string, 0, len(rawEnum))
		for _, value := range rawEnum {
			if text, ok := value.(string); ok {
				actual = append(actual, text)
			}
		}
		slices.Sort(actual)
		want := slices.Clone(expected)
		slices.Sort(want)
		if !slices.Equal(actual, want) {
			t.Fatalf("%s relation enum = %v, want %v", toolName, actual, want)
		}
	}
}

func TestMCPRequiresDatabase(t *testing.T) {
	executor := operations.New("test", engine.Options{})
	for _, options := range []mcp.Options{
		{Bundle: fixture()},
		{Bundle: fixture(), DB: ""},
		{Bundle: fixture(), Workspace: true},
	} {
		if _, err := mcp.New(executor, options); err == nil {
			t.Fatalf("expected empty database to be rejected: %+v", options)
		} else if !strings.Contains(err.Error(), "database is required") {
			t.Fatalf("unexpected error: %v", err)
		}
	}
}

func TestMCPMissingDatabaseFailsReads(t *testing.T) {
	executor := operations.New("test", engine.Options{})
	db := filepath.Join(t.TempDir(), "missing.db")
	server, err := mcp.New(executor, mcp.Options{Bundle: fixture(), DB: db})
	if err != nil {
		t.Fatal(err)
	}
	_, err = server.Call(context.Background(), "weave_list", map[string]any{})
	if err == nil {
		t.Fatal("expected missing database error")
	}
	failure := toolError(t, err)
	if failure.Code != contractv1.ErrInvalidRequest {
		t.Fatalf("code=%s, want INVALID_REQUEST", failure.Code)
	}
	if _, statErr := os.Stat(db); !os.IsNotExist(statErr) {
		t.Fatalf("read created database: %v", statErr)
	}
}
