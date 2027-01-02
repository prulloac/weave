package search

import (
	"errors"
	"sort"
	"strings"
	"unicode/utf8"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

const (
	defaultTopK    = 10
	maxTopK        = 100
	fuzzyThreshold = 0.55
	fieldThreshold = 0.05
	keywordExact   = 1.0
	keywordPrefix  = 0.75
	// legacyKeywordWeight and legacyFuzzyWeight preserve the auxiliary hybrid
	// list returned by explicit keyword and fuzzy modes; hybrid/default mode
	// uses the calibrated weights in hybrid_bm25.go.
	legacyKeywordWeight = 0.50
	legacyFuzzyWeight   = 0.50
	fieldWeightSum      = 1.90

	// FuzzyThreshold is the minimum token similarity for a fuzzy candidate.
	FuzzyThreshold = fuzzyThreshold
	// FuzzyFieldThreshold is the minimum weighted field score for a matched field.
	FuzzyFieldThreshold = fieldThreshold
	// FuzzyFieldWeightSum normalizes weighted field scores.
	FuzzyFieldWeightSum = fieldWeightSum
)

var (
	ErrInvalidTopK = errors.New("top_k must be between 1 and 100")
	ErrInvalidMode = errors.New("unknown search mode")
	// ErrBM25RequiresStorage is returned by the in-memory search path.
	ErrBM25RequiresStorage = errors.New("bm25 requires persistent storage")
)

var fuzzyWeights = map[contractv1.SearchField]float64{
	contractv1.FieldTitle:       1.00,
	contractv1.FieldDescription: 0.60,
	contractv1.FieldBody:        0.30,
}

// Search runs the keyword, fuzzy and hybrid dimensions.
func Search(
	index *Index,
	query string,
	mode contractv1.SearchMode,
	topK int,
) (contractv1.SearchResponse, error) {
	return SearchWithFilters(index, query, mode, topK, nil)
}

// SearchWithFilters runs the keyword, fuzzy and hybrid dimensions with metadata filters applied
// before the top-K cut.
func SearchWithFilters(
	index *Index,
	query string,
	mode contractv1.SearchMode,
	topK int,
	filters []contractv1.SearchFilter,
) (contractv1.SearchResponse, error) {
	return SearchWithFiltersAndKeywordGroups(index, query, mode, topK, filters, nil)
}

// SearchWithFiltersAndKeywordGroups runs a filtered search with keyword groups supplied by a caller.
// Each group is one AND position; the terms inside a group are alternatives (OR). A nil groups slice
// keeps the built-in tokenizer.
func SearchWithFiltersAndKeywordGroups(
	index *Index,
	query string,
	mode contractv1.SearchMode,
	topK int,
	filters []contractv1.SearchFilter,
	groups [][]string,
) (contractv1.SearchResponse, error) {
	filterSet, err := NewFilterSet(filters)
	if err != nil {
		return contractv1.SearchResponse{}, err
	}
	if mode == "" {
		mode = contractv1.SearchHybrid
	}
	switch mode {
	case contractv1.SearchKeyword, contractv1.SearchFuzzy, contractv1.SearchHybrid:
	case contractv1.SearchBM25:
		return contractv1.SearchResponse{}, ErrBM25RequiresStorage
	default:
		return contractv1.SearchResponse{}, ErrInvalidMode
	}

	if topK == 0 {
		topK = defaultTopK
	}
	if topK < 1 || topK > maxTopK {
		return contractv1.SearchResponse{}, ErrInvalidTopK
	}

	response := contractv1.SearchResponse{
		Query:   query,
		Mode:    mode,
		TopK:    topK,
		Filters: filters,
		Keyword: []contractv1.KeywordHit{},
		Fuzzy:   []contractv1.FuzzyHit{},
		Hybrid:  []contractv1.HybridHit{},
	}
	tokens := Tokenize(query)
	if len(groups) == 0 {
		groups = make([][]string, 0, len(tokens))
		for _, token := range tokens {
			groups = append(groups, []string{token})
		}
	}
	if len(tokens) == 0 && len(groups) == 0 {
		return response, nil
	}

	keywordHits := keywordSearch(index, groups, topK, filterSet)
	fuzzyHits := fuzzySearch(index, tokens, topK, filterSet)
	response.Keyword = keywordHits
	response.Fuzzy = fuzzyHits
	if mode == contractv1.SearchHybrid {
		response.Hybrid = Hybrid(keywordHits, nil, fuzzyHits, topK)
	} else {
		response.Hybrid = legacyHybridSearch(index, keywordHits, fuzzyHits, topK)
	}
	return response, nil
}

func keywordSearch(index *Index, queryGroups [][]string, topK int, filters FilterSet) []contractv1.KeywordHit {
	scores := make([]map[int]float64, len(queryGroups))
	origins := make([]map[int]string, len(queryGroups))
	candidates := make(map[int]bool)

	for queryPosition, queryGroup := range queryGroups {
		scores[queryPosition] = make(map[int]float64)
		origins[queryPosition] = make(map[int]string)

		for _, queryToken := range queryGroup {
			for token, postings := range index.KeywordPostings {
				score, _ := keywordTokenScore(queryToken, token)
				if score == 0 {
					continue
				}

				for documentIndex := range postings {
					if score > scores[queryPosition][documentIndex] {
						scores[queryPosition][documentIndex] = score
						origins[queryPosition][documentIndex] = index.Documents[documentIndex].KeywordOrigin[token]
					}
				}
			}
		}

		if queryPosition == 0 {
			for documentIndex := range scores[queryPosition] {
				candidates[documentIndex] = true
			}
		} else {
			for documentIndex := range candidates {
				if _, exists := scores[queryPosition][documentIndex]; !exists {
					delete(candidates, documentIndex)
				}
			}
		}
		if len(candidates) == 0 {
			return []contractv1.KeywordHit{}
		}
	}

	results := make([]contractv1.KeywordHit, 0, len(candidates))
	for documentIndex := range candidates {
		total := 0.0
		matched := make(map[string]bool)
		for queryPosition := range queryGroups {
			total += scores[queryPosition][documentIndex]
			if origin := origins[queryPosition][documentIndex]; origin != "" {
				matched[origin] = true
			}
		}
		document := index.Documents[documentIndex]
		if !filters.Match(FilterMeta{
			Type:     document.Type,
			Status:   document.Status,
			Tags:     document.Tags,
			Keywords: document.Keywords,
		}) {
			continue
		}
		results = append(results, contractv1.KeywordHit{
			ID:              document.ID,
			Title:           document.Title,
			Path:            document.Path,
			Type:            document.Type,
			Keywords:        document.Keywords,
			MatchedKeywords: sortedKeys(matched),
			Score:           RoundScore(total / float64(len(queryGroups))),
		})
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].Score != results[j].Score {
			return results[i].Score > results[j].Score
		}
		return results[i].ID < results[j].ID
	})
	if len(results) > topK {
		results = results[:topK]
	}
	return results
}

