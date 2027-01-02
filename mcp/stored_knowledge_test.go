package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/operations"
	"github.com/prulloac/kumonosu/mcp"
)

func storedMCPExecutor() *operations.Executor {
	return operations.New("test", engine.Options{})
}

func storedMCPServer(t *testing.T, root, db string, readOnly bool) *mcp.Server {
	t.Helper()
	server, err := mcp.New(storedMCPExecutor(), mcp.Options{
		Bundle:   root,
		DB:       db,
		ReadOnly: readOnly,
	})
	if err != nil {
		t.Fatalf("mcp server: %v", err)
	}
	return server
}

func storedMCPTool(t *testing.T, server *mcp.Server, name string) mcp.ToolDescriptor {
	t.Helper()
	for _, tool := range server.Tools() {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %s not advertised", name)
	return mcp.ToolDescriptor{}
}

func storedMCPCall(t *testing.T, server *mcp.Server, name string, args map[string]any) any {
	t.Helper()
	result, err := server.Call(context.Background(), name, args)
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	return result
}

func storedMCPError(t *testing.T, err error) *mcp.Error {
	t.Helper()
	var failure *mcp.Error
	if !errors.As(err, &failure) {
		t.Fatalf("expected *mcp.Error, got %T: %v", err, err)
	}
	return failure
}

func storedMCPShow(t *testing.T, server *mcp.Server, id string) *contractv1.ShowResult {
	t.Helper()
	value := storedMCPCall(t, server, "kumonosu_show", map[string]any{"id": id})
	view, ok := value.(*contractv1.ShowResult)
	if !ok {
		t.Fatalf("kumonosu_show returned %T", value)
	}
	return view
}

func storedMCPListCount(t *testing.T, server *mcp.Server) int {
	t.Helper()
	value := storedMCPCall(t, server, "kumonosu_list", map[string]any{})
	payload, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("kumonosu_list returned %T", value)
	}
	listed, ok := payload["items"].([]contractv1.ListResult)
	if !ok {
		t.Fatalf("kumonosu_list items returned %T", payload["items"])
	}
	return len(listed)
}

