package sqlite

import (
	"context"
	"sort"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/search"
)

// ExplainFuzzy returns fuzzy evidence for one target from persistent postings.
func (s *Store) ExplainFuzzy(
	ctx context.Context,
	root string,
	query string,
	target string,
) (contractv1.ExplainFuzzy, error) {
	root, err := normalizeRoot(root)
	if err != nil {
		return contractv1.ExplainFuzzy{}, err
	}
	if err := requireCurrentDerivedIndex(ctx, s.db, root); err != nil {
		return contractv1.ExplainFuzzy{}, err
	}
	queryTokens := search.Tokenize(query)
	if len(queryTokens) == 0 {
		return contractv1.ExplainFuzzy{}, search.ErrEmptyQuery
	}
	data, err := s.loadFuzzyQuery(ctx, root, queryTokens)
	if err != nil {
		return contractv1.ExplainFuzzy{}, err
	}
	documentIndex := sort.SearchStrings(data.ids, target)
	if documentIndex >= len(data.ids) || data.ids[documentIndex] != target {
		return contractv1.ExplainFuzzy{}, search.ErrConceptNotFound
	}
	return s.explainFuzzyFromData(ctx, root, data, target, documentIndex)
}

func (s *Store) explainFuzzyFromData(
	ctx context.Context,
	root string,
	data *fuzzyQueryData,
	target string,
	documentIndex int,
) (contractv1.ExplainFuzzy, error) {
	fields := []contractv1.SearchField{
		contractv1.FieldTitle,
		contractv1.FieldDescription,
		contractv1.FieldBody,
	}
	targetIndex := int32(documentIndex)
	fieldScores := make([]float64, len(fields))
	fieldTokens := make([][]string, len(fields))
	evidence := make([]contractv1.ExplainFuzzyToken, 0)
	for fieldIndex, field := range fields {
		values := make([]float64, len(data.queryTokens))
		tokens := make([]string, len(data.queryTokens))
		for position, queryToken := range data.queryTokens {
			bestSimilarity := 0.0
			bestToken := ""
			for token, similarities := range data.sims[string(field)] {
				similarity := similarities[position]
				if similarity == 0 || similarity <= bestSimilarity {
					continue
				}
				if !containsPosting(data.postings[string(field)][token], targetIndex) {
					continue
				}
				bestSimilarity = similarity
				bestToken = token
			}
			values[position] = bestSimilarity
			tokens[position] = bestToken
			if bestSimilarity > 0 {
				evidence = append(evidence, contractv1.ExplainFuzzyToken{
					QueryToken:   queryToken,
					MatchedToken: bestToken,
					Field:        field,
					Similarity:   search.RoundScore(bestSimilarity),
				})
			}
		}
		fieldTokens[fieldIndex] = tokens
		score := 0.0
		for _, value := range values {
			score += value
		}
		fieldScores[fieldIndex] = score / float64(len(data.queryTokens))
	}

	explainFields := make([]contractv1.ExplainFuzzyField, 0, len(fields))
	matchedFields := make([]contractv1.SearchField, 0, len(fields))
	weighted := 0.0
	for index, field := range fields {
		contribution := fieldScores[index] * search.FuzzyFieldWeight(field) / search.FuzzyFieldWeightSum
		weighted += contribution
		explainFields = append(explainFields, contractv1.ExplainFuzzyField{
			Field:        field,
			Score:        search.RoundScore(fieldScores[index]),
			Weight:       search.FuzzyFieldWeight(field),
			Contribution: search.RoundScore(contribution),
		})
		if contribution > search.FuzzyFieldThreshold {
			matchedFields = append(matchedFields, field)
		}
	}
	sort.Slice(matchedFields, func(i, j int) bool {
		return matchedFields[i] < matchedFields[j]
	})
	sort.Slice(evidence, func(i, j int) bool {
		if evidence[i].QueryToken != evidence[j].QueryToken {
			return evidence[i].QueryToken < evidence[j].QueryToken
		}
		if evidence[i].Field != evidence[j].Field {
			return evidence[i].Field < evidence[j].Field
		}
		return evidence[i].MatchedToken < evidence[j].MatchedToken
	})

	var snippet *string
	if fieldScores[2] > 0 {
		body, err := s.searchBodyText(ctx, root, target)
		if err != nil {
			return contractv1.ExplainFuzzy{}, err
		}
		snippet = search.Snippet(body, fieldTokens[2])
	}
	return contractv1.ExplainFuzzy{
		Score:         search.RoundScore(weighted),
		MatchedFields: matchedFields,
		Fields:        explainFields,
		Tokens:        evidence,
		Snippet:       snippet,
	}, nil
}

func containsPosting(postings []int32, target int32) bool {
	index := sort.Search(len(postings), func(i int) bool {
		return postings[i] >= target
	})
	return index < len(postings) && postings[index] == target
}
