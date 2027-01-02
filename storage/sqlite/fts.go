package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/privacy"
	"github.com/prulloac/kumonosu/engine/search"
)

// SearchBM25 returns lexical hits for a bundle.
func (s *Store) SearchBM25(
	ctx context.Context,
	root string,
	query string,
	topK int,
) ([]contractv1.LexicalHit, error) {
	return s.SearchBM25WithFilters(ctx, root, query, topK, nil)
}

// SearchBM25WithFilters returns lexical hits with metadata filters applied before the top-K cut.
func (s *Store) SearchBM25WithFilters(
	ctx context.Context,
	root string,
	query string,
	topK int,
	filters []contractv1.SearchFilter,
) ([]contractv1.LexicalHit, error) {
	if _, err := search.NewFilterSet(filters); err != nil {
		return nil, err
	}
	where, filterArgs, err := filterSQL(filters)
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
	if topK == 0 {
		topK = 10
	}
	if topK < 1 || topK > 100 {
		return nil, search.ErrInvalidTopK
	}
	match := ""
	if s.Tokenizer != nil {
		match, err = s.Tokenizer.Match(ctx, query)
		if err != nil {
			return nil, err
		}
	} else {
		match = buildFTSQuery(query)
	}
	aliases := privacy.ExpandQuery(query, s.privacyRefs(ctx, root), func(id string) ([]byte, error) {
		return privacy.ResolveKey(root, id)
	})
	if len(aliases) > 0 {
		if match == "" {
			match = strings.Join(aliases, " OR ")
		} else {
			match = "(" + match + ") OR (" + strings.Join(aliases, " OR ") + ")"
		}
	}
	if match == "" {
		return []contractv1.LexicalHit{}, nil
	}

	if len(filters) == 0 {
		return s.searchBM25NoFilters(ctx, root, match, topK)
	}
	args := make([]any, 0, 3+len(filterArgs))
	args = append(args, root, match)
	args = append(args, filterArgs...)
	args = append(args, topK)
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.id, d.title, d.file_path, d.doc_type,
		       -bm25(fts_documents, 0.0, 0.0, 10.0, 8.0, 4.0, 1.0) AS raw
		FROM fts_documents
		JOIN documents d
		  ON d.bundle_root = fts_documents.bundle_root
		 AND d.id = fts_documents.id
		WHERE fts_documents.bundle_root = ?
		  AND fts_documents MATCH ?`+where+`
		ORDER BY raw DESC, d.id ASC
		LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hits := make([]contractv1.LexicalHit, 0)
	for rows.Next() {
		var hit contractv1.LexicalHit
		var docType sql.NullString
		if err := rows.Scan(&hit.ID, &hit.Title, &hit.Path, &docType, &hit.RawScore); err != nil {
			return nil, err
		}
		hit.Type = docType.String
		hits = append(hits, hit)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	normalizeLexicalHits(hits)
	return hits, nil
}

func (s *Store) searchBM25NoFilters(
	ctx context.Context,
	root string,
	match string,
	topK int,
) ([]contractv1.LexicalHit, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT rowid, id, -bm25(fts_documents, 0.0, 0.0, 10.0, 8.0, 4.0, 1.0) AS raw
		FROM fts_documents
		WHERE bundle_root = ? AND fts_documents MATCH ?
		ORDER BY raw DESC, id ASC
		LIMIT ?`, root, match, topK)
	if err != nil {
		return nil, err
	}
	type ranked struct {
		rowid int64
		id    string
		raw   float64
	}
	rankedRows := make([]ranked, 0, topK)
	for rows.Next() {
		var item ranked
		if err := rows.Scan(&item.rowid, &item.id, &item.raw); err != nil {
			rows.Close()
			return nil, err
		}
		rankedRows = append(rankedRows, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(rankedRows) == 0 {
		return []contractv1.LexicalHit{}, nil
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(rankedRows)), ",")
	args := make([]any, 0, len(rankedRows)+1)
	args = append(args, root)
	for _, item := range rankedRows {
		args = append(args, item.rowid)
	}
	metaRows, err := s.db.QueryContext(ctx, `
		SELECT rowid, id, title, file_path, doc_type
		FROM documents
		WHERE bundle_root = ? AND rowid IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, err
	}
	type rankMeta struct {
		id, title, path, docType string
	}
	metadata := make(map[int64]rankMeta, len(rankedRows))
	for metaRows.Next() {
		var rowid int64
		var meta rankMeta
		var docType sql.NullString
		if err := metaRows.Scan(&rowid, &meta.id, &meta.title, &meta.path, &docType); err != nil {
			metaRows.Close()
			return nil, err
		}
		meta.docType = docType.String
		metadata[rowid] = meta
	}
	if err := metaRows.Err(); err != nil {
		metaRows.Close()
		return nil, err
	}
	metaRows.Close()

	hits := make([]contractv1.LexicalHit, 0, len(rankedRows))
	for _, item := range rankedRows {
		meta, ok := metadata[item.rowid]
		if !ok {
			continue
		}
		hits = append(hits, contractv1.LexicalHit{
			ID:       meta.id,
			Title:    meta.title,
			Path:     meta.path,
			Type:     meta.docType,
			RawScore: item.raw,
		})
	}
	normalizeLexicalHits(hits)
	return hits, nil
}

