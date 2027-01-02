package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

// Resources returns the static resource descriptors.
func (s *Server) Resources() []ResourceDescriptor {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var resources []ResourceDescriptor
	if s.workspace {
		resources = []ResourceDescriptor{
			{
				URI:         "kumonosu://workspace/sources",
				Name:        "Workspace sources",
				Description: "Registered workspace sources with their lifecycle status and counts.",
				MimeType:    "application/json",
			},
			{
				URI:         "kumonosu://workspace/concepts",
				Name:        "Workspace concepts",
				Description: "Concept catalog across all active workspace sources.",
				MimeType:    "application/json",
			},
			{
				URI:         "kumonosu://workspace/stats",
				Name:        "Workspace stats",
				Description: "Aggregate and per-source concept, edge and validation counts.",
				MimeType:    "application/json",
			},
		}
	} else {
		resources = []ResourceDescriptor{
			{
				URI:         "kumonosu://bundle/index",
				Name:        "Bundle index",
				Description: "Root index entries for the bundle.",
				MimeType:    "application/json",
			},
			{
				URI:         "kumonosu://bundle/stats",
				Name:        "Bundle stats",
				Description: "Bundle counts and validation summary.",
				MimeType:    "application/json",
			},
			{
				URI:         "kumonosu://workspace/sources",
				Name:        "Workspace sources",
				Description: "Registered sources with lifecycle status and counts; an empty array on single-bundle servers.",
				MimeType:    "application/json",
			},
		}
	}
	resources = append(resources, ResourceDescriptor{
		URI:         "kumonosu://contract",
		Name:        "Operations contract",
		Description: "Kumonosu operations contract, CLI version, operation descriptors and error codes.",
		MimeType:    "application/json",
	})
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
			URI:         "kumonosu://extension/" + ref.Extension + "/" + ref.Key,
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
			URITemplate: "kumonosu://concept/{id}",
			Name:        "Concept",
			Description: "Concept metadata and body.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "kumonosu://blob/{id}",
			Name:        "Blob",
			Description: "Opaque blob bytes with their stored media type.",
			MimeType:    "application/octet-stream",
		},
		{
			URITemplate: "kumonosu://graph/neighborhood/{id}",
			Name:        "Graph neighborhood",
			Description: "Bounded graph neighborhood for a concept.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "kumonosu://extension/{name}/{key}",
			Name:        "Extension data",
			Description: "Opaque extension-owned artifact bytes.",
			MimeType:    "application/octet-stream",
		},
		{
			URITemplate: "kumonosu://source/{source}/bundle/index",
			Name:        "Source bundle index",
			Description: "Root index entries for one source.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "kumonosu://source/{source}/bundle/stats",
			Name:        "Source bundle stats",
			Description: "Bundle counts and validation summary for one source.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "kumonosu://source/{source}/concept/{id}",
			Name:        "Source concept",
			Description: "Concept metadata and body from one source.",
			MimeType:    "application/json",
		},
		{
			URITemplate: "kumonosu://source/{source}/blob/{id}",
			Name:        "Source blob",
			Description: "Opaque blob bytes from one source.",
			MimeType:    "application/octet-stream",
		},
		{
			URITemplate: "kumonosu://source/{source}/graph/neighborhood/{id}",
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
	switch uri {
	case "kumonosu://workspace/sources":
		data, err := json.Marshal(s.sourceList(ctx))
		if err != nil {
			return ResourceContent{}, &Error{Code: contractv1.ErrInternal, Message: err.Error()}
		}
		return ResourceContent{URI: uri, MimeType: "application/json", Text: string(data)}, nil
	case "kumonosu://contract":
		value, err := s.execute(ctx, contractv1.OperationRequest{Op: contractv1.OpContract, Path: s.bundle, DB: s.db})
		if err != nil {
			return ResourceContent{}, err
		}
		data, err := json.Marshal(value)
		if err != nil {
			return ResourceContent{}, &Error{Code: contractv1.ErrInternal, Message: err.Error()}
		}
		return ResourceContent{URI: uri, MimeType: "application/json", Text: string(data)}, nil
	}
	if s.workspace {
		switch uri {
		case "kumonosu://workspace/concepts":
			concepts, err := s.workspaceConcepts(ctx)
			if err != nil {
				return ResourceContent{}, &Error{Code: contractv1.ErrInternal, Message: err.Error()}
			}
			data, err := json.Marshal(concepts)
			if err != nil {
				return ResourceContent{}, &Error{Code: contractv1.ErrInternal, Message: err.Error()}
			}
			return ResourceContent{URI: uri, MimeType: "application/json", Text: string(data)}, nil
		case "kumonosu://workspace/stats":
			data, err := json.Marshal(s.workspaceStats(ctx))
			if err != nil {
				return ResourceContent{}, &Error{Code: contractv1.ErrInternal, Message: err.Error()}
			}
			return ResourceContent{URI: uri, MimeType: "application/json", Text: string(data)}, nil
		}
	}
	if strings.HasPrefix(uri, "kumonosu://extension/") {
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
	tail := strings.TrimPrefix(uri, "kumonosu://extension/")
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
	return strings.HasPrefix(uri, "kumonosu://blob/") || strings.Contains(uri, "/blob/")
}
func (s *Server) resourcePayload(ctx context.Context, uri string) (any, error) {
	if s.workspace && strings.HasPrefix(uri, "kumonosu://bundle/") {
		return nil, &Error{
			Code: contractv1.ErrInvalidRequest,
			Message: "workspace mode: use kumonosu://workspace/... or " +
				"kumonosu://source/<alias>/... instead of " + uri,
		}
	}
	path := s.bundle
	rest := uri
	sourceAlias := ""
	if strings.HasPrefix(uri, "kumonosu://source/") {
		tail := strings.TrimPrefix(uri, "kumonosu://source/")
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
		rest = "kumonosu://" + tail[slash+1:]
		sourceAlias = alias
	}

	switch rest {
	case "kumonosu://bundle/index":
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
	case "kumonosu://bundle/stats":
		stats, err := s.bundleStats(ctx, path)
		if err != nil {
			return nil, err
		}
		return stats, nil
	}

	for _, prefix := range []string{"kumonosu://concept/", "kumonosu://blob/", "kumonosu://graph/neighborhood/"} {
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
		if prefix == "kumonosu://concept/" || prefix == "kumonosu://blob/" {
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
