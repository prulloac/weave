package mcp

import ()

func toolDescriptors(writeEnabled bool) []ToolDescriptor {
	tools := []ToolDescriptor{
		{
			Name:        "weave_search",
			Description: "Search a bundle by keyword, fuzzy, hybrid or BM25 ranking.",
			InputSchema: objectSchema(
				map[string]any{
					"query": map[string]any{"type": "string"},
					"mode":  map[string]any{"type": "string", "enum": []any{"keyword", "fuzzy", "hybrid", "bm25"}},
					"top_k": map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
				},
				[]any{"query"},
			),
		},
		{
			Name:        "weave_explain",
			Description: "Explain a search result.",
			InputSchema: objectSchema(
				map[string]any{
					"query": map[string]any{"type": "string"},
					"id":    map[string]any{"type": "string"},
					"mode":  map[string]any{"type": "string", "enum": []any{"keyword", "fuzzy", "hybrid", "bm25"}},
					"top_k": map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
				},
				[]any{"query"},
			),
		},
		{
			Name:        "weave_relate",
			Description: "Return a bounded graph neighborhood.",
			InputSchema: objectSchema(
				map[string]any{
					"id":        map[string]any{"type": "string"},
					"depth":     map[string]any{"type": "integer", "minimum": 0, "maximum": 5},
					"direction": map[string]any{"type": "string", "enum": []any{"out", "in", "both"}},
					"relations": relationSchema(),
				},
				[]any{"id"},
			),
		},
		{
			Name:        "weave_audit",
			Description: "Audit bundle conformance and graph quality.",
			InputSchema: objectSchema(
				map[string]any{
					"fail_on":     map[string]any{"type": "string", "enum": []any{"error", "warning", "none"}},
					"verify_keys": map[string]any{"type": "boolean"},
				},
				[]any{},
			),
		},
		{
			Name:        "weave_list",
			Description: "List concepts with optional metadata filters.",
			InputSchema: objectSchema(
				map[string]any{
					"types":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"tags":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"status": map[string]any{"type": "string"},
					"limit":  map[string]any{"type": "integer", "minimum": 1},
				},
				[]any{},
			),
		},
		{
			Name:        "weave_show",
			Description: "Show one concept.",
			InputSchema: objectSchema(
				map[string]any{"id": map[string]any{"type": "string"}},
				[]any{"id"},
			),
		},
		{
			Name:        "weave_backlinks",
			Description: "List incoming references for a concept.",
			InputSchema: objectSchema(
				map[string]any{"id": map[string]any{"type": "string"}},
				[]any{"id"},
			),
		},
		{
			Name:        "weave_path",
			Description: "Find a shortest path between concepts.",
			InputSchema: objectSchema(
				map[string]any{
					"from":      map[string]any{"type": "string"},
					"to":        map[string]any{"type": "string"},
					"relations": relationSchema(),
				},
				[]any{"from", "to"},
			),
		},
		{
			Name:        "weave_sources",
			Description: "List registered workspace sources with their lifecycle status.",
			InputSchema: objectSchema(map[string]any{}, []any{}),
		},
		{
			Name:        "weave_contract",
			Description: "Return the operations contract.",
			InputSchema: objectSchema(map[string]any{}, []any{}),
		},
	}
	for index := range tools {
		if tools[index].Name == "weave_contract" || tools[index].Name == "weave_sources" {
			continue
		}
		properties, ok := tools[index].InputSchema["properties"].(map[string]any)
		if !ok {
			continue
		}
		properties["source"] = map[string]any{"type": "string"}
	}
	if writeEnabled {
		tools = append(tools, ToolDescriptor{
			Name:        "weave_store",
			Description: "Store a Markdown knowledge document inline in the persistent SQLite database. Enabled by default on single-bundle servers; start the server with --read-only to disable. Never writes Markdown files.",
			InputSchema: objectSchema(
				map[string]any{
					"content":     map[string]any{"type": "string"},
					"type":        map[string]any{"type": "string"},
					"keywords":    map[string]any{"type": "array", "items": map[string]any{"type": "string", "minLength": 1}, "minItems": 1},
					"id":          map[string]any{"type": "string"},
					"title":       map[string]any{"type": "string"},
					"description": map[string]any{"type": "string"},
					"tags":        map[string]any{"type": "array", "items": map[string]any{"type": "string", "minLength": 1}},
					"status":      map[string]any{"type": "string", "enum": []any{"draft", "stable", "deprecated"}},
					"frontmatter": map[string]any{"type": "object", "additionalProperties": true},
				},
				[]any{"content", "type", "keywords"},
			),
		})
	}
	return tools
}
func relationSchema() map[string]any {
	return map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "string",
			"enum": []any{
				"link", "related", "imports", "declares", "references", "calls", "inherits", "implements",
				"contains", "depends_on", "parent_of",
			},
		},
	}
}
func objectSchema(properties map[string]any, required []any) map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             required,
		"additionalProperties": false,
	}
}
