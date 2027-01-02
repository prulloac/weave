package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/search"
)

// ExplainKeyword returns keyword evidence for one target from persistent
// metadata, matching the score and matched keywords of KeywordHitsWithFilters.
func (s *Store) ExplainKeyword(
	ctx context.Context,
	root string,
	query string,
	target string,
) (contractv1.ExplainKeyword, error) {
	root, err := normalizeRoot(root)
	if err != nil {
		return contractv1.ExplainKeyword{}, err
	}
	if err := requireCurrentDerivedIndex(ctx, s.db, root); err != nil {
		return contractv1.ExplainKeyword{}, err
	}
	groups, err := s.queryGroups(ctx, query)
	if err != nil {
		return contractv1.ExplainKeyword{}, err
	}
	if len(groups) == 0 {
		return contractv1.ExplainKeyword{}, search.ErrEmptyQuery
	}
	return s.explainKeywordFromGroups(ctx, root, groups, target)
}

func (s *Store) explainKeywordFromGroups(
	ctx context.Context,
	root string,
	groups [][]string,
	target string,
) (contractv1.ExplainKeyword, error) {
	var keywordsJSON, searchKeywordsJSON, policy string
	err := s.db.QueryRowContext(ctx, `
		SELECT keywords_json, search_keywords_json, privacy_policy
		FROM documents
		WHERE bundle_root = ? AND id = ?`, root, target).Scan(
		&keywordsJSON, &searchKeywordsJSON, &policy)
	if errors.Is(err, sql.ErrNoRows) {
		return contractv1.ExplainKeyword{}, search.ErrConceptNotFound
	}
	if err != nil {
		return contractv1.ExplainKeyword{}, err
	}
	if contractv1.PrivacyPolicy(policy) == contractv1.PrivacyEncrypt {
		return contractv1.ExplainKeyword{}, search.ErrConceptNotFound
	}

	var keywords, searchKeywords []string
	if err := json.Unmarshal([]byte(keywordsJSON), &keywords); err != nil {
		return contractv1.ExplainKeyword{}, err
	}
	if searchKeywordsJSON == keywordsJSON {
		searchKeywords = keywords
	} else if err := json.Unmarshal([]byte(searchKeywordsJSON), &searchKeywords); err != nil {
		return contractv1.ExplainKeyword{}, err
	}
	if len(searchKeywords) == 0 {
		searchKeywords = keywords
	}

	matchedSet := make(map[string]bool)
	tokens := make([]contractv1.ExplainKeywordToken, 0, len(groups))
	total := 0.0
	for _, group := range groups {
		best := 0.0
		bestKeyword := ""
		bestMatch := contractv1.ExplainMatchNone
		for _, term := range group {
			matcher := search.NewKeywordMatcher(term)
			for _, keyword := range searchKeywords {
				score, match := matcher.ScoreText(keyword)
				if score > best {
					best = score
					bestKeyword = keyword
					bestMatch = match
				}
			}
		}
		queryToken := ""
		if len(group) > 0 {
			queryToken = group[0]
		}
		total += best
		if bestKeyword != "" {
			matchedSet[bestKeyword] = true
		}
		tokens = append(tokens, contractv1.ExplainKeywordToken{
			QueryToken:     queryToken,
			MatchedKeyword: bestKeyword,
			Match:          bestMatch,
			Score:          search.RoundScore(best),
		})
	}

	matched := make([]string, 0, len(matchedSet))
	for keyword := range matchedSet {
		matched = append(matched, keyword)
	}
	sort.Strings(matched)
	score := 0.0
	if len(groups) > 0 {
		score = search.RoundScore(total / float64(len(groups)))
	}
	return contractv1.ExplainKeyword{
		Score:           score,
		MatchedKeywords: matched,
		Tokens:          tokens,
	}, nil
}
