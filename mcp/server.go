// Package mcp exposes Weave operations as an in-process tool harness.
package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"

	contractv1 "github.com/prulloac/weave/contract/v1"
	"github.com/prulloac/weave/engine/operations"
)

// SourceProvenance describes generic acquisition metadata for one workspace source.
type SourceProvenance struct {
	Provider string         `json:"provider,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// Options configures an MCP server.
type Options struct {
	Bundle           string
	Sources          []contractv1.SourceSpec
	SourceStatuses   map[string]string
	SourceProvenance map[string]SourceProvenance
	Workspace        bool
	DB               string
	TopKDefault      int
	AllowSensitive   bool
	AllowWrite       bool
}

// ToolDescriptor describes one MCP tool.
type ToolDescriptor struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// ResourceDescriptor describes one static MCP resource.
type ResourceDescriptor struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

// ResourceTemplate describes one parameterized MCP resource.
type ResourceTemplate struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

// ResourceContent is one resolved resource payload.
type ResourceContent struct {
	URI      string `json:"uri"`
	MimeType string `json:"mimeType"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

// Error is a structured MCP tool error.
type Error struct {
	Code    contractv1.ErrorCode `json:"code"`
	Message string               `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// Server is a bundle-bound MCP tool dispatcher.
type Server struct {
	executor       *operations.Executor
	mu             sync.RWMutex
	bundle         string
	sources        []contractv1.SourceSpec
	sourcePaths    map[string]string
	statuses       map[string]string
	provenance     map[string]SourceProvenance
	workspace      bool
	db             string
	topKDefault    int
	allowSensitive bool
	allowWrite     bool
	tools          []ToolDescriptor
}

// New creates an in-process MCP tool server.
func New(executor *operations.Executor, options Options) (*Server, error) {
	if executor == nil {
		return nil, fmt.Errorf("executor is required")
	}
	if options.Bundle == "" && len(options.Sources) == 0 {
		return nil, fmt.Errorf("bundle is required")
	}
	topK := options.TopKDefault
	if topK == 0 {
		topK = 10
	}
	if topK < 1 || topK > 100 {
		return nil, fmt.Errorf("top_k default must be between 1 and 100")
	}
	sources := append([]contractv1.SourceSpec(nil), options.Sources...)
	paths := make(map[string]string, len(sources))
	aliases := make(map[string]bool, len(sources))
	for _, source := range sources {
		if source.Alias == "" || source.Path == "" {
			return nil, fmt.Errorf("source alias and path are required")
		}
		if aliases[source.Alias] {
			return nil, fmt.Errorf("duplicate source alias %q", source.Alias)
		}
		aliases[source.Alias] = true
		paths[source.Alias] = source.Path
	}
	primary := options.Bundle
	if len(sources) > 0 {
		primary = sources[0].Path
	}
	if primary == "" {
		return nil, fmt.Errorf("bundle is required")
	}
	statuses := make(map[string]string, len(sources))
	for alias, status := range options.SourceStatuses {
		statuses[alias] = status
	}
	for _, source := range sources {
		if _, ok := statuses[source.Alias]; !ok {
			statuses[source.Alias] = "active"
		}
	}
	if options.AllowWrite {
		if options.DB == "" {
			return nil, fmt.Errorf("--allow-write requires --db")
		}
		if options.Workspace {
			return nil, fmt.Errorf("--allow-write is not supported with --workspace")
		}
		if len(sources) > 0 {
			return nil, fmt.Errorf("--allow-write requires a single bundle target and does not support --source")
		}
	}
	provenance := make(map[string]SourceProvenance, len(options.SourceProvenance))
	for alias, value := range options.SourceProvenance {
		provenance[alias] = value
	}
	return &Server{
		executor:       executor,
		bundle:         primary,
		sources:        sources,
		sourcePaths:    paths,
		statuses:       statuses,
		provenance:     provenance,
		workspace:      options.Workspace,
		db:             options.DB,
		topKDefault:    topK,
		allowSensitive: options.AllowSensitive,
		allowWrite:     options.AllowWrite,
		tools:          toolDescriptors(options.AllowWrite),
	}, nil
}

// SetSources swaps the served source set without restarting the server.
func (s *Server) SetSources(sources []contractv1.SourceSpec, statuses map[string]string) error {
	paths := make(map[string]string, len(sources))
	aliases := make(map[string]bool, len(sources))
	for _, source := range sources {
		if source.Alias == "" || source.Path == "" {
			return fmt.Errorf("source alias and path are required")
		}
		if aliases[source.Alias] {
			return fmt.Errorf("duplicate source alias %q", source.Alias)
		}
		aliases[source.Alias] = true
		paths[source.Alias] = source.Path
	}
	nextStatuses := make(map[string]string, len(sources))
	for alias, status := range statuses {
		nextStatuses[alias] = status
	}
	for _, source := range sources {
		if _, ok := nextStatuses[source.Alias]; !ok {
			nextStatuses[source.Alias] = "active"
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.sources = append([]contractv1.SourceSpec(nil), sources...)
	s.sourcePaths = paths
	s.statuses = nextStatuses
	if len(sources) > 0 {
		s.bundle = sources[0].Path
	}
	return nil
}

// SetSourceProvenance swaps the acquisition metadata for the served sources.
func (s *Server) SetSourceProvenance(values map[string]SourceProvenance) {
	provenance := make(map[string]SourceProvenance, len(values))
	for alias, value := range values {
		provenance[alias] = value
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.provenance = provenance
}

func (s *Server) sourceList(ctx context.Context) []map[string]any {
	result := make([]map[string]any, 0, len(s.sources))
	for _, source := range s.sources {
		status := s.statuses[source.Alias]
		if status == "" {
			status = "active"
		}
		entry := map[string]any{
			"alias": source.Alias, "path": source.Path, "status": status,
		}
		provenance := s.provenance[source.Alias]
		if provenance.Provider != "" {
			entry["provider"] = provenance.Provider
		}
		if len(provenance.Metadata) > 0 {
			entry["metadata"] = provenance.Metadata
		}
		if stats, err := s.bundleStats(ctx, source.Path); err == nil {
			for key, value := range stats {
				entry[key] = value
			}
		}
		result = append(result, entry)
	}
	return result
}

func (s *Server) bundleStats(ctx context.Context, path string) (map[string]any, error) {
	value, err := s.execute(ctx, contractv1.OperationRequest{Op: contractv1.OpParse, Path: path})
	if err != nil {
		return nil, err
	}
	bundle, ok := value.(*contractv1.Bundle)
	if !ok {
		return nil, &Error{Code: contractv1.ErrInternal, Message: "unexpected bundle payload"}
	}
	graphValue, err := s.execute(ctx, contractv1.OperationRequest{Op: contractv1.OpGraph, Path: path})
	if err != nil {
		return nil, err
	}
	graph, ok := graphValue.(contractv1.Graph)
	if !ok {
		return nil, &Error{Code: contractv1.ErrInternal, Message: "unexpected graph payload"}
	}
	orphans := 0
	for _, node := range graph.Nodes {
		if node.InDegree == 0 && node.OutDegree == 0 {
			orphans++
		}
	}
	version := ""
	if bundle.OkfVersion != nil {
		version = string(*bundle.OkfVersion)
	}
	return map[string]any{
		"concepts":      len(bundle.Concepts),
		"edges":         len(graph.Edges),
		"orphans":       orphans,
		"index_entries": len(bundle.Index),
		"valid":         bundle.Validation.Valid,
		"okf_version":   version,
	}, nil
}

// sourceServed reports whether an alias is active or degraded and may be served.
func (s *Server) sourceServed(alias string) bool {
	status := s.statuses[alias]
	return status == "" || status == "active" || status == "degraded"
}

func (s *Server) servedSources() []contractv1.SourceSpec {
	result := make([]contractv1.SourceSpec, 0, len(s.sources))
	for _, source := range s.sources {
		if s.sourceServed(source.Alias) {
			result = append(result, source)
		}
	}
	return result
}

func (s *Server) servedSourcePath(alias string) (string, bool) {
	path, ok := s.sourcePaths[alias]
	if !ok || !s.sourceServed(alias) {
		return "", false
	}
	return path, true
}

func (s *Server) workspaceConcepts(ctx context.Context) ([]contractv1.ListResult, error) {
	combined := make([]contractv1.ListResult, 0)
	limit := 10000
	for _, source := range s.sources {
		if !s.sourceServed(source.Alias) {
			continue
		}
		value, err := s.execute(ctx, contractv1.OperationRequest{
			Op: contractv1.OpList, Path: source.Path, Limit: &limit,
		})
		if err != nil {
			continue
		}
		results, ok := value.([]contractv1.ListResult)
		if !ok {
			continue
		}
		for index := range results {
			results[index].Source = source.Alias
		}
		combined = append(combined, results...)
	}
	sort.Slice(combined, func(i, j int) bool {
		if combined[i].Source != combined[j].Source {
			return combined[i].Source < combined[j].Source
		}
		return combined[i].ID < combined[j].ID
	})
	return combined, nil
}

func (s *Server) workspaceStats(ctx context.Context) map[string]any {
	aggregate := map[string]any{
		"sources": 0, "concepts": 0, "edges": 0,
		"index_entries": 0, "valid": true,
	}
	perSource := make([]map[string]any, 0, len(s.sources))
	for _, source := range s.sources {
		if !s.sourceServed(source.Alias) {
			continue
		}
		stats, err := s.bundleStats(ctx, source.Path)
		if err != nil {
			continue
		}
		perSource = append(perSource, map[string]any{
			"source":   source.Alias,
			"concepts": stats["concepts"], "edges": stats["edges"],
			"index_entries": stats["index_entries"], "valid": stats["valid"],
		})
		aggregate["concepts"] = aggregate["concepts"].(int) + stats["concepts"].(int)
		aggregate["edges"] = aggregate["edges"].(int) + stats["edges"].(int)
		aggregate["index_entries"] = aggregate["index_entries"].(int) + stats["index_entries"].(int)
		if valid, ok := stats["valid"].(bool); ok && !valid {
			aggregate["valid"] = false
		}
	}
	aggregate["sources"] = len(perSource)
	aggregate["per_source"] = perSource
	return aggregate
}

// Tools returns the advertised tool descriptors.
func (s *Server) Tools() []ToolDescriptor {
	return append([]ToolDescriptor(nil), s.tools...)
}

// Call dispatches one tool invocation.
func (s *Server) Call(ctx context.Context, name string, arguments map[string]any) (any, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if arguments == nil {
		arguments = map[string]any{}
	}

	var request contractv1.OperationRequest
	switch name {
	case "weave_sources":
		return s.sourceList(ctx), nil
	case "weave_store":
		if !s.allowWrite {
			return nil, &Error{
				Code:    contractv1.ErrInvalidRequest,
				Message: "unknown tool: " + name,
			}
		}
		return s.callStore(ctx, arguments)
	case "weave_contract":
		request = contractv1.OperationRequest{Op: contractv1.OpContract}
	case "weave_search":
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
	case "weave_explain":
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
	case "weave_relate":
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
	case "weave_audit":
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
	case "weave_list":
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
		request = contractv1.OperationRequest{
			Op:     contractv1.OpList,
			Types:  types,
			Tags:   tags,
			Status: status,
			Limit:  limit,
		}
	case "weave_show", "weave_backlinks":
		id, err := requiredString(arguments, "id")
		if err != nil {
			return nil, err
		}
		op := contractv1.OpShow
		decrypt := false
		if name == "weave_backlinks" {
			op = contractv1.OpBacklinks
		} else {
			decrypt = s.allowSensitive
		}
		request = contractv1.OperationRequest{Op: op, Target: id, Decrypt: decrypt}
	case "weave_path":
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
	request.NoDB = s.db == ""

	if name != "weave_contract" {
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
			return annotateResult(value, sourceName), nil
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

	return s.execute(ctx, request)
}

func (s *Server) callStore(ctx context.Context, arguments map[string]any) (any, error) {
	for name := range arguments {
		switch name {
		case "content", "type", "keywords", "id", "title", "description", "tags", "status", "frontmatter":
		default:
			return nil, invalid("unknown argument for weave_store: " + name)
		}
	}
	content, err := requiredString(arguments, "content")
	if err != nil {
		return nil, err
	}
	storeType, err := requiredString(arguments, "type")
	if err != nil {
		return nil, err
	}
	keywords, err := requiredStringSlice(arguments, "keywords")
	if err != nil {
		return nil, err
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
	if raw, ok := arguments["frontmatter"]; ok {
		object, ok := raw.(map[string]any)
		if !ok {
			return nil, invalid("frontmatter must be an object")
		}
		data, err := json.Marshal(object)
		if err != nil {
			return nil, invalid("frontmatter must be a JSON object")
		}
		frontmatter = data
	}
	request := contractv1.OperationRequest{
		Op:          contractv1.OpStore,
		Path:        s.bundle,
		DB:          s.db,
		NoDB:        false,
		ID:          id,
		Type:        storeType,
		Keywords:    keywords,
		Content:     &content,
		Title:       title,
		Description: description,
		Tags:        tags,
		Status:      status,
		Frontmatter: frontmatter,
	}
	return s.execute(ctx, request)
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
			typed.BlobURI = "weave://source/" + alias + "/blob/" + typed.ID
		}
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
	if request.Op == contractv1.OpStore {
		if !s.allowWrite || s.db == "" {
			return nil, &Error{Code: contractv1.ErrInvalidRequest, Message: "weave_store is not enabled"}
		}
		request.DB = s.db
		request.NoDB = false
	} else {
		request.DB = s.db
		request.NoDB = s.db == ""
	}
	value := s.executor.Execute(ctx, request)
	switch envelope := value.(type) {
	case contractv1.SuccessEnvelope:
		return s.sanitize(envelope.Result), nil
	case contractv1.FailureEnvelope:
		return nil, &Error{Code: envelope.Error.Code, Message: envelope.Error.Message}
	default:
		return nil, &Error{Code: contractv1.ErrInternal, Message: "internal tool error"}
	}
}

// sanitize redacts untransformed tokenized/hashed bodies in in-memory mode,
// where privacy directives are not applied by storage.
func (s *Server) sanitize(value any) any {
	if s.db != "" {
		return value
	}
	view, ok := value.(*contractv1.ShowResult)
	if !ok || view.Privacy == nil {
		return value
	}
	switch view.Privacy.Policy {
	case contractv1.PrivacyTokenize, contractv1.PrivacyHash, contractv1.PrivacyMixed:
		view.Body = ""
		view.Privacy.Redacted = true
	}
	return view
}

// Resources returns the static resource descriptors.
func (s *Server) Resources() []ResourceDescriptor {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var resources []ResourceDescriptor
	if s.workspace {
		resources = []ResourceDescriptor{
			{
				URI:         "weave://workspace/sources",
				Name:        "Workspace sources",
				Description: "Registered workspace sources with their lifecycle status and counts.",
				MimeType:    "application/json",
			},
			{
				URI:         "weave://workspace/concepts",
				Name:        "Workspace concepts",
				Description: "Concept catalog across all active workspace sources.",
				MimeType:    "application/json",
			},
			{
				URI:         "weave://workspace/stats",
				Name:        "Workspace stats",
				Description: "Aggregate and per-source concept, edge and validation counts.",
				MimeType:    "application/json",
			},
		}
	} else {
		resources = []ResourceDescriptor{
			{
				URI:         "weave://bundle/index",
				Name:        "Bundle index",
				Description: "Root index entries for the bundle.",
				MimeType:    "application/json",
			},
			{
				URI:         "weave://bundle/stats",
				Name:        "Bundle stats",
				Description: "Bundle counts and validation summary.",
				MimeType:    "application/json",
			},
		}
	}
	if s.db == "" {
		return resources
	}
	refs, err := s.executor.ExtensionDataList(context.Background(), contractv1.OperationRequest{
		Path: s.bundle,
		DB:   s.db,
	})
	if err != nil {
		return resources
	}
	for _, ref := range refs {
		mimeType := ref.MediaType
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		resources = append(resources, ResourceDescriptor{
			URI:         "weave://extension/" + ref.Extension + "/" + ref.Key,
			Name:        "Extension data: " + ref.Extension + "/" + ref.Key,
			Description: "Opaque extension-owned artifact.",
			MimeType:    mimeType,
		})
	}
	return resources
}

// ResourceTemplates returns the parameterized resource descriptors.
func (s *Server) ResourceTemplates() []ResourceTemplate {
	return []ResourceTemplate{
		{
			URITemplate: "weave://concept/{id}",
			Name:        "Concept",
			Description: "Concept metadata and body.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "weave://blob/{id}",
			Name:        "Blob",
			Description: "Opaque blob bytes with their stored media type.",
			MimeType:    "application/octet-stream",
		},
		{
			URITemplate: "weave://graph/neighborhood/{id}",
			Name:        "Graph neighborhood",
			Description: "Bounded graph neighborhood for a concept.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "weave://extension/{name}/{key}",
			Name:        "Extension data",
			Description: "Opaque extension-owned artifact bytes.",
			MimeType:    "application/octet-stream",
		},
		{
			URITemplate: "weave://source/{source}/bundle/index",
			Name:        "Source bundle index",
			Description: "Root index entries for one source.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "weave://source/{source}/bundle/stats",
			Name:        "Source bundle stats",
			Description: "Bundle counts and validation summary for one source.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "weave://source/{source}/concept/{id}",
			Name:        "Source concept",
			Description: "Concept metadata and body from one source.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "weave://source/{source}/blob/{id}",
			Name:        "Source blob",
			Description: "Opaque blob bytes from one source.",
			MimeType:    "application/octet-stream",
		},
		{
			URITemplate: "weave://source/{source}/graph/neighborhood/{id}",
			Name:        "Source graph neighborhood",
			Description: "Bounded graph neighborhood for a concept in one source.",
			MimeType:    "application/json",
		},
	}
}

// ReadResource resolves one resource URI.
func (s *Server) ReadResource(ctx context.Context, uri string) (ResourceContent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.workspace {
		switch uri {
		case "weave://workspace/sources":
			data, err := json.Marshal(s.sourceList(ctx))
			if err != nil {
				return ResourceContent{}, &Error{Code: contractv1.ErrInternal, Message: err.Error()}
			}
			return ResourceContent{URI: uri, MimeType: "application/json", Text: string(data)}, nil
		case "weave://workspace/concepts":
			concepts, err := s.workspaceConcepts(ctx)
			if err != nil {
				return ResourceContent{}, &Error{Code: contractv1.ErrInternal, Message: err.Error()}
			}
			data, err := json.Marshal(concepts)
			if err != nil {
				return ResourceContent{}, &Error{Code: contractv1.ErrInternal, Message: err.Error()}
			}
			return ResourceContent{URI: uri, MimeType: "application/json", Text: string(data)}, nil
		case "weave://workspace/stats":
			data, err := json.Marshal(s.workspaceStats(ctx))
			if err != nil {
				return ResourceContent{}, &Error{Code: contractv1.ErrInternal, Message: err.Error()}
			}
			return ResourceContent{URI: uri, MimeType: "application/json", Text: string(data)}, nil
		}
	}
	if strings.HasPrefix(uri, "weave://extension/") {
		return s.readExtensionDataResource(ctx, uri)
	}
	if isBlobResource(uri) {
		payload, err := s.resourcePayload(ctx, uri)
		if err != nil {
			return ResourceContent{}, err
		}
		view, ok := payload.(*contractv1.ShowResult)
		if !ok || view.ContentKind != "blob" {
			return ResourceContent{}, &Error{Code: contractv1.ErrInvalidRequest, Message: "resource not found: " + uri}
		}
		return ResourceContent{
			URI:      uri,
			MimeType: view.MediaType,
			Blob:     base64.StdEncoding.EncodeToString(view.BodyBytes),
		}, nil
	}
	payload, err := s.resourcePayload(ctx, uri)
	if err != nil {
		return ResourceContent{}, err
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return ResourceContent{}, &Error{Code: contractv1.ErrInternal, Message: err.Error()}
	}
	return ResourceContent{
		URI:      uri,
		MimeType: "application/json",
		Text:     string(data),
	}, nil
}

func (s *Server) readExtensionDataResource(ctx context.Context, uri string) (ResourceContent, error) {
	if s.db == "" {
		return ResourceContent{}, &Error{Code: contractv1.ErrInvalidRequest, Message: "extension data requires persistent storage"}
	}
	tail := strings.TrimPrefix(uri, "weave://extension/")
	slash := strings.IndexByte(tail, '/')
	if slash <= 0 || slash == len(tail)-1 {
		return ResourceContent{}, &Error{Code: contractv1.ErrInvalidRequest, Message: "resource not found: " + uri}
	}
	name := tail[:slash]
	key := tail[slash+1:]
	data, record, err := s.executor.ExtensionDataRead(ctx, contractv1.OperationRequest{
		Path: s.bundle,
		DB:   s.db,
	}, name, key)
	if err != nil {
		return ResourceContent{}, &Error{Code: contractv1.ErrInvalidRequest, Message: err.Error()}
	}
	mimeType := record.MediaType
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return ResourceContent{
		URI:      uri,
		MimeType: mimeType,
		Blob:     base64.StdEncoding.EncodeToString(data),
	}, nil
}

func isBlobResource(uri string) bool {
	return strings.HasPrefix(uri, "weave://blob/") || strings.Contains(uri, "/blob/")
}

func (s *Server) resourcePayload(ctx context.Context, uri string) (any, error) {
	if s.workspace && strings.HasPrefix(uri, "weave://bundle/") {
		return nil, &Error{
			Code: contractv1.ErrInvalidRequest,
			Message: "workspace mode: use weave://workspace/... or " +
				"weave://source/<alias>/... instead of " + uri,
		}
	}
	path := s.bundle
	rest := uri
	sourceAlias := ""
	if strings.HasPrefix(uri, "weave://source/") {
		tail := strings.TrimPrefix(uri, "weave://source/")
		slash := strings.Index(tail, "/")
		if slash <= 0 {
			return nil, &Error{Code: contractv1.ErrInvalidRequest, Message: "resource not found: " + uri}
		}
		alias := tail[:slash]
		resolved, exists := s.servedSourcePath(alias)
		if !exists {
			return nil, &Error{Code: contractv1.ErrInvalidRequest, Message: "resource not found: " + uri}
		}
		path = resolved
		rest = "weave://" + tail[slash+1:]
		sourceAlias = alias
	}

	switch rest {
	case "weave://bundle/index":
		value, err := s.execute(ctx, contractv1.OperationRequest{Op: contractv1.OpParse, Path: path})
		if err != nil {
			return nil, err
		}
		bundle, ok := value.(*contractv1.Bundle)
		if !ok {
			return nil, &Error{Code: contractv1.ErrInternal, Message: "unexpected bundle payload"}
		}
		if bundle.Index == nil {
			return []contractv1.IndexEntry{}, nil
		}
		return bundle.Index, nil
	case "weave://bundle/stats":
		stats, err := s.bundleStats(ctx, path)
		if err != nil {
			return nil, err
		}
		return stats, nil
	}

	for _, prefix := range []string{"weave://concept/", "weave://blob/", "weave://graph/neighborhood/"} {
		if !strings.HasPrefix(rest, prefix) {
			continue
		}
		id, err := url.PathUnescape(strings.TrimPrefix(rest, prefix))
		if err != nil || id == "" {
			return nil, &Error{Code: contractv1.ErrInvalidRequest, Message: "resource not found: " + uri}
		}
		request := contractv1.OperationRequest{Path: path, Target: id, Decrypt: s.allowSensitive}
		if s.workspace && sourceAlias == "" {
			served := s.servedSources()
			if len(served) == 0 {
				return nil, &Error{Code: contractv1.ErrInvalidRequest, Message: "no active sources"}
			}
			request.Path = served[0].Path
			request.Sources = served
		}
		if prefix == "weave://concept/" || prefix == "weave://blob/" {
			request.Op = contractv1.OpShow
		} else {
			request.Op = contractv1.OpRelate
		}
		value, err := s.execute(ctx, request)
		if err != nil {
			return nil, err
		}
		if sourceAlias != "" {
			return annotateResult(value, sourceAlias), nil
		}
		return value, nil
	}

	return nil, &Error{Code: contractv1.ErrInvalidRequest, Message: "resource not found: " + uri}
}

func (s *Server) topKArgument(arguments map[string]any) (*int, error) {
	topK, err := optionalInt(arguments, "top_k")
	if err != nil {
		return nil, err
	}
	if topK == nil {
		value := s.topKDefault
		return &value, nil
	}
	if *topK < 1 || *topK > 100 {
		return nil, invalid("top_k must be between 1 and 100")
	}
	return topK, nil
}

func requiredString(arguments map[string]any, name string) (string, error) {
	value, ok := arguments[name]
	if !ok || value == nil {
		return "", invalid(name + " is required")
	}
	text, ok := value.(string)
	if !ok {
		return "", invalid(name + " must be a string")
	}
	return text, nil
}

func optionalString(arguments map[string]any, name string) (string, error) {
	value, ok := arguments[name]
	if !ok || value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", invalid(name + " must be a string")
	}
	return text, nil
}

func optionalStringSlice(arguments map[string]any, name string) ([]string, error) {
	value, ok := arguments[name]
	if !ok || value == nil {
		return nil, nil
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

func optionalRelations(arguments map[string]any, name string) ([]contractv1.RelationKind, error) {
	values, err := optionalStringSlice(arguments, name)
	if err != nil {
		return nil, err
	}
	relations := make([]contractv1.RelationKind, 0, len(values))
	for _, value := range values {
		relations = append(relations, contractv1.RelationKind(value))
	}
	return relations, nil
}

func optionalBool(arguments map[string]any, name string) (bool, error) {
	value, ok := arguments[name]
	if !ok || value == nil {
		return false, nil
	}
	flag, ok := value.(bool)
	if !ok {
		return false, invalid(name + " must be a boolean")
	}
	return flag, nil
}

func optionalInt(arguments map[string]any, name string) (*int, error) {
	value, ok := arguments[name]
	if !ok || value == nil {
		return nil, nil
	}
	switch typed := value.(type) {
	case int:
		result := typed
		return &result, nil
	case int64:
		result := int(typed)
		return &result, nil
	case float64:
		if typed != float64(int(typed)) {
			return nil, invalid(name + " must be an integer")
		}
		result := int(typed)
		return &result, nil
	default:
		return nil, invalid(name + " must be an integer")
	}
}

func invalid(message string) *Error {
	return &Error{Code: contractv1.ErrInvalidRequest, Message: message}
}

func toolDescriptors(allowWrite bool) []ToolDescriptor {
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
	if allowWrite {
		tools = append(tools, ToolDescriptor{
			Name:        "weave_store",
			Description: "Store a Markdown knowledge document inline in the persistent index.",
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
