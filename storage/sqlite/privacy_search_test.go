package sqlite_test

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/okf"
	"github.com/prulloac/kumonosu/engine/search"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

const (
	testPrivacyKeyID = "test-key"
	privacySecret    = "qzxvprotected"
)

func configurePrivacyTestKey(t *testing.T) {
	t.Helper()
	t.Setenv("KUMONOSU_KEY_TEST_KEY", strings.Repeat("ab", 32))
}

func decodePostingsForTest(t *testing.T, data []byte) []int32 {
	t.Helper()
	values := make([]int32, 0)
	var previous int32
	for len(data) > 0 {
		delta, read := binary.Uvarint(data)
		if read <= 0 {
			t.Fatalf("truncated postings %x", data)
		}
		previous += int32(delta)
		values = append(values, previous)
		data = data[read:]
	}
	return values
}

func fuzzyHitSet(t *testing.T, store *sqlitestore.Store, root, query string) map[string]bool {
	t.Helper()
	hits, err := store.FuzzyHits(context.Background(), root, query, 10)
	if err != nil {
		t.Fatalf("FuzzyHits(%q): %v", query, err)
	}
	ids := make(map[string]bool, len(hits))
	for _, hit := range hits {
		ids[hit.ID] = true
	}
	return ids
}

func assertNoSearchTokenLeak(
	t *testing.T,
	db *sql.DB,
	root string,
	searchableCount int,
	forbidden ...string,
) {
	t.Helper()
	blocked := make(map[string]bool, len(forbidden))
	for _, token := range forbidden {
		blocked[token] = true
	}
	rows, err := db.Query(
		"SELECT field, token, postings FROM search_tokens WHERE bundle_root = ?", root)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var field, token string
		var blob []byte
		if err := rows.Scan(&field, &token, &blob); err != nil {
			t.Fatal(err)
		}
		if blocked[token] {
			t.Fatalf("protected token %q leaked into search_tokens field %q", token, field)
		}
		if strings.HasPrefix(token, "tok") || strings.HasPrefix(token, "hash") {
			t.Fatalf("protected alias %q leaked into search_tokens field %q", token, field)
		}
		for _, index := range decodePostingsForTest(t, blob) {
			if index < 0 || int(index) >= searchableCount {
				t.Fatalf("posting for %s/%s index = %d, want within [0,%d)", field, token, index, searchableCount)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestPrivacySearchTokensAlignWithSearchableDocuments(t *testing.T) {
	ctx := context.Background()
	configurePrivacyTestKey(t)
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	const (
		tokenizedSecret     = "qzxvtokenprotected"
		hashedSecret        = "qzxvhashprotected"
		inlineTokenSecret   = "qzxvinlineprotectedtoken"
		inlineTokenPublic   = "qzxvinlinepublictoken"
		inlineHashSecret    = "qzxvinlineprotectedhash"
		inlineEncryptSecret = "qzxvinlineprotectedencrypt"
		encryptedSecret     = "qzxvencryptedsecret"
	)
	title := func(value string) *string { return &value }
	bundle := &contractv1.Bundle{
		Root: root,
		Concepts: []contractv1.OkfConcept{
			{
				ID: "zebra", Path: "zebra.md", Type: "Concept", Title: title("Zebra"),
				Keywords: []string{"zebra"}, Body: "zebra sharedword",
			},
			{
				ID: "aardvark", Path: "aardvark.md", Type: "Concept", Title: title("Aardvark"),
				Keywords: []string{"aardvark"}, Body: "alpha sharedword",
			},
			{
				ID: "cipher", Path: "cipher.md", Type: "Concept", Title: title("Cipher Title"),
				Keywords: []string{"cipherkw"}, Body: encryptedSecret,
				Privacy: &contractv1.PrivacyDirective{
					Policy: contractv1.PrivacyEncrypt, Provider: "aes-256-gcm", KeyID: testPrivacyKeyID,
				},
			},
			{
				ID: "tokenized", Path: "tokenized.md", Type: "Concept", Title: title("Tokenized Title"),
				Keywords: []string{"tokenkw"}, Body: tokenizedSecret,
				Privacy: &contractv1.PrivacyDirective{
					Policy: contractv1.PrivacyTokenize, Provider: "hmac-sha256", KeyID: testPrivacyKeyID,
				},
			},
			{
				ID: "hashed", Path: "hashed.md", Type: "Concept", Title: title("Hashed Title"),
				Keywords: []string{"hashkw"}, Body: hashedSecret,
				Privacy: &contractv1.PrivacyDirective{
					Policy: contractv1.PrivacyHash, Provider: "hmac-sha256", KeyID: testPrivacyKeyID,
				},
			},
			{
				ID: "inline-token", Path: "inline-token.md", Type: "Concept",
				Title: title("Inline Token"), Keywords: []string{"inlinetokenkw"},
				Body: inlineTokenPublic + ` <!-- kumonosu:tokenize key_id="` + testPrivacyKeyID + `" -->` +
					inlineTokenSecret + `<!-- /kumonosu:tokenize -->`,
			},
			{
				ID: "inline-hash", Path: "inline-hash.md", Type: "Concept",
				Title: title("Inline Hash"), Keywords: []string{"inlinehashkw"},
				Body: `mixed <!-- kumonosu:hash key_id="` + testPrivacyKeyID + `" -->` +
					inlineHashSecret + `<!-- /kumonosu:hash -->`,
			},
			{
				ID: "inline-encrypt", Path: "inline-encrypt.md", Type: "Concept",
				Title: title("Inline Encrypt"), Keywords: []string{"inlineencryptkw"},
				Body: `mixed <!-- kumonosu:encrypt key_id="` + testPrivacyKeyID + `" -->` +
					inlineEncryptSecret + `<!-- /kumonosu:encrypt -->`,
			},
		},
		Validation: contractv1.Validation{Valid: true},
	}
	if _, err := store.Ingest(ctx, bundle, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}

	raw := storeTestDB(t, dbPath)
	policies := map[string]string{}
	rows, err := raw.Query(
		"SELECT id, privacy_policy FROM documents WHERE bundle_root = ?", root)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id, policy string
		if err := rows.Scan(&id, &policy); err != nil {
			t.Fatal(err)
		}
		policies[id] = policy
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"aardvark":       "none",
		"zebra":          "none",
		"cipher":         "encrypt",
		"tokenized":      "tokenize",
		"hashed":         "hash",
		"inline-token":   "mixed",
		"inline-hash":    "mixed",
		"inline-encrypt": "mixed",
	} {
		if policies[id] != want {
			t.Fatalf("policy for %s = %q, want %q", id, policies[id], want)
		}
	}

	assertNoSearchTokenLeak(t, raw, root, 2,
		tokenizedSecret, hashedSecret, encryptedSecret,
		inlineTokenSecret, inlineTokenPublic, inlineHashSecret, inlineEncryptSecret,
	)

	type postingKey struct{ field, token string }
	postings := map[postingKey][]int32{}
	rows, err = raw.Query(
		"SELECT field, token, postings FROM search_tokens WHERE bundle_root = ?", root)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var field, token string
		var blob []byte
		if err := rows.Scan(&field, &token, &blob); err != nil {
			t.Fatal(err)
		}
		postings[postingKey{field, token}] = decodePostingsForTest(t, blob)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if got := postings[postingKey{"body", "sharedword"}]; len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Fatalf("sharedword body postings = %v, want [0 1]", got)
	}
	if got := postings[postingKey{"body", "alpha"}]; len(got) != 1 || got[0] != 0 {
		t.Fatalf("alpha body postings = %v, want [0]", got)
	}
	if got := postings[postingKey{"body", "zebra"}]; len(got) != 1 || got[0] != 1 {
		t.Fatalf("zebra body postings = %v, want [1]", got)
	}

	for query, want := range map[string][]string{
		"sharedword": {"aardvark", "zebra"},
		"alpha":      {"aardvark"},
		"zebra":      {"zebra"},
	} {
		hits := fuzzyHitSet(t, store, root, query)
		if len(hits) != len(want) {
			t.Fatalf("fuzzy %q = %v, want %v", query, hits, want)
		}
		for _, id := range want {
			if !hits[id] {
				t.Fatalf("fuzzy %q missing %s: %v", query, id, hits)
			}
		}
	}
	for _, query := range []string{
		tokenizedSecret, hashedSecret, encryptedSecret,
		inlineTokenSecret, inlineTokenPublic, inlineHashSecret, inlineEncryptSecret,
	} {
		if hits := fuzzyHitSet(t, store, root, query); len(hits) != 0 {
			t.Fatalf("fuzzy %q leaked non-searchable document: %v", query, hits)
		}
	}

	bm25, err := store.SearchBM25(ctx, root, tokenizedSecret, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(bm25) != 1 || bm25[0].ID != "tokenized" {
		t.Fatalf("tokenized BM25 = %+v, want tokenized", bm25)
	}
	bm25, err = store.SearchBM25(ctx, root, hashedSecret, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(bm25) != 1 || bm25[0].ID != "hashed" {
		t.Fatalf("hashed BM25 = %+v, want hashed", bm25)
	}
	bm25, err = store.SearchBM25(ctx, root, encryptedSecret, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(bm25) != 0 {
		t.Fatalf("encrypted BM25 = %+v, want none", bm25)
	}
	keyword, err := store.KeywordHits(ctx, root, "cipherkw", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keyword) != 0 {
		t.Fatalf("encrypted keyword hits = %+v, want none", keyword)
	}
	keyword, err = store.KeywordHits(ctx, root, "aardvark", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(keyword) != 1 || keyword[0].ID != "aardvark" {
		t.Fatalf("normal keyword hits = %+v, want aardvark", keyword)
	}

	explanation, err := store.ExplainFuzzy(ctx, root, "sharedword", "zebra")
	if err != nil {
		t.Fatal(err)
	}
	if explanation.Score <= 0 {
		t.Fatalf("fuzzy explanation score = %v, want > 0", explanation.Score)
	}
	if _, err := store.ExplainFuzzy(ctx, root, tokenizedSecret, "tokenized"); !errors.Is(err, search.ErrConceptNotFound) {
		t.Fatalf("ExplainFuzzy for tokenized = %v, want ErrConceptNotFound", err)
	}
	hybrid, err := store.ExplainHybrid(ctx, root, "sharedword", 10, "aardvark")
	if err != nil {
		t.Fatal(err)
	}
	if hybrid.Target != "aardvark" || hybrid.Fuzzy.Score <= 0 {
		t.Fatalf("unexpected hybrid explanation: %+v", hybrid)
	}
}

func TestPrivacyOnlyBundleEmptyVocabularyReturnsEmpty(t *testing.T) {
	ctx := context.Background()
	configurePrivacyTestKey(t)
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const tokenizedSecret = "qzxvtokenprotected"
	bundle := &contractv1.Bundle{
		Root: root,
		Concepts: []contractv1.OkfConcept{
			{
				ID: "cipher", Path: "cipher.md", Type: "Concept", Keywords: []string{"cipherkw"},
				Body:    privacySecret,
				Privacy: &contractv1.PrivacyDirective{Policy: contractv1.PrivacyEncrypt, KeyID: testPrivacyKeyID},
			},
			{
				ID: "tokenized", Path: "tokenized.md", Type: "Concept", Keywords: []string{"tokenkw"},
				Body:    tokenizedSecret,
				Privacy: &contractv1.PrivacyDirective{Policy: contractv1.PrivacyTokenize, KeyID: testPrivacyKeyID},
			},
		},
		Validation: contractv1.Validation{Valid: true},
	}
	if _, err := store.Ingest(ctx, bundle, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	raw := storeTestDB(t, dbPath)
	var count int
	if err := raw.QueryRow(
		"SELECT COUNT(*) FROM search_tokens WHERE bundle_root = ?", root).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("search_tokens = %d for privacy-only bundle, want 0", count)
	}

	hits, err := store.FuzzyHits(ctx, root, "anything", 10)
	if err != nil {
		t.Fatalf("FuzzyHits on empty vocabulary = %v, want nil error", err)
	}
	if errors.Is(err, sqlitestore.ErrSearchIndexUnavailable) || len(hits) != 0 {
		t.Fatalf("FuzzyHits = %+v, %v, want empty without ErrSearchIndexUnavailable", hits, err)
	}
	hits, err = store.FuzzyHits(ctx, root, "", 10)
	if err != nil || len(hits) != 0 {
		t.Fatalf("FuzzyHits empty query = %+v, %v", hits, err)
	}
	if _, err := store.ExplainFuzzy(ctx, root, "anything", "tokenized"); !errors.Is(err, search.ErrConceptNotFound) {
		t.Fatalf("ExplainFuzzy on privacy-only bundle = %v, want ErrConceptNotFound", err)
	}
	bm25, err := store.SearchBM25(ctx, root, tokenizedSecret, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(bm25) != 1 || bm25[0].ID != "tokenized" {
		t.Fatalf("tokenized alias BM25 = %+v, want tokenized", bm25)
	}
	bm25, err = store.SearchBM25(ctx, root, privacySecret, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(bm25) != 0 {
		t.Fatalf("encrypted BM25 = %+v, want none", bm25)
	}
}

func TestSyncUpdateRepopulatesPrivacySafeSearchTokens(t *testing.T) {
	ctx := context.Background()
	configurePrivacyTestKey(t)
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "index.db")
	const (
		tokenizedSecret = "qzxvtokenprotected"
		inlineSecret    = "qzxvinlineprotectedtoken"
		inlinePublic    = "qzxvinlinepublictoken"
	)
	writeBundleFile(t, root, "plain.md", `---
type: Concept
title: "Plain"
keywords:
  - "plain"
---
sharedword initial
`)
	writeBundleFile(t, root, "token.md", `---
type: Concept
title: "Token"
keywords:
  - "token"
privacy:
  policy: tokenize
  key_id: `+testPrivacyKeyID+`
---
`+tokenizedSecret+`
`)
	writeBundleFile(t, root, "inline.md", `---
type: Concept
title: "Inline"
keywords:
  - "inline"
---
`+inlinePublic+` <!-- kumonosu:tokenize key_id="`+testPrivacyKeyID+`" -->`+inlineSecret+`<!-- /kumonosu:tokenize -->
`)

	bundle, err := okf.ParseBundle(ctx, root, okf.Options{Cache: false})
	if err != nil {
		t.Fatal(err)
	}
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Ingest(ctx, bundle, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		t.Fatal(err)
	}
	if hits := fuzzyHitSet(t, store, root, "initial"); len(hits) != 1 || !hits["plain"] {
		t.Fatalf("initial fuzzy hits = %v, want plain", hits)
	}

	writeBundleFile(t, root, "plain.md", `---
type: Concept
title: "Plain"
keywords:
  - "plain"
---
sharedword updatedword
`)
	if report, err := store.Sync(ctx, root, sqlitestore.SyncOptions{}); err != nil {
		t.Fatal(err)
	} else if report.Updated != 1 {
		t.Fatalf("sync report = %+v, want updated=1", report)
	}
	if hits := fuzzyHitSet(t, store, root, "updatedword"); len(hits) != 1 || !hits["plain"] {
		t.Fatalf("updated fuzzy hits = %v, want plain", hits)
	}
	if hits := fuzzyHitSet(t, store, root, tokenizedSecret); len(hits) != 0 {
		t.Fatalf("tokenized fuzzy hits = %v, want none", hits)
	}
	if hits := fuzzyHitSet(t, store, root, inlineSecret); len(hits) != 0 {
		t.Fatalf("inline secret fuzzy hits = %v, want none", hits)
	}
	if hits := fuzzyHitSet(t, store, root, inlinePublic); len(hits) != 0 {
		t.Fatalf("mixed fuzzy hits = %v, want none", hits)
	}
	raw := storeTestDB(t, dbPath)
	assertNoSearchTokenLeak(t, raw, root, 1, tokenizedSecret, inlineSecret, inlinePublic)
	rows, err := raw.Query(
		"SELECT id FROM documents WHERE bundle_root = ? AND privacy_policy = 'none' ORDER BY id", root)
	if err != nil {
		t.Fatal(err)
	}
	searchable := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		searchable = append(searchable, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(searchable) != 1 || searchable[0] != "plain" {
		t.Fatalf("searchable ids = %v, want [plain]", searchable)
	}
	bm25, err := store.SearchBM25(ctx, root, tokenizedSecret, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(bm25) != 1 || bm25[0].ID != "token" {
		t.Fatalf("tokenized alias BM25 = %+v, want token", bm25)
	}
}
