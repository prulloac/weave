package search_test

import (
	"reflect"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/search"
)

func TestHybridBlendsNormalizedComponents(t *testing.T) {
	snippet := "matched body snippet"
	keyword := []contractv1.KeywordHit{{
		ID: "b", Title: "B", Path: "b.md", Type: "Concept",
		Score: 0.75, MatchedKeywords: []string{"kw"},
	}}
	lexical := []contractv1.LexicalHit{{
		ID: "a", Title: "A", Path: "a.md", Type: "Concept", Score: 1,
	}}
	fuzzy := []contractv1.FuzzyHit{
		{
			ID: "b", Title: "B", Path: "b.md", Type: "Concept",
			Score: 1, MatchedFields: []contractv1.SearchField{contractv1.FieldTitle},
			Snippet: &snippet,
		},
		{
			ID: "c", Title: "C", Path: "c.md", Type: "Concept",
			Score: 0.5, MatchedFields: []contractv1.SearchField{contractv1.FieldBody},
		},
	}

	hits := search.Hybrid(keyword, lexical, fuzzy, 10)
	if len(hits) != 3 {
		t.Fatalf("hits=%d, want 3: %+v", len(hits), hits)
	}
	order := []string{hits[0].ID, hits[1].ID, hits[2].ID}
	if !reflect.DeepEqual(order, []string{"b", "a", "c"}) {
		t.Fatalf("order=%v, want [b a c]", order)
	}
	b := hits[0]
	if !almost(b.KeywordScore, 0.75) || !almost(b.LexicalScore, 0) || !almost(b.FuzzyScore, 1) ||
		!almost(b.TotalScore, 0.55) {
		t.Fatalf("unexpected b scores: %+v", b)
	}
	if !reflect.DeepEqual(b.MatchedKeywords, []string{"kw"}) ||
		!reflect.DeepEqual(b.MatchedFields, []contractv1.SearchField{contractv1.FieldTitle}) ||
		b.Snippet == nil || *b.Snippet != snippet {
		t.Fatalf("unexpected b evidence: %+v", b)
	}
	a := hits[1]
	if !almost(a.KeywordScore, 0) || !almost(a.LexicalScore, 1) || !almost(a.FuzzyScore, 0) ||
		!almost(a.TotalScore, 0.40) {
		t.Fatalf("unexpected a scores: %+v", a)
	}
	if a.MatchedKeywords == nil || a.MatchedFields == nil {
		t.Fatalf("component lists must be empty slices, got %+v", a)
	}
	c := hits[2]
	if !almost(c.TotalScore, 0.20) {
		t.Fatalf("unexpected c scores: %+v", c)
	}
}

func TestHybridIncludesKeywordOnlyCandidate(t *testing.T) {
	keyword := []contractv1.KeywordHit{{
		ID: "keyword-only", Title: "Keyword Only", Path: "k.md", Type: "Concept",
		Score: 0.75, MatchedKeywords: []string{"authentication"},
	}}
	hits := search.Hybrid(keyword, nil, nil, 10)
	if len(hits) != 1 || hits[0].ID != "keyword-only" {
		t.Fatalf("unexpected hits: %+v", hits)
	}
	if !almost(hits[0].KeywordScore, 0.75) || !almost(hits[0].TotalScore, 0.15) {
		t.Fatalf("unexpected keyword-only scores: %+v", hits[0])
	}
}

func TestHybridTieBreaksByID(t *testing.T) {
	keyword := []contractv1.KeywordHit{
		{ID: "b", Score: 1, MatchedKeywords: []string{"alpha"}},
		{ID: "a", Score: 1, MatchedKeywords: []string{"alpha"}},
	}
	hits := search.Hybrid(keyword, nil, nil, 10)
	if len(hits) != 2 || hits[0].ID != "a" || hits[1].ID != "b" {
		t.Fatalf("tie-break order=%+v, want [a b]", hits)
	}
	capped := search.Hybrid(keyword, nil, nil, 1)
	if len(capped) != 1 || capped[0].ID != "a" {
		t.Fatalf("top-k cap=%+v, want [a]", capped)
	}
}

func TestHybridWeightsAreCalibratedConstants(t *testing.T) {
	if !almost(search.HybridKeywordWeight, 0.2) ||
		!almost(search.HybridLexicalWeight, 0.4) ||
		!almost(search.HybridFuzzyWeight, 0.4) {
		t.Fatalf("unexpected hybrid weights: %v %v %v",
			search.HybridKeywordWeight, search.HybridLexicalWeight, search.HybridFuzzyWeight)
	}
	if !almost(search.HybridKeywordWeight+search.HybridLexicalWeight+search.HybridFuzzyWeight, 1) {
		t.Fatal("hybrid weights must sum to 1")
	}
}

func TestSearchOmittedModeMatchesHybrid(t *testing.T) {
	index := explainIndex(t)
	omitted, err := search.Search(index, "oauth", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	explicit, err := search.Search(index, "oauth", contractv1.SearchHybrid, 10)
	if err != nil {
		t.Fatal(err)
	}
	if omitted.Mode != contractv1.SearchHybrid {
		t.Fatalf("omitted mode=%q, want hybrid", omitted.Mode)
	}
	if !reflect.DeepEqual(omitted, explicit) {
		t.Fatalf("omitted mode differs from explicit hybrid:\n%+v\n%+v", omitted, explicit)
	}
}
