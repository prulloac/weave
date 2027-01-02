package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func TestFuzzyHitsCandidatePostingsChunking(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := sqlitestore.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	concepts := make([]contractv1.OkfConcept, 0, 950)
	for index := 0; index < 950; index++ {
		id := "doc-" + threeDigits(index)
		concepts = append(concepts, contractv1.OkfConcept{
			ID:       id,
			Path:     id + ".md",
			Type:     "Concept",
			Keywords: []string{"term" + fourDigits(index)},
			Body:     "term" + fourDigits(index),
		})
	}
	bundle := &contractv1.Bundle{Root: root, Concepts: concepts, Validation: contractv1.Validation{Valid: true}}
	if _, err := store.Ingest(ctx, bundle, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	hits, err := store.FuzzyHits(ctx, root, "term0001x", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("expected fuzzy hits across candidate chunks")
	}
	for _, hit := range hits {
		if hit.ID == "" || hit.Score <= 0 {
			t.Fatalf("unexpected hit: %+v", hit)
		}
	}
}

func threeDigits(value int) string {
	return string([]byte{
		byte('0' + (value/100)%10),
		byte('0' + (value/10)%10),
		byte('0' + value%10),
	})
}

func fourDigits(value int) string {
	return string([]byte{
		byte('0' + (value/1000)%10),
		byte('0' + (value/100)%10),
		byte('0' + (value/10)%10),
		byte('0' + value%10),
	})
}