func TestMCPStoreToolDiscoveryAndStartupValidation(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing", "notes")
	db := filepath.Join(t.TempDir(), "index.db")

	readOnly := storedMCPServer(t, root, db, true)
	readOnlyTools := readOnly.Tools()
	for _, tool := range readOnlyTools {
		if tool.Name == "kumonosu_store" {
			t.Fatal("read-only server must not advertise kumonosu_store")
		}
	}
	if len(readOnlyTools) != 8 {
		t.Fatalf("read-only tool count = %d, want 8", len(readOnlyTools))
	}

	writeServer := storedMCPServer(t, root, db, false)
	tools := writeServer.Tools()
	if len(tools) != len(readOnlyTools)+5 {
		t.Fatalf("default tool count = %d, want %d", len(tools), len(readOnlyTools)+5)
	}
	if !reflect.DeepEqual(tools[:len(readOnlyTools)], readOnlyTools) {
		t.Fatal("existing read tool descriptors changed with default kumonosu_store")
	}
	if !reflect.DeepEqual(writeServer.Resources(), readOnly.Resources()) {
		t.Fatal("MCP resources changed with default kumonosu_store")
	}
	if !reflect.DeepEqual(writeServer.ResourceTemplates(), readOnly.ResourceTemplates()) {
		t.Fatal("MCP resource templates changed with default kumonosu_store")
	}

	storeTool := storedMCPTool(t, writeServer, "kumonosu_store")
	if storeTool.Description == "" {
		t.Fatal("kumonosu_store missing description")
	}
	for _, want := range []string{"SQLite", "--read-only", "default", "Markdown files"} {
		if !strings.Contains(storeTool.Description, want) {
			t.Fatalf("kumonosu_store description missing %q: %s", want, storeTool.Description)
		}
	}
	schema := storeTool.InputSchema
	if schema["type"] != "object" || schema["additionalProperties"] != false {
		t.Fatalf("unexpected kumonosu_store schema envelope: %+v", schema)
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("kumonosu_store missing properties: %+v", schema)
	}
	propertyNames := make([]string, 0, len(properties))
	for name := range properties {
		propertyNames = append(propertyNames, name)
	}
	slices.Sort(propertyNames)
	wantProperties := []string{
		"content", "description", "frontmatter", "id", "keywords", "links",
		"scope", "sensitive", "source_type", "source_uri", "status",
		"tags", "title", "type", "workspace_root",
	}
	if !slices.Equal(propertyNames, wantProperties) {
		t.Fatalf("kumonosu_store properties = %v, want %v", propertyNames, wantProperties)
	}
	for _, forbidden := range []string{"path", "source", "db", "bundle"} {
		if _, exists := properties[forbidden]; exists {
			t.Fatalf("kumonosu_store must not accept %s", forbidden)
		}
	}
	required := make([]string, 0)
	for _, value := range schema["required"].([]any) {
		required = append(required, value.(string))
	}
	slices.Sort(required)
	if !slices.Equal(required, []string{"content", "keywords", "type"}) {
		t.Fatalf("kumonosu_store required = %v", required)
	}
	if properties["content"].(map[string]any)["type"] != "string" ||
		properties["type"].(map[string]any)["type"] != "string" ||
		properties["id"].(map[string]any)["type"] != "string" ||
		properties["title"].(map[string]any)["type"] != "string" ||
		properties["description"].(map[string]any)["type"] != "string" {
		t.Fatalf("unexpected string properties: %+v", properties)
	}
	keywords := properties["keywords"].(map[string]any)
	if keywords["type"] != "array" || keywords["minItems"] != 1 {
		t.Fatalf("unexpected keywords schema: %+v", keywords)
	}
	keywordItems := keywords["items"].(map[string]any)
	if keywordItems["type"] != "string" || keywordItems["minLength"] != 1 {
		t.Fatalf("unexpected keywords items schema: %+v", keywordItems)
	}
	tags := properties["tags"].(map[string]any)
	if tags["type"] != "array" || tags["items"].(map[string]any)["type"] != "string" {
		t.Fatalf("unexpected tags schema: %+v", tags)
	}
	status := properties["status"].(map[string]any)
	if status["type"] != "string" || !reflect.DeepEqual(status["enum"], []any{"draft", "stable", "deprecated"}) {
		t.Fatalf("unexpected status schema: %+v", status)
	}
	frontmatter := properties["frontmatter"].(map[string]any)
	if frontmatter["type"] != "object" || frontmatter["additionalProperties"] != true {
		t.Fatalf("unexpected frontmatter schema: %+v", frontmatter)
	}

	if _, err := mcp.New(storedMCPExecutor(), mcp.Options{Bundle: root}); err == nil {
		t.Fatal("missing db: expected startup error")
	}
	for _, testCase := range []struct {
		name    string
		options mcp.Options
	}{
		{"workspace", mcp.Options{Bundle: root, DB: db, Workspace: true}},
		{"workspace deprecated allow-write", mcp.Options{Bundle: root, DB: db, Workspace: true, AllowWrite: true}},
		{
			"source", mcp.Options{
				Bundle: root, DB: db,
				Sources: []contractv1.SourceSpec{{Alias: "other", Path: root}},
			},
		},
		{
			"source deprecated allow-write", mcp.Options{
				Bundle: root, DB: db, AllowWrite: true,
				Sources: []contractv1.SourceSpec{{Alias: "other", Path: root}},
			},
		},
		{"read-only", mcp.Options{Bundle: root, DB: db, ReadOnly: true}},
		{"read-only deprecated allow-write", mcp.Options{Bundle: root, DB: db, ReadOnly: true, AllowWrite: true}},
	} {
		server, err := mcp.New(storedMCPExecutor(), testCase.options)
		if err != nil {
			t.Fatalf("%s: unexpected startup error: %v", testCase.name, err)
		}
		for _, tool := range server.Tools() {
			if tool.Name == "kumonosu_store" {
				t.Fatalf("%s: must not advertise kumonosu_store", testCase.name)
			}
		}
	}
	deprecated, err := mcp.New(storedMCPExecutor(), mcp.Options{Bundle: root, DB: db, AllowWrite: true})
	if err != nil {
		t.Fatalf("deprecated allow-write: %v", err)
	}
	if !reflect.DeepEqual(deprecated.Tools(), tools) {
		t.Fatal("deprecated allow-write changed default tool descriptors")
	}
	independent, err := mcp.New(storedMCPExecutor(), mcp.Options{
		Bundle: root, DB: db, AllowWrite: true, AllowSensitive: true,
	})
	if err != nil {
		t.Fatalf("allow-sensitive must be independent of allow-write: %v", err)
	}
	if !reflect.DeepEqual(independent.Resources(), readOnly.Resources()) {
		t.Fatal("allow-sensitive changed resources")
	}
}