func fuzzySearch(index *Index, queryTokens []string, topK int, filters FilterSet) []contractv1.FuzzyHit {
	fieldScores := make([]map[int][]float64, len(Fields))
	bodyTokens := make(map[int][]string)
	for position := range Fields {
		fieldScores[position] = make(map[int][]float64)
	}

	for fieldPosition, field := range Fields {
		for queryPosition, queryToken := range queryTokens {
			candidates := fuzzyCandidates(index, field, queryToken)
			for token := range candidates {
				similarity := tokenSimilarity(queryToken, token)
				if similarity < fuzzyThreshold {
					continue
				}
				for _, rawIndex := range index.TokenPostings[field][token] {
					documentIndex := int(rawIndex)
					values := fieldScores[fieldPosition][documentIndex]
					if len(values) == 0 {
						values = make([]float64, len(queryTokens))
					}
					if similarity > values[queryPosition] {
						values[queryPosition] = similarity
						if field == contractv1.FieldBody {
							bodyValues := bodyTokens[documentIndex]
							if len(bodyValues) == 0 {
								bodyValues = make([]string, len(queryTokens))
							}
							bodyValues[queryPosition] = token
							bodyTokens[documentIndex] = bodyValues
						}
					}
					fieldScores[fieldPosition][documentIndex] = values
				}
			}
		}
	}

	seen := make(map[int]bool)
	for fieldPosition := range Fields {
		for documentIndex := range fieldScores[fieldPosition] {
			seen[documentIndex] = true
		}
	}

	type scoredFuzzy struct {
		hit      contractv1.FuzzyHit
		document int
		body     bool
	}
	scored := make([]scoredFuzzy, 0, len(seen))
	for documentIndex := range seen {
		weighted := 0.0
		fieldValues := make(map[contractv1.SearchField]float64, len(Fields))
		for fieldPosition, field := range Fields {
			values := fieldScores[fieldPosition][documentIndex]
			fieldScore := 0.0
			if len(values) > 0 {
				for _, value := range values {
					fieldScore += value
				}
				fieldScore /= float64(len(queryTokens))
			}
			fieldValues[field] = fieldScore
			weighted += fieldScore * fuzzyWeights[field]
		}
		weighted /= fieldWeightSum
		if weighted <= 0 {
			continue
		}

		matchedFields := make([]contractv1.SearchField, 0, len(Fields))
		for _, field := range Fields {
			if fieldValues[field]*fuzzyWeights[field]/fieldWeightSum > fieldThreshold {
				matchedFields = append(matchedFields, field)
			}
		}
		sort.Slice(matchedFields, func(i, j int) bool {
			return matchedFields[i] < matchedFields[j]
		})

		document := index.Documents[documentIndex]
		if !filters.Match(FilterMeta{
			Type:     document.Type,
			Status:   document.Status,
			Tags:     document.Tags,
			Keywords: document.Keywords,
		}) {
			continue
		}
		hit := contractv1.FuzzyHit{
			ID:            document.ID,
			Title:         document.Title,
			Path:          document.Path,
			Type:          document.Type,
			Score:         RoundScore(weighted),
			MatchedFields: matchedFields,
		}
		scored = append(scored, scoredFuzzy{
			hit:      hit,
			document: documentIndex,
			body:     fieldValues[contractv1.FieldBody] > 0,
		})
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].hit.Score != scored[j].hit.Score {
			return scored[i].hit.Score > scored[j].hit.Score
		}
		return scored[i].hit.ID < scored[j].hit.ID
	})
	if len(scored) > topK {
		scored = scored[:topK]
	}
	results := make([]contractv1.FuzzyHit, 0, len(scored))
	for _, item := range scored {
		hit := item.hit
		if item.body {
			hit.Snippet = snippet(StripMarkdown(index.Documents[item.document].body), bodyTokens[item.document])
		}
		results = append(results, hit)
	}
	return results
}

