package watch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/okf"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

type fakeEventBackend struct {
	mu        sync.Mutex
	events    chan fsnotify.Event
	errors    chan error
	added     map[string]int
	removed   map[string]int
	healthy   bool
	closed    bool
	closeCall int
}

func newFakeEventBackend() *fakeEventBackend {
	return &fakeEventBackend{
		events:  make(chan fsnotify.Event, 16),
		errors:  make(chan error, 16),
		added:   make(map[string]int),
		removed: make(map[string]int),
		healthy: true,
	}
}

func (b *fakeEventBackend) Events() <-chan fsnotify.Event { return b.events }
func (b *fakeEventBackend) Errors() <-chan error          { return b.errors }

func (b *fakeEventBackend) Add(path string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return fsnotify.ErrClosed
	}
	b.added[filepath.Clean(path)]++
	return nil
}

func (b *fakeEventBackend) Remove(path string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.removed[filepath.Clean(path)]++
	return nil
}

func (b *fakeEventBackend) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closeCall++
	b.closed = true
	return nil
}

func (b *fakeEventBackend) Healthy() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.healthy && !b.closed
}

func (b *fakeEventBackend) setHealthy(healthy bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.healthy = healthy
}

func (b *fakeEventBackend) isClosed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

func (b *fakeEventBackend) addedPaths() map[string]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	result := make(map[string]int, len(b.added))
	for path, count := range b.added {
		result[path] = count
	}
	return result
}

func (b *fakeEventBackend) sendEvent(event fsnotify.Event) {
	b.events <- event
}

func (b *fakeEventBackend) sendError(err error) {
	b.errors <- err
}

type internalHarness struct {
	root    string
	store   *sqlitestore.Store
	ready   chan struct{}
	reports chan contractv1.SyncReport
	errors  chan error
	cancel  context.CancelFunc
	done    chan error
	mu      sync.Mutex
	syncs   int
}

func newInternalRoot(t *testing.T, setup func(root string)) string {
	t.Helper()
	destination := t.TempDir()
	source := filepath.Join("..", "cmd/kumonosu/testdata/storage/bundle-a")
	if err := os.CopyFS(destination, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	if setup != nil {
		setup(destination)
	}
	return destination
}

func newInternalStore(t *testing.T, root string) *sqlitestore.Store {
	t.Helper()
	store, err := sqlitestore.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := okf.ParseBundle(context.Background(), root, okf.Options{})
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	if _, err := store.Ingest(context.Background(), bundle, sqlitestore.IngestOptions{Mode: "strict"}); err != nil {
		store.Close()
		t.Fatal(err)
	}
	return store
}

func startInternalWatcher(t *testing.T, root string, store *sqlitestore.Store, interval time.Duration) *internalHarness {
	t.Helper()
	h := &internalHarness{
		root:    root,
		store:   store,
		ready:   make(chan struct{}),
		reports: make(chan contractv1.SyncReport, 64),
		errors:  make(chan error, 64),
		done:    make(chan error, 1),
	}
	watcher, err := New(Options{
		Root:     root,
		Store:    store,
		Interval: interval,
		OnSync: func(report contractv1.SyncReport) {
			h.mu.Lock()
			h.syncs++
			h.mu.Unlock()
			select {
			case h.reports <- report:
			default:
			}
		},
		OnError: func(err error) {
			select {
			case h.errors <- err:
			default:
			}
		},
		OnReady: func() { close(h.ready) },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() { h.done <- watcher.Run(ctx) }()
	select {
	case <-h.ready:
	case <-time.After(3 * time.Second):
		t.Fatal("watcher did not become ready")
	}
	select {
	case <-h.reports:
	case <-time.After(2 * time.Second):
		t.Fatal("missing initial sync report")
	}
	return h
}

func (h *internalHarness) syncCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.syncs
}

func (h *internalHarness) waitError(t *testing.T, contains string) error {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case err := <-h.errors:
			if strings.Contains(strings.ToLower(err.Error()), contains) {
				return err
			}
		case <-timeout:
			t.Fatalf("timed out waiting for watch error containing %q", contains)
			return nil
		}
	}
}

