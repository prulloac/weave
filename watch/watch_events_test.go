package watch_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/okf"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
	"github.com/prulloac/kumonosu/watch"
)

const onePixelPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

type runningWatcher struct {
	root       string
	store      *sqlitestore.Store
	ready      chan struct{}
	reports    chan contractv1.SyncReport
	errors     chan error
	cancel     context.CancelFunc
	done       chan error
	mu         sync.Mutex
	syncCount  int
	initial    contractv1.SyncReport
	stopped    bool
	stopResult error
}

func startWatcher(t *testing.T, root string, store *sqlitestore.Store, interval time.Duration) *runningWatcher {
	t.Helper()
	rw := &runningWatcher{
		root:    root,
		store:   store,
		ready:   make(chan struct{}),
		reports: make(chan contractv1.SyncReport, 64),
		errors:  make(chan error, 64),
		done:    make(chan error, 1),
	}
	watcher, err := watch.New(watch.Options{
		Root:     root,
		Store:    store,
		Interval: interval,
		OnSync: func(report contractv1.SyncReport) {
			rw.mu.Lock()
			rw.syncCount++
			rw.mu.Unlock()
			select {
			case rw.reports <- report:
			default:
			}
		},
		OnError: func(err error) {
			select {
			case rw.errors <- err:
			default:
			}
		},
		OnReady: func() { close(rw.ready) },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	rw.cancel = cancel
	go func() { rw.done <- watcher.Run(ctx) }()
	waitReady(t, rw.ready)
	select {
	case report := <-rw.reports:
		rw.initial = report
	case <-time.After(2 * time.Second):
		t.Fatal("missing initial sync report")
	}
	return rw
}

func (rw *runningWatcher) syncs() int {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	return rw.syncCount
}

func (rw *runningWatcher) nextReport(t *testing.T) contractv1.SyncReport {
	t.Helper()
	select {
	case report := <-rw.reports:
		return report
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for sync report")
		return contractv1.SyncReport{}
	}
}

func (rw *runningWatcher) waitError(t *testing.T) error {
	t.Helper()
	select {
	case err := <-rw.errors:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for watch error")
		return nil
	}
}

func (rw *runningWatcher) stop(t *testing.T) {
	t.Helper()
	if rw.stopped {
		return
	}
	rw.stopped = true
	rw.cancel()
	select {
	case err := <-rw.done:
		rw.stopResult = err
	case <-time.After(5 * time.Second):
		t.Fatal("watcher did not stop")
	}
	if rw.stopResult != nil {
		t.Fatalf("watcher shutdown: %v", rw.stopResult)
	}
}

func decodePNG(t *testing.T) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(onePixelPNGBase64)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func ingestBundleWithAssetTypes(t *testing.T, store *sqlitestore.Store, root string, assetTypes []string) {
	t.Helper()
	bundle, err := okf.ParseBundle(context.Background(), root, okf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Ingest(context.Background(), bundle, sqlitestore.IngestOptions{
		Mode:       "strict",
		AssetTypes: assetTypes,
	}); err != nil {
		t.Fatal(err)
	}
}

func writeMarkdown(t *testing.T, path, title, keyword, body string) {
	t.Helper()
	content := "---\ntype: Concept\ntitle: \"" + title + "\"\nkeywords:\n  - \"" + keyword + "\"\n---\n\n# " + title + "\n\n" + body + "\n"
	writeFile(t, path, content)
}

func conceptByID(bundle *contractv1.Bundle, id string) (contractv1.OkfConcept, bool) {
	for _, concept := range bundle.Concepts {
		if concept.ID == id {
			return concept, true
		}
	}
	return contractv1.OkfConcept{}, false
}

func TestWatchEventCreateIndexesDocument(t *testing.T) {
	root := copyBundle(t)
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)

	writeMarkdown(t, filepath.Join(root, "created.md"), "Created", "newlycreated", "Created while watching.")
	waitFor(t, func() bool {
		bundle, err := store.LoadBundle(context.Background(), root)
		if err != nil {
			return false
		}
		_, ok := conceptByID(bundle, "created")
		return ok
	})
	report := rw.nextReport(t)
	if report.Added != 1 {
		t.Fatalf("expected added=1, got %+v", report)
	}
	bundle, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	concept, ok := conceptByID(bundle, "created")
	if !ok || !strings.Contains(concept.Body, "Created while watching") {
		t.Fatalf("created document missing or wrong: %+v", concept)
	}
}

func TestWatchEventModifyUpdatesSearch(t *testing.T) {
	root := copyBundle(t)
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)

	writeMarkdown(t, filepath.Join(root, "b.md"), "B Updated", "zephyrkeyword", "Updated body for search.")
	waitFor(t, func() bool {
		bundle, err := store.LoadBundle(context.Background(), root)
		return err == nil && strings.Contains(conceptBody(bundle, "b"), "Updated body for search")
	})
	hits, err := store.KeywordHits(context.Background(), root, "zephyrkeyword", 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, hit := range hits {
		if hit.ID == "b" {
			found = true
		}
	}
	if !found {
		t.Fatalf("search did not find updated document: %+v", hits)
	}
}

func TestWatchEventDeleteRemovesDocumentAndEdges(t *testing.T) {
	root := copyBundle(t)
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)

	if err := os.Remove(filepath.Join(root, "c.md")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		bundle, err := store.LoadBundle(context.Background(), root)
		return err == nil && !hasConcept(bundle, "c")
	})
	bundle, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	for _, concept := range bundle.Concepts {
		for _, link := range concept.Links {
			if link.Resolved != nil && strings.TrimSuffix(*link.Resolved, ".md") == "c" && link.ResolvesInBundle {
				t.Fatalf("edge to deleted concept still resolves: %+v", concept.Links)
			}
		}
	}
}

