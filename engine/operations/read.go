package operations

import (
	"context"
	"errors"

	contractv1 "github.com/prulloac/weave/contract/v1"
	"github.com/prulloac/weave/engine"
	"github.com/prulloac/weave/engine/audit"
	"github.com/prulloac/weave/engine/codecs"
	"github.com/prulloac/weave/engine/graph"
	"github.com/prulloac/weave/engine/nav"
	"github.com/prulloac/weave/engine/privacy"
	"github.com/prulloac/weave/engine/relate"
	"github.com/prulloac/weave/engine/search"
	sqlitestore "github.com/prulloac/weave/storage/sqlite"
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
	var (
		tokenizer *sqlitestore.Tokenizer
		groups    [][]string
		tokenized bool
	)
	if request.NoDB {
		tokenizer, groups, tokenized = e.transientSearchTokenizer(ctx, request, extensionTimeout(request))
	}
	var result contractv1.SearchResponse
	var err error
	if tokenized {
		index, buildErr := eng.SearchIndexWithKeywordTokenizer(func(text string) ([]string, error) {
			terms, _, termErr := tokenizer.Terms(ctx, text, "index")
			return terms, termErr
		})
		if buildErr != nil {
			return failure(extensionErrorCode(buildErr), buildErr.Error(), map[string]any{
				"tokenizer": request.Tokenizer,
			})
		}
		result, err = search.SearchWithFiltersAndKeywordGroups(index, request.Query, mode, limit, request.Filters, groups)
	} else {
		result, err = eng.SearchWithFilters(request.Query, mode, limit, request.Filters)
	}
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

func (e *Executor) readList(_ context.Context, eng *engine.Engine, request contractv1.OperationRequest) any {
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
		result.BlobURI = "weave://blob/" + result.ID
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
	if !request.NoDB {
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
	if !request.NoDB {
		if infos, err := codecs.New(request.Path, extensionTimeout(request)).List(ctx); err == nil {
			for _, info := range infos {
				installedCodecs = append(installedCodecs, info.Name)
			}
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
