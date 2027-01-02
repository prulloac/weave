package operations

import (
	"context"
	"errors"
	"path/filepath"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/search"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func (e *Executor) searchPersistent(ctx context.Context, request contractv1.OperationRequest) any {
	if err := validateFilters(request.Filters); err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	topK := 10
	if request.TopK != nil {
		topK = *request.TopK
	}
	if topK < 1 || topK > 100 {
		return failure(contractv1.ErrInvalidRequest, "top_k must be between 1 and 100", map[string]any{
			"top_k": topK,
		})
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
	indexed, err := store.HasBundle(ctx, request.Path)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"path": request.Path})
	}
	if !indexed {
		return failure(contractv1.ErrBundleNotIndexed, "bundle is not indexed; run: kumonosu ingest "+request.Path, map[string]any{
			"path": request.Path,
		})
	}
	if err := e.searchTokenizer(ctx, store, request, extensionTimeout(request)); err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{"tokenizer": request.Tokenizer})
	}
	limit := searchLimit(request, topK)
	fuzzy, err := store.FuzzyHitsWithFilters(ctx, request.Path, request.Query, limit, request.Filters)
	if err != nil {
		if errors.Is(err, sqlitestore.ErrSearchIndexUnavailable) {
			return failure(contractv1.ErrInvalidRequest,
				"search index is unavailable; run: kumonosu rebuild "+request.Path,
				map[string]any{"path": request.Path})
		}
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"path": request.Path})
	}

	mode := request.Mode
	if mode == "" {
		mode = contractv1.SearchHybrid
	}
	if mode == contractv1.SearchFuzzy {
		keyword, err := store.KeywordHitsWithFilters(ctx, request.Path, request.Query, limit, request.Filters)
		if err != nil {
			code, message := mapStorageError(err)
			return failure(code, message, map[string]any{"path": request.Path})
		}
		response := contractv1.SearchResponse{
			Query:   request.Query,
			Mode:    mode,
			TopK:    topK,
			Filters: request.Filters,
			Keyword: keyword,
			Fuzzy:   fuzzy,
			Hybrid:  search.CombineHybrid(keyword, fuzzy, limit),
		}
		if err := e.applyScorerFromStore(ctx, request, store, &response); err != nil {
			return failure(extensionErrorCode(err), err.Error(), map[string]any{
				"scorer": request.Scorer,
			})
		}
		return success(response)
	}

	keyword, err := store.KeywordHitsWithFilters(ctx, request.Path, request.Query, limit, request.Filters)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"path": request.Path})
	}
	lexical, err := store.SearchBM25WithFilters(ctx, request.Path, request.Query, limit, request.Filters)
	if err != nil {
		if errors.Is(err, search.ErrInvalidTopK) {
			return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"top_k": topK})
		}
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"path": request.Path})
	}
	response := contractv1.SearchResponse{
		Query:   request.Query,
		Mode:    contractv1.SearchHybrid,
		TopK:    topK,
		Filters: request.Filters,
		Keyword: keyword,
		Fuzzy:   fuzzy,
		Hybrid:  search.Hybrid(keyword, lexical, fuzzy, limit),
		Lexical: lexical,
	}
	if err := e.applyScorerFromStore(ctx, request, store, &response); err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{
			"scorer": request.Scorer,
		})
	}
	return success(response)
}

