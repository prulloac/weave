package operations

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/extensions"
	"github.com/prulloac/kumonosu/engine/privacy"
	"github.com/prulloac/kumonosu/engine/search"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func (e *Executor) resolveProvider(root, name string) (privacy.Provider, error) {
	if root == "" {
		return nil, nil
	}
	return privacy.ResolveProviderWithWarnings(root, name, func(message string) {
		e.warn("%s", message)
	})
}

// providerFailureCode reports the failure code for an unresolved crypto provider.
func providerFailureCode(err error) contractv1.ErrorCode {
	switch {
	case errors.Is(err, extensions.ErrUntrusted):
		return contractv1.ErrExtensionUntrusted
	case errors.Is(err, extensions.ErrRequirementUnmet):
		return contractv1.ErrExtensionRequirement
	default:
		return contractv1.ErrPrivacyKey
	}
}

func (e *Executor) warn(format string, args ...any) {
	if e.Warn == nil {
		return
	}
	e.Warn(fmt.Sprintf(format, args...))
}

func (e *Executor) listExtensions(root string) contractv1.ExtensionList {
	discovered := extensions.Discover(root)
	result := contractv1.ExtensionList{
		Extensions:  make([]contractv1.ExtensionInfo, 0, len(discovered)),
		SearchPaths: extensionSearchPaths(root),
	}
	for _, extension := range discovered {
		result.Extensions = append(result.Extensions, contractv1.ExtensionInfo{
			Name:   extension.Name,
			Path:   extension.Path,
			Source: extension.Source,
		})
	}
	return result
}

func extensionSearchPaths(root string) []string {
	paths := make([]string, 0)
	if strings.TrimSpace(root) != "" {
		paths = append(paths, filepath.Join(root, ".kumonosu", "bin"))
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir != "" {
			paths = append(paths, dir)
		}
	}
	return paths
}

func extensionTimeout(request contractv1.OperationRequest) time.Duration {
	if request.TimeoutMS > 0 {
		return time.Duration(request.TimeoutMS) * time.Millisecond
	}
	return extensions.DefaultTimeout
}

// requireExtension selects an extension and enforces its requires entries before any invocation.
func (e *Executor) requireExtension(ctx context.Context, path, name string, timeout time.Duration) (extensions.Extension, error) {
	extension, warnings, err := extensions.Require(ctx, path, name, timeout)
	for _, warning := range warnings {
		e.warn("%s", warning)
	}
	return extension, err
}

func (e *Executor) newEnricher(ctx context.Context, store *sqlitestore.Store, request contractv1.OperationRequest, concepts []contractv1.OkfConcept) (sqlitestore.Enricher, extensions.Manifest, error) {
	if request.Enricher == "" {
		return nil, extensions.Manifest{}, nil
	}
	extension, err := e.requireExtension(ctx, request.Path, request.Enricher, extensionTimeout(request))
	if err != nil {
		return nil, extensions.Manifest{}, err
	}
	timeout := extensionTimeout(request)
	runner := extensions.Runner{Timeout: timeout}
	parallelism, err := enrichmentParallelism(request)
	if err != nil {
		return nil, extensions.Manifest{}, err
	}
	manifest, err := extensions.DescribeWithTimeout(ctx, extension, timeout)
	if err != nil {
		return func(ctx context.Context, concept contractv1.OkfConcept) (sqlitestore.EnrichmentApply, error) {
			return e.enrichOne(ctx, request.Path, extension, extensions.Manifest{}, runner, concept)
		}, extensions.Manifest{}, nil
	}
	applies, remaining := e.cachedEnrichmentApplies(ctx, store, request, extension, manifest, concepts)
	batch := manifest.SupportsCapability("batch")
	if batch || parallelism > 1 {
		invoked, errs := e.enrichmentResults(ctx, request.Path, extension, manifest, runner, remaining, parallelism, batch)
		for id, apply := range invoked {
			applies[id] = apply
		}
		return func(ctx context.Context, concept contractv1.OkfConcept) (sqlitestore.EnrichmentApply, error) {
			if itemErr := errs[concept.ID]; itemErr != nil {
				return sqlitestore.EnrichmentApply{}, itemErr
			}
			if apply, ok := applies[concept.ID]; ok {
				return apply, nil
			}
			return e.enrichOne(ctx, request.Path, extension, manifest, runner, concept)
		}, manifest, nil
	}
	return func(ctx context.Context, concept contractv1.OkfConcept) (sqlitestore.EnrichmentApply, error) {
		if apply, ok := applies[concept.ID]; ok {
			return apply, nil
		}
		return e.enrichOne(ctx, request.Path, extension, manifest, runner, concept)
	}, manifest, nil
}

func mergeKeywords(declared, inferred []string) []string {
	merged := make([]string, 0, len(declared)+len(inferred))
	seen := make(map[string]bool, len(declared)+len(inferred))
	for _, keyword := range append(append([]string{}, declared...), inferred...) {
		trimmed := strings.TrimSpace(keyword)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		merged = append(merged, trimmed)
	}
	return merged
}