func TestMCPStoreCreatesUpdatesAndReads(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing", "notes")
	db := filepath.Join(t.TempDir(), "index.db")
	server := storedMCPServer(t, root, db, false)
	ctx := context.Background()

	createArgs := map[string]any{
		"type":        "note",
		"keywords":    []any{"alpha", "beta"},
		"content":     "# Alpha\n\nStored body",
		"title":       "Alpha note",
		"description": "Stored description",
		"tags":        []any{"topic"},
		"status":      "draft",
		"frontmatter": map[string]any{
			"owner":  "team",
			"count":  float64(3),
			"nested": map[string]any{"enabled": true},
		},
	}
	value, err := server.Call(ctx, "kumonosu_store", createArgs)
	if err != nil {
		t.Fatalf("kumonosu_store create: %v", err)
	}
	created, ok := value.(contractv1.StoreResult)
	if !ok {
		t.Fatalf("unexpected store result type: %T", value)
	}
	if !created.Created || created.Updated || created.Origin != "inline" ||
		created.ID == "" || created.Path != created.ID+".md" ||
		created.Bundle != root || created.DB != db || created.ContentHash == "" {
		t.Fatalf("unexpected create result: %+v", created)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("store created bundle root: %v", err)
	}

	show := storedMCPShow(t, server, created.ID)
	if show.Origin != "inline" || show.Type != "note" ||
		show.Title == nil || *show.Title != "Alpha note" ||
		show.Description == nil || *show.Description != "Stored description" ||
		show.Status == nil || *show.Status != contractv1.StatusDraft ||
		!reflect.DeepEqual(show.Keywords, []string{"alpha", "beta"}) ||
		!reflect.DeepEqual(show.Tags, []string{"topic"}) ||
		show.Frontmatter["owner"] != "team" ||
		show.Frontmatter["count"] != float64(3) ||
		!reflect.DeepEqual(show.Frontmatter["nested"], map[string]any{"enabled": true}) ||
		show.Body != "# Alpha\n\nStored body" {
		t.Fatalf("unexpected created show: %+v", show)
	}
	searchValue, err := server.Call(ctx, "kumonosu_search", map[string]any{
		"query": "alpha", "mode": "keyword",
	})
	if err != nil {
		t.Fatalf("kumonosu_search: %v", err)
	}
	search := searchValue.(contractv1.SearchResponse)
	found := false
	for _, hit := range search.Keyword {
		if hit.ID == created.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("stored document not searchable: %+v", search.Keyword)
	}

	updateArgs := map[string]any{
		"id":          created.ID,
		"type":        "note",
		"keywords":    []any{"gamma"},
		"content":     "Updated body",
		"title":       "Changed title",
		"status":      "stable",
		"frontmatter": map[string]any{"owner": "ops"},
	}
	value, err = server.Call(ctx, "kumonosu_store", updateArgs)
	if err != nil {
		t.Fatalf("kumonosu_store update: %v", err)
	}
	updated := value.(contractv1.StoreResult)
	if updated.ID != created.ID || updated.Created || !updated.Updated || updated.Origin != "inline" {
		t.Fatalf("unexpected update result: %+v", updated)
	}
	show = storedMCPShow(t, server, created.ID)
	if show.Body != "Updated body" ||
		show.Title == nil || *show.Title != "Changed title" ||
		show.Description != nil ||
		!reflect.DeepEqual(show.Keywords, []string{"gamma"}) ||
		show.Frontmatter["owner"] != "ops" ||
		show.Status == nil || *show.Status != contractv1.StatusStable {
		t.Fatalf("unexpected updated show: %+v", show)
	}
	oldSearchValue, err := server.Call(ctx, "kumonosu_search", map[string]any{
		"query": "beta", "mode": "keyword",
	})
	if err != nil {
		t.Fatalf("kumonosu_search old keyword: %v", err)
	}
	for _, hit := range oldSearchValue.(contractv1.SearchResponse).Keyword {
		if hit.ID == created.ID {
			t.Fatalf("old keyword still matches updated document: %+v", hit)
		}
	}
	if count := storedMCPListCount(t, server); count != 1 {
		t.Fatalf("document count = %d, want 1", count)
	}

	// Unknown properties and invalid inputs are rejected without writing.
	countBefore := storedMCPListCount(t, server)
	validArgs := func(overrides map[string]any) map[string]any {
		args := map[string]any{
			"type":     "note",
			"keywords": []any{"valid"},
			"content":  "Valid body",
		}
		for key, value := range overrides {
			if value == nil {
				delete(args, key)
			} else {
				args[key] = value
			}
		}
		return args
	}
	invalidCases := []struct {
		name string
		args map[string]any
	}{
		{"source", validArgs(map[string]any{"source": "other"})},
		{"path", validArgs(map[string]any{"path": "x.md"})},
		{"db", validArgs(map[string]any{"db": db})},
		{"unknown property", validArgs(map[string]any{"extra": true})},
		{"missing content", validArgs(map[string]any{"content": nil})},
		{"missing type", validArgs(map[string]any{"type": nil})},
		{"missing keywords", validArgs(map[string]any{"keywords": nil})},
		{"empty keywords", validArgs(map[string]any{"keywords": []any{}})},
		{"empty keyword item", validArgs(map[string]any{"keywords": []any{""}})},
		{"wrong content type", validArgs(map[string]any{"content": float64(1)})},
		{"wrong keyword type", validArgs(map[string]any{"keywords": "alpha"})},
		{"wrong tags type", validArgs(map[string]any{"tags": "topic"})},
		{"wrong title type", validArgs(map[string]any{"title": float64(1)})},
		{"invalid status", validArgs(map[string]any{"status": "bogus"})},
		{"empty status", validArgs(map[string]any{"status": ""})},
		{"empty id", validArgs(map[string]any{"id": ""})},
		{"invalid id", validArgs(map[string]any{"id": "../escape"})},
		{"frontmatter array", validArgs(map[string]any{"frontmatter": []any{"x"}})},
		{"reserved frontmatter", validArgs(map[string]any{"frontmatter": map[string]any{"origin": "file"}})},
	}
	for _, testCase := range invalidCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := server.Call(ctx, "kumonosu_store", testCase.args)
			if err == nil {
				t.Fatal("expected INVALID_REQUEST")
			}
			failure := storedMCPError(t, err)
			if failure.Code != contractv1.ErrInvalidRequest {
				t.Fatalf("code = %s, want INVALID_REQUEST (%s)", failure.Code, failure.Message)
			}
		})
	}
	if count := storedMCPListCount(t, server); count != countBefore {
		t.Fatalf("invalid calls changed document count: %d -> %d", countBefore, count)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("store calls wrote bundle root: %v", err)
	}

	// A source-backed document id cannot be overwritten through MCP.
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(root, "taken.md")
	sourceContent := "---\ntype: Concept\ntitle: Taken\nkeywords:\n  - taken\n---\n\n# Taken\n"
	if err := os.WriteFile(sourcePath, []byte(sourceContent), 0o644); err != nil {
		t.Fatal(err)
	}
	envelope := storedMCPExecutor().Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpIngest, Path: root, DB: db, Strict: true,
	})
	if success, ok := envelope.(contractv1.SuccessEnvelope); !ok {
		t.Fatalf("ingest failed: %+v", envelope)
	} else if _, ok := success.Result.(contractv1.IngestReport); !ok {
		t.Fatalf("unexpected ingest result: %T", success.Result)
	}
	_, err = server.Call(ctx, "kumonosu_store", map[string]any{
		"id": "taken", "type": "note", "keywords": []any{"new"}, "content": "replacement",
	})
	if err == nil {
		t.Fatal("expected DOCUMENT_ID_CONFLICT")
	}
	conflict := storedMCPError(t, err)
	if conflict.Code != contractv1.ErrDocumentIDConflict {
		t.Fatalf("conflict code = %s, want DOCUMENT_ID_CONFLICT", conflict.Code)
	}
	if data, err := os.ReadFile(sourcePath); err != nil || string(data) != sourceContent {
		t.Fatalf("source file changed: %q %v", data, err)
	}
	if show := storedMCPShow(t, server, "taken"); show.Body != "\n# Taken\n" || show.Origin != "" {
		t.Fatalf("source document changed: %+v", show)
	}
}

