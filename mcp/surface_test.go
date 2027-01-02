package mcp_test

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/mcp"
)

func advertisedTool(t *testing.T, server *mcp.Server, name string) mcp.ToolDescriptor {
	t.Helper()
	for _, tool := range server.Tools() {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %s is not advertised", name)
	return mcp.ToolDescriptor{}
}

func TestMCPGraphToolSchema(t *testing.T) {
	server, _, _ := newServer(t, fixture())
	tool := advertisedTool(t, server, "kumonosu_graph")
	for _, want := range []string{"neighbors", "path", "backlinks", "Use when", "Do not use", "Returns"} {
		if !strings.Contains(tool.Description, want) {
			t.Fatalf("kumonosu_graph description missing %q: %s", want, tool.Description)
		}
	}
	schema := tool.InputSchema
	if schema["type"] != "object" || schema["additionalProperties"] != false {
		t.Fatalf("unexpected kumonosu_graph schema envelope: %+v", schema)
	}
	required, ok := schema["required"].([]any)
	if !ok || len(required) != 0 {
		t.Fatalf("kumonosu_graph required = %+v, want none universally required", schema["required"])
	}
	properties := schema["properties"].(map[string]any)
	for _, field := range []string{"operation", "id", "from", "to", "depth", "direction", "relations", "source"} {
		if _, ok := properties[field]; !ok {
			t.Fatalf("kumonosu_graph missing property %s: %+v", field, properties)
		}
	}
	operation := properties["operation"].(map[string]any)
	if operation["type"] != "string" || operation["default"] != "neighbors" ||
		!reflect.DeepEqual(operation["enum"], []any{"neighbors", "path", "backlinks"}) {
		t.Fatalf("unexpected operation schema: %+v", operation)
	}
	depth := properties["depth"].(map[string]any)
	if depth["type"] != "integer" || depth["minimum"] != 0 || depth["maximum"] != 5 {
		t.Fatalf("unexpected depth schema: %+v", depth)
	}
	direction := properties["direction"].(map[string]any)
	if direction["type"] != "string" || !reflect.DeepEqual(direction["enum"], []any{"out", "in", "both"}) {
		t.Fatalf("unexpected direction schema: %+v", direction)
	}
}

func TestMCPLegacyToolsRemovedFromDiscoveryButCallable(t *testing.T) {
	server, _, _ := newServer(t, fixture())
	legacy := []string{"kumonosu_sources", "kumonosu_contract", "kumonosu_relate", "kumonosu_path", "kumonosu_backlinks"}
	for _, tool := range server.Tools() {
		if slices.Contains(legacy, tool.Name) {
			t.Fatalf("legacy tool %s is still advertised", tool.Name)
		}
	}
	ctx := context.Background()

	graphNeighbors, err := server.Call(ctx, "kumonosu_graph", map[string]any{"id": "concepts/okf-bundle"})
	if err != nil {
		t.Fatalf("kumonosu_graph neighbors: %v", err)
	}
	legacyRelate, err := server.Call(ctx, "kumonosu_relate", map[string]any{"id": "concepts/okf-bundle"})
	if err != nil {
		t.Fatalf("kumonosu_relate: %v", err)
	}
	if !reflect.DeepEqual(graphNeighbors, legacyRelate) {
		t.Fatalf("neighbors mismatch: graph=%+v legacy=%+v", graphNeighbors, legacyRelate)
	}

	graphPathArgs := map[string]any{"operation": "path", "from": "concepts/okf-bundle", "to": "tables/users"}
	graphPath, err := server.Call(ctx, "kumonosu_graph", graphPathArgs)
	if err != nil {
		t.Fatalf("kumonosu_graph path: %v", err)
	}
	legacyPath, err := server.Call(ctx, "kumonosu_path", map[string]any{"from": "concepts/okf-bundle", "to": "tables/users"})
	if err != nil {
		t.Fatalf("kumonosu_path: %v", err)
	}
	if !reflect.DeepEqual(graphPath, legacyPath) {
		t.Fatalf("path mismatch: graph=%+v legacy=%+v", graphPath, legacyPath)
	}

	graphBacklinks, err := server.Call(ctx, "kumonosu_graph", map[string]any{
		"operation": "backlinks", "id": "concepts/search-index",
	})
	if err != nil {
		t.Fatalf("kumonosu_graph backlinks: %v", err)
	}
	legacyBacklinks, err := server.Call(ctx, "kumonosu_backlinks", map[string]any{"id": "concepts/search-index"})
	if err != nil {
		t.Fatalf("kumonosu_backlinks: %v", err)
	}
	if !reflect.DeepEqual(graphBacklinks, legacyBacklinks) {
		t.Fatalf("backlinks mismatch: graph=%+v legacy=%+v", graphBacklinks, legacyBacklinks)
	}

	legacySources, err := server.Call(ctx, "kumonosu_sources", map[string]any{})
	if err != nil {
		t.Fatalf("kumonosu_sources: %v", err)
	}
	legacySourcesObj, ok := legacySources.(map[string]any)
	if !ok {
		t.Fatalf("kumonosu_sources returned %T, want map[string]any", legacySources)
	}
	sourcesContent, err := server.ReadResource(ctx, "kumonosu://workspace/sources")
	if err != nil {
		t.Fatalf("workspace sources resource: %v", err)
	}
	var resourceSources []map[string]any
	if err := json.Unmarshal([]byte(sourcesContent.Text), &resourceSources); err != nil {
		t.Fatalf("decode sources resource: %v", err)
	}
	if !sameJSON(t, legacySourcesObj["sources"], resourceSources) {
		t.Fatalf("sources mismatch: tool=%+v resource=%+v", legacySources, resourceSources)
	}
}

func sameJSON(t *testing.T, left, right any) bool {
	t.Helper()
	leftJSON, err := json.Marshal(left)
	if err != nil {
		t.Fatalf("marshal left: %v", err)
	}
	rightJSON, err := json.Marshal(right)
	if err != nil {
		t.Fatalf("marshal right: %v", err)
	}
	return string(leftJSON) == string(rightJSON)
}

func TestMCPGraphToolValidation(t *testing.T) {
	server, _, _ := newServer(t, fixture())
	ctx := context.Background()
	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"unknown operation", map[string]any{"operation": "mystery", "id": "concepts/okf-bundle"}, "unknown kumonosu_graph operation: mystery"},
		{"non-string operation", map[string]any{"operation": 1, "id": "concepts/okf-bundle"}, "operation must be a string"},
		{"neighbors missing id", map[string]any{"operation": "neighbors"}, "id is required"},
		{"neighbors with from", map[string]any{"operation": "neighbors", "id": "concepts/okf-bundle", "from": "x"}, "from"},
		{"neighbors with to", map[string]any{"id": "concepts/okf-bundle", "to": "x"}, "to"},
		{"path missing from", map[string]any{"operation": "path", "to": "tables/users"}, "from is required"},
		{"path missing to", map[string]any{"operation": "path", "from": "concepts/okf-bundle"}, "to is required"},
		{"path with depth", map[string]any{
			"operation": "path", "from": "concepts/okf-bundle", "to": "tables/users", "depth": float64(1),
		}, "not valid for kumonosu_graph operation path"},
		{"path with direction", map[string]any{
			"operation": "path", "from": "concepts/okf-bundle", "to": "tables/users", "direction": "out",
		}, "not valid for kumonosu_graph operation path"},
		{"path with id", map[string]any{
			"operation": "path", "id": "concepts/okf-bundle", "from": "concepts/okf-bundle", "to": "tables/users",
		}, "not valid for kumonosu_graph operation path"},
		{"backlinks missing id", map[string]any{"operation": "backlinks"}, "id is required"},
		{"backlinks with from", map[string]any{
			"operation": "backlinks", "id": "concepts/search-index", "from": "x",
		}, "not valid for kumonosu_graph operation backlinks"},
		{"backlinks with depth", map[string]any{
			"operation": "backlinks", "id": "concepts/search-index", "depth": float64(1),
		}, "not valid for kumonosu_graph operation backlinks"},
		{"backlinks with relations", map[string]any{
			"operation": "backlinks", "id": "concepts/search-index", "relations": []any{"link"},
		}, "not valid for kumonosu_graph operation backlinks"},
		{"invalid depth", map[string]any{
			"operation": "neighbors", "id": "concepts/okf-bundle", "depth": float64(6),
		}, "depth must be between 0 and 5"},
		{"negative depth", map[string]any{
			"operation": "neighbors", "id": "concepts/okf-bundle", "depth": float64(-1),
		}, "depth must be between 0 and 5"},
		{"wrong depth type", map[string]any{
			"operation": "neighbors", "id": "concepts/okf-bundle", "depth": "two",
		}, "depth must be an integer"},
		{"invalid direction", map[string]any{
			"operation": "neighbors", "id": "concepts/okf-bundle", "direction": "sideways",
		}, "direction must be out, in or both"},
		{"wrong direction type", map[string]any{
			"operation": "neighbors", "id": "concepts/okf-bundle", "direction": 1,
		}, "direction must be a string"},
		{"invalid relations", map[string]any{
			"operation": "neighbors", "id": "concepts/okf-bundle", "relations": []any{"BadRelation"},
		}, "unknown relation kind"},
		{"wrong relations type", map[string]any{
			"operation": "neighbors", "id": "concepts/okf-bundle", "relations": "link",
		}, "relations must be an array of strings"},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			_, err := server.Call(ctx, "kumonosu_graph", test.args)
			if err == nil {
				t.Fatal("expected INVALID_REQUEST")
			}
			failure := toolError(t, err)
			if failure.Code != contractv1.ErrInvalidRequest {
				t.Fatalf("code = %s, want INVALID_REQUEST (%s)", failure.Code, failure.Message)
			}
			if !strings.Contains(failure.Message, test.want) {
				t.Fatalf("message = %q, want substring %q", failure.Message, test.want)
			}
		})
	}
}

