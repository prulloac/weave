package sqlite

import (
	"context"
	"sort"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/search"
)

// HybridExplanation is the shared persistent evidence for one hybrid explain.
type HybridExplanation struct {
	Target  string
	Rank    int
	Keyword contractv1.ExplainKeyword
	Lexical contractv1.ExplainLexical
	Fuzzy   contractv1.ExplainFuzzy
}

// ExplainHybrid computes the hybrid top-K ranking once and reuses its keyword,
// lexical and fuzzy data to explain the target document.
func (s *Store) ExplainHybrid(
	ctx context.Context,
	root string,
	query string,
	topK int,
	target string,
) (HybridExplanation, error) {
	root, err := normalizeRoot(root)
	if err != nil {
		return HybridExplanation{}, err
	}
	lexical, err := s.SearchBM25(ctx, root, query, topK)
	if err != nil {
		return HybridExplanation{}, err
	}
	effectiveTopK := topK
	if effectiveTopK == 0 {
		effectiveTopK = 10
	}
	keywordHits, err := s.KeywordHitsWithFilters(ctx, root, query, effectiveTopK, nil)
	if err != nil {
		return HybridExplanation{}, err
	}
	queryGroups, err := s.queryGroups(ctx, query)
	if err != nil {
		return HybridExplanation{}, err
	}

	queryTokens := search.Tokenize(query)
	var data *fuzzyQueryData
	fuzzyHits := []contractv1.FuzzyHit{}
	if len(queryTokens) > 0 {
		data, err = s.loadFuzzyQuery(ctx, root, queryTokens)
		if err != nil {
			return HybridExplanation{}, err
		}
		fuzzyHits, err = s.fuzzyHitsFromData(ctx, root, data, effectiveTopK, search.FilterSet{})
		if err != nil {
			return HybridExplanation{}, err
		}
	}

	hybrid := search.Hybrid(keywordHits, lexical, fuzzyHits, effectiveTopK)
	resolvedTarget := target
	rank := 0
	if resolvedTarget == "" {
		if len(hybrid) == 0 {
			return HybridExplanation{}, search.ErrNoResult
		}
		resolvedTarget = hybrid[0].ID
		rank = 1
	} else {
		for index, hit := range hybrid {
			if hit.ID == resolvedTarget {
				rank = index + 1
				break
			}
		}
	}

	lexicalExplanation, err := s.explainBM25WithHits(
		ctx, root, query, effectiveTopK, resolvedTarget, lexical, true,
	)
	if err != nil {
		return HybridExplanation{Target: resolvedTarget}, err
	}
	if data == nil {
		return HybridExplanation{Target: resolvedTarget, Rank: rank}, search.ErrEmptyQuery
	}
	documentIndex := sort.SearchStrings(data.ids, resolvedTarget)
	if documentIndex >= len(data.ids) || data.ids[documentIndex] != resolvedTarget {
		return HybridExplanation{Target: resolvedTarget}, search.ErrConceptNotFound
	}
	fuzzyExplanation, err := s.explainFuzzyFromData(ctx, root, data, resolvedTarget, documentIndex)
	if err != nil {
		return HybridExplanation{Target: resolvedTarget}, err
	}
	keywordExplanation, err := s.explainKeywordFromGroups(ctx, root, queryGroups, resolvedTarget)
	if err != nil {
		return HybridExplanation{Target: resolvedTarget}, err
	}
	return HybridExplanation{
		Target:  resolvedTarget,
		Rank:    rank,
		Keyword: keywordExplanation,
		Lexical: lexicalExplanation.Lexical,
		Fuzzy:   fuzzyExplanation,
	}, nil
}
