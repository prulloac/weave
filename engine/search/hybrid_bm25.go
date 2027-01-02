package search

import (
	"sort"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

// Hybrid ranking weights from ADR 0024 and specs/hybrid-search-keyword.md.
// Each component score is normalized to [0,1] by its dedicated search mode;
// the hybrid total is a deterministic weighted blend of keyword, normalized
// BM25 lexical and fuzzy scores. Change these constants only with calibration
// corpus and baseline updates.
const (
	HybridKeywordWeight = 0.20
	HybridLexicalWeight = 0.40
	HybridFuzzyWeight   = 0.40
)

// Hybrid combines keyword, normalized BM25 lexical and fuzzy hits into one
// deterministic ranking. Candidates are the union of the three lists,
// deduplicated by document ID and ordered by total score descending then ID
// ascending. The lexical list may be nil for in-memory callers without BM25.
func Hybrid(
	keywordHits []contractv1.KeywordHit,
	lexicalHits []contractv1.LexicalHit,
	fuzzyHits []contractv1.FuzzyHit,
	topK int,
) []contractv1.HybridHit {
	if topK <= 0 {
		topK = defaultTopK
	}
	if topK > maxTopK {
		topK = maxTopK
	}

	keywordByID := make(map[string]contractv1.KeywordHit, len(keywordHits))
	lexicalByID := make(map[string]contractv1.LexicalHit, len(lexicalHits))
	fuzzyByID := make(map[string]contractv1.FuzzyHit, len(fuzzyHits))
	ids := make(map[string]bool, len(keywordHits)+len(lexicalHits)+len(fuzzyHits))
	for _, hit := range keywordHits {
		keywordByID[hit.ID] = hit
		ids[hit.ID] = true
	}
	for _, hit := range lexicalHits {
		lexicalByID[hit.ID] = hit
		ids[hit.ID] = true
	}
	for _, hit := range fuzzyHits {
		fuzzyByID[hit.ID] = hit
		ids[hit.ID] = true
	}

	results := make([]contractv1.HybridHit, 0, len(ids))
	for id := range ids {
		keywordHit, hasKeyword := keywordByID[id]
		lexicalHit, hasLexical := lexicalByID[id]
		fuzzyHit, hasFuzzy := fuzzyByID[id]

		keywordScore := 0.0
		if hasKeyword {
			keywordScore = keywordHit.Score
		}
		lexicalScore := 0.0
		if hasLexical {
			lexicalScore = lexicalHit.Score
		}
		fuzzyScore := 0.0
		if hasFuzzy {
			fuzzyScore = fuzzyHit.Score
		}

		title, path, docType := "", "", ""
		switch {
		case hasKeyword:
			title, path, docType = keywordHit.Title, keywordHit.Path, keywordHit.Type
		case hasLexical:
			title, path, docType = lexicalHit.Title, lexicalHit.Path, lexicalHit.Type
		case hasFuzzy:
			title, path, docType = fuzzyHit.Title, fuzzyHit.Path, fuzzyHit.Type
		}

		hit := contractv1.HybridHit{
			ID:              id,
			Title:           title,
			Path:            path,
			Type:            docType,
			KeywordScore:    keywordScore,
			LexicalScore:    lexicalScore,
			FuzzyScore:      fuzzyScore,
			TotalScore:      hybridTotal(keywordScore, lexicalScore, fuzzyScore),
			MatchedKeywords: []string{},
			MatchedFields:   []contractv1.SearchField{},
		}
		if hasKeyword {
			if keywordHit.MatchedKeywords != nil {
				hit.MatchedKeywords = keywordHit.MatchedKeywords
			}
		}
		if hasFuzzy {
			if fuzzyHit.MatchedFields != nil {
				hit.MatchedFields = fuzzyHit.MatchedFields
			}
			hit.Snippet = fuzzyHit.Snippet
		}
		results = append(results, hit)
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].TotalScore != results[j].TotalScore {
			return results[i].TotalScore > results[j].TotalScore
		}
		return results[i].ID < results[j].ID
	})
	if len(results) > topK {
		results = results[:topK]
	}
	return results
}

func hybridTotal(keywordScore, lexicalScore, fuzzyScore float64) float64 {
	return RoundScore(
		HybridKeywordWeight*keywordScore +
			HybridLexicalWeight*lexicalScore +
			HybridFuzzyWeight*fuzzyScore,
	)
}

// HybridBM25 combines normalized BM25 and fuzzy scores without a keyword
// component. It delegates to Hybrid so ordering and normalization stay shared.
func HybridBM25(
	lexical []contractv1.LexicalHit,
	fuzzy []contractv1.FuzzyHit,
	topK int,
) []contractv1.HybridHit {
	return Hybrid(nil, lexical, fuzzy, topK)
}