func TestMCPStoreResultMatchesCLIRequestShape(t *testing.T) {
	rootA := filepath.Join(t.TempDir(), "missing", "notes")
	dbA := filepath.Join(t.TempDir(), "index.db")
	server := storedMCPServer(t, rootA, dbA, false)
	value, err := server.Call(context.Background(), "kumonosu_store", map[string]any{
		"type":        "note",
		"keywords":    []any{"alpha", "beta"},
		"content":     "# Alpha",
		"title":       "Alpha note",
		"description": "Stored description",
		"tags":        []any{"topic"},
		"status":      "draft",
		"frontmatter": map[string]any{"owner": "team"},
	})
	if err != nil {
		t.Fatalf("kumonosu_store: %v", err)
	}
	mcpResult := value.(contractv1.StoreResult)

	rootB := filepath.Join(t.TempDir(), "missing", "notes")
	dbB := filepath.Join(t.TempDir(), "index.db")
	content := "# Alpha"
	title := "Alpha note"
	description := "Stored description"
	direct := storedMCPExecutor().Execute(context.Background(), contractv1.OperationRequest{
		Op:          contractv1.OpStore,
		Path:        rootB,
		DB:          dbB,
		Type:        "note",
		Keywords:    []string{"alpha", "beta"},
		Content:     &content,
		Title:       &title,
		Description: &description,
		Tags:        []string{"topic"},
		Status:      "draft",
		Frontmatter: json.RawMessage(`{"owner":"team"}`),
	})
	envelope, ok := direct.(contractv1.SuccessEnvelope)
	if !ok {
		t.Fatalf("direct store failed: %+v", direct)
	}
	directResult := envelope.Result.(contractv1.StoreResult)
	if mcpResult.ID != directResult.ID ||
		mcpResult.Path != directResult.Path ||
		mcpResult.Origin != directResult.Origin ||
		mcpResult.Created != directResult.Created ||
		mcpResult.Updated != directResult.Updated ||
		mcpResult.ContentHash != directResult.ContentHash {
		t.Fatalf("MCP result differs from operation result:\nmcp=%+v\ndirect=%+v", mcpResult, directResult)
	}
}

