package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

func hybridKeywordOnlyFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	content := `---
type: Concept
title: "Keyword Only"
keywords:
  - "kaleidoscope"
---

# Keyword Only

Unrelated body text.
`
	if err := os.WriteFile(filepath.Join(root, "keyword-only.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func runSearchResponse(t *testing.T, args ...string) contractv1.SearchResponse {
	t.Helper()
	code, stdout, stderr := InvokeRead(t, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("search exit=%d stderr=%q", code, stderr)
	}
	var response contractv1.SearchResponse
	if err := json.Unmarshal(decodeEnvelope(t, stdout).Result, &response); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	return response
}

func TestHybridDefaultSearchIncludesKeywordOnlyCandidate(t *testing.T) {
	root := hybridKeywordOnlyFixture(t)
	omitted := runSearchResponse(t, "search", root, "kalei", "--json")
	explicit := runSearchResponse(t, "search", root, "kalei", "--mode", "hybrid", "--json")
	if !reflect.DeepEqual(omitted, explicit) {
		t.Fatalf("omitted mode differs from explicit hybrid:\nomitted:  %+v\nexplicit: %+v", omitted, explicit)
	}
	if omitted.Mode != contractv1.SearchHybrid {
		t.Fatalf("mode=%q, want hybrid", omitted.Mode)
	}
	foundKeyword := false
	for _, hit := range omitted.Keyword {
		if hit.ID == "keyword-only" && almostEqual(hit.Score, 0.75) {
			foundKeyword = true
		}
	}
	if !foundKeyword {
		t.Fatalf("keyword hit list missing keyword-only: %+v", omitted.Keyword)
	}
	var hybrid contractv1.HybridHit
	foundHybrid := false
	for _, hit := range omitted.Hybrid {
		if hit.ID == "keyword-only" {
			hybrid = hit
			foundHybrid = true
		}
	}
	if !foundHybrid {
		t.Fatalf("hybrid list missing keyword-only: %+v", omitted.Hybrid)
	}
	if !almostEqual(hybrid.KeywordScore, 0.75) || hybrid.LexicalScore != 0 || hybrid.FuzzyScore != 0 ||
		!almostEqual(hybrid.TotalScore, 0.15) {
		t.Fatalf("unexpected keyword-only hybrid scores: %+v", hybrid)
	}
	if len(hybrid.MatchedKeywords) != 1 || hybrid.MatchedKeywords[0] != "kaleidoscope" {
		t.Fatalf("unexpected matched keywords: %+v", hybrid.MatchedKeywords)
	}
}

func TestHybridDefaultExplainMatchesSearchAndExplicitHybrid(t *testing.T) {
	path := explainFixture()
	search := runSearchJSON(t, path, "oauth", "hybrid", 10)
	code, _, implicit := runExplainJSON(t, path, "oauth", "--json")
	if code != 0 {
		t.Fatalf("default explain exit=%d", code)
	}
	code, _, explicit := runExplainJSON(t, path, "oauth", "--mode", "hybrid", "--json")
	if code != 0 {
		t.Fatalf("explicit explain exit=%d", code)
	}
	if !reflect.DeepEqual(implicit, explicit) {
		t.Fatalf("default explain differs from explicit hybrid:\ndefault:  %+v\nexplicit: %+v", implicit, explicit)
	}
	if implicit.Mode != "hybrid" || implicit.ID != "concepts/oauth" || implicit.Rank != 1 {
		t.Fatalf("unexpected explain header: %+v", implicit)
	}
	keyword, ok := keywordHit(search, "concepts/oauth")
	if !ok {
		t.Fatal("search keyword hit missing")
	}
	if !almostEqual(implicit.Keyword.Score, keyword.Score) ||
		!reflect.DeepEqual(implicit.Keyword.MatchedKeywords, keyword.MatchedKeywords) ||
		len(implicit.Keyword.Tokens) == 0 {
		t.Fatalf("keyword evidence mismatch: search=%+v explain=%+v", keyword, implicit.Keyword)
	}
	fuzzy, ok := fuzzyHit(search, "concepts/oauth")
	if !ok {
		t.Fatal("search fuzzy hit missing")
	}
	if !almostEqual(implicit.Fuzzy.Score, fuzzy.Score) || len(implicit.Fuzzy.Tokens) == 0 {
		t.Fatalf("fuzzy evidence mismatch: search=%+v explain=%+v", fuzzy, implicit.Fuzzy)
	}
	hybrid, ok := hybridHit(search, "concepts/oauth")
	if !ok {
		t.Fatal("search hybrid hit missing")
	}
	if len(search.Lexical) == 0 || implicit.Lexical.Score <= 0 {
		t.Fatal("expected lexical list in hybrid search and explain")
	}
	foundLexical := false
	for _, hit := range search.Lexical {
		if hit.ID == "concepts/oauth" && almostEqual(implicit.Lexical.Score, hit.Score) {
			foundLexical = true
		}
	}
	if !foundLexical {
		t.Fatalf("lexical evidence mismatch: explain=%+v search=%+v", implicit.Lexical, search.Lexical)
	}
	if !almostEqual(implicit.Hybrid.Total, hybrid.TotalScore) {
		t.Fatalf("hybrid total=%f, want %f", implicit.Hybrid.Total, hybrid.TotalScore)
	}
	if !almostEqual(implicit.Hybrid.KeywordWeight, 0.2) ||
		!almostEqual(implicit.Hybrid.LexicalWeight, 0.4) ||
		!almostEqual(implicit.Hybrid.FuzzyWeight, 0.4) {
		t.Fatalf("unexpected hybrid weights: %+v", implicit.Hybrid)
	}
	want := math.Round((0.2*implicit.Keyword.Score+0.4*implicit.Lexical.Score+0.4*implicit.Fuzzy.Score)*10000) / 10000
	if !almostEqual(implicit.Hybrid.Total, want) {
		t.Fatalf("hybrid total=%f, want %f", implicit.Hybrid.Total, want)
	}
}

func TestHybridDefaultConfigModeMatchesExplicitHybrid(t *testing.T) {
	clearConfigEnv(t)
	root := copyStorageBundle(t, storageFixture("bundle-a"))
	db := filepath.Join(t.TempDir(), "index.db")
	config := writeConfig(t, "db: "+db+"\n")
	if code, _, stderr := Invoke(t, "ingest", root, "--config", config, "--strict", "--json"); code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}
	configDefault := runConfigSearch(t, root, "alpha", "--config", config, "--json")
	explicit := runConfigSearch(t, root, "alpha", "--config", config, "--mode", "hybrid", "--json")
	if !reflect.DeepEqual(configDefault, explicit) {
		t.Fatalf("config default differs from explicit hybrid:\ndefault:  %+v\nexplicit: %+v", configDefault, explicit)
	}
	if configDefault.Mode != contractv1.SearchHybrid || len(configDefault.Hybrid) == 0 {
		t.Fatalf("unexpected default config response: %+v", configDefault)
	}
}