func fuzzyCandidates(index *Index, field contractv1.SearchField, queryToken string) map[string]bool {
	candidates := make(map[string]bool)
	if utf8.RuneCountInString(queryToken) < 3 {
		for token := range index.TokenPostings[field] {
			if token == queryToken || strings.HasPrefix(token, queryToken) {
				candidates[token] = true
			}
		}
		return candidates
	}

	if _, ok := index.TokenPostings[field][queryToken]; ok {
		candidates[queryToken] = true
	}
	if len(index.TrigramIndex[field]) == 0 {
		for token := range index.TokenPostings[field] {
			candidates[token] = true
		}
		return candidates
	}
	for _, trigram := range trigrams(queryToken) {
		for token := range index.TrigramIndex[field][trigram] {
			candidates[token] = true
		}
	}
	return candidates
}

func legacyHybridSearch(
	index *Index,
	keywordHits []contractv1.KeywordHit,
	fuzzyHits []contractv1.FuzzyHit,
	topK int,
) []contractv1.HybridHit {
	keywordByID := make(map[string]contractv1.KeywordHit, len(keywordHits))
	fuzzyByID := make(map[string]contractv1.FuzzyHit, len(fuzzyHits))
	ids := make(map[string]bool)

	for _, hit := range keywordHits {
		keywordByID[hit.ID] = hit
		ids[hit.ID] = true
	}
	for _, hit := range fuzzyHits {
		fuzzyByID[hit.ID] = hit
		ids[hit.ID] = true
	}

	documentByID := make(map[string]Document, len(index.Documents))
	for _, document := range index.Documents {
		documentByID[document.ID] = document
	}

	results := make([]contractv1.HybridHit, 0, len(ids))
	for id := range ids {
		keywordHit, hasKeyword := keywordByID[id]
		fuzzyHit, hasFuzzy := fuzzyByID[id]
		keywordScore := 0.0
		fuzzyScore := 0.0
		if hasKeyword {
			keywordScore = keywordHit.Score
		}
		if hasFuzzy {
			fuzzyScore = fuzzyHit.Score
		}
		document := documentByID[id]

		hit := contractv1.HybridHit{
			ID:              id,
			Title:           document.Title,
			Path:            document.Path,
			Type:            document.Type,
			KeywordScore:    keywordScore,
			FuzzyScore:      fuzzyScore,
			TotalScore:      RoundScore(legacyKeywordWeight*keywordScore + legacyFuzzyWeight*fuzzyScore),
			MatchedKeywords: []string{},
			MatchedFields:   []contractv1.SearchField{},
		}
		if hasKeyword {
			hit.MatchedKeywords = keywordHit.MatchedKeywords
		}
		if hasFuzzy {
			hit.MatchedFields = fuzzyHit.MatchedFields
			hit.Snippet = fuzzyHit.Snippet
		}
		results = append(results, hit)
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].TotalScore != results[j].TotalScore {
			return results[i].TotalScore > results[j].TotalScore
		}
		if results[i].FuzzyScore != results[j].FuzzyScore {
			return results[i].FuzzyScore > results[j].FuzzyScore
		}
		if results[i].KeywordScore != results[j].KeywordScore {
			return results[i].KeywordScore > results[j].KeywordScore
		}
		return results[i].ID < results[j].ID
	})
	if len(results) > topK {
		results = results[:topK]
	}
	return results
}

