package main

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

type bddHybridResponse struct {
	Query   string          `json:"query"`
	Mode    string          `json:"mode"`
	TopK    int             `json:"top_k"`
	Keyword []bddKeywordHit `json:"keyword"`
	Hybrid  []bddHybridHit  `json:"hybrid"`
	Lexical []bddLexicalHit `json:"lexical"`
}

type bddKeywordHit struct {
	ID    string  `json:"id"`
	Score float64 `json:"score"`
}

type bddHybridHit struct {
	ID           string  `json:"id"`
	KeywordScore float64 `json:"keyword_score"`
	LexicalScore float64 `json:"lexical_score"`
	FuzzyScore   float64 `json:"fuzzy_score"`
	TotalScore   float64 `json:"total_score"`
}

func runHybrid(t *testing.T, bundle, query string, extra ...string) bddHybridResponse {
	t.Helper()

	args := []string{"search", bundle, query, "--mode", "hybrid", "--json"}
	args = append(args, extra...)
	code, stdout, stderr := InvokePersistent(t, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("hybrid search exit=%d stderr=%q", code, stderr)
	}
	envelope := decodeEnvelope(t, stdout)
	if !envelope.OK {
		t.Fatalf("hybrid search failed: %+v", envelope.Error)
	}
	var response bddHybridResponse
	if err := json.Unmarshal(envelope.Result, &response); err != nil {
		t.Fatalf("decode hybrid response: %v", err)
	}
	return response
}

func TestBM25CalibrationBehavior(t *testing.T) {
	t.Run("persistent hybrid blends keyword, normalized BM25 and fuzzy", func(t *testing.T) {
		bundle := bm25Fixture()
		ingestBM25(t, bundle)

		response := runHybrid(t, bundle, "alpha beta")
		if response.Mode != "hybrid" {
			t.Fatalf("mode=%q, want hybrid", response.Mode)
		}
		if len(response.Hybrid) == 0 {
			t.Fatal("expected hybrid results")
		}
		hasLexical := false
		for _, hit := range response.Hybrid {
			if hit.LexicalScore > 0 {
				hasLexical = true
			}
			want := math.Round((0.2*hit.KeywordScore+0.4*hit.LexicalScore+0.4*hit.FuzzyScore)*10000) / 10000
			if !almostEqual(hit.TotalScore, want) {
				t.Fatalf("total=%f, want %f for %+v", hit.TotalScore, want, hit)
			}
		}
		if !hasLexical {
			t.Fatalf("expected at least one lexical contribution: %+v", response.Hybrid)
		}

		keywordResponse := runHybrid(t, bundle, "alpha")
		if len(keywordResponse.Keyword) == 0 {
			t.Fatal("expected hybrid search keyword evidence")
		}
		keywordScores := make(map[string]float64, len(keywordResponse.Keyword))
		for _, hit := range keywordResponse.Keyword {
			keywordScores[hit.ID] = hit.Score
		}
		hasKeyword := false
		for _, hit := range keywordResponse.Hybrid {
			if want, ok := keywordScores[hit.ID]; ok {
				hasKeyword = true
				if !almostEqual(hit.KeywordScore, want) {
					t.Fatalf("keyword score for %s = %f, want %f", hit.ID, hit.KeywordScore, want)
				}
			}
		}
		if !hasKeyword {
			t.Fatalf("expected a keyword component in hybrid results: %+v", keywordResponse.Hybrid)
		}
	})

	t.Run("hybrid is deterministic", func(t *testing.T) {
		bundle := bm25Fixture()
		ingestBM25(t, bundle)

		first := runHybrid(t, bundle, "alpha beta")
		second := runHybrid(t, bundle, "alpha beta")
		if !reflect.DeepEqual(first.Hybrid, second.Hybrid) {
			t.Fatalf("hybrid is not deterministic:\nfirst:  %+v\nsecond: %+v", first.Hybrid, second.Hybrid)
		}
	})
}