func normalizeLexicalHits(hits []contractv1.LexicalHit) {
	maxScore := 0.0
	for _, hit := range hits {
		if hit.RawScore > maxScore {
			maxScore = hit.RawScore
		}
	}
	if maxScore <= 0 {
		return
	}
	for index := range hits {
		hits[index].Score = search.RoundScore(hits[index].RawScore / maxScore)
	}
}

// BM25Explanation is one document's lexical evidence.
type BM25Explanation struct {
	Target  string
	Rank    int
	Lexical contractv1.ExplainLexical
}

// ExplainBM25 explains one document's BM25 score.
func (s *Store) ExplainBM25(
	ctx context.Context,
	root string,
	query string,
	topK int,
	target string,
) (BM25Explanation, error) {
	root, err := normalizeRoot(root)
	if err != nil {
		return BM25Explanation{}, err
	}
	if err := requireCurrentDerivedIndex(ctx, s.db, root); err != nil {
		return BM25Explanation{}, err
	}
	return s.explainBM25WithHits(ctx, root, query, topK, target, nil, false)
}

func (s *Store) explainBM25WithHits(
	ctx context.Context,
	root string,
	query string,
	topK int,
	target string,
	precomputed []contractv1.LexicalHit,
	haveHits bool,
) (BM25Explanation, error) {
	positives, negatives := splitFTSQuery(query)
	aliases := privacy.ExpandQuery(query, s.privacyRefs(ctx, root), func(id string) ([]byte, error) {
		return privacy.ResolveKey(root, id)
	})
	for _, alias := range aliases {
		positives = append(positives, quoteFTSTerm(alias))
	}
	if len(positives) == 0 {
		return BM25Explanation{}, search.ErrEmptyQuery
	}
	match := strings.Join(positives, " OR ")
	if len(positives) > 1 {
		match = "(" + match + ")"
	}
	if len(negatives) > 0 {
		match += " NOT (" + strings.Join(negatives, " OR ") + ")"
	}
	hits := precomputed
	if !haveHits {
		var err error
		hits, err = s.SearchBM25(ctx, root, query, topK)
		if err != nil {
			return BM25Explanation{}, err
		}
	}
	rank := 0
	if target == "" {
		if len(hits) == 0 {
			return BM25Explanation{}, search.ErrNoResult
		}
		target = hits[0].ID
		rank = 1
	} else {
		exists, err := s.HasConcept(ctx, root, target)
		if err != nil {
			return BM25Explanation{}, err
		}
		if !exists {
			return BM25Explanation{}, search.ErrConceptNotFound
		}
		for index, hit := range hits {
			if hit.ID == target {
				rank = index + 1
				break
			}
		}
	}

	rowid, err := s.documentRowid(ctx, root, target)
	if err != nil {
		return BM25Explanation{}, err
	}
	maxRaw := 0.0
	raw := 0.0
	for _, hit := range hits {
		if hit.RawScore > maxRaw {
			maxRaw = hit.RawScore
		}
		if hit.ID == target {
			raw = hit.RawScore
		}
	}
	if raw == 0 && rowid != 0 {
		raw, err = s.bm25RawRowid(ctx, rowid, match)
		if err != nil {
			return BM25Explanation{}, err
		}
	}
	score := 0.0
	if maxRaw > 0 {
		score = search.RoundScore(raw / maxRaw)
	}

	matchedFields := make([]contractv1.SearchField, 0)
	for _, field := range []contractv1.SearchField{
		contractv1.FieldTitle,
		contractv1.FieldKeywords,
		contractv1.FieldDescription,
		contractv1.FieldBody,
	} {
		expression := string(field) + ":(" + strings.Join(positives, " OR ") + ")"
		if len(negatives) > 0 {
			expression += " NOT (" + strings.Join(negatives, " OR ") + ")"
		}
		matched := false
		if rowid != 0 {
			matched, err = s.ftsMatchesRowid(ctx, rowid, expression)
			if err != nil {
				return BM25Explanation{}, err
			}
		}
		if matched {
			matchedFields = append(matchedFields, field)
		}
	}

	tokens := make([]contractv1.ExplainLexicalToken, 0, len(positives))
	rawCache := make(map[string]float64, len(positives))
	for _, term := range positives {
		contribution, cached := rawCache[term]
		if !cached && rowid != 0 {
			contribution, err = s.bm25RawRowid(ctx, rowid, term)
			if err != nil {
				return BM25Explanation{}, err
			}
			rawCache[term] = contribution
		}
		tokens = append(tokens, contractv1.ExplainLexicalToken{
			QueryToken:   strings.Trim(term, "\""),
			Matched:      contribution > 0,
			Contribution: contribution,
		})
	}

	return BM25Explanation{
		Target: target,
		Rank:   rank,
		Lexical: contractv1.ExplainLexical{
			RawScore:      raw,
			Score:         score,
			MatchedFields: matchedFields,
			Tokens:        tokens,
		},
	}, nil
}