// FuzzyFieldWeight returns the ranking weight for one field.
func FuzzyFieldWeight(field contractv1.SearchField) float64 {
	return fuzzyWeights[field]
}

// Snippet returns a short body excerpt around the matched terms.
func Snippet(body string, terms []string) *string {
	return snippet(body, terms)
}

// CombineHybrid merges keyword and fuzzy hits for the auxiliary hybrid list of
// explicit keyword/fuzzy modes using the legacy 0.5/0.5 formula. Hybrid and
// default search use Hybrid instead.
func CombineHybrid(
	keywordHits []contractv1.KeywordHit,
	fuzzyHits []contractv1.FuzzyHit,
	topK int,
) []contractv1.HybridHit {
	type identity struct {
		title string
		path  string
		kind  string
	}
	keywordByID := make(map[string]contractv1.KeywordHit, len(keywordHits))
	fuzzyByID := make(map[string]contractv1.FuzzyHit, len(fuzzyHits))
	identities := make(map[string]identity)
	for _, hit := range keywordHits {
		keywordByID[hit.ID] = hit
		identities[hit.ID] = identity{hit.Title, hit.Path, hit.Type}
	}
	for _, hit := range fuzzyHits {
		fuzzyByID[hit.ID] = hit
		if _, exists := identities[hit.ID]; !exists {
			identities[hit.ID] = identity{hit.Title, hit.Path, hit.Type}
		}
	}
	results := make([]contractv1.HybridHit, 0, len(identities))
	for id, identity := range identities {
		keywordHit, hasKeyword := keywordByID[id]
		fuzzyHit, hasFuzzy := fuzzyByID[id]
		keywordScore := 0.0
		if hasKeyword {
			keywordScore = keywordHit.Score
		}
		fuzzyScore := 0.0
		if hasFuzzy {
			fuzzyScore = fuzzyHit.Score
		}
		hit := contractv1.HybridHit{
			ID:              id,
			Title:           identity.title,
			Path:            identity.path,
			Type:            identity.kind,
			KeywordScore:    keywordScore,
			FuzzyScore:      fuzzyScore,
			TotalScore:      RoundScore(legacyKeywordWeight*keywordScore + legacyFuzzyWeight*fuzzyScore),
			MatchedKeywords: []string{},
			MatchedFields:   []contractv1.SearchField{},
		}
		if hasKeyword {
			hit.MatchedKeywords = keywordHit.MatchedKeywords
		}
		if hasFuzzy {
			hit.MatchedFields = fuzzyHit.MatchedFields
			hit.Snippet = fuzzyHit.Snippet
		}
		results = append(results, hit)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].TotalScore != results[j].TotalScore {
			return results[i].TotalScore > results[j].TotalScore
		}
		if results[i].FuzzyScore != results[j].FuzzyScore {
			return results[i].FuzzyScore > results[j].FuzzyScore
		}
		if results[i].KeywordScore != results[j].KeywordScore {
			return results[i].KeywordScore > results[j].KeywordScore
		}
		return results[i].ID < results[j].ID
	})
	if topK <= 0 {
		topK = defaultTopK
	}
	if len(results) > topK {
		results = results[:topK]
	}
	return results
}

func snippet(body string, terms []string) *string {
	lowerBody := strings.ToLower(body)
	position := -1
	for _, term := range terms {
		if term == "" {
			continue
		}
		found := strings.Index(lowerBody, strings.ToLower(term))
		if found != -1 && (position == -1 || found < position) {
			position = found
		}
	}
	if position == -1 {
		return nil
	}

	start := max(0, position-40)
	end := min(len(body), start+120)
	var result string
	if start > 0 {
		result = "…" + body[start+1:end]
	} else {
		result = body[start:end]
	}
	if end < len(body) {
		result += "…"
	}
	return &result
}

func sortedKeys(values map[string]bool) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
