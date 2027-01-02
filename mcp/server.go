// Package mcp exposes Kumonosu operations as an in-process tool harness.
package mcp

import (
	"context"
	"fmt"
	"sort"
	"sync"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/operations"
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
	// ReadOnly disables kumonosu_store discovery and dispatch. Bundle servers
	// enable writes by default; workspace and multi-source servers stay
	// read-only regardless of this option.
	ReadOnly bool
	// AllowWrite is retained as a deprecated compatibility no-op. Writes are
	// enabled by default for single-bundle servers; use ReadOnly to opt out.
	AllowWrite bool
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
	readOnly       bool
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
	if options.DB == "" {
		return nil, fmt.Errorf("database is required; pass --db <file> or configure db")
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
	readOnly := options.ReadOnly || options.Workspace || len(sources) > 0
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
		readOnly:       readOnly,
		tools:          toolDescriptors(!readOnly),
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

func invalid(message string) *Error {
	return &Error{Code: contractv1.ErrInvalidRequest, Message: message}
}