func TestMCPGraphToolSourceScoping(t *testing.T) {
	ctx := context.Background()
	workspace := workspaceServer(t)

	neighborsValue, err := workspace.Call(ctx, "kumonosu_graph", map[string]any{
		"operation": "neighbors", "id": "docs:concepts/okf-bundle", "source": "docs",
	})
	if err != nil {
		t.Fatalf("workspace graph neighbors: %v", err)
	}
	neighbors, ok := neighborsValue.(contractv1.RelateResult)
	if !ok || neighbors.Source != "docs" || neighbors.Root != "concepts/okf-bundle" {
		t.Fatalf("unexpected scoped neighbors: %T %+v", neighborsValue, neighborsValue)
	}

	pathValue, err := workspace.Call(ctx, "kumonosu_graph", map[string]any{
		"operation": "path", "from": "concepts/okf-bundle", "to": "tables/users", "source": "docs",
	})
	if err != nil {
		t.Fatalf("workspace graph path: %v", err)
	}
	path, ok := pathValue.(*contractv1.PathResult)
	if !ok || path.Source != "docs" || len(path.Path) == 0 {
		t.Fatalf("unexpected scoped path: %T %+v", pathValue, pathValue)
	}

	backlinksValue, err := workspace.Call(ctx, "kumonosu_graph", map[string]any{
		"operation": "backlinks", "id": "docs:concepts/search-index", "source": "docs",
	})
	if err != nil {
		t.Fatalf("workspace graph backlinks: %v", err)
	}
	legacyBacklinks, err := workspace.Call(ctx, "kumonosu_backlinks", map[string]any{
		"id": "concepts/search-index", "source": "docs",
	})
	if err != nil {
		t.Fatalf("workspace legacy backlinks: %v", err)
	}
	if !reflect.DeepEqual(backlinksValue, legacyBacklinks) {
		t.Fatalf("scoped backlinks mismatch: graph=%+v legacy=%+v", backlinksValue, legacyBacklinks)
	}

	for _, test := range []struct {
		source string
		want   string
	}{
		{"notes", "source is not active: notes"},
		{"missing", "unknown source: missing"},
	} {
		_, err := workspace.Call(ctx, "kumonosu_graph", map[string]any{
			"operation": "neighbors", "id": "concepts/okf-bundle", "source": test.source,
		})
		if err == nil {
			t.Fatalf("source %s must be rejected", test.source)
		}
		failure := toolError(t, err)
		if failure.Code != contractv1.ErrInvalidRequest || failure.Message != test.want {
			t.Fatalf("source %s error = %+v, want %q", test.source, failure, test.want)
		}
	}

	rootA, _, sources := multiFixture(t)
	multi := multiServer(t, rootA, sources)
	multiNeighbors, err := multi.Call(ctx, "kumonosu_graph", map[string]any{
		"operation": "neighbors", "id": "common", "source": "b",
	})
	if err != nil {
		t.Fatalf("multi-source graph neighbors: %v", err)
	}
	scoped, ok := multiNeighbors.(contractv1.RelateResult)
	if !ok || scoped.Source != "b" || scoped.Root != "common" {
		t.Fatalf("unexpected multi-source scoped neighbors: %T %+v", multiNeighbors, multiNeighbors)
	}
	if _, err := multi.Call(ctx, "kumonosu_graph", map[string]any{
		"operation": "neighbors", "id": "common",
	}); err == nil {
		t.Fatal("ambiguous multi-source graph call must fail")
	} else if failure := toolError(t, err); failure.Code != contractv1.ErrInvalidRequest {
		t.Fatalf("ambiguous graph error = %+v", failure)
	}
}

