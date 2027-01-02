package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/search"
)

var safeKeywordToken = regexp.MustCompile(`^[A-Za-z0-9]+$`)

// KeywordHits answers a keyword query from metadata only.
func (s *Store) KeywordHits(
	ctx context.Context,
	root string,
	query string,
	topK int,
) ([]contractv1.KeywordHit, error) {
	return s.KeywordHitsWithFilters(ctx, root, query, topK, nil)
}

// KeywordHitsWithFilters answers a keyword query and applies filters before the top-K cut.
func (s *Store) KeywordHitsWithFilters(
	ctx context.Context,
	root string,
	query string,
	topK int,
	filters []contractv1.SearchFilter,
) ([]contractv1.KeywordHit, error) {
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
	queryGroups, err := s.queryGroups(ctx, query)
	if err != nil {
		return nil, err
	}
	if len(queryGroups) == 0 {
		return []contractv1.KeywordHit{}, nil
	}
	matchers := make([][]search.KeywordMatcher, len(queryGroups))
	for groupIndex, group := range queryGroups {
		matchers[groupIndex] = make([]search.KeywordMatcher, len(group))
		for tokenIndex, token := range group {
			matchers[groupIndex][tokenIndex] = search.NewKeywordMatcher(token)
		}
	}

	where := "WHERE bundle_root = ? AND privacy_policy != 'encrypt'"
	args := []any{root}
	if prefilter, prefilterArgs := keywordPrefilter(queryGroups); prefilter != "" {
		where += prefilter
		args = append(args, prefilterArgs...)
	}
	columns := "id, title, file_path, doc_type, keywords_json, search_keywords_json"
	if !filterSet.Empty() {
		columns += ", status, tags_json"
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+columns+`
		FROM documents `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hits := make([]contractv1.KeywordHit, 0)
	for rows.Next() {
		var id, title, path, keywordsJSON, searchKeywordsJSON string
		var docType sql.NullString
		var status, tagsJSON sql.NullString
		scanTargets := []any{&id, &title, &path, &docType, &keywordsJSON, &searchKeywordsJSON}
		if !filterSet.Empty() {
			scanTargets = append(scanTargets, &status, &tagsJSON)
		}
		if err := rows.Scan(scanTargets...); err != nil {
			return nil, err
		}
		var keywords, searchKeywords, tags []string
		if !filterSet.Empty() {
			if err := json.Unmarshal([]byte(tagsJSON.String), &tags); err != nil {
				return nil, err
			}
		}
		if err := json.Unmarshal([]byte(keywordsJSON), &keywords); err != nil {
			return nil, err
		}
		if searchKeywordsJSON == keywordsJSON {
			searchKeywords = keywords
		} else if err := json.Unmarshal([]byte(searchKeywordsJSON), &searchKeywords); err != nil {
			return nil, err
		}
		if len(searchKeywords) == 0 {
			searchKeywords = keywords
		}
		if !filterSet.Empty() && !filterSet.Match(search.FilterMeta{
			Type:     docType.String,
			Status:   status.String,
			Tags:     tags,
			Keywords: keywords,
		}) {
			continue
		}
		hit, ok := keywordHit(matchers, id, title, path, docType.String, keywords, searchKeywords)
		if !ok {
			continue
		}
		hits = append(hits, hit)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].ID < hits[j].ID
	})
	if len(hits) > topK {
		hits = hits[:topK]
	}
	return hits, nil
}

func keywordPrefilter(queryGroups [][]string) (string, []any) {
	var where strings.Builder
	args := make([]any, 0, len(queryGroups)*4)
	patterns := 0
	escaped := regexp.MustCompile(`[\\%_]`).ReplaceAllStringFunc
	for _, group := range queryGroups {
		if len(group) == 0 {
			continue
		}
		clauses := make([]string, 0, len(group))
		for _, token := range group {
			if !safeKeywordToken.MatchString(token) {
				return "", nil
			}
			pattern := "%" + escaped(token, func(value string) string { return `\` + value }) + "%"
			clauses = append(clauses, `(keywords_json LIKE ? ESCAPE '\' OR search_keywords_json LIKE ? ESCAPE '\')`)
			args = append(args, pattern, pattern)
			patterns += 2
			if patterns > 400 {
				return "", nil
			}
		}
		if where.Len() > 0 {
			where.WriteString(" AND ")
		}
		where.WriteString("(" + strings.Join(clauses, " OR ") + ")")
	}
	if where.Len() == 0 {
		return "", nil
	}
	return " AND (" + where.String() + ")", args
}

func keywordHit(
	matchers [][]search.KeywordMatcher,
	id, title, path, docType string,
	keywords, searchKeywords []string,
) (contractv1.KeywordHit, bool) {
	matched := make(map[string]bool)
	total := 0.0
	for _, group := range matchers {
		best := 0.0
		bestKeyword := ""
		for _, matcher := range group {
			for _, keyword := range searchKeywords {
				score, _ := matcher.ScoreText(keyword)
				if score > best {
					best = score
					bestKeyword = keyword
				}
			}
		}
		if best == 0 {
			return contractv1.KeywordHit{}, false
		}
		total += best
		if bestKeyword != "" {
			matched[bestKeyword] = true
		}
	}
	matchedKeywords := make([]string, 0, len(matched))
	for keyword := range matched {
		matchedKeywords = append(matchedKeywords, keyword)
	}
	sort.Strings(matchedKeywords)
	return contractv1.KeywordHit{
		ID:              id,
		Title:           title,
		Path:            path,
		Type:            docType,
		Keywords:        keywords,
		MatchedKeywords: matchedKeywords,
		Score:           search.RoundScore(total / float64(len(matchers))),
	}, true
}
