package operations

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	_ "modernc.org/sqlite"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func cacheTestWrite(t *testing.T, root, name, keywords, body string) {
	t.Helper()
	content := "---\ntype: Concept\ntitle: \"" + name + "\"\nkeywords:\n  - \"" + keywords + "\"\n---\n\n# " + name + "\n\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(root, name+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func cacheTestExecutor() *Executor {
	return New("test", engine.Options{})
}

func cacheTestSuccess(t *testing.T, value any) any {
	t.Helper()
	envelope, ok := value.(contractv1.SuccessEnvelope)
	if !ok {
		t.Fatalf("expected success envelope, got %T: %+v", value, value)
	}
	return envelope.Result
}

func cacheTestFailure(t *testing.T, value any) contractv1.OperationError {
	t.Helper()
	envelope, ok := value.(contractv1.FailureEnvelope)
	if !ok {
		t.Fatalf("expected failure envelope, got %T: %+v", value, value)
	}
	return envelope.Error
}

func cacheTestIngest(t *testing.T, exec *Executor, root, db string) {
	t.Helper()
	cacheTestSuccess(t, exec.Execute(context.Background(), contractv1.OperationRequest{
		Op: contractv1.OpIngest, Path: root, DB: db, Strict: true,
	}))
}

func cacheTestShow(t *testing.T, exec *Executor, root, db, id string) *contractv1.ShowResult {
	t.Helper()
	result := cacheTestSuccess(t, exec.Execute(context.Background(), contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: root, DB: db, Target: id,
	}))
	view, ok := result.(*contractv1.ShowResult)
	if !ok {
		t.Fatalf("expected ShowResult, got %T", result)
	}
	return view
}

func cacheTestStore(t *testing.T, exec *Executor, root, db, id, content string) contractv1.StoreResult {
	t.Helper()
	keywords := []string{"inline"}
	result := cacheTestSuccess(t, exec.Execute(context.Background(), contractv1.OperationRequest{
		Op:       contractv1.OpStore,
		Path:     root,
		DB:       db,
		ID:       id,
		Type:     "note",
		Keywords: keywords,
		Content:  &content,
	}))
	stored, ok := result.(contractv1.StoreResult)
	if !ok {
		t.Fatalf("expected StoreResult, got %T", result)
	}
	return stored
}

func cacheTestSync(t *testing.T, exec *Executor, root, db string) contractv1.SyncReport {
	t.Helper()
	result := cacheTestSuccess(t, exec.Execute(context.Background(), contractv1.OperationRequest{
		Op: contractv1.OpSync, Path: root, DB: db,
	}))
	report, ok := result.(contractv1.SyncReport)
	if !ok {
		t.Fatalf("expected SyncReport, got %T", result)
	}
	return report
}

func TestReadCacheHitMissParity(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	cacheTestWrite(t, root, "a", "alpha", "Alpha body linking [B](b.md).")
	cacheTestWrite(t, root, "b", "beta", "Beta body linking [A](a.md).")
	db := filepath.Join(t.TempDir(), "index.db")

	cachedExec := cacheTestExecutor()
	cacheTestIngest(t, cachedExec, root, db)
	uncachedExec := cacheTestExecutor()

	requests := []contractv1.OperationRequest{
		{Op: contractv1.OpParse, Path: root, DB: db},
		{Op: contractv1.OpGraph, Path: root, DB: db},
		{Op: contractv1.OpList, Path: root, DB: db},
		{Op: contractv1.OpShow, Path: root, DB: db, Target: "a"},
		{Op: contractv1.OpBacklinks, Path: root, DB: db, Target: "a"},
		{Op: contractv1.OpPath, Path: root, DB: db, From: "a", To: "b"},
		{Op: contractv1.OpRelate, Path: root, DB: db, Target: "a"},
		{Op: contractv1.OpAudit, Path: root, DB: db},
	}

	for _, request := range requests {
		cached := cacheTestSuccess(t, cachedExec.Execute(ctx, request))
		uncached := cacheTestSuccess(t, uncachedExec.Execute(ctx, request))
		if !reflect.DeepEqual(cached, uncached) {
			t.Fatalf("%s cached/uncached mismatch:\ncached:   %+v\nuncached: %+v", request.Op, cached, uncached)
		}
	}

	stats := cachedExec.engineCache().Stats()
	if stats.Misses == 0 || stats.Hits == 0 {
		t.Fatalf("expected cache hits and misses after repeated reads, got %+v", stats)
	}
	if stats.Entries != 1 {
		t.Fatalf("expected one cached engine for the bundle, got %+v", stats)
	}
}

