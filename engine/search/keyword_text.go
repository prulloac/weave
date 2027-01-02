package search

import (
	"unicode"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

// KeywordMatcher scores keyword strings against one query token without
// allocating token slices for every keyword.
type KeywordMatcher struct {
	runes []rune
}

// NewKeywordMatcher prepares one query token for repeated keyword matching.
func NewKeywordMatcher(queryToken string) KeywordMatcher {
	return KeywordMatcher{runes: []rune(queryToken)}
}

// ScoreText returns the best exact or prefix score over the tokens in text.
func (matcher KeywordMatcher) ScoreText(text string) (float64, contractv1.ExplainKeywordMatch) {
	if len(matcher.runes) == 0 {
		return 0, contractv1.ExplainMatchNone
	}
	best := 0.0
	bestMatch := contractv1.ExplainMatchNone
	tokenLength := 0
	matched := 0
	prefix := true
	evaluate := func() {
		if tokenLength > 0 && prefix && matched == len(matcher.runes) {
			switch {
			case tokenLength == len(matcher.runes):
				if keywordExact > best {
					best = keywordExact
					bestMatch = contractv1.ExplainMatchExact
				}
			case keywordPrefix > best:
				best = keywordPrefix
				bestMatch = contractv1.ExplainMatchPrefix
			}
		}
		tokenLength = 0
		matched = 0
		prefix = true
	}
	for _, char := range text {
		if !unicode.IsLetter(char) && !unicode.IsNumber(char) {
			evaluate()
			continue
		}
		tokenLength++
		if prefix {
			lower := unicode.ToLower(char)
			if matched < len(matcher.runes) {
				if matcher.runes[matched] != lower {
					prefix = false
				}
				matched++
			}
		}
	}
	evaluate()
	return best, bestMatch
}