func TestMCPContractResource(t *testing.T) {
	ctx := context.Background()
	bundleServer, executor, _ := newServer(t, fixture())
	workspace := workspaceServer(t)

	servers := map[string]*mcp.Server{"bundle": bundleServer, "workspace": workspace}
	for name, server := range servers {
		t.Run(name, func(t *testing.T) {
			found := false
			for _, resource := range server.Resources() {
				if resource.URI == "kumonosu://contract" {
					found = true
					if resource.MimeType != "application/json" {
						t.Fatalf("contract resource mime = %q", resource.MimeType)
					}
				}
			}
			if !found {
				t.Fatal("kumonosu://contract resource not listed")
			}
			content, err := server.ReadResource(ctx, "kumonosu://contract")
			if err != nil {
				t.Fatalf("read kumonosu://contract: %v", err)
			}
			if content.MimeType != "application/json" {
				t.Fatalf("content mime = %q", content.MimeType)
			}
			var fromResource contractv1.ContractInfo
			if err := json.Unmarshal([]byte(content.Text), &fromResource); err != nil {
				t.Fatalf("decode contract resource: %v", err)
			}
			toolValue, err := server.Call(ctx, "kumonosu_contract", map[string]any{})
			if err != nil {
				t.Fatalf("legacy kumonosu_contract: %v", err)
			}
			fromTool, ok := toolValue.(contractv1.ContractInfo)
			if !ok {
				t.Fatalf("unexpected contract tool payload: %T", toolValue)
			}
			if !reflect.DeepEqual(fromResource, fromTool) {
				t.Fatalf("contract resource mismatch:\nresource=%+v\ntool=%+v", fromResource, fromTool)
			}
			if len(fromResource.Operations) == 0 || len(fromResource.Errors) == 0 {
				t.Fatalf("incomplete contract payload: %+v", fromResource)
			}
		})
	}

	direct := directResult(t, executor, contractv1.OperationRequest{Op: contractv1.OpContract})
	content, err := bundleServer.ReadResource(ctx, "kumonosu://contract")
	if err != nil {
		t.Fatal(err)
	}
	var fromResource contractv1.ContractInfo
	if err := json.Unmarshal([]byte(content.Text), &fromResource); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromResource, direct) {
		t.Fatalf("contract resource differs from OpContract:\nresource=%+v\ndirect=%+v", fromResource, direct)
	}
}