func runConfigSearch(t *testing.T, root string, args ...string) contractv1.SearchResponse {
	t.Helper()
	code, stdout, stderr := Invoke(t, append([]string{"search", root}, args...)...)
	if code != 0 || stderr != "" {
		t.Fatalf("search exit=%d stderr=%q", code, stderr)
	}
	var response contractv1.SearchResponse
	if err := json.Unmarshal(decodeEnvelope(t, stdout).Result, &response); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	return response
}

func TestHybridDefaultRerankPathIncludesAllComponents(t *testing.T) {
	root := extensionFixture(t)
	installExtension(t, root, "rerank", "rerank.sh")
	db := mustIngest(t, root, "--strict")

	implicit := runPersistentSearch(t, "search", root, "alpha", "--rerank", "rerank", "--db", db, "--json")
	explicit := runPersistentSearch(t, "search", root, "alpha", "--mode", "hybrid", "--rerank", "rerank", "--db", db, "--json")
	if !reflect.DeepEqual(implicit, explicit) {
		t.Fatalf("default rerank differs from explicit hybrid:\ndefault:  %+v\nexplicit: %+v", implicit, explicit)
	}
	if implicit.Mode != contractv1.SearchHybrid ||
		len(implicit.Keyword) == 0 || len(implicit.Fuzzy) == 0 ||
		len(implicit.Lexical) == 0 || len(implicit.Hybrid) == 0 {
		t.Fatalf("missing hybrid component lists: %+v", implicit)
	}
	hasAllComponents := false
	for _, hit := range implicit.Hybrid {
		if hit.KeywordScore > 0 && hit.LexicalScore > 0 && hit.FuzzyScore > 0 {
			hasAllComponents = true
		}
		if hit.RerankScore == nil {
			t.Fatalf("missing rerank score: %+v", hit)
		}
	}
	if !hasAllComponents {
		t.Fatalf("expected keyword+lexical+fuzzy hybrid score: %+v", implicit.Hybrid)
	}
}

func runPersistentSearch(t *testing.T, args ...string) contractv1.SearchResponse {
	t.Helper()
	code, stdout, stderr := Invoke(t, args...)
	if code != 0 || stderr != "" {
		t.Fatalf("search exit=%d stderr=%q", code, stderr)
	}
	var response contractv1.SearchResponse
	if err := json.Unmarshal(decodeEnvelope(t, stdout).Result, &response); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	return response
}
