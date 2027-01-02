package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/search"
)

// ErrSearchIndexUnavailable is retained for callers that still recognize the
// legacy in-memory fallback signal. Persistent reads no longer return it;
// outdated or incomplete indexes return ErrIndexIncomplete instead.
var ErrSearchIndexUnavailable = errors.New("persistent search index unavailable")

type searchDocument struct {
	ID    string
	Title string
	Path  string
	Type  string
}

// fuzzyQueryData holds the persistent vocabulary, candidate similarities and
// candidate postings needed by fuzzy search and explanation.
type fuzzyQueryData struct {
	queryTokens   []string
	ids           []string
	sims          map[string]map[string][]float64
	postings      map[string]map[string][]int32
	hasVocabulary bool
}

// FuzzyHits answers a fuzzy query from persistent token postings.
func (s *Store) FuzzyHits(
	ctx context.Context,
	root string,
	query string,
	topK int,
) ([]contractv1.FuzzyHit, error) {
	return s.FuzzyHitsWithFilters(ctx, root, query, topK, nil)
}

// FuzzyHitsWithFilters answers a fuzzy query and applies filters before the top-K cut.
func (s *Store) FuzzyHitsWithFilters(
	ctx context.Context,
	root string,
	query string,
	topK int,
	filters []contractv1.SearchFilter,
) ([]contractv1.FuzzyHit, error) {
	filterSet, err := search.NewFilterSet(filters)
	if err != nil {
		return nil, err
	}
	root, err = normalizeRoot(root)
	if err != nil {
		return nil, err
	}
	if err := requireCurrentDerivedIndex(ctx, s.db, root); err != nil {
		return nil, err
	}
	if topK <= 0 {
		topK = 10
	}
	if topK > 100 {
		topK = 100
	}
	queryTokens := search.Tokenize(query)
	if len(queryTokens) == 0 {
		return []contractv1.FuzzyHit{}, nil
	}
	data, err := s.loadFuzzyQuery(ctx, root, queryTokens)
	if err != nil {
		return nil, err
	}
	return s.fuzzyHitsFromData(ctx, root, data, topK, filterSet)
}

