package mcp

import (
	"context"
	"encoding/json"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

// Call dispatches one tool invocation.
func (s *Server) Call(ctx context.Context, name string, arguments map[string]any) (any, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if arguments == nil {
		arguments = map[string]any{}
	}

	var request contractv1.OperationRequest
	switch name {
	case "kumonosu_sources":
		return map[string]any{"sources": s.sourceList(ctx)}, nil
	case "kumonosu_update", "kumonosu_redact", "kumonosu_delete", "kumonosu_restore":
		return s.callKnowledgeWrite(ctx, name, arguments)
	case "kumonosu_audit_log", "kumonosu_changes":
		return s.callKnowledgeRead(ctx, name, arguments)
	case "kumonosu_store":
		if s.readOnly {
			return nil, &Error{
				Code:    contractv1.ErrInvalidRequest,
				Message: "unknown tool: " + name,
			}
		}
		return s.callStore(ctx, arguments)
	case "kumonosu_contract":
		request = contractv1.OperationRequest{Op: contractv1.OpContract}
	case "kumonosu_search":
		query, err := requiredString(arguments, "query")
		if err != nil {
			return nil, err
		}
		mode, err := optionalString(arguments, "mode")
		if err != nil {
			return nil, err
		}
		topK, err := s.topKArgument(arguments)
		if err != nil {
			return nil, err
		}
		request = contractv1.OperationRequest{
			Op:    contractv1.OpSearch,
			Query: query,
			Mode:  contractv1.SearchMode(mode),
			TopK:  topK,
		}
	case "kumonosu_explain":
		query, err := requiredString(arguments, "query")
		if err != nil {
			return nil, err
		}
		id, err := optionalString(arguments, "id")
		if err != nil {
			return nil, err
		}
		mode, err := optionalString(arguments, "mode")
		if err != nil {
			return nil, err
		}
		topK, err := s.topKArgument(arguments)
		if err != nil {
			return nil, err
		}
		request = contractv1.OperationRequest{
			Op:     contractv1.OpExplain,
			Query:  query,
			Target: id,
			Mode:   contractv1.SearchMode(mode),
			TopK:   topK,
		}
	case "kumonosu_graph":
		graphRequest, err := graphRequest(arguments)
		if err != nil {
			return nil, err
		}
		request = graphRequest
	case "kumonosu_relate":
		id, err := requiredString(arguments, "id")
		if err != nil {
			return nil, err
		}
		depth, err := optionalInt(arguments, "depth")
		if err != nil {
			return nil, err
		}
		direction, err := optionalString(arguments, "direction")
		if err != nil {
			return nil, err
		}
		relations, err := optionalRelations(arguments, "relations")
		if err != nil {
			return nil, err
		}
		request = contractv1.OperationRequest{
			Op:        contractv1.OpRelate,
			Target:    id,
			Depth:     depth,
			Direction: contractv1.RelateDirection(direction),
			Relations: relations,
		}
	case "kumonosu_audit":
		failOn, err := optionalString(arguments, "fail_on")
		if err != nil {
			return nil, err
		}
		verifyKeys, err := optionalBool(arguments, "verify_keys")
		if err != nil {
			return nil, err
		}
		request = contractv1.OperationRequest{
			Op:         contractv1.OpAudit,
			FailOn:     contractv1.AuditFailOn(failOn),
			VerifyKeys: verifyKeys,
		}
	case "kumonosu_list":
		types, err := optionalStringSlice(arguments, "types")
		if err != nil {
			return nil, err
		}
		tags, err := optionalStringSlice(arguments, "tags")
		if err != nil {
			return nil, err
		}
		status, err := optionalString(arguments, "status")
		if err != nil {
			return nil, err
		}
		limit, err := optionalInt(arguments, "limit")
		if err != nil {
			return nil, err
		}
		scope, err := optionalString(arguments, "scope")
		if err != nil {
			return nil, err
		}
		wsRoot, err := optionalString(arguments, "workspace_root")
		if err != nil {
			return nil, err
		}
		srcType, err := optionalString(arguments, "source_type")
		if err != nil {
			return nil, err
		}
		sens, err := optionalBoolPointer(arguments, "sensitive")
		if err != nil {
			return nil, err
		}
		trash, err := optionalBoolPointer(arguments, "trash")
		if err != nil {
			return nil, err
		}
		sessionID, err := optionalString(arguments, "session_id")
		if err != nil {
			return nil, err
		}
		query, err := optionalString(arguments, "q")
		if err != nil {
			return nil, err
		}
		cursor, err := optionalString(arguments, "cursor")
		if err != nil {
			return nil, err
		}
		request = contractv1.OperationRequest{
			Op:               contractv1.OpList,
			Types:            types,
			Tags:             tags,
			Status:           status,
			Limit:            limit,
			Scope:            scope,
			DocWorkspaceRoot: wsRoot,
			SourceType:       srcType,
			Sensitive:        sens,
			Trash:            trash,
			SessionID:        sessionID,
			Query:            query,
			Cursor:           cursor,
		}
	case "kumonosu_show", "kumonosu_backlinks":
		id, err := requiredString(arguments, "id")
		if err != nil {
			return nil, err
		}
		op := contractv1.OpShow
		decrypt := false
		reveal := false
		includeChunks := false
		var actor string
		if name == "kumonosu_backlinks" {
			op = contractv1.OpBacklinks
		} else {
			decrypt = s.allowSensitive
			if r, err := optionalBoolPointer(arguments, "reveal"); err != nil {
				return nil, err
			} else if r != nil {
				reveal = *r
			}
			if ic, err := optionalBoolPointer(arguments, "include_chunks"); err != nil {
				return nil, err
			} else if ic != nil {
				includeChunks = *ic
			}
			actor, err = optionalString(arguments, "actor")
			if err != nil {
				return nil, err
			}
		}
		request = contractv1.OperationRequest{
			Op:            op,
			Target:        id,
			Decrypt:       decrypt,
			Reveal:        reveal,
			IncludeChunks: includeChunks,
			Actor:         actor,
		}
	case "kumonosu_path":
		from, err := requiredString(arguments, "from")
		if err != nil {
			return nil, err
		}
		to, err := requiredString(arguments, "to")
		if err != nil {
			return nil, err
		}
		relations, err := optionalRelations(arguments, "relations")
		if err != nil {
			return nil, err
		}
		request = contractv1.OperationRequest{Op: contractv1.OpPath, From: from, To: to, Relations: relations}
	default:
		return nil, &Error{
			Code:    contractv1.ErrInvalidRequest,
			Message: "unknown tool: " + name,
		}
	}

	request.Path = s.bundle
	request.DB = s.db

	if name != "kumonosu_contract" {
		sourceName, err := optionalString(arguments, "source")
		if err != nil {
			return nil, err
		}
		if sourceName != "" {
			path, ok := s.servedSourcePath(sourceName)
			if !ok {
				message := "unknown source: " + sourceName
				if _, exists := s.sourcePaths[sourceName]; exists {
					message = "source is not active: " + sourceName
				}
				return nil, &Error{
					Code:    contractv1.ErrInvalidRequest,
					Message: message,
				}
			}
			request.Path = path
			request.Sources = nil
			request.Target = stripSourcePrefix(request.Target, sourceName)
			request.From = stripSourcePrefix(request.From, sourceName)
			request.To = stripSourcePrefix(request.To, sourceName)
			value, err := s.execute(ctx, request)
			if err != nil {
				return nil, err
			}
			annotated := annotateResult(value, sourceName)
			if name == "kumonosu_list" {
				return wrapListResult(annotated), nil
			}
			return annotated, nil
		}
		if s.workspace || len(s.sources) > 1 {
			served := s.servedSources()
			if len(served) == 0 {
				return nil, &Error{Code: contractv1.ErrInvalidRequest, Message: "no active sources"}
			}
			request.Path = served[0].Path
			request.Sources = served
		}
	}

	value, err := s.execute(ctx, request)
	if err != nil {
		return nil, err
	}
	if name == "kumonosu_list" {
		return wrapListResult(value), nil
	}
	return value, nil
}

func wrapListResult(value any) any {
	listed, ok := value.([]contractv1.ListResult)
	if !ok {
		return value
	}
	if listed == nil {
		listed = []contractv1.ListResult{}
	}
	return map[string]any{"items": listed}
}
func (s *Server) callStore(ctx context.Context, arguments map[string]any) (any, error) {
	for name := range arguments {
		switch name {
		case "content", "type", "keywords", "id", "title", "description", "tags", "links", "status", "frontmatter",
			"scope", "workspace_root", "source_type", "source_uri", "sensitive":
		default:
			return nil, invalid("unknown argument for kumonosu_store: " + name)
		}
	}
	content, err := requiredString(arguments, "content")
	if err != nil {
		return nil, err
	}
	scope, err := optionalString(arguments, "scope")
	if err != nil {
		return nil, err
	}
	wsRoot, err := optionalString(arguments, "workspace_root")
	if err != nil {
		return nil, err
	}
	srcType, err := optionalString(arguments, "source_type")
	if err != nil {
		return nil, err
	}
	srcURI, err := optionalString(arguments, "source_uri")
	if err != nil {
		return nil, err
	}
	sens, err := optionalBoolPointer(arguments, "sensitive")
	if err != nil {
		return nil, err
	}
	isUINote := scope != "" || wsRoot != "" || srcType != "" || srcURI != "" || sens != nil
	var storeType string
	if isUINote {
		storeType, err = optionalString(arguments, "type")
		if err != nil {
			return nil, err
		}
	} else {
		storeType, err = requiredString(arguments, "type")
		if err != nil {
			return nil, err
		}
	}
	var keywords []string
	if isUINote {
		keywords, err = optionalStringSlice(arguments, "keywords")
		if err != nil {
			return nil, err
		}
	} else {
		keywords, err = requiredStringSlice(arguments, "keywords")
		if err != nil {
			return nil, err
		}
	}
	id, err := optionalString(arguments, "id")
	if err != nil {
		return nil, err
	}
	if raw, ok := arguments["id"]; ok && raw != nil && id == "" {
		return nil, invalid("id must not be empty")
	}
	title, err := optionalStringPointer(arguments, "title")
	if err != nil {
		return nil, err
	}
	description, err := optionalStringPointer(arguments, "description")
	if err != nil {
		return nil, err
	}
	tags, err := optionalStringSlice(arguments, "tags")
	if err != nil {
		return nil, err
	}
	status, err := optionalString(arguments, "status")
	if err != nil {
		return nil, err
	}
	if raw, ok := arguments["status"]; ok && raw != nil && status == "" {
		return nil, invalid("status must be draft, stable or deprecated")
	}
	var frontmatter json.RawMessage
	fmObj := map[string]any{}
	if raw, ok := arguments["frontmatter"]; ok {
		object, ok := raw.(map[string]any)
		if !ok {
			return nil, invalid("frontmatter must be an object")
		}
		for k, v := range object {
			fmObj[k] = v
		}
	}
	if links, err := optionalStringSlice(arguments, "links"); err != nil {
		return nil, err
	} else if len(links) > 0 {
		existing := make([]string, 0, len(links))
		seen := make(map[string]bool, len(links))
		if rawRelated, ok := fmObj["related"]; ok {
			switch typed := rawRelated.(type) {
			case []any:
				for _, item := range typed {
					if s, ok := item.(string); ok && strings.TrimSpace(s) != "" && !seen[s] {
						seen[s] = true
						existing = append(existing, s)
					}
				}
			case []string:
				for _, s := range typed {
					if strings.TrimSpace(s) != "" && !seen[s] {
						seen[s] = true
						existing = append(existing, s)
					}
				}
			}
		}
		for _, target := range links {
			target = strings.TrimSpace(target)
			if target != "" && !seen[target] {
				seen[target] = true
				existing = append(existing, target)
			}
		}
		fmObj["related"] = existing
	}
	if len(fmObj) > 0 {
		data, err := json.Marshal(fmObj)
		if err != nil {
			return nil, invalid("frontmatter must be a JSON object")
		}
		frontmatter = data
	}
	request := contractv1.OperationRequest{
		Op:               contractv1.OpStore,
		Path:             s.bundle,
		DB:               s.db,
		ID:               id,
		Type:             storeType,
		Keywords:         keywords,
		Content:          &content,
		Title:            title,
		Description:      description,
		Tags:             tags,
		Status:           status,
		Frontmatter:      frontmatter,
		Scope:            scope,
		DocWorkspaceRoot: wsRoot,
		SourceType:       srcType,
		SourceURI:        srcURI,
		Sensitive:        sens,
	}
	return s.execute(ctx, request)
}
func graphRequest(arguments map[string]any) (contractv1.OperationRequest, error) {
	operation := "neighbors"
	if value, ok := arguments["operation"]; ok && value != nil {
		text, ok := value.(string)
		if !ok {
			return contractv1.OperationRequest{}, invalid("operation must be a string")
		}
		switch text {
		case "neighbors", "path", "backlinks":
			operation = text
		default:
			return contractv1.OperationRequest{}, invalid("unknown kumonosu_graph operation: " + text)
		}
	}
	switch operation {
	case "neighbors":
		if err := rejectGraphArguments(operation, arguments, "from", "to"); err != nil {
			return contractv1.OperationRequest{}, err
		}
		id, err := requiredString(arguments, "id")
		if err != nil {
			return contractv1.OperationRequest{}, err
		}
		depth, err := optionalInt(arguments, "depth")
		if err != nil {
			return contractv1.OperationRequest{}, err
		}
		direction, err := optionalString(arguments, "direction")
		if err != nil {
			return contractv1.OperationRequest{}, err
		}
		relations, err := optionalRelations(arguments, "relations")
		if err != nil {
			return contractv1.OperationRequest{}, err
		}
		return contractv1.OperationRequest{
			Op:        contractv1.OpRelate,
			Target:    id,
			Depth:     depth,
			Direction: contractv1.RelateDirection(direction),
			Relations: relations,
		}, nil
	case "path":
		if err := rejectGraphArguments(operation, arguments, "id", "depth", "direction"); err != nil {
			return contractv1.OperationRequest{}, err
		}
		from, err := requiredString(arguments, "from")
		if err != nil {
			return contractv1.OperationRequest{}, err
		}
		to, err := requiredString(arguments, "to")
		if err != nil {
			return contractv1.OperationRequest{}, err
		}
		relations, err := optionalRelations(arguments, "relations")
		if err != nil {
			return contractv1.OperationRequest{}, err
		}
		return contractv1.OperationRequest{
			Op:        contractv1.OpPath,
			From:      from,
			To:        to,
			Relations: relations,
		}, nil
	case "backlinks":
		if err := rejectGraphArguments(operation, arguments, "from", "to", "depth", "direction", "relations"); err != nil {
			return contractv1.OperationRequest{}, err
		}
		id, err := requiredString(arguments, "id")
		if err != nil {
			return contractv1.OperationRequest{}, err
		}
		return contractv1.OperationRequest{Op: contractv1.OpBacklinks, Target: id}, nil
	default:
		return contractv1.OperationRequest{}, invalid("unknown kumonosu_graph operation: " + operation)
	}
}

func rejectGraphArguments(operation string, arguments map[string]any, names ...string) error {
	present := make([]string, 0, len(names))
	for _, name := range names {
		if value, ok := arguments[name]; ok && value != nil {
			present = append(present, name)
		}
	}
	if len(present) == 0 {
		return nil
	}
	verb := " is"
	if len(present) > 1 {
		verb = " are"
	}
	return invalid(strings.Join(present, ", ") + verb + " not valid for kumonosu_graph operation " + operation)
}

func optionalStringPointer(arguments map[string]any, name string) (*string, error) {
	value, ok := arguments[name]
	if !ok || value == nil {
		return nil, nil
	}
	text, ok := value.(string)
	if !ok {
		return nil, invalid(name + " must be a string")
	}
	return &text, nil
}
func requiredStringSlice(arguments map[string]any, name string) ([]string, error) {
	value, ok := arguments[name]
	if !ok || value == nil {
		return nil, invalid(name + " is required")
	}
	switch typed := value.(type) {
	case []string:
		result := make([]string, len(typed))
		copy(result, typed)
		return result, nil
	case []any:
		values := make([]string, 0, len(typed))
		for _, entry := range typed {
			text, ok := entry.(string)
			if !ok {
				return nil, invalid(name + " must be an array of strings")
			}
			values = append(values, text)
		}
		return values, nil
	default:
		return nil, invalid(name + " must be an array of strings")
	}
}
func stripSourcePrefix(target, alias string) string {
	prefix := alias + ":"
	if strings.HasPrefix(target, prefix) {
		return strings.TrimPrefix(target, prefix)
	}
	return target
}
func annotateResult(value any, alias string) any {
	switch typed := value.(type) {
	case *contractv1.ShowResult:
		typed.Source = alias
		if typed.ContentKind == "blob" {
			typed.BlobURI = "kumonosu://source/" + alias + "/blob/" + typed.ID
		}
	case *contractv1.BacklinksResult:
		// BacklinksResult has no source field; the qualified target still
		// selects and scopes the payload to the requested source.
		return typed
	case *contractv1.PathResult:
		typed.Source = alias
	case contractv1.RelateResult:
		typed.Source = alias
		for index := range typed.Nodes {
			typed.Nodes[index].Source = alias
		}
		return typed
	case contractv1.ExplainResult:
		typed.Source = alias
		return typed
	case contractv1.SearchResponse:
		for index := range typed.Keyword {
			typed.Keyword[index].Source = alias
		}
		for index := range typed.Fuzzy {
			typed.Fuzzy[index].Source = alias
		}
		for index := range typed.Hybrid {
			typed.Hybrid[index].Source = alias
		}
		for index := range typed.Lexical {
			typed.Lexical[index].Source = alias
		}
		return typed
	case []contractv1.ListResult:
		for index := range typed {
			typed[index].Source = alias
		}
		return typed
	case contractv1.AuditReport:
		for index := range typed.Findings {
			typed.Findings[index].Source = alias
		}
		return typed
	}
	return value
}
func (s *Server) execute(ctx context.Context, request contractv1.OperationRequest) (any, error) {
	if request.Path == "" {
		request.Path = s.bundle
	}
	if request.Op == contractv1.OpStore && s.readOnly {
		return nil, &Error{Code: contractv1.ErrInvalidRequest, Message: "unknown tool: kumonosu_store"}
	}
	request.DB = s.db
	value := s.executor.Execute(ctx, request)
	switch envelope := value.(type) {
	case contractv1.SuccessEnvelope:
		return envelope.Result, nil
	case contractv1.FailureEnvelope:
		return nil, &Error{Code: envelope.Error.Code, Message: envelope.Error.Message}
	default:
		return nil, &Error{Code: contractv1.ErrInternal, Message: "internal tool error"}
	}
}
