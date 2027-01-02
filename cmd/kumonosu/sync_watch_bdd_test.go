package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(data)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func waitForOutput(t *testing.T, buffer *syncBuffer, substring string) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(buffer.String(), substring) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("output missing %q:\n%s", substring, buffer.String())
}

func TestSyncWatchRequiresDB(t *testing.T) {
	root := copyStorageBundle(t, storageFixture("bundle-a"))
	code, _, _ := Invoke(t, "sync", root, "--watch", "--json")
	if code != 2 {
		t.Fatalf("expected exit 2 without --db, got %d", code)
	}
	code, _, stderr := Invoke(t, "sync", root, "--watch", "--no-db", "--json")
	if code != 2 || !strings.Contains(stderr, "--no-db was removed") {
		t.Fatalf("expected migration error with --no-db, got %d %q", code, stderr)
	}
}

func TestSyncWatchRejectsUnsupportedFlags(t *testing.T) {
	root := copyStorageBundle(t, storageFixture("bundle-a"))
	db := filepath.Join(t.TempDir(), "index.db")
	code, _, _ := Invoke(t, "sync", root, "--watch", "--with-enricher", "echo", "--db", db)
	if code != 2 {
		t.Fatalf("expected exit 2 for enricher, got %d", code)
	}
	code, _, _ = Invoke(t, "sync", root, "--events", "--json")
	if code != 2 {
		t.Fatalf("expected exit 2 for --events without --watch, got %d", code)
	}
}

func TestSyncWatchRequiresIndexedBundle(t *testing.T) {
	rootA := copyStorageBundle(t, storageFixture("bundle-a"))
	rootB := copyStorageBundle(t, storageFixture("bundle-b"))
	db := filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", rootA, "--db", db, "--strict", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderrBuffer syncBuffer
	code = runSyncWatch(ctx, syncWatchOptions{
		Root: rootB, DB: db, JSON: true,
	}, &stdout, &stderrBuffer)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d stderr=%q", code, stderrBuffer.String())
	}
	if !strings.Contains(stdout.String(), "BUNDLE_NOT_INDEXED") {
		t.Fatalf("expected BUNDLE_NOT_INDEXED, got %s", stdout.String())
	}
}

func TestSyncWatchHonorsTimeout(t *testing.T) {
	root := blobBundle(t)
	buildSlowCodec(t, root)
	db := filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict",
		"--assets", "--asset-types", "image/png", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}
	if err := os.WriteFile(filepath.Join(root, "photo.png"), []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0x01, 0x02, 0x03}, 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := Invoke(t, "sync", root, "--watch", "--db", db,
		"--codec", "slow", "--timeout", "50ms", "--json")
	if code != 1 {
		t.Fatalf("watch sync exit=%d, want 1; stderr=%q stdout=%s", code, stderr, stdout)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != contractv1.ErrCodecTimeout {
		t.Fatalf("expected CODEC_TIMEOUT, got %+v", envelope.Error)
	}
}

func TestSyncWatchInitialAndUpdates(t *testing.T) {
	root := copyStorageBundle(t, storageFixture("bundle-a"))
	db := filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var stdout, stderrBuffer syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- runSyncWatch(ctx, syncWatchOptions{Root: root, DB: db}, &stdout, &stderrBuffer)
	}()

	waitForOutput(t, &stdout, "documents")

	content := "---\ntype: Concept\ntitle: \"B Updated\"\nkeywords:\n  - \"watched\"\n---\n\n# B Updated\n\nWatched content.\n"
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForOutput(t, &stdout, "updated=1")
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("watch exit=%d stderr=%q", code, stderrBuffer.String())
	}
}

func TestSyncWatchJSONEvents(t *testing.T) {
	root := copyStorageBundle(t, storageFixture("bundle-a"))
	db := filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var stdout, stderrBuffer syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- runSyncWatch(ctx, syncWatchOptions{Root: root, DB: db, JSON: true, Events: true}, &stdout, &stderrBuffer)
	}()

	waitForOutput(t, &stdout, `"ok":true`)
	content := "---\ntype: Concept\ntitle: \"B Event\"\nkeywords:\n  - \"event\"\n---\n\n# B Event\n\nEvent content.\n"
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForOutput(t, &stdout, `"event":"sync"`)
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("watch exit=%d stderr=%q", code, stderrBuffer.String())
	}
	if !strings.Contains(stdout.String(), `"updated":1`) {
		t.Fatalf("event missing update count:\n%s", stdout.String())
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) < 2 {
		t.Fatalf("expected an initial envelope and one event, got:\n%s", stdout.String())
	}
	validateCLIJSON(t, lines[0], "sync.schema.json")
	for _, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var doc any
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			t.Fatalf("decode watch event: %v\n%s", err, line)
		}
		validateTestSchema(t, "watch-event.schema.json", doc)
		var event contractv1.WatchEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		if event.Event != "sync" {
			t.Fatalf("unexpected watch event: %+v", event)
		}
	}
}

func TestSyncWatchPollingFallbackJSONEvents(t *testing.T) {
	t.Setenv("KUMONOSU_WATCH_FORCE_POLLING", "1")
	root := copyStorageBundle(t, storageFixture("bundle-a"))
	db := filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var stdout, stderrBuffer syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- runSyncWatch(ctx, syncWatchOptions{Root: root, DB: db, JSON: true, Events: true}, &stdout, &stderrBuffer)
	}()

	waitForOutput(t, &stdout, `"ok":true`)
	waitForOutput(t, &stderrBuffer, "kumonosu sync: watch:")
	waitForOutput(t, &stderrBuffer, "polling")
	warningLines := 0
	for _, line := range strings.Split(strings.TrimSpace(stderrBuffer.String()), "\n") {
		if strings.Contains(line, "kumonosu sync: watch:") {
			warningLines++
		}
	}
	if warningLines != 1 {
		t.Fatalf("expected one fallback warning, got %d:\n%s", warningLines, stderrBuffer.String())
	}

	content := "---\ntype: Concept\ntitle: \"B Polled\"\nkeywords:\n  - \"pollingkeyword\"\n---\n\n# B Polled\n\nPolling fallback content.\n"
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForOutput(t, &stdout, `"event":"sync"`)
	waitForOutput(t, &stdout, `"updated":1`)
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("watch exit=%d stderr=%q", code, stderrBuffer.String())
	}

	code, searchOut, searchErr := Invoke(t, "search", root, "pollingkeyword", "--db", db, "--json")
	if code != 0 || searchErr != "" {
		t.Fatalf("search exit=%d stderr=%q stdout=%s", code, searchErr, searchOut)
	}
	if !strings.Contains(searchOut, `"id":"b"`) {
		t.Fatalf("database does not reflect polling update: %s", searchOut)
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) < 2 {
		t.Fatalf("expected an initial envelope and one event, got:\n%s", stdout.String())
	}
	validateCLIJSON(t, lines[0], "sync.schema.json")
	for _, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var doc any
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			t.Fatalf("decode watch event: %v\n%s", err, line)
		}
		validateTestSchema(t, "watch-event.schema.json", doc)
		var event contractv1.WatchEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		if event.Event != "sync" || event.Updated != 1 {
			t.Fatalf("unexpected watch event: %+v", event)
		}
	}
}