func (s *Store) loadFuzzyQuery(
	ctx context.Context,
	root string,
	queryTokens []string,
) (*fuzzyQueryData, error) {
	ids, err := s.searchDocumentIDs(ctx, root)
	if err != nil {
		return nil, err
	}
	vocabulary, err := s.searchVocabulary(ctx, root)
	if err != nil {
		return nil, err
	}
	data := &fuzzyQueryData{
		queryTokens:   queryTokens,
		ids:           ids,
		sims:          make(map[string]map[string][]float64),
		postings:      make(map[string]map[string][]int32),
		hasVocabulary: len(vocabulary) > 0,
	}
	if !data.hasVocabulary {
		return data, nil
	}

	profiles := make([]search.TokenProfile, len(queryTokens))
	for position, token := range queryTokens {
		profiles[position] = search.NewTokenProfile(token)
	}
	// The same token text scores identically in every field, so share the
	// vector across fields instead of re-running similarity per column.
	similarityCache := make(map[string][]float64)
	fields := []contractv1.SearchField{
		contractv1.FieldTitle,
		contractv1.FieldDescription,
		contractv1.FieldBody,
	}
	for _, field := range fields {
		candidates := make(map[string][]float64)
		for _, token := range vocabulary[string(field)] {
			values, cached := similarityCache[token]
			if !cached {
				values = fuzzyTokenSimilarities(profiles, token)
				similarityCache[token] = values
			}
			if values != nil {
				candidates[token] = values
			}
		}
		data.sims[string(field)] = candidates
	}
	data.postings, err = s.searchPostingsFor(ctx, root, data.sims)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func fuzzyTokenSimilarities(profiles []search.TokenProfile, token string) []float64 {
	var values []float64
	for position := range profiles {
		similarity := profiles[position].Similarity(token)
		if similarity < search.FuzzyThreshold {
			continue
		}
		if values == nil {
			values = make([]float64, len(profiles))
		}
		if similarity > values[position] {
			values[position] = similarity
		}
	}
	return values
}

type scoredFuzzyHit struct {
	hit         contractv1.FuzzyHit
	documentIdx int
	bodyMatch   bool
}

func (s *Store) fuzzyHitsFromData(
	ctx context.Context,
	root string,
	data *fuzzyQueryData,
	topK int,
	filterSet search.FilterSet,
) ([]contractv1.FuzzyHit, error) {
	fields := []contractv1.SearchField{
		contractv1.FieldTitle,
		contractv1.FieldDescription,
		contractv1.FieldBody,
	}
	fieldValues, bodyTokens := scoreFuzzyFields(data, fields)
	var metadata map[string]search.FilterMeta
	if !filterSet.Empty() {
		var err error
		metadata, err = s.searchMetadata(ctx, root)
		if err != nil {
			return nil, err
		}
	}

	scored := make([]scoredFuzzyHit, 0, len(data.ids))
	for documentIndex := range data.ids {
		weighted := 0.0
		values := make([]float64, len(fields))
		for fieldIndex, field := range fields {
			value := fieldValues[fieldIndex][documentIndex]
			values[fieldIndex] = value
			weighted += value * search.FuzzyFieldWeight(field)
		}
		weighted /= search.FuzzyFieldWeightSum
		if weighted <= 0 {
			continue
		}
		id := data.ids[documentIndex]
		if !filterSet.Empty() && !filterSet.Match(metadata[id]) {
			continue
		}
		matchedFields := make([]contractv1.SearchField, 0, len(fields))
		for fieldIndex, field := range fields {
			if values[fieldIndex]*search.FuzzyFieldWeight(field)/search.FuzzyFieldWeightSum > search.FuzzyFieldThreshold {
				matchedFields = append(matchedFields, field)
			}
		}
		sort.Slice(matchedFields, func(i, j int) bool {
			return matchedFields[i] < matchedFields[j]
		})
		scored = append(scored, scoredFuzzyHit{
			hit: contractv1.FuzzyHit{
				ID:            id,
				Score:         search.RoundScore(weighted),
				MatchedFields: matchedFields,
			},
			documentIdx: documentIndex,
			bodyMatch:   values[2] > 0,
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
		document, err := s.searchDocument(ctx, root, hit.ID)
		if err != nil {
			return nil, err
		}
		hit.Title = document.Title
		hit.Path = document.Path
		hit.Type = document.Type
		if item.bodyMatch && len(bodyTokens) > 0 {
			terms := make([]string, len(data.queryTokens))
			for position := range terms {
				if position < len(bodyTokens) && bodyTokens[position] != nil {
					terms[position] = bodyTokens[position][item.documentIdx]
				}
			}
			body, err := s.searchBodyText(ctx, root, hit.ID)
			if err != nil {
				return nil, err
			}
			hit.Snippet = search.Snippet(body, terms)
		}
		results = append(results, hit)
	}
	return results, nil
}

func scoreFuzzyFields(
	data *fuzzyQueryData,
	fields []contractv1.SearchField,
) ([3][]float64, [][]string) {
	documentCount := len(data.ids)
	queryCount := len(data.queryTokens)
	var fieldValues [3][]float64
	bodyTokens := make([][]string, queryCount)
	for fieldIndex, field := range fields {
		totals := make([]float64, documentCount)
		fieldCandidates := data.sims[string(field)]
		fieldPostings := data.postings[string(field)]
		for position := 0; position < queryCount; position++ {
			best := make([]float64, documentCount)
			var tokensAtPosition []string
			if field == contractv1.FieldBody {
				tokensAtPosition = make([]string, documentCount)
				bodyTokens[position] = tokensAtPosition
			}
			for token, values := range fieldCandidates {
				similarity := values[position]
				if similarity == 0 {
					continue
				}
				for _, rawIndex := range fieldPostings[token] {
					documentIndex := int(rawIndex)
					if documentIndex >= documentCount || similarity <= best[documentIndex] {
						continue
					}
					best[documentIndex] = similarity
					if tokensAtPosition != nil {
						tokensAtPosition[documentIndex] = token
					}
				}
			}
			for documentIndex, value := range best {
				if value > 0 {
					totals[documentIndex] += value
				}
			}
		}
		if queryCount > 0 {
			scale := 1 / float64(queryCount)
			for documentIndex := range totals {
				totals[documentIndex] *= scale
			}
		}
		fieldValues[fieldIndex] = totals
	}
	return fieldValues, bodyTokens
}

func (s *Store) searchDocumentIDs(ctx context.Context, root string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id
		FROM documents
		WHERE bundle_root = ? AND privacy_policy = 'none'
		ORDER BY id`, root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) searchMetadata(ctx context.Context, root string) (map[string]search.FilterMeta, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, doc_type, status, tags_json, keywords_json
		FROM documents
		WHERE bundle_root = ?`, root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	metadata := make(map[string]search.FilterMeta)
	for rows.Next() {
		var id, tagsJSON, keywordsJSON string
		var docType, status sql.NullString
		if err := rows.Scan(&id, &docType, &status, &tagsJSON, &keywordsJSON); err != nil {
			return nil, err
		}
		var tags, keywords []string
		if err := json.Unmarshal([]byte(tagsJSON), &tags); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(keywordsJSON), &keywords); err != nil {
			return nil, err
		}
		metadata[id] = search.FilterMeta{
			Type:     docType.String,
			Status:   status.String,
			Tags:     tags,
			Keywords: keywords,
		}
	}
	return metadata, rows.Err()
}

func (s *Store) searchDocument(ctx context.Context, root, id string) (searchDocument, error) {
	var document searchDocument
	var docType sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT id, title, file_path, doc_type
		FROM documents
		WHERE bundle_root = ? AND id = ?`, root, id).Scan(
		&document.ID, &document.Title, &document.Path, &docType)
	if err != nil {
		return searchDocument{}, err
	}
	document.Type = docType.String
	return document, nil
}

func (s *Store) searchVocabulary(ctx context.Context, root string) (map[string][]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT field, token FROM search_tokens WHERE bundle_root = ?`, root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	vocabulary := make(map[string][]string)
	for rows.Next() {
		var field, token string
		if err := rows.Scan(&field, &token); err != nil {
			return nil, err
		}
		vocabulary[field] = append(vocabulary[field], token)
	}
	return vocabulary, rows.Err()
}

func (s *Store) searchPostingsFor(
	ctx context.Context,
	root string,
	candidates map[string]map[string][]float64,
) (map[string]map[string][]int32, error) {
	const chunkSize = 900
	postings := make(map[string]map[string][]int32, len(candidates))
	for field, tokens := range candidates {
		if len(tokens) == 0 {
			continue
		}
		names := make([]string, 0, len(tokens))
		for token := range tokens {
			names = append(names, token)
		}
		sort.Strings(names)
		fieldPostings := make(map[string][]int32, len(names))
		for start := 0; start < len(names); start += chunkSize {
			end := min(start+chunkSize, len(names))
			placeholders := strings.TrimSuffix(strings.Repeat("?,", end-start), ",")
			args := make([]any, 0, end-start+2)
			args = append(args, root, field)
			for _, name := range names[start:end] {
				args = append(args, name)
			}
			rows, err := s.db.QueryContext(ctx, `
				SELECT token, postings FROM search_tokens
				WHERE bundle_root = ? AND field = ? AND token IN (`+placeholders+`)`, args...)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var token string
				var blob []byte
				if err := rows.Scan(&token, &blob); err != nil {
					rows.Close()
					return nil, err
				}
				fieldPostings[token] = decodePostings(blob)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return nil, err
			}
			rows.Close()
		}
		postings[field] = fieldPostings
	}
	return postings, nil
}

func (s *Store) searchBodyText(ctx context.Context, root, id string) (string, error) {
	var bodyRaw sql.NullString
	var metadata string
	if err := s.db.QueryRowContext(ctx,
		"SELECT body_raw, content_metadata FROM documents WHERE bundle_root = ? AND id = ?",
		root, id).Scan(&bodyRaw, &metadata); err != nil {
		return "", err
	}
	body := bodyRaw.String
	if !bodyRaw.Valid {
		body = metadataText(metadata)
	}
	return search.StripMarkdown(body), nil
}
