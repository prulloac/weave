package operations

import (
	"context"
	"errors"
	"path/filepath"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/search"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func (e *Executor) explainBM25(ctx context.Context, request contractv1.OperationRequest) any {
	topK := 10
	if request.TopK != nil {
		topK = *request.TopK
	}
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	store, err := sqlitestore.OpenExisting(dbPath)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"db": dbPath})
	}
	defer store.Close()

	root, err := filepath.Abs(request.Path)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"path": request.Path})
	}
	has, err := store.HasBundle(ctx, root)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"path": request.Path})
	}
	if !has {
		return failure(contractv1.ErrBundleNotIndexed, "bundle is not indexed; run: kumonosu ingest "+request.Path, map[string]any{
			"path": request.Path,
		})
	}
	explanation, err := store.ExplainBM25(ctx, root, request.Query, topK, request.Target)
	if err != nil {
		if errors.Is(err, search.ErrConceptNotFound) || errors.Is(err, search.ErrNoResult) || errors.Is(err, search.ErrEmptyQuery) {
			return failure(contractv1.ErrConceptNotFound, err.Error(), map[string]any{
				"query": request.Query,
				"id":    request.Target,
			})
		}
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{
			"query": request.Query,
			"top_k": topK,
		})
	}
	lexical := explanation.Lexical
	result := contractv1.ExplainResult{
		Query: request.Query,
		Mode:  contractv1.SearchBM25,
		TopK:  topK,
		ID:    explanation.Target,
		Rank:  explanation.Rank,
		Found: true,
		Keyword: contractv1.ExplainKeyword{
			MatchedKeywords: []string{},
			Tokens:          []contractv1.ExplainKeywordToken{},
		},
		Fuzzy: contractv1.ExplainFuzzy{
			MatchedFields: []contractv1.SearchField{},
			Fields:        []contractv1.ExplainFuzzyField{},
			Tokens:        []contractv1.ExplainFuzzyToken{},
		},
		Hybrid:  contractv1.ExplainHybrid{},
		Lexical: &lexical,
	}
	if failureEnvelope, failed := e.applyScorerExplain(ctx, request, &result); failed {
		return failureEnvelope
	}
	return success(result)
}
func (e *Executor) explainHybridBM25(ctx context.Context, request contractv1.OperationRequest) any {
	topK := 10
	if request.TopK != nil {
		topK = *request.TopK
	}
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	store, err := sqlitestore.OpenExisting(dbPath)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"db": dbPath})
	}
	defer store.Close()

	root, err := filepath.Abs(request.Path)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"path": request.Path})
	}
	has, err := store.HasBundle(ctx, root)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"path": request.Path})
	}
	if !has {
		return failure(contractv1.ErrBundleNotIndexed, "bundle is not indexed; run: kumonosu ingest "+request.Path, map[string]any{
			"path": request.Path,
		})
	}
	return e.explainPersistent(ctx, store, root, request, topK)
}

func (e *Executor) explainPersistent(
	ctx context.Context,
	store *sqlitestore.Store,
	root string,
	request contractv1.OperationRequest,
	topK int,
) any {
	explanation, err := store.ExplainHybrid(ctx, root, request.Query, topK, request.Target)
	if err != nil {
		if errors.Is(err, sqlitestore.ErrSearchIndexUnavailable) {
			return failure(contractv1.ErrInvalidRequest,
				"search index is unavailable; run: kumonosu rebuild "+request.Path,
				map[string]any{"path": request.Path})
		}
		if errors.Is(err, search.ErrConceptNotFound) || errors.Is(err, search.ErrNoResult) || errors.Is(err, search.ErrEmptyQuery) {
			details := map[string]any{"query": request.Query}
			if request.Target != "" {
				details["id"] = request.Target
			} else if explanation.Target != "" && !errors.Is(err, search.ErrNoResult) {
				details["id"] = explanation.Target
			}
			return failure(contractv1.ErrConceptNotFound, err.Error(), details)
		}
		details := map[string]any{"query": request.Query}
		if errors.Is(err, search.ErrInvalidTopK) {
			details["top_k"] = topK
		}
		return failure(contractv1.ErrInvalidRequest, err.Error(), details)
	}
	total := search.RoundScore(
		search.HybridKeywordWeight*explanation.Keyword.Score +
			search.HybridLexicalWeight*explanation.Lexical.Score +
			search.HybridFuzzyWeight*explanation.Fuzzy.Score,
	)
	result := contractv1.ExplainResult{
		Query: request.Query,
		Mode:  contractv1.SearchHybrid,
		TopK:  topK,
		ID:    explanation.Target,
		Rank:  explanation.Rank,
		Found: true,
		Keyword: contractv1.ExplainKeyword{
			Score:           explanation.Keyword.Score,
			MatchedKeywords: explanation.Keyword.MatchedKeywords,
			Tokens:          explanation.Keyword.Tokens,
		},
		Fuzzy: explanation.Fuzzy,
		Hybrid: contractv1.ExplainHybrid{
			KeywordWeight: search.HybridKeywordWeight,
			LexicalWeight: search.HybridLexicalWeight,
			FuzzyWeight:   search.HybridFuzzyWeight,
			Total:         total,
		},
		Lexical: &explanation.Lexical,
	}
	if failureEnvelope, failed := e.applyScorerExplain(ctx, request, &result); failed {
		return failureEnvelope
	}
	return success(result)
}