func TestWatchNewSubdirectoriesWatchedRecursively(t *testing.T) {
	root := copyBundle(t)
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)

	nested := filepath.Join(root, "projects", "sub")
	writeMarkdown(t, filepath.Join(nested, "deep.md"), "Deep", "deepdoc", "Deeply nested first body.")
	waitFor(t, func() bool {
		bundle, err := store.LoadBundle(context.Background(), root)
		return err == nil && strings.Contains(conceptBody(bundle, "projects/sub/deep"), "Deeply nested first body")
	})

	writeMarkdown(t, filepath.Join(nested, "deep.md"), "Deep", "deepdoc", "Deeply nested edited body.")
	waitFor(t, func() bool {
		bundle, err := store.LoadBundle(context.Background(), root)
		return err == nil && strings.Contains(conceptBody(bundle, "projects/sub/deep"), "Deeply nested edited body")
	})
}

func TestWatchIgnoresChangesOutsideBundleRoot(t *testing.T) {
	root := copyBundle(t)
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "outside.md")
	writeMarkdown(t, outsideFile, "Outside", "outside", "Outside initial.")

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)
	baseline := rw.syncs()

	writeMarkdown(t, outsideFile, "Outside", "outside", "Outside changed.")
	time.Sleep(150 * time.Millisecond)
	if got := rw.syncs(); got != baseline {
		t.Fatalf("outside change triggered sync: %d -> %d", baseline, got)
	}
	bundle, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if hasConcept(bundle, "outside") || hasConcept(bundle, "../outside") {
		t.Fatal("outside file appeared in stored bundle")
	}
}

func TestWatchIgnoresIgnoredDirectories(t *testing.T) {
	root := copyBundle(t)
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)
	baseline := rw.syncs()

	paths := map[string]string{
		".git/ignored-git.md":        "ignored-git",
		"node_modules/ignored-nm.md": "ignored-nm",
		".kumonosu/ignored-kumonosu.md":    "ignored-kumonosu",
		".hidden/ignored-dot.md":     "ignored-dot",
	}
	for relative := range paths {
		writeMarkdown(t, filepath.Join(root, filepath.FromSlash(relative)), "Ignored", "ignored", "Should never index.")
	}
	time.Sleep(200 * time.Millisecond)
	if got := rw.syncs(); got != baseline {
		t.Fatalf("ignored directories triggered sync: %d -> %d", baseline, got)
	}
	bundle, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	for _, concept := range bundle.Concepts {
		for _, forbidden := range []string{".git/", "node_modules/", ".kumonosu/", ".hidden/"} {
			if strings.Contains(concept.Path, forbidden) {
				t.Fatalf("ignored concept appeared: %+v", concept)
			}
		}
	}
}

func TestWatchIgnoresTempAndSwapFiles(t *testing.T) {
	root := copyBundle(t)
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)
	baseline := rw.syncs()

	for _, name := range []string{".dotfile.md", "note.md~", "draft.tmp", "edit.swp"} {
		writeMarkdown(t, filepath.Join(root, name), "Temp", "temp", "Temporary content.")
	}
	time.Sleep(200 * time.Millisecond)
	if got := rw.syncs(); got != baseline {
		t.Fatalf("temp/swap files triggered sync: %d -> %d", baseline, got)
	}
	bundle, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".dotfile.md", "note.md~", "draft.tmp", "edit.swp"} {
		if _, ok := conceptByID(bundle, strings.TrimSuffix(name, ".md")); ok {
			t.Fatalf("temporary file %q became a concept", name)
		}
	}
}

