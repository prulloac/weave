package sqlite_test

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/search"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func TestExplainFuzzyMatchesInMemory(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := sqlitestore.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	bundle := sampleBundle(root)
	if _, err := store.Ingest(ctx, bundle, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	eng := engine.FromBundle(bundle)
	want, err := eng.Explain("alpha", contractv1.SearchFuzzy, 10, "a")
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.ExplainFuzzy(ctx, root, "alpha", "a")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want.Fuzzy) {
		t.Fatalf("fuzzy evidence mismatch\ngot:  %+v\nwant: %+v", got, want.Fuzzy)
	}
}

func TestExplainKeywordMatchesInMemory(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := sqlitestore.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	bundle := sampleBundle(root)
	if _, err := store.Ingest(ctx, bundle, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	eng := engine.FromBundle(bundle)
	for _, query := range []string{"alpha", "alp"} {
		want, err := eng.Explain(query, contractv1.SearchKeyword, 10, "a")
		if err != nil {
			t.Fatal(err)
		}
		got, err := store.ExplainKeyword(ctx, root, query, "a")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want.Keyword) {
			t.Fatalf("%s keyword evidence mismatch\ngot:  %+v\nwant: %+v", query, got, want.Keyword)
		}
	}
}

func TestExplainHybridMatchesSeparateSteps(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := sqlitestore.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Ingest(ctx, sampleBundle(root), sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	query := "alpha"
	keyword, err := store.KeywordHits(ctx, root, query, 10)
	if err != nil {
		t.Fatal(err)
	}
	lexical, err := store.SearchBM25(ctx, root, query, 10)
	if err != nil {
		t.Fatal(err)
	}
	fuzzy, err := store.FuzzyHits(ctx, root, query, 10)
	if err != nil {
		t.Fatal(err)
	}
	hybrid := search.Hybrid(keyword, lexical, fuzzy, 10)
	if len(hybrid) == 0 {
		t.Fatal("expected hybrid hits")
	}
	explanation, err := store.ExplainHybrid(ctx, root, query, 10, hybrid[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	keywordExplanation, err := store.ExplainKeyword(ctx, root, query, hybrid[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	lexicalExplanation, err := store.ExplainBM25(ctx, root, query, 10, hybrid[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	fuzzyExplanation, err := store.ExplainFuzzy(ctx, root, query, hybrid[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if explanation.Target != hybrid[0].ID || explanation.Rank != 1 {
		t.Fatalf("target/rank = %q/%d", explanation.Target, explanation.Rank)
	}
	if !reflect.DeepEqual(explanation.Keyword, keywordExplanation) {
		t.Fatalf("keyword mismatch:\n%+v\n%+v", explanation.Keyword, keywordExplanation)
	}
	if !reflect.DeepEqual(explanation.Lexical, lexicalExplanation.Lexical) {
		t.Fatalf("lexical mismatch:\n%+v\n%+v", explanation.Lexical, lexicalExplanation.Lexical)
	}
	if !reflect.DeepEqual(explanation.Fuzzy, fuzzyExplanation) {
		t.Fatalf("fuzzy mismatch:\n%+v\n%+v", explanation.Fuzzy, fuzzyExplanation)
	}
}