func TestMCPWorkspaceSourcesResourceModes(t *testing.T) {
	ctx := context.Background()

	bundleServer, _, _ := newServer(t, fixture())
	found := false
	for _, resource := range bundleServer.Resources() {
		if resource.URI == "kumonosu://workspace/sources" {
			found = true
		}
	}
	if !found {
		t.Fatal("single-bundle server must list kumonosu://workspace/sources")
	}
	content, err := bundleServer.ReadResource(ctx, "kumonosu://workspace/sources")
	if err != nil {
		t.Fatalf("single-bundle sources resource: %v", err)
	}
	var bundleSources []map[string]any
	if err := json.Unmarshal([]byte(content.Text), &bundleSources); err != nil {
		t.Fatalf("decode single-bundle sources: %v", err)
	}
	if len(bundleSources) != 0 {
		t.Fatalf("single-bundle sources = %+v, want []", bundleSources)
	}

	rootA, _, sources := multiFixture(t)
	multi := multiServer(t, rootA, sources)
	found = false
	for _, resource := range multi.Resources() {
		if resource.URI == "kumonosu://workspace/sources" {
			found = true
		}
	}
	if !found {
		t.Fatal("multi-source server must list kumonosu://workspace/sources")
	}
	content, err = multi.ReadResource(ctx, "kumonosu://workspace/sources")
	if err != nil {
		t.Fatalf("multi-source sources resource: %v", err)
	}
	var multiSources []map[string]any
	if err := json.Unmarshal([]byte(content.Text), &multiSources); err != nil {
		t.Fatalf("decode multi-source sources: %v", err)
	}
	if len(multiSources) != 2 || multiSources[0]["alias"] != "team-a" || multiSources[1]["alias"] != "b" {
		t.Fatalf("multi-source sources = %+v", multiSources)
	}
	if multiSources[0]["status"] != "active" || multiSources[0]["concepts"] == nil {
		t.Fatalf("multi-source entry missing status/counts: %+v", multiSources[0])
	}
	legacySources, err := multi.Call(ctx, "kumonosu_sources", map[string]any{})
	if err != nil {
		t.Fatalf("legacy kumonosu_sources: %v", err)
	}
	legacySourcesObj, ok := legacySources.(map[string]any)
	if !ok {
		t.Fatalf("legacy kumonosu_sources returned %T, want map[string]any", legacySources)
	}
	if !sameJSON(t, legacySourcesObj["sources"], multiSources) {
		t.Fatalf("multi-source legacy sources mismatch: tool=%+v resource=%+v", legacySources, multiSources)
	}
}