func TestReadCacheOwnWritesInvalidate(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	cacheTestWrite(t, root, "a", "alpha", "Alpha body v1.")
	cacheTestWrite(t, root, "b", "beta", "Beta body v1.")
	db := filepath.Join(t.TempDir(), "index.db")
	exec := cacheTestExecutor()
	cacheTestIngest(t, exec, root, db)

	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "Alpha body v1") {
		t.Fatalf("initial show = %+v", view)
	}
	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "Alpha body v1") {
		t.Fatalf("cached show = %+v", view)
	}
	before := exec.engineCache().Stats()
	if before.Hits == 0 || before.Entries != 1 {
		t.Fatalf("warm cache stats = %+v", before)
	}

	// No-op sync must not change generation and keeps serving the cached model.
	store, err := sqlitestore.OpenExisting(db)
	if err != nil {
		t.Fatal(err)
	}
	stateBefore, err := store.BundleState(ctx, root)
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	if report := cacheTestSync(t, exec, root, db); report.Updated != 0 || report.Added != 0 || report.Removed != 0 {
		store.Close()
		t.Fatalf("no-op sync report = %+v", report)
	}
	stateAfter, err := store.BundleState(ctx, root)
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	if stateAfter.Generation != stateBefore.Generation {
		store.Close()
		t.Fatalf("no-op sync changed generation %d -> %d", stateBefore.Generation, stateAfter.Generation)
	}
	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "Alpha body v1") {
		store.Close()
		t.Fatalf("no-op sync show = %+v", view)
	}
	afterNoop := exec.engineCache().Stats()
	if afterNoop.Hits <= before.Hits || afterNoop.Invalidations != before.Invalidations {
		store.Close()
		t.Fatalf("no-op sync disturbed cache: before=%+v after=%+v", before, afterNoop)
	}

	// Sync change invalidates.
	cacheTestWrite(t, root, "a", "alpha", "Alpha body v2.")
	if report := cacheTestSync(t, exec, root, db); report.Updated != 1 {
		store.Close()
		t.Fatalf("sync report = %+v", report)
	}
	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "Alpha body v2") {
		store.Close()
		t.Fatalf("post-sync show = %+v", view)
	}
	stateSync, err := store.BundleState(ctx, root)
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	if stateSync.Generation <= stateAfter.Generation {
		store.Close()
		t.Fatalf("sync did not bump generation: %d -> %d", stateAfter.Generation, stateSync.Generation)
	}
	store.Close()

	// Ingest/rebuild invalidate and replace the cached model.
	cacheTestWrite(t, root, "a", "alpha", "Alpha body v3.")
	cacheTestIngest(t, exec, root, db)
	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "Alpha body v3") {
		t.Fatalf("post-ingest show = %+v", view)
	}
	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "Alpha body v3") {
		t.Fatalf("post-ingest cached show = %+v", view)
	}

	// Inline store create and update invalidate.
	if stored := cacheTestStore(t, exec, root, db, "note", "inline body v1"); !stored.Created {
		t.Fatalf("store create = %+v", stored)
	}
	if view := cacheTestShow(t, exec, root, db, "note"); !strings.Contains(view.Body, "inline body v1") {
		t.Fatalf("post-store show = %+v", view)
	}
	if stored := cacheTestStore(t, exec, root, db, "note", "inline body v2"); !stored.Updated {
		t.Fatalf("store update = %+v", stored)
	}
	if view := cacheTestShow(t, exec, root, db, "note"); !strings.Contains(view.Body, "inline body v2") {
		t.Fatalf("post-store-update show = %+v", view)
	}

	// mv rewrites files and syncs the index, invalidating the old model.
	cacheTestShow(t, exec, root, db, "a")
	result := cacheTestSuccess(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpMv, Path: root, DB: db, From: "a.md", To: "c.md",
	}))
	if _, ok := result.(contractv1.MoveResult); !ok {
		t.Fatalf("expected MoveResult, got %T", result)
	}
	if view := cacheTestShow(t, exec, root, db, "c"); !strings.Contains(view.Body, "Alpha body v3") {
		t.Fatalf("post-move show = %+v", view)
	}
	if failure := cacheTestFailure(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpShow, Path: root, DB: db, Target: "a",
	})); failure.Code != contractv1.ErrConceptNotFound {
		t.Fatalf("old id after move code = %s, want CONCEPT_NOT_FOUND", failure.Code)
	}
}

