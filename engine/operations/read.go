package operations

import (
	"context"
	"errors"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/audit"
	"github.com/prulloac/kumonosu/engine/codecs"
	"github.com/prulloac/kumonosu/engine/graph"
	"github.com/prulloac/kumonosu/engine/nav"
	"github.com/prulloac/kumonosu/engine/privacy"
	"github.com/prulloac/kumonosu/engine/relate"
	"github.com/prulloac/kumonosu/engine/search"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func (e *Executor) readParse(_ context.Context, eng *engine.Engine, _ contractv1.OperationRequest) any {
	return success(eng.Bundle())
}

func (e *Executor) readGraph(_ context.Context, eng *engine.Engine, request contractv1.OperationRequest) any {
	view := eng.Graph()
	return success(contractv1.Graph{
		Nodes:    graph.SortedNodes(view),
		Edges:    graph.FilterEdges(graph.SortedEdges(view), request.Relations),
		Dangling: view.Dangling,
	})
}

func (e *Executor) readSearch(ctx context.Context, eng *engine.Engine, request contractv1.OperationRequest) any {
	if err := validateFilters(request.Filters); err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	topK := 10
	if request.TopK != nil {
		topK = *request.TopK
	}
	mode := request.Mode
	if mode == "" {
		mode = contractv1.SearchHybrid
	}
	limit := searchLimit(request, topK)
	result, err := eng.SearchWithFilters(request.Query, mode, limit, request.Filters)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{
			"query": request.Query,
			"mode":  mode,
			"top_k": topK,
		})
	}
	result.TopK = topK
	if err := e.applyRerank(ctx, request, &result); err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{
			"extension": request.Rerank,
		})
	}
	if err := e.applyScorer(ctx, request, eng, &result); err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{
			"scorer": request.Scorer,
		})
	}
	return success(result)
}

func (e *Executor) readList(ctx context.Context, eng *engine.Engine, request contractv1.OperationRequest) any {
	if hasKnowledgeListFilters(request) {
		return e.knowledgeList(ctx, request)
	}
	limit := 20
	if request.Limit != nil {
		limit = *request.Limit
	}
	return success(eng.List(nav.ListFilters{
		Types:  request.Types,
		Tags:   request.Tags,
		Status: request.Status,
		Limit:  limit,
	}))
}

func (e *Executor) readShow(ctx context.Context, eng *engine.Engine, request contractv1.OperationRequest) any {
	result, ok, err := eng.ShowWithOptions(request.Target, engine.ShowOptions{
		Decrypt:  request.Decrypt,
		Provider: request.Provider,
	})
	if err != nil {
		switch {
		case errors.Is(err, privacy.ErrKeyUnavailable):
			return failure(contractv1.ErrPrivacyKey, err.Error(), map[string]any{
				"target":   request.Target,
				"provider": request.Provider,
			})
		case errors.Is(err, privacy.ErrDecrypt):
			return failure(contractv1.ErrPrivacyDecrypt, err.Error(), map[string]any{
				"target":   request.Target,
				"provider": request.Provider,
			})
		case errors.Is(err, privacy.ErrProvider):
			return failure(contractv1.ErrPrivacyProvider, err.Error(), map[string]any{
				"target":   request.Target,
				"provider": request.Provider,
			})
		default:
			return failure(contractv1.ErrInternal, err.Error(), map[string]any{"target": request.Target})
		}
	}
	if !ok {
		return failure(contractv1.ErrConceptNotFound, "concept not found: "+request.Target, map[string]any{
			"target": request.Target,
		})
	}
	result.ExtensionData = e.showExtensionData(ctx, request, result.ID)
	if result.ContentKind == "blob" {
		result.BlobURI = "kumonosu://blob/" + result.ID
	}
	if dbPath, err := resolveDBPath(request.DB); err == nil {
		if root, err := expandedAbsoluteRoot(request.Path); err == nil {
			if store, err := sqlitestore.Open(dbPath); err == nil {
				defer store.Close()
				if meta, err := store.GetDocumentMeta(ctx, root, result.ID); err == nil {
					result.Scope = meta.Scope
					result.DocWorkspaceRoot = meta.WorkspaceRoot
					result.SourceType = meta.SourceType
					result.SourceURI = meta.SourceURI
					sens := meta.Sensitive
					result.Sensitive = &sens
					result.CreatedAt = meta.CreatedAt
					result.UpdatedAt = meta.UpdatedAt
					result.DeletedAt = meta.DeletedAt
					result.DeletedScope = meta.DeletedScope
					result.DeletedSessionID = meta.DeletedSessionID
					if meta.Sensitive && !request.Reveal {
						masked := true
						result.Masked = &masked
						result.Body = ""
						result.Chunks = []contractv1.DocumentChunk{}
						_ = store.RecordAudit(ctx, root, "read_detail", result.ID, request.Actor, "masked=true")
					} else {
						if request.IncludeChunks || meta.Sensitive || request.Reveal {
							masked := false
							result.Masked = &masked
							if chunks, err := store.GetDocumentChunks(ctx, root, result.ID); err == nil {
								result.Chunks = chunks
							}
						}
						action := "read_detail"
						if meta.Sensitive && request.Reveal {
							action = "reveal_sensitive"
						}
						_ = store.RecordAudit(ctx, root, action, result.ID, request.Actor, "")
					}
				}
			}
		}
	}
	return success(result)
}