func TestWatchIgnoresNonParticipatingFiles(t *testing.T) {
	root := copyBundle(t)
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)
	baseline := rw.syncs()

	if err := os.WriteFile(filepath.Join(root, "image.png"), decodePNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "notes.txt"), "plain text\n")
	time.Sleep(200 * time.Millisecond)
	if got := rw.syncs(); got != baseline {
		t.Fatalf("non-participating files triggered sync: %d -> %d", baseline, got)
	}
	bundle, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if hasConcept(bundle, "image.png") || hasConcept(bundle, "notes.txt") {
		t.Fatal("non-participating file appeared in stored bundle")
	}
}

func TestWatchAssetFilterTriggersSyncForMatchingAssets(t *testing.T) {
	root := copyBundle(t)
	store, _ := openStore(t)
	defer store.Close()
	ingestBundleWithAssetTypes(t, store, root, []string{"image/png"})

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)

	png := decodePNG(t)
	if err := os.WriteFile(filepath.Join(root, "photo.png"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		bundle, err := store.LoadBundle(context.Background(), root)
		if err != nil {
			return false
		}
		concept, ok := conceptByID(bundle, "photo.png")
		return ok && concept.MediaType == "image/png" && bytes.Equal(concept.BodyBytes, png)
	})

	updated := append(append([]byte{}, png...), []byte("updated")...)
	if err := os.WriteFile(filepath.Join(root, "photo.png"), updated, 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		bundle, err := store.LoadBundle(context.Background(), root)
		if err != nil {
			return false
		}
		concept, ok := conceptByID(bundle, "photo.png")
		return ok && bytes.HasSuffix(concept.BodyBytes, []byte("updated"))
	})

	// A file that does not match the stored filter still never triggers sync.
	baseline := rw.syncs()
	writeFile(t, filepath.Join(root, "ignored.txt"), "not an image\n")
	time.Sleep(150 * time.Millisecond)
	if got := rw.syncs(); got != baseline {
		t.Fatalf("non-matching file triggered sync: %d -> %d", baseline, got)
	}
}

func TestWatchAtomicSaveUpdatesDestinationOnly(t *testing.T) {
	root := copyBundle(t)
	notePath := filepath.Join(root, "note.md")
	writeMarkdown(t, notePath, "Note", "atomic", "Original note body.")
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)
	baseline := rw.syncs()

	tempPath := filepath.Join(root, "note.md.tmp")
	writeMarkdown(t, tempPath, "Note", "atomic", "Atomically saved note body.")
	time.Sleep(150 * time.Millisecond)
	if got := rw.syncs(); got != baseline {
		t.Fatalf("temporary file triggered sync before rename: %d -> %d", baseline, got)
	}

	if err := os.Rename(tempPath, notePath); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		bundle, err := store.LoadBundle(context.Background(), root)
		return err == nil && strings.Contains(conceptBody(bundle, "note"), "Atomically saved note body")
	})
	report := rw.nextReport(t)
	if report.Removed != 0 || report.Updated != 1 || report.Added != 0 {
		t.Fatalf("atomic save report = %+v, want updated=1 removed=0 added=0", report)
	}
	bundle, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if hasConcept(bundle, "note.md.tmp") {
		t.Fatal("temporary file became a concept")
	}
}

func TestWatchRenameIsDeletePlusCreate(t *testing.T) {
	root := copyBundle(t)
	writeMarkdown(t, filepath.Join(root, "old.md"), "Old", "rename", "Renamed content.")
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)

	if err := os.Rename(filepath.Join(root, "old.md"), filepath.Join(root, "new.md")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		bundle, err := store.LoadBundle(context.Background(), root)
		return err == nil && !hasConcept(bundle, "old") && hasConcept(bundle, "new")
	})
	report := rw.nextReport(t)
	if report.Added != 1 || report.Removed != 1 || report.Updated != 0 {
		t.Fatalf("rename report = %+v, want added=1 removed=1 updated=0", report)
	}
}