func (e *Executor) applyRerank(
	ctx context.Context,
	request contractv1.OperationRequest,
	response *contractv1.SearchResponse,
) error {
	if request.Rerank == "" {
		return nil
	}
	extension, err := e.requireExtension(ctx, request.Path, request.Rerank, extensionTimeout(request))
	if err != nil {
		return err
	}
	mode := request.Mode
	if mode == "" {
		mode = contractv1.SearchHybrid
	}
	candidates := rerankCandidates(*response, mode)
	if len(candidates) == 0 {
		return nil
	}
	runner := extensions.Runner{Timeout: extensionTimeout(request)}
	scores, err := runner.Rerank(ctx, extension, extensions.RerankRequest{
		Query:      response.Query,
		Candidates: candidates,
	})
	if err != nil {
		e.warn("extension %s: %v", extension.Name, err)
		return nil
	}
	blendRerank(response, mode, scores)
	return nil
}

func rerankCandidates(response contractv1.SearchResponse, mode contractv1.SearchMode) []extensions.Candidate {
	switch mode {
	case contractv1.SearchKeyword:
		candidates := make([]extensions.Candidate, 0, len(response.Keyword))
		for _, hit := range response.Keyword {
			candidates = append(candidates, extensions.Candidate{ID: hit.ID, KeywordScore: hit.Score})
		}
		return candidates
	case contractv1.SearchFuzzy:
		candidates := make([]extensions.Candidate, 0, len(response.Fuzzy))
		for _, hit := range response.Fuzzy {
			candidates = append(candidates, extensions.Candidate{ID: hit.ID, FuzzyScore: hit.Score})
		}
		return candidates
	case contractv1.SearchBM25:
		candidates := make([]extensions.Candidate, 0, len(response.Lexical))
		for _, hit := range response.Lexical {
			candidates = append(candidates, extensions.Candidate{ID: hit.ID, LexicalScore: hit.Score})
		}
		return candidates
	default:
		candidates := make([]extensions.Candidate, 0, len(response.Hybrid))
		for _, hit := range response.Hybrid {
			candidates = append(candidates, extensions.Candidate{
				ID:           hit.ID,
				KeywordScore: hit.KeywordScore,
				LexicalScore: hit.LexicalScore,
				FuzzyScore:   hit.FuzzyScore,
			})
		}
		return candidates
	}
}

func blendRerank(
	response *contractv1.SearchResponse,
	mode contractv1.SearchMode,
	scores map[string]float64,
) {
	blend := func(core, rerank float64) float64 {
		return search.RoundScore(0.5*core + 0.5*rerank)
	}
	switch mode {
	case contractv1.SearchKeyword:
		for index := range response.Keyword {
			hit := &response.Keyword[index]
			score := scores[hit.ID]
			hit.Score = blend(hit.Score, score)
			hit.RerankScore = &score
		}
		sort.SliceStable(response.Keyword, func(i, j int) bool {
			if response.Keyword[i].Score != response.Keyword[j].Score {
				return response.Keyword[i].Score > response.Keyword[j].Score
			}
			return response.Keyword[i].ID < response.Keyword[j].ID
		})
	case contractv1.SearchFuzzy:
		for index := range response.Fuzzy {
			hit := &response.Fuzzy[index]
			score := scores[hit.ID]
			hit.Score = blend(hit.Score, score)
			hit.RerankScore = &score
		}
		sort.SliceStable(response.Fuzzy, func(i, j int) bool {
			if response.Fuzzy[i].Score != response.Fuzzy[j].Score {
				return response.Fuzzy[i].Score > response.Fuzzy[j].Score
			}
			return response.Fuzzy[i].ID < response.Fuzzy[j].ID
		})
	case contractv1.SearchBM25:
		for index := range response.Lexical {
			hit := &response.Lexical[index]
			score := scores[hit.ID]
			hit.Score = blend(hit.Score, score)
			hit.RerankScore = &score
		}
		sort.SliceStable(response.Lexical, func(i, j int) bool {
			if response.Lexical[i].Score != response.Lexical[j].Score {
				return response.Lexical[i].Score > response.Lexical[j].Score
			}
			return response.Lexical[i].ID < response.Lexical[j].ID
		})
	default:
		for index := range response.Hybrid {
			hit := &response.Hybrid[index]
			score := scores[hit.ID]
			hit.TotalScore = blend(hit.TotalScore, score)
			hit.RerankScore = &score
		}
		sort.SliceStable(response.Hybrid, func(i, j int) bool {
			if response.Hybrid[i].TotalScore != response.Hybrid[j].TotalScore {
				return response.Hybrid[i].TotalScore > response.Hybrid[j].TotalScore
			}
			return response.Hybrid[i].ID < response.Hybrid[j].ID
		})
	}
}