func (e *Executor) readBacklinks(_ context.Context, eng *engine.Engine, request contractv1.OperationRequest) any {
	result, ok := eng.Backlinks(request.Target)
	if !ok {
		return failure(contractv1.ErrConceptNotFound, "concept not found: "+request.Target, map[string]any{
			"target": request.Target,
		})
	}
	return success(result)
}

func (e *Executor) readPath(ctx context.Context, eng *engine.Engine, request contractv1.OperationRequest) any {
	options, err := e.traversalOptions(ctx, request)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"relations": request.Relations})
	}
	result, ok := nav.PathWithOptions(eng.Bundle(), eng.Graph(), request.From, request.To, options)
	if !ok {
		return failure(contractv1.ErrConceptNotFound, "concept not found", map[string]any{
			"from": request.From,
			"to":   request.To,
		})
	}
	if result.Path == nil {
		return failure(contractv1.ErrPathNotFound, "no route between concepts", map[string]any{
			"from": result.From,
			"to":   result.To,
		})
	}
	return success(result)
}

func (e *Executor) readAudit(ctx context.Context, eng *engine.Engine, request contractv1.OperationRequest) any {
	failOn := request.FailOn
	if failOn == "" {
		failOn = contractv1.AuditFailOnError
	}
	extraFindings := make([]contractv1.AuditFinding, 0)
	if dbPath, err := resolveDBPath(request.DB); err == nil {
		if store, err := sqlitestore.OpenExisting(dbPath); err == nil {
			findings, err := store.EmbeddingFindings(ctx, request.Path)
			store.Close()
			if err != nil {
				return failure(contractv1.ErrInternal, err.Error(), map[string]any{"path": request.Path})
			}
			extraFindings = findings
		}
	}
	provider, err := e.resolveProvider(request.Path, request.Provider)
	if request.Provider == "" && !request.VerifyKeys {
		provider, err = nil, nil
	}
	if err != nil {
		return failure(providerFailureCode(err), err.Error(), map[string]any{"provider": request.Provider})
	}
	if provider != nil {
		defer provider.Close()
	}
	installedCodecs := make([]string, 0)
	if infos, err := codecs.New(request.Path, extensionTimeout(request)).List(ctx); err == nil {
		for _, info := range infos {
			installedCodecs = append(installedCodecs, info.Name)
		}
	}
	return success(audit.Build(eng.Bundle(), eng.Graph(), audit.Options{
		FailOn:        failOn,
		VerifyKeys:    request.VerifyKeys,
		Permissive:    request.Permissive,
		Provider:      provider,
		ExtraFindings: extraFindings,
		Codecs:        installedCodecs,
	}))
}

func (e *Executor) readRelate(ctx context.Context, eng *engine.Engine, request contractv1.OperationRequest) any {
	id, ok := nav.NormalizeTarget(eng.Bundle(), request.Target)
	if !ok {
		return failure(contractv1.ErrConceptNotFound, "concept not found: "+request.Target, map[string]any{
			"target": request.Target,
		})
	}
	depth := 1
	if request.Depth != nil {
		depth = *request.Depth
	}
	direction := request.Direction
	if direction == "" {
		direction = contractv1.RelateBoth
	}
	options, err := e.traversalOptions(ctx, request)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{
			"relations": request.Relations,
		})
	}
	result, err := relate.BuildWithOptions(eng.Graph(), id, direction, depth, options)
	if err != nil {
		switch {
		case errors.Is(err, relate.ErrInvalidDepth), errors.Is(err, relate.ErrInvalidDirection):
			return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{
				"target":    id,
				"depth":     depth,
				"direction": direction,
			})
		case errors.Is(err, relate.ErrRootNotFound):
			return failure(contractv1.ErrConceptNotFound, "concept not found: "+request.Target, map[string]any{
				"target": request.Target,
			})
		default:
			return failure(contractv1.ErrInternal, err.Error(), map[string]any{"target": id})
		}
	}
	return success(result)
}

func (e *Executor) readExplain(ctx context.Context, eng *engine.Engine, request contractv1.OperationRequest) any {
	topK := 10
	if request.TopK != nil {
		topK = *request.TopK
	}
	mode := request.Mode
	if mode == "" {
		mode = contractv1.SearchHybrid
	}
	result, err := eng.Explain(request.Query, mode, topK, request.Target)
	if err != nil {
		switch {
		case errors.Is(err, search.ErrConceptNotFound), errors.Is(err, search.ErrNoResult), errors.Is(err, search.ErrEmptyQuery):
			return failure(contractv1.ErrConceptNotFound, err.Error(), map[string]any{
				"query": request.Query,
				"id":    request.Target,
			})
		default:
			return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{
				"query": request.Query,
				"mode":  mode,
				"top_k": topK,
			})
		}
	}
	if failureEnvelope, failed := e.applyScorerExplain(ctx, request, &result); failed {
		return failureEnvelope
	}
	return success(result)
}