func TestWatchBurstEditsCoalesceIntoSingleSync(t *testing.T) {
	root := copyBundle(t)
	writeMarkdown(t, filepath.Join(root, "extra.md"), "Extra", "extra", "Extra initial.")
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	rw := startWatcher(t, root, store, 150*time.Millisecond)
	defer rw.stop(t)
	baseline := rw.syncs()

	writeMarkdown(t, filepath.Join(root, "d.md"), "D", "burstkeyword", "Burst created document.")
	writeMarkdown(t, filepath.Join(root, "b.md"), "B", "burstkeyword", "Burst modified document.")
	if err := os.Rename(filepath.Join(root, "extra.md"), filepath.Join(root, "renamed.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "a.md")); err != nil {
		t.Fatal(err)
	}

	waitFor(t, func() bool {
		bundle, err := store.LoadBundle(context.Background(), root)
		if err != nil {
			return false
		}
		_, hasD := conceptByID(bundle, "d")
		_, hasRenamed := conceptByID(bundle, "renamed")
		return hasD && hasRenamed &&
			!hasConcept(bundle, "extra") &&
			!hasConcept(bundle, "a") &&
			strings.Contains(conceptBody(bundle, "b"), "Burst modified document")
	})
	time.Sleep(300 * time.Millisecond)
	if got := rw.syncs() - baseline; got != 1 {
		t.Fatalf("burst produced %d syncs, want 1", got)
	}

	fresh, err := okf.ParseBundle(context.Background(), root, okf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Concepts) != len(fresh.Concepts) {
		t.Fatalf("stored concepts = %d, fresh = %d", len(stored.Concepts), len(fresh.Concepts))
	}
	for _, expected := range fresh.Concepts {
		actual, ok := conceptByID(stored, expected.ID)
		if !ok || actual.Body != expected.Body {
			t.Fatalf("stored concept %q diverged from fresh sync", expected.ID)
		}
	}
	hits, err := store.KeywordHits(context.Background(), root, "burstkeyword", 10)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, hit := range hits {
		found[hit.ID] = true
	}
	if !found["b"] || !found["d"] {
		t.Fatalf("final search results missing burst documents: %+v", hits)
	}
}

func TestWatchQueriesRemainReadableDuringSync(t *testing.T) {
	root := copyBundle(t)
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)

	stopReaders := make(chan struct{})
	readerErrors := make(chan error, 16)
	var wait sync.WaitGroup
	for i := 0; i < 4; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for {
				select {
				case <-stopReaders:
					return
				default:
				}
				bundle, err := store.LoadBundle(context.Background(), root)
				if err != nil {
					select {
					case readerErrors <- err:
					default:
					}
					return
				}
				if len(bundle.Concepts) == 0 {
					select {
					case readerErrors <- os.ErrInvalid:
					default:
					}
					return
				}
				if _, err := store.KeywordHits(context.Background(), root, "batch", 10); err != nil {
					select {
					case readerErrors <- err:
					default:
					}
					return
				}
			}
		}()
	}

	for i := 0; i < 25; i++ {
		name := fmt.Sprintf("batch-%02d.md", i)
		writeMarkdown(t, filepath.Join(root, name), "Batch", "batch", "Batch content.")
	}
	last := "batch-final.md"
	writeMarkdown(t, filepath.Join(root, last), "Batch", "batch", "Batch final content.")
	waitFor(t, func() bool {
		bundle, err := store.LoadBundle(context.Background(), root)
		return err == nil && strings.Contains(conceptBody(bundle, "batch-final"), "Batch final content")
	})
	close(stopReaders)
	wait.Wait()
	select {
	case err := <-readerErrors:
		t.Fatalf("reader failed during sync: %v", err)
	default:
	}
}

func TestWatchParseFailureRetainsPreviousDocument(t *testing.T) {
	root := copyBundle(t)
	notePath := filepath.Join(root, "b.md")
	writeMarkdown(t, notePath, "B Good", "good", "Previous good content stays available.")
	store, _ := openStore(t)
	defer store.Close()
	ingestBundle(t, store, root)

	rw := startWatcher(t, root, store, 20*time.Millisecond)
	defer rw.stop(t)
	baseline := rw.syncs()

	writeFile(t, notePath, "---\ntype: Concept\ntitle: [unterminated\nkeywords:\n  - broken\n---\n\n# Broken\n")
	err := rw.waitError(t)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "parse") {
		t.Fatalf("expected parse error, got %v", err)
	}
	bundle, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(conceptBody(bundle, "b"), "Previous good content stays available") {
		t.Fatal("parse failure discarded previous good document")
	}
	if got := rw.syncs(); got != baseline {
		t.Fatalf("parse failure emitted a sync: %d -> %d", baseline, got)
	}

	writeMarkdown(t, notePath, "B Fixed", "fixed", "Recovered valid content.")
	waitFor(t, func() bool {
		bundle, err := store.LoadBundle(context.Background(), root)
		return err == nil && strings.Contains(conceptBody(bundle, "b"), "Recovered valid content")
	})
}