func TestMCPStoreUnavailableReadOnly(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing", "notes")
	db := filepath.Join(t.TempDir(), "index.db")
	server := storedMCPServer(t, root, db, true)
	validArgs := map[string]any{
		"type": "note", "keywords": []any{"alpha"}, "content": "Body",
	}
	_, err := server.Call(context.Background(), "kumonosu_store", validArgs)
	if err == nil {
		t.Fatal("read-only server must reject kumonosu_store")
	}
	failure := storedMCPError(t, err)
	if failure.Code != contractv1.ErrInvalidRequest {
		t.Fatalf("code = %s, want INVALID_REQUEST", failure.Code)
	}
	unknown := storedMCPError(t, func() error {
		_, err := server.Call(context.Background(), "kumonosu_unknown", map[string]any{})
		return err
	}())
	if failure.Message != "unknown tool: kumonosu_store" || unknown.Message != "unknown tool: kumonosu_unknown" {
		t.Fatalf("store error = %q, unknown tool = %q", failure.Message, unknown.Message)
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("rejected call created database: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("rejected call created bundle root: %v", err)
	}
}

func TestMCPReadOnlyServerReadsExistingDocuments(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing", "notes")
	db := filepath.Join(t.TempDir(), "index.db")
	writeServer := storedMCPServer(t, root, db, false)
	if _, err := writeServer.Call(context.Background(), "kumonosu_store", map[string]any{
		"id": "existing", "type": "note", "keywords": []any{"alpha"}, "content": "Existing body",
	}); err != nil {
		t.Fatalf("default kumonosu_store: %v", err)
	}
	readOnly := storedMCPServer(t, root, db, true)
	for _, tool := range readOnly.Tools() {
		if tool.Name == "kumonosu_store" {
			t.Fatal("read-only server must not advertise kumonosu_store")
		}
	}
	if _, err := readOnly.Call(context.Background(), "kumonosu_store", map[string]any{
		"id": "blocked", "type": "note", "keywords": []any{"alpha"}, "content": "Blocked",
	}); err == nil {
		t.Fatal("read-only server must reject kumonosu_store")
	} else if failure := storedMCPError(t, err); failure.Code != contractv1.ErrInvalidRequest ||
		failure.Message != "unknown tool: kumonosu_store" {
		t.Fatalf("unexpected read-only error: %+v", failure)
	}
	if show := storedMCPShow(t, readOnly, "existing"); show.Body != "Existing body" {
		t.Fatalf("read-only show = %+v", show)
	}
	if count := storedMCPListCount(t, readOnly); count != 1 {
		t.Fatalf("read-only list count = %d, want 1", count)
	}
}

func TestMCPStoreStdioTransport(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing", "notes")
	db := filepath.Join(t.TempDir(), "index.db")

	readOnly := storedMCPServer(t, root, db, true)
	readOnlyTransport := &mcp.Transport{Server: readOnly, Version: "test"}
	responses := stdioResponses(t, readOnlyTransport,
		initializeRequest(""),
		requestLine(2, "tools/list", map[string]any{}),
		requestLine(3, "tools/call", map[string]any{
			"name": "kumonosu_store",
			"arguments": map[string]any{
				"type": "note", "keywords": []any{"alpha"}, "content": "Body",
			},
		}),
	)
	if len(responses) != 3 {
		t.Fatalf("expected 3 responses, got %+v", responses)
	}
	readOnlyTools := responses[1]["result"].(map[string]any)["tools"].([]any)
	for _, raw := range readOnlyTools {
		if raw.(map[string]any)["name"] == "kumonosu_store" {
			t.Fatal("read-only transport advertised kumonosu_store")
		}
	}
	readOnlyCall := responses[2]["result"].(map[string]any)
	if readOnlyCall["isError"] != true {
		t.Fatalf("read-only kumonosu_store must fail: %+v", readOnlyCall)
	}
	structured := readOnlyCall["structuredContent"].(map[string]any)
	if structured["code"] != string(contractv1.ErrInvalidRequest) ||
		!strings.Contains(structured["message"].(string), "unknown tool: kumonosu_store") {
		t.Fatalf("unexpected read-only store error: %+v", structured)
	}

	writeServer := storedMCPServer(t, root, db, false)
	writeTransport := &mcp.Transport{Server: writeServer, Version: "test"}
	responses = stdioResponses(t, writeTransport,
		initializeRequest(""),
		requestLine(2, "tools/list", map[string]any{}),
		requestLine(3, "tools/call", map[string]any{
			"name": "kumonosu_store",
			"arguments": map[string]any{
				"id":       "transport-note",
				"type":     "note",
				"keywords": []any{"alpha", "beta"},
				"content":  "Transport body",
			},
		}),
		requestLine(4, "tools/call", map[string]any{
			"name": "kumonosu_show",
			"arguments": map[string]any{
				"id": "transport-note",
			},
		}),
		requestLine(5, "tools/call", map[string]any{
			"name": "kumonosu_store",
			"arguments": map[string]any{
				"type": "note", "keywords": []any{"alpha"}, "content": "Body",
				"source": "other",
			},
		}),
	)
	if len(responses) != 5 {
		t.Fatalf("expected 5 responses, got %+v", responses)
	}
	writeTools := responses[1]["result"].(map[string]any)["tools"].([]any)
	found := false
	for _, raw := range writeTools {
		if raw.(map[string]any)["name"] == "kumonosu_store" {
			found = true
		}
	}
	if !found {
		t.Fatalf("write transport tools/list missing kumonosu_store: %+v", writeTools)
	}
	createResult := responses[2]["result"].(map[string]any)
	if createResult["isError"] != false {
		t.Fatalf("write transport kumonosu_store failed: %+v", createResult)
	}
	stored := createResult["structuredContent"].(map[string]any)
	id, _ := stored["id"].(string)
	if id == "" || stored["created"] != true || stored["origin"] != "inline" {
		t.Fatalf("unexpected transport store result: %+v", stored)
	}
	showResult := responses[3]["result"].(map[string]any)
	if showResult["isError"] != false {
		t.Fatalf("transport kumonosu_show failed: %+v", showResult)
	}
	shown := showResult["structuredContent"].(map[string]any)
	if shown["id"] != id || shown["body"] != "Transport body" || shown["origin"] != "inline" {
		t.Fatalf("unexpected transport show result: %+v", shown)
	}
	rejected := responses[4]["result"].(map[string]any)
	if rejected["isError"] != true ||
		rejected["structuredContent"].(map[string]any)["code"] != string(contractv1.ErrInvalidRequest) {
		t.Fatalf("source argument must be rejected over transport: %+v", rejected)
	}
	if _, err := os.Stat(filepath.Join(root, id+".md")); !os.IsNotExist(err) {
		t.Fatalf("MCP store wrote a source file: %v", err)
	}
}