func TestReadCacheExternalWriterAndStaleGeneration(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	cacheTestWrite(t, root, "a", "alpha", "Alpha body v1.")
	db := filepath.Join(t.TempDir(), "index.db")
	exec := cacheTestExecutor()
	cacheTestIngest(t, exec, root, db)

	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "Alpha body v1") {
		t.Fatalf("initial show = %+v", view)
	}
	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "Alpha body v1") {
		t.Fatalf("cached show = %+v", view)
	}

	// A separate store handle commits a sync; the cached executor must see it.
	cacheTestWrite(t, root, "a", "alpha", "Alpha body external.")
	external, err := sqlitestore.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := external.Sync(ctx, root, sqlitestore.SyncOptions{}); err != nil {
		external.Close()
		t.Fatal(err)
	}
	external.Close()
	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "Alpha body external") {
		t.Fatalf("external writer not visible: %+v", view)
	}

	// A second executor writer is also visible.
	other := cacheTestExecutor()
	cacheTestWrite(t, root, "a", "alpha", "Alpha body second.")
	cacheTestSync(t, other, root, db)
	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "Alpha body second") {
		t.Fatalf("second executor not visible: %+v", view)
	}

	// Direct SQL generation bump without executor invalidation makes the old
	// key stale; the validator refuses to serve it and the next read reloads.
	store, err := sqlitestore.OpenExisting(db)
	if err != nil {
		t.Fatal(err)
	}
	state, err := store.BundleState(ctx, root)
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	store.Close()
	staleKey := engineCacheKey(canonicalDBIdentity(db), canonicalBundleRoot(root), "", state)
	if _, ok := exec.engineCache().Get(staleKey); !ok {
		t.Fatal("expected warmed entry for current generation")
	}
	raw, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("UPDATE bundles SET generation = generation + 1 WHERE bundle_root = ?", root); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	if _, err := raw.Exec(`UPDATE documents SET body_raw = 'raw external body' WHERE bundle_root = ? AND id = 'a'`, root); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	raw.Close()
	if _, ok := exec.engineCache().Get(staleKey); ok {
		t.Fatal("stale generation key was served")
	}
	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "raw external body") {
		t.Fatalf("stale generation data served: %+v", view)
	}
}