func (s *Store) documentRowid(ctx context.Context, root, id string) (int64, error) {
	var rowid int64
	err := s.db.QueryRowContext(ctx,
		"SELECT rowid FROM documents WHERE bundle_root = ? AND id = ?", root, id).Scan(&rowid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return rowid, nil
}

func (s *Store) bm25RawRowid(ctx context.Context, rowid int64, match string) (float64, error) {
	var raw float64
	err := s.db.QueryRowContext(ctx, `
		SELECT -bm25(fts_documents, 0.0, 0.0, 10.0, 8.0, 4.0, 1.0)
		FROM fts_documents
		WHERE rowid = ? AND fts_documents MATCH ?`, rowid, match).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return raw, nil
}

func (s *Store) ftsMatchesRowid(ctx context.Context, rowid int64, match string) (bool, error) {
	var found int
	err := s.db.QueryRowContext(ctx, `
		SELECT 1 FROM fts_documents
		WHERE rowid = ? AND fts_documents MATCH ?
		LIMIT 1`, rowid, match).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) privacyRefs(ctx context.Context, root string) []privacy.KeyRef {
	rows, err := s.db.QueryContext(ctx, `
		SELECT privacy_policy, privacy_provider, privacy_key_id, privacy_spans_json
		FROM documents
		WHERE bundle_root = ? AND privacy_policy IN ('tokenize', 'hash', 'mixed')`, root)
	if err != nil {
		return nil
	}
	defer rows.Close()
	refs := make([]privacy.KeyRef, 0)
	seen := make(map[string]bool)
	add := func(policy contractv1.PrivacyPolicy, provider, keyID string) {
		if keyID == "" || (policy != contractv1.PrivacyTokenize && policy != contractv1.PrivacyHash) {
			return
		}
		key := string(policy) + "\x00" + provider + "\x00" + keyID
		if seen[key] {
			return
		}
		seen[key] = true
		refs = append(refs, privacy.KeyRef{Policy: policy, Provider: provider, KeyID: keyID})
	}
	for rows.Next() {
		var policy, provider, keyID, spansJSON string
		if err := rows.Scan(&policy, &provider, &keyID, &spansJSON); err != nil {
			return nil
		}
		stored := contractv1.PrivacyPolicy(policy)
		if stored == contractv1.PrivacyMixed {
			var spans []privacy.Span
			if err := json.Unmarshal([]byte(spansJSON), &spans); err == nil {
				for _, span := range spans {
					add(span.Policy, span.Provider, span.KeyID)
				}
			}
			continue
		}
		add(stored, provider, keyID)
	}
	return refs
}

// HasConcept reports whether a concept exists in a bundle.
func (s *Store) HasConcept(ctx context.Context, root, id string) (bool, error) {
	var found int
	err := s.db.QueryRowContext(ctx,
		"SELECT 1 FROM documents WHERE bundle_root = ? AND id = ?", root, id).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