func (e *Executor) searchKeywordStore(ctx context.Context, request contractv1.OperationRequest) any {
	if err := validateFilters(request.Filters); err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	topK := 10
	if request.TopK != nil {
		topK = *request.TopK
	}
	if topK < 1 || topK > 100 {
		return failure(contractv1.ErrInvalidRequest, "top_k must be between 1 and 100", map[string]any{
			"top_k": topK,
		})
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
	indexed, err := store.HasBundle(ctx, request.Path)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"path": request.Path})
	}
	if !indexed {
		return failure(contractv1.ErrBundleNotIndexed, "bundle is not indexed; run: kumonosu ingest "+request.Path, map[string]any{
			"path": request.Path,
		})
	}
	if err := e.searchTokenizer(ctx, store, request, extensionTimeout(request)); err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{"tokenizer": request.Tokenizer})
	}
	limit := searchLimit(request, topK)
	hits, err := store.KeywordHitsWithFilters(ctx, request.Path, request.Query, limit, request.Filters)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"path": request.Path})
	}
	hybrid := make([]contractv1.HybridHit, 0, len(hits))
	for _, hit := range hits {
		hybrid = append(hybrid, contractv1.HybridHit{
			ID:              hit.ID,
			Title:           hit.Title,
			Path:            hit.Path,
			Type:            hit.Type,
			KeywordScore:    hit.Score,
			FuzzyScore:      0,
			TotalScore:      search.RoundScore(0.5 * hit.Score),
			MatchedKeywords: hit.MatchedKeywords,
			MatchedFields:   []contractv1.SearchField{},
		})
	}
	response := contractv1.SearchResponse{
		Query:   request.Query,
		Mode:    contractv1.SearchKeyword,
		TopK:    topK,
		Filters: request.Filters,
		Keyword: hits,
		Fuzzy:   []contractv1.FuzzyHit{},
		Hybrid:  hybrid,
	}
	if err := e.applyScorerFromStore(ctx, request, store, &response); err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{
			"scorer": request.Scorer,
		})
	}
	return success(response)
}

func (e *Executor) searchBM25(ctx context.Context, request contractv1.OperationRequest) any {
	if err := validateFilters(request.Filters); err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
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
	if err := e.searchTokenizer(ctx, store, request, extensionTimeout(request)); err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{"tokenizer": request.Tokenizer})
	}
	limit := searchLimit(request, topK)
	hits, err := store.SearchBM25WithFilters(ctx, root, request.Query, limit, request.Filters)
	if err != nil {
		if errors.Is(err, search.ErrInvalidTopK) {
			return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"top_k": topK})
		}
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"path": request.Path})
	}
	response := contractv1.SearchResponse{
		Query:   request.Query,
		Mode:    contractv1.SearchBM25,
		TopK:    topK,
		Filters: request.Filters,
		Keyword: []contractv1.KeywordHit{},
		Fuzzy:   []contractv1.FuzzyHit{},
		Hybrid:  []contractv1.HybridHit{},
		Lexical: hits,
	}
	if err := e.applyRerank(ctx, request, &response); err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{
			"extension": request.Rerank,
		})
	}
	if err := e.applyScorerFromStore(ctx, request, store, &response); err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{
			"scorer": request.Scorer,
		})
	}
	return success(response)
}

func (e *Executor) searchHybridBM25(ctx context.Context, request contractv1.OperationRequest) any {
	if err := validateFilters(request.Filters); err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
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

	limit := searchLimit(request, topK)
	keyword, err := store.KeywordHitsWithFilters(ctx, root, request.Query, limit, request.Filters)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"path": request.Path})
	}
	lexical, err := store.SearchBM25WithFilters(ctx, root, request.Query, limit, request.Filters)
	if err != nil {
		if errors.Is(err, search.ErrInvalidTopK) {
			return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"top_k": topK})
		}
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"path": request.Path})
	}
	fuzzy, err := store.FuzzyHitsWithFilters(ctx, root, request.Query, limit, request.Filters)
	if err != nil {
		if errors.Is(err, sqlitestore.ErrSearchIndexUnavailable) {
			return failure(contractv1.ErrInvalidRequest,
				"search index is unavailable; run: kumonosu rebuild "+request.Path,
				map[string]any{"path": request.Path})
		}
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"path": request.Path})
	}
	hybrid := search.Hybrid(keyword, lexical, fuzzy, limit)
	response := contractv1.SearchResponse{
		Query:   request.Query,
		Mode:    contractv1.SearchHybrid,
		TopK:    topK,
		Filters: request.Filters,
		Keyword: keyword,
		Fuzzy:   fuzzy,
		Hybrid:  hybrid,
		Lexical: lexical,
	}
	if err := e.applyRerank(ctx, request, &response); err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{
			"extension": request.Rerank,
		})
	}
	if err := e.applyScorerFromStore(ctx, request, store, &response); err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{
			"scorer": request.Scorer,
		})
	}
	return success(response)
}

func validateFilters(filters []contractv1.SearchFilter) error {
	_, err := search.NewFilterSet(filters)
	return err
}