func TestReadCachePrivacyBoundaries(t *testing.T) {
	ctx := context.Background()
	key := strings.Repeat("ab", 32)
	t.Setenv("KUMONOSU_KEY_CACHE_PRIVACY", key)
	root := t.TempDir()
	secret := "zanzibar-cache-secret"
	content := "---\ntype: Concept\ntitle: \"Secret\"\nkeywords:\n  - \"secret\"\nprivacy:\n  policy: encrypt\n  provider: aes-256-gcm\n  key_id: cache-privacy\n---\n\n# Secret\n\n" + secret + "\n"
	if err := os.WriteFile(filepath.Join(root, "secret.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "index.db")
	exec := cacheTestExecutor()
	cacheTestIngest(t, exec, root, db)

	show := func(decrypt bool) *contractv1.ShowResult {
		t.Helper()
		result := cacheTestSuccess(t, exec.Execute(ctx, contractv1.OperationRequest{
			Op: contractv1.OpShow, Path: root, DB: db, Target: "secret", Decrypt: decrypt,
		}))
		view, ok := result.(*contractv1.ShowResult)
		if !ok {
			t.Fatalf("expected ShowResult, got %T", result)
		}
		return view
	}
	if view := show(false); view.Body != "" || strings.Contains(view.Body, secret) {
		t.Fatalf("redacted show leaked body: %+v", view)
	}
	if view := show(true); !strings.Contains(view.Body, secret) {
		t.Fatalf("decrypted show missing plaintext: %+v", view)
	}
	if view := show(false); view.Body != "" || strings.Contains(view.Body, secret) {
		t.Fatalf("cached decrypted body leaked without decrypt flag: %+v", view)
	}

	// Inspect the cached read model: it must hold the stored ciphertext form.
	store, err := sqlitestore.OpenExisting(db)
	if err != nil {
		t.Fatal(err)
	}
	state, err := store.BundleState(ctx, root)
	store.Close()
	if err != nil {
		t.Fatal(err)
	}
	cacheKey := engineCacheKey(canonicalDBIdentity(db), canonicalBundleRoot(root), "", state)
	eng, ok := exec.engineCache().Get(cacheKey)
	if !ok {
		t.Fatal("expected cached engine")
	}
	found := false
	for _, concept := range eng.Bundle().Concepts {
		if concept.ID != "secret" {
			continue
		}
		found = true
		if strings.Contains(concept.Body, secret) {
			t.Fatalf("cache stored decrypted body: %q", concept.Body)
		}
		if concept.Privacy == nil || concept.Privacy.Policy != contractv1.PrivacyEncrypt {
			t.Fatalf("cache lost privacy metadata: %+v", concept.Privacy)
		}
	}
	if !found {
		t.Fatal("secret concept missing from cached engine")
	}
}

func TestReadCacheWorkspaceSourceInvalidation(t *testing.T) {
	ctx := context.Background()
	rootA := t.TempDir()
	rootB := t.TempDir()
	cacheTestWrite(t, rootA, "one", "alpha", "Source A body v1.")
	cacheTestWrite(t, rootB, "two", "beta", "Source B body v1.")
	db := filepath.Join(t.TempDir(), "index.db")
	exec := cacheTestExecutor()
	sources := []contractv1.SourceSpec{
		{Alias: "docs", Path: rootA},
		{Alias: "notes", Path: rootB},
	}
	cacheTestSuccess(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpIngest, Path: rootA, DB: db, Sources: sources,
	}))
	if view := cacheTestShow(t, exec, rootA, db, "one"); !strings.Contains(view.Body, "Source A body v1") {
		t.Fatalf("source A show = %+v", view)
	}
	if view := cacheTestShow(t, exec, rootB, db, "two"); !strings.Contains(view.Body, "Source B body v1") {
		t.Fatalf("source B show = %+v", view)
	}
	if view := cacheTestShow(t, exec, rootA, db, "one"); !strings.Contains(view.Body, "Source A body v1") {
		t.Fatalf("source A cached show = %+v", view)
	}
	if view := cacheTestShow(t, exec, rootB, db, "two"); !strings.Contains(view.Body, "Source B body v1") {
		t.Fatalf("source B cached show = %+v", view)
	}
	before := exec.engineCache().Stats()
	if before.Entries != 2 {
		t.Fatalf("expected two cached engines, got %+v", before)
	}

	cacheTestWrite(t, rootA, "one", "alpha", "Source A body v2.")
	cacheTestSuccess(t, exec.Execute(ctx, contractv1.OperationRequest{
		Op: contractv1.OpSync, Path: rootA, DB: db, Sources: sources,
	}))
	if view := cacheTestShow(t, exec, rootA, db, "one"); !strings.Contains(view.Body, "Source A body v2") {
		t.Fatalf("source A post-sync show = %+v", view)
	}
	if view := cacheTestShow(t, exec, rootB, db, "two"); !strings.Contains(view.Body, "Source B body v1") {
		t.Fatalf("source B should be unchanged: %+v", view)
	}
	after := exec.engineCache().Stats()
	if after.Entries != 2 || after.Hits <= before.Hits {
		t.Fatalf("source invalidation disturbed unaffected cache entries: before=%+v after=%+v", before, after)
	}
}