func (h *internalHarness) stop(t *testing.T) {
	t.Helper()
	h.cancel()
	select {
	case err := <-h.done:
		if err != nil {
			t.Fatalf("watcher shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watcher did not stop")
	}
}

func internalWriteMarkdown(t *testing.T, path, title, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\ntype: Concept\ntitle: \"" + title + "\"\nkeywords:\n  - \"watched\"\n---\n\n# " + title + "\n\n" + body + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func internalConceptBody(t *testing.T, store *sqlitestore.Store, root, id string) string {
	t.Helper()
	bundle, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		return ""
	}
	for _, concept := range bundle.Concepts {
		if concept.ID == id {
			return concept.Body
		}
	}
	return ""
}

func internalWaitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestWatchUsesEventBackendAndRegistersRecursively(t *testing.T) {
	root := newInternalRoot(t, func(root string) {
		internalWriteMarkdown(t, filepath.Join(root, "nested", "inner.md"), "Inner", "Inner body.")
		internalWriteMarkdown(t, filepath.Join(root, ".git", "ignored.md"), "Ignored", "Ignored body.")
		internalWriteMarkdown(t, filepath.Join(root, ".hidden", "ignored.md"), "Ignored", "Ignored body.")
		internalWriteMarkdown(t, filepath.Join(root, "node_modules", "ignored.md"), "Ignored", "Ignored body.")
	})
	store := newInternalStore(t, root)
	defer store.Close()

	fake := newFakeEventBackend()
	previous := eventBackendFactory
	eventBackendFactory = func() (eventBackend, error) { return fake, nil }
	defer func() { eventBackendFactory = previous }()

	h := startInternalWatcher(t, root, store, 20*time.Millisecond)
	baseline := h.syncCount()

	added := fake.addedPaths()
	for _, expected := range []string{root, filepath.Join(root, "nested")} {
		if added[filepath.Clean(expected)] == 0 {
			t.Fatalf("expected watch on %q, got %v", expected, added)
		}
	}
	for _, ignored := range []string{".git", ".hidden", "node_modules"} {
		if added[filepath.Join(root, ignored)] > 0 {
			t.Fatalf("ignored directory %q received a watch: %v", ignored, added)
		}
	}

	// Changes on disk alone must not sync while the event backend is active.
	internalWriteMarkdown(t, filepath.Join(root, "event-only.md"), "Event Only", "Event only body.")
	time.Sleep(150 * time.Millisecond)
	if got := h.syncCount(); got != baseline {
		t.Fatalf("event-mode watcher polled without an event: %d -> %d", baseline, got)
	}

	fake.sendEvent(fsnotify.Event{Name: filepath.Join(root, "event-only.md"), Op: fsnotify.Create})
	internalWaitFor(t, func() bool {
		return strings.Contains(internalConceptBody(t, store, root, "event-only"), "Event only body")
	})

	// Newly created directories are added recursively before later events sync.
	created := filepath.Join(root, "fresh", "child")
	if err := os.MkdirAll(created, 0o755); err != nil {
		t.Fatal(err)
	}
	fake.sendEvent(fsnotify.Event{Name: filepath.Join(root, "fresh"), Op: fsnotify.Create})
	internalWaitFor(t, func() bool {
		paths := fake.addedPaths()
		return paths[filepath.Clean(filepath.Join(root, "fresh"))] > 0 && paths[filepath.Clean(created)] > 0
	})
	internalWriteMarkdown(t, filepath.Join(created, "new.md"), "New Nested", "New nested body.")
	fake.sendEvent(fsnotify.Event{Name: filepath.Join(created, "new.md"), Op: fsnotify.Write})
	internalWaitFor(t, func() bool {
		return strings.Contains(internalConceptBody(t, store, root, "fresh/child/new"), "New nested body")
	})

	h.stop(t)
	if !fake.isClosed() {
		t.Fatal("event backend was not closed on shutdown")
	}
}

func TestWatchBackendUnavailableFallsBackToPolling(t *testing.T) {
	root := newInternalRoot(t, nil)
	store := newInternalStore(t, root)
	defer store.Close()

	previous := eventBackendFactory
	eventBackendFactory = func() (eventBackend, error) {
		return nil, errors.New("fsnotify unavailable")
	}
	defer func() { eventBackendFactory = previous }()

	h := startInternalWatcher(t, root, store, 20*time.Millisecond)
	warning := h.waitError(t, "polling")
	if !strings.Contains("\n"+warning.Error(), "fsnotify unavailable") {
		t.Fatalf("fallback warning did not include backend failure: %v", warning)
	}

	internalWriteMarkdown(t, filepath.Join(root, "poll.md"), "Poll", "Polled fallback change.")
	internalWaitFor(t, func() bool {
		return strings.Contains(internalConceptBody(t, store, root, "poll"), "Polled fallback change")
	})
	h.stop(t)

	select {
	case err := <-h.errors:
		t.Fatalf("expected only one fallback warning, got extra: %v", err)
	default:
	}
}

func TestWatchRuntimeBackendErrorFallsBackToPolling(t *testing.T) {
	root := newInternalRoot(t, nil)
	store := newInternalStore(t, root)
	defer store.Close()

	fake := newFakeEventBackend()
	previous := eventBackendFactory
	eventBackendFactory = func() (eventBackend, error) { return fake, nil }
	defer func() { eventBackendFactory = previous }()

	h := startInternalWatcher(t, root, store, 20*time.Millisecond)
	fake.setHealthy(false)
	fake.sendError(errors.New("backend exploded"))
	warning := h.waitError(t, "polling")
	if !strings.Contains(warning.Error(), "backend exploded") {
		t.Fatalf("fallback warning did not include backend error: %v", warning)
	}

	internalWriteMarkdown(t, filepath.Join(root, "bb.md"), "BB", "Fallback polling picked this up.")
	internalWaitFor(t, func() bool {
		return strings.Contains(internalConceptBody(t, store, root, "bb"), "Fallback polling picked this up")
	})
	h.stop(t)
	if !fake.isClosed() {
		t.Fatal("failed event backend was not closed")
	}
}

func TestWatchRecoverableBackendErrorReconcilesSnapshot(t *testing.T) {
	root := newInternalRoot(t, nil)
	store := newInternalStore(t, root)
	defer store.Close()

	fake := newFakeEventBackend()
	previous := eventBackendFactory
	eventBackendFactory = func() (eventBackend, error) { return fake, nil }
	defer func() { eventBackendFactory = previous }()

	h := startInternalWatcher(t, root, store, 20*time.Millisecond)
	internalWriteMarkdown(t, filepath.Join(root, "rec.md"), "Rec", "Recoverable error reconciliation.")
	fake.sendError(errors.New("transient read error"))
	_ = h.waitError(t, "transient read error")
	internalWaitFor(t, func() bool {
		return strings.Contains(internalConceptBody(t, store, root, "rec"), "Recoverable error reconciliation")
	})
	if fake.isClosed() {
		t.Fatal("healthy backend should remain active after recoverable error")
	}
	h.stop(t)
}

func TestWatchOverflowReconcilesAndRepeatedOverflowFallsBack(t *testing.T) {
	root := newInternalRoot(t, nil)
	store := newInternalStore(t, root)
	defer store.Close()

	fake := newFakeEventBackend()
	previous := eventBackendFactory
	eventBackendFactory = func() (eventBackend, error) { return fake, nil }
	defer func() { eventBackendFactory = previous }()

	h := startInternalWatcher(t, root, store, 20*time.Millisecond)
	internalWriteMarkdown(t, filepath.Join(root, "overflow1.md"), "Overflow One", "Overflow reconciliation one.")
	fake.sendError(fsnotify.ErrEventOverflow)
	_ = h.waitError(t, "overflow")
	internalWaitFor(t, func() bool {
		return strings.Contains(internalConceptBody(t, store, root, "overflow1"), "Overflow reconciliation one")
	})
	if fake.isClosed() {
		t.Fatal("first overflow should keep event backend active")
	}

	internalWriteMarkdown(t, filepath.Join(root, "overflow2.md"), "Overflow Two", "Overflow reconciliation two.")
	fake.sendError(fsnotify.ErrEventOverflow)
	_ = h.waitError(t, "polling")
	internalWaitFor(t, func() bool {
		return strings.Contains(internalConceptBody(t, store, root, "overflow2"), "Overflow reconciliation two")
	})
	h.stop(t)
	if !fake.isClosed() {
		t.Fatal("repeated overflow did not close event backend")
	}
}

func TestWatchShutdownFinishesInFlightSync(t *testing.T) {
	root := newInternalRoot(t, nil)
	store := newInternalStore(t, root)
	defer store.Close()

	var block atomic.Bool
	started := make(chan struct{})
	release := make(chan struct{})
	previousHook := syncTestHook
	syncTestHook = func() {
		if block.CompareAndSwap(true, false) {
			close(started)
			<-release
		}
	}
	defer func() { syncTestHook = previousHook }()

	h := startInternalWatcher(t, root, store, 20*time.Millisecond)
	block.Store(true)
	internalWriteMarkdown(t, filepath.Join(root, "inflight.md"), "In Flight", "In-flight sync must commit.")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("follow-up sync did not start")
	}
	h.cancel()
	select {
	case err := <-h.done:
		t.Fatalf("Run returned before in-flight sync finished: %v", err)
	case <-time.After(60 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-h.done:
		if err != nil {
			t.Fatalf("watcher shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watcher did not return after in-flight sync completed")
	}
	internalWaitFor(t, func() bool {
		return strings.Contains(internalConceptBody(t, store, root, "inflight"), "In-flight sync must commit")
	})
}
