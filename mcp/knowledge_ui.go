package mcp

import (
	"context"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

func knowledgeReadToolDescriptors() []ToolDescriptor {
	return []ToolDescriptor{
		{
			Name: "kumonosu_audit_log",
			Description: "Query the append-only document lifecycle audit log in reverse chronological order. " +
				"Use when you need recent create, update, read_detail, reveal_sensitive, redact, soft_delete or restore events. " +
				"Do not use for bundle conformance checks (use kumonosu_audit). " +
				"Returns an AuditLogResult object with entries and limit. " +
				"Example: {\"limit\":25}",
			InputSchema: objectSchema(
				map[string]any{
					"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 500},
				},
				[]any{},
			),
		},
		{
			Name: "kumonosu_changes",
			Description: "Query documents mutated since a monotonic revision cursor. " +
				"Use when checking for Knowledge UI changes after CLI or MCP mutations without polling full documents. " +
				"Do not use to list document metadata (use kumonosu_list). " +
				"Returns a ChangesResult object with revision, since and doc_ids. " +
				"Example: {\"since\":0,\"limit\":100}",
			InputSchema: objectSchema(
				map[string]any{
					"since": map[string]any{"type": "integer", "minimum": 0},
					"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 1000},
				},
				[]any{},
			),
		},
	}
}

func knowledgeWriteToolDescriptors() []ToolDescriptor {
	return []ToolDescriptor{
		{
			Name: "kumonosu_update",
			Description: "Partially update document metadata without re-sending body content. " +
				"Use when changing title, tags, status (draft|stable|deprecated), sensitive, scope, workspace_root, source_type or source_uri on an existing document. " +
				"Do not use to replace document body content (use kumonosu_store) or redact spans (use kumonosu_redact). " +
				"Returns an UpdateResult object with bundle, db, id, updated_at and revision. " +
				"Example: {\"id\":\"note-1\",\"status\":\"deprecated\",\"tags\":[\"oauth\"]}",
			InputSchema: objectSchema(
				map[string]any{
					"id":             map[string]any{"type": "string", "minLength": 1},
					"title":          map[string]any{"type": "string"},
					"tags":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"status":         map[string]any{"type": "string", "enum": []any{"draft", "stable", "deprecated"}},
					"scope":          map[string]any{"type": "string", "enum": []any{"global", "workspace"}},
					"workspace_root": map[string]any{"type": "string"},
					"source_type":    map[string]any{"type": "string"},
					"source_uri":     map[string]any{"type": "string"},
					"sensitive":      map[string]any{"type": "boolean"},
					"actor":          map[string]any{"type": "string"},
				},
				[]any{"id"},
			),
		},
		{
			Name: "kumonosu_redact",
			Description: "Redact sensitive spans or character ranges from an existing document body and re-index search. " +
				"Use when removing secrets or sensitive text by exact span, [start, end) offset or chunk_id. " +
				"Do not use for metadata-only edits (use kumonosu_update) or soft-delete (use kumonosu_delete). " +
				"Returns a RedactResult object with replacements, chunk_count, updated_at and revision. " +
				"Example: {\"id\":\"note-1\",\"targets\":[{\"span\":\"secret-token\"}]}",
			InputSchema: objectSchema(
				map[string]any{
					"id": map[string]any{"type": "string", "minLength": 1},
					"targets": map[string]any{
						"type":     "array",
						"minItems": 1,
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"span":        map[string]any{"type": "string"},
								"start":       map[string]any{"type": "integer", "minimum": 0},
								"end":         map[string]any{"type": "integer", "minimum": 0},
								"chunk_id":    map[string]any{"type": "string"},
								"replacement": map[string]any{"type": "string"},
							},
							"additionalProperties": false,
						},
					},
					"actor": map[string]any{"type": "string"},
				},
				[]any{"id", "targets"},
			),
		},
		{
			Name: "kumonosu_delete",
			Description: "Soft-delete a document into Trash with session or project scope. " +
				"Use when hiding a document from default list and search results without destroying it. " +
				"Do not use to redact sensitive substrings (use kumonosu_redact). " +
				"Returns a DeleteResult object with deleted_at, deleted_scope, deleted_session_id and revision. " +
				"Example: {\"id\":\"note-1\",\"deleted_scope\":\"project\"}",
			InputSchema: objectSchema(
				map[string]any{
					"id":                 map[string]any{"type": "string", "minLength": 1},
					"deleted_scope":      map[string]any{"type": "string", "enum": []any{"session", "project"}},
					"deleted_session_id": map[string]any{"type": "string"},
					"actor":              map[string]any{"type": "string"},
				},
				[]any{"id"},
			),
		},
		{
			Name: "kumonosu_restore",
			Description: "Restore a soft-deleted document from Trash back to active list and search results. " +
				"Use when reversing a session- or project-scoped kumonosu_delete. " +
				"Do not use to create new documents (use kumonosu_store). " +
				"Returns a RestoreResult object with bundle, db, id, updated_at and revision. " +
				"Example: {\"id\":\"note-1\"}",
			InputSchema: objectSchema(
				map[string]any{
					"id":    map[string]any{"type": "string", "minLength": 1},
					"actor": map[string]any{"type": "string"},
				},
				[]any{"id"},
			),
		},
	}
}