func TestReadCacheConcurrentReadersAndWriter(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	cacheTestWrite(t, root, "a", "alpha", "Alpha body start.")
	cacheTestWrite(t, root, "b", "beta", "Beta body stable.")
	db := filepath.Join(t.TempDir(), "index.db")
	exec := cacheTestExecutor()
	cacheTestIngest(t, exec, root, db)
	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "Alpha body start") {
		t.Fatalf("warm show = %+v", view)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 16)
	const readers = 8
	const iterations = 40
	for worker := 0; worker < readers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				switch (worker + i) % 4 {
				case 0:
					envelope := exec.Execute(ctx, contractv1.OperationRequest{
						Op: contractv1.OpShow, Path: root, DB: db, Target: "a",
					})
					if _, ok := envelope.(contractv1.SuccessEnvelope); !ok {
						errCh <- &cacheTestError{"show failed"}
						return
					}
				case 1:
					envelope := exec.Execute(ctx, contractv1.OperationRequest{
						Op: contractv1.OpParse, Path: root, DB: db,
					})
					if _, ok := envelope.(contractv1.SuccessEnvelope); !ok {
						errCh <- &cacheTestError{"parse failed"}
						return
					}
				case 2:
					envelope := exec.Execute(ctx, contractv1.OperationRequest{
						Op: contractv1.OpList, Path: root, DB: db,
					})
					if _, ok := envelope.(contractv1.SuccessEnvelope); !ok {
						errCh <- &cacheTestError{"list failed"}
						return
					}
				default:
					envelope := exec.Execute(ctx, contractv1.OperationRequest{
						Op: contractv1.OpGraph, Path: root, DB: db,
					})
					if _, ok := envelope.(contractv1.SuccessEnvelope); !ok {
						errCh <- &cacheTestError{"graph failed"}
						return
					}
				}
			}
		}(worker)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 12; i++ {
			content := "---\ntype: Concept\ntitle: \"a\"\nkeywords:\n  - \"alpha\"\n---\n\n# a\n\nAlpha body iteration " + string(rune('a'+i)) + ".\n"
			if err := os.WriteFile(filepath.Join(root, "a.md"), []byte(content), 0o644); err != nil {
				errCh <- err
				return
			}
			envelope := exec.Execute(ctx, contractv1.OperationRequest{
				Op: contractv1.OpSync, Path: root, DB: db,
			})
			if _, ok := envelope.(contractv1.SuccessEnvelope); !ok {
				errCh <- &cacheTestError{"writer sync failed"}
				return
			}
			inlineBody := "inline body iteration " + string(rune('a'+i))
			envelope = exec.Execute(ctx, contractv1.OperationRequest{
				Op: contractv1.OpStore, Path: root, DB: db, ID: "inline",
				Type: "note", Keywords: []string{"inline"}, Content: &inlineBody,
			})
			if _, ok := envelope.(contractv1.SuccessEnvelope); !ok {
				errCh <- &cacheTestError{"writer store failed"}
				return
			}
		}
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	cacheTestWrite(t, root, "a", "alpha", "Alpha body final.")
	cacheTestSync(t, exec, root, db)
	if view := cacheTestShow(t, exec, root, db, "a"); !strings.Contains(view.Body, "Alpha body final") {
		t.Fatalf("final show = %+v", view)
	}
	stats := exec.engineCache().Stats()
	if stats.Entries > exec.engineCache().MaxEntries() || stats.Bytes > exec.engineCache().MaxBytes() {
		t.Fatalf("cache exceeded bounds: %+v", stats)
	}
}

type cacheTestError struct{ message string }

func (e *cacheTestError) Error() string { return e.message }
