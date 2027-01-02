package mcp

func toolDescriptors(writeEnabled bool) []ToolDescriptor {
	tools := []ToolDescriptor{
		{
			Name: "kumonosu_search",
			Description: "Search the persisted snapshot by keyword, fuzzy, hybrid or BM25 ranking. " +
				"Use when you need to find concepts by text; default mode is hybrid and filters include top_k and source. " +
				"Do not use to read a known concept (use kumonosu_show), browse metadata without a query (use kumonosu_list), or inspect ranking internals (use kumonosu_explain). " +
				"Returns ranked search hits with scores and source annotations. " +
				"Example: {\"query\":\"graph\",\"mode\":\"hybrid\",\"top_k\":10}",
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
			Name: "kumonosu_explain",
			Description: "Explain ranking evidence for one search result. " +
				"Use when you need to debug why a search matched; use only to inspect ranking, score components or mode differences. " +
				"Do not use for primary discovery (use kumonosu_search) or reading content (use kumonosu_show). " +
				"Returns ExplainResult with matched tokens, field scores and rank evidence. " +
				"Example: {\"query\":\"graph\",\"mode\":\"hybrid\"}",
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
			Name: "kumonosu_show",
			Description: "Read one concept, including metadata, links, backlinks, privacy state and blob URI. " +
				"Use when you know the concept id and need its body or full metadata. " +
				"Do not use to search by text (use kumonosu_search), browse many concepts (use kumonosu_list), or traverse graph neighborhoods or paths (use kumonosu_graph). " +
				"Returns ShowResult for the concept or blob. " +
				"Example: {\"id\":\"concepts/example\"}",
			InputSchema: objectSchema(
				map[string]any{
					"id":             map[string]any{"type": "string"},
					"reveal":         map[string]any{"type": "boolean"},
					"include_chunks": map[string]any{"type": "boolean"},
					"actor":          map[string]any{"type": "string"},
				},
				[]any{"id"},
			),
		},
		{
			Name: "kumonosu_list",
			Description: "Browse concepts by metadata filters without a text query. " +
				"Use when you need a concept inventory filtered by types, tags or status. " +
				"Do not use to search keywords or text (use kumonosu_search) or read one concept body (use kumonosu_show). " +
				"Returns an object with an items array of matching ListResult metadata entries. " +
				"Example: {\"types\":[\"Concept\"],\"limit\":20}",
			InputSchema: objectSchema(
				map[string]any{
					"types":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"tags":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"status":         map[string]any{"type": "string"},
					"scope":          map[string]any{"type": "string", "enum": []any{"global", "workspace"}},
					"workspace_root": map[string]any{"type": "string"},
					"source_type":    map[string]any{"type": "string"},
					"sensitive":      map[string]any{"type": "boolean"},
					"trash":          map[string]any{"type": "boolean"},
					"session_id":     map[string]any{"type": "string"},
					"q":              map[string]any{"type": "string"},
					"cursor":         map[string]any{"type": "string"},
					"limit":          map[string]any{"type": "integer", "minimum": 1},
				},
				[]any{},
			),
		},
		{
			Name: "kumonosu_graph",
			Description: "Navigate the knowledge graph with operation neighbors (default), path or backlinks. " +
				"Use when you need a bounded neighborhood (neighbors with id, optional depth 0-5, direction out|in|both and relations), " +
				"a shortest route (path with from and to), or incoming references (backlinks with id). " +
				"Do not use to search text (use kumonosu_search) or read concept bodies (use kumonosu_show). " +
				"Returns RelateResult for neighbors, PathResult for path, and BacklinksResult for backlinks. " +
				"Examples: {\"operation\":\"neighbors\",\"id\":\"concepts/example\",\"depth\":2,\"direction\":\"both\"}; " +
				"{\"operation\":\"path\",\"from\":\"concepts/a\",\"to\":\"tables/b\"}; " +
				"{\"operation\":\"backlinks\",\"id\":\"concepts/example\"}",
			InputSchema: graphSchema(),
		},
		{
			Name: "kumonosu_audit",
			Description: "Audit bundle conformance, links, schema and graph quality. " +
				"Use when you need validation findings, broken links or quality summaries for the served bundle or workspace. " +
				"Do not use to search content (use kumonosu_search) or inspect graph relationships (use kumonosu_graph). " +
				"Returns AuditReport with summary counts and findings. " +
				"Example: {\"fail_on\":\"warning\"}",
			InputSchema: objectSchema(
				map[string]any{
					"fail_on":     map[string]any{"type": "string", "enum": []any{"error", "warning", "none"}},
					"verify_keys": map[string]any{"type": "boolean"},
				},
				[]any{},
			),
		},
	}
	tools = append(tools, knowledgeReadToolDescriptors()...)
	for index := range tools {
		properties, ok := tools[index].InputSchema["properties"].(map[string]any)
		if !ok {
			continue
		}
		properties["source"] = map[string]any{"type": "string"}
	}
	if writeEnabled {
		tools = append(tools, ToolDescriptor{
			Name: "kumonosu_store",
			Description: "Store a Markdown knowledge document inline in the persistent SQLite database. " +
				"Enabled by default on single-bundle servers; start the server with --read-only to disable. " +
				"Writes affect only inline SQLite documents and never modify Markdown files. " +
				"Use when you need to create or update inline knowledge from an agent. " +
				"Do not use to edit source Markdown files, or to read existing content (use kumonosu_search or kumonosu_show). " +
				"Returns StoreResult with id, path, origin, created/updated flags and content hash. " +
				"Links and backlinks are indexed from standard Markdown links in content ([label](target.md), not [[wikilinks]]), frontmatter.related ID arrays, or the optional links ID array (merged into frontmatter.related). " +
				"Example: {\"type\":\"note\",\"keywords\":[\"alpha\"],\"content\":\"# Note\\n\\nSee [Beta](beta.md).\",\"links\":[\"gamma\"]}",
			InputSchema: objectSchema(
				map[string]any{
					"content":        map[string]any{"type": "string"},
					"type":           map[string]any{"type": "string"},
					"keywords":       map[string]any{"type": "array", "items": map[string]any{"type": "string", "minLength": 1}, "minItems": 1},
					"id":             map[string]any{"type": "string"},
					"title":          map[string]any{"type": "string"},
					"description":    map[string]any{"type": "string"},
					"tags":           map[string]any{"type": "array", "items": map[string]any{"type": "string", "minLength": 1}},
					"links":          map[string]any{"type": "array", "items": map[string]any{"type": "string", "minLength": 1}},
					"status":         map[string]any{"type": "string", "enum": []any{"draft", "stable", "deprecated"}},
					"frontmatter":    map[string]any{"type": "object", "additionalProperties": true},
					"scope":          map[string]any{"type": "string", "enum": []any{"global", "workspace"}},
					"workspace_root": map[string]any{"type": "string"},
					"source_type":    map[string]any{"type": "string"},
					"source_uri":     map[string]any{"type": "string"},
					"sensitive":      map[string]any{"type": "boolean"},
				},
				[]any{"content", "type", "keywords"},
			),
		})
		tools = append(tools, knowledgeWriteToolDescriptors()...)
	}
	return tools
}

func graphSchema() map[string]any {
	schema := objectSchema(
		map[string]any{
			"operation": map[string]any{
				"type":    "string",
				"enum":    []any{"neighbors", "path", "backlinks"},
				"default": "neighbors",
			},
			"id":        map[string]any{"type": "string"},
			"from":      map[string]any{"type": "string"},
			"to":        map[string]any{"type": "string"},
			"depth":     map[string]any{"type": "integer", "minimum": 0, "maximum": 5, "default": 1},
			"direction": map[string]any{"type": "string", "enum": []any{"out", "in", "both"}, "default": "both"},
			"relations": relationSchema(),
		},
		[]any{},
	)
	schema["anyOf"] = []any{
		map[string]any{
			"required":   []any{"id"},
			"properties": map[string]any{"operation": map[string]any{"const": "neighbors"}},
		},
		map[string]any{
			"required":   []any{"operation", "from", "to"},
			"properties": map[string]any{"operation": map[string]any{"const": "path"}},
		},
		map[string]any{
			"required":   []any{"operation", "id"},
			"properties": map[string]any{"operation": map[string]any{"const": "backlinks"}},
		},
	}
	return schema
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