func (s *Server) callKnowledgeWrite(ctx context.Context, name string, arguments map[string]any) (any, error) {
	if s.readOnly {
		return nil, &Error{
			Code:    contractv1.ErrInvalidRequest,
			Message: "unknown tool: " + name,
		}
	}
	id, err := requiredString(arguments, "id")
	if err != nil {
		return nil, err
	}
	actor, err := optionalString(arguments, "actor")
	if err != nil {
		return nil, err
	}
	req := contractv1.OperationRequest{
		Path:   s.bundle,
		DB:     s.db,
		Target: id,
		Actor:  actor,
	}
	switch name {
	case "kumonosu_update":
		req.Op = contractv1.OpUpdate
		if title, err := optionalStringPointer(arguments, "title"); err != nil {
			return nil, err
		} else {
			req.Title = title
		}
		if raw, ok := arguments["tags"]; ok && raw != nil {
			tags, err := optionalStringSlice(arguments, "tags")
			if err != nil {
				return nil, err
			}
			req.Tags = tags
			req.TagsSet = true
		}
		if status, err := optionalString(arguments, "status"); err != nil {
			return nil, err
		} else if status != "" {
			req.Status = status
		}
		if scope, err := optionalString(arguments, "scope"); err != nil {
			return nil, err
		} else {
			req.Scope = scope
		}
		if wsRoot, err := optionalString(arguments, "workspace_root"); err != nil {
			return nil, err
		} else {
			req.DocWorkspaceRoot = wsRoot
		}
		if srcType, err := optionalString(arguments, "source_type"); err != nil {
			return nil, err
		} else {
			req.SourceType = srcType
		}
		if srcURI, err := optionalString(arguments, "source_uri"); err != nil {
			return nil, err
		} else {
			req.SourceURI = srcURI
		}
		if sens, err := optionalBoolPointer(arguments, "sensitive"); err != nil {
			return nil, err
		} else {
			req.Sensitive = sens
		}
	case "kumonosu_redact":
		req.Op = contractv1.OpRedact
		rawTargets, ok := arguments["targets"].([]any)
		if !ok || len(rawTargets) == 0 {
			return nil, invalid("targets must be a non-empty array")
		}
		targets := make([]contractv1.RedactTarget, 0, len(rawTargets))
		for _, item := range rawTargets {
			obj, ok := item.(map[string]any)
			if !ok {
				return nil, invalid("each redact target must be an object")
			}
			var t contractv1.RedactTarget
			if v, err := optionalString(obj, "span"); err != nil {
				return nil, err
			} else {
				t.Span = v
			}
			if v, err := optionalString(obj, "chunk_id"); err != nil {
				return nil, err
			} else {
				t.ChunkID = v
			}
			if v, err := optionalString(obj, "replacement"); err != nil {
				return nil, err
			} else {
				t.Replacement = v
			}
			if v, err := optionalInt(obj, "start"); err != nil {
				return nil, err
			} else {
				t.Start = v
			}
			if v, err := optionalInt(obj, "end"); err != nil {
				return nil, err
			} else {
				t.End = v
			}
			targets = append(targets, t)
		}
		req.RedactTargets = targets
	case "kumonosu_delete":
		req.Op = contractv1.OpDelete
		if scope, err := optionalString(arguments, "deleted_scope"); err != nil {
			return nil, err
		} else {
			req.DeletedScope = scope
		}
		if sid, err := optionalString(arguments, "deleted_session_id"); err != nil {
			return nil, err
		} else {
			req.DeletedSessionID = sid
		}
	case "kumonosu_restore":
		req.Op = contractv1.OpRestore
	}
	return s.execute(ctx, req)
}

func (s *Server) callKnowledgeRead(ctx context.Context, name string, arguments map[string]any) (any, error) {
	req := contractv1.OperationRequest{
		Path: s.bundle,
		DB:   s.db,
	}
	switch name {
	case "kumonosu_audit_log":
		req.Op = contractv1.OpAuditLog
		limit, err := optionalInt(arguments, "limit")
		if err != nil {
			return nil, err
		}
		req.Limit = limit
	case "kumonosu_changes":
		req.Op = contractv1.OpChanges
		limit, err := optionalInt(arguments, "limit")
		if err != nil {
			return nil, err
		}
		req.Limit = limit
		if raw, ok := arguments["since"]; ok && raw != nil {
			v, err := optionalInt(arguments, "since")
			if err != nil {
				return nil, err
			}
			if v != nil {
				s64 := int64(*v)
				req.Since = &s64
			}
		}
	}
	return s.execute(ctx, req)
}

func optionalBoolPointer(arguments map[string]any, name string) (*bool, error) {
	raw, ok := arguments[name]
	if !ok || raw == nil {
		return nil, nil
	}
	value, ok := raw.(bool)
	if !ok {
		return nil, invalid(strings.TrimSpace(name) + " must be a boolean")
	}
	return &value, nil
}
