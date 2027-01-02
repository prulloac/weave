package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/operations"
	"github.com/prulloac/kumonosu/mcp"
)

func writeNote(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\ntype: Note\ntitle: " + name + "\nkeywords:\n  - note\n  - " + strings.ToLower(name) + "\n---\n\n# " + name + "\n"
	if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceInitShowPath(t *testing.T) {
	dir := t.TempDir()

	code, stdout, stderr := Invoke(t, "workspace", "init", dir)
	if code != 0 {
		t.Fatalf("init exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "kumonosu.workspace.yaml") {
		t.Fatalf("init stdout = %q", stdout)
	}
	if _, err := os.Stat(filepath.Join(dir, "kumonosu.workspace.yaml")); err != nil {
		t.Fatalf("manifest missing: %v", err)
	}

	code, stdout, stderr = Invoke(t, "workspace", "show", "--workspace", dir, "--json")
	if code != 0 {
		t.Fatalf("show exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, `"index"`) {
		t.Fatalf("show json = %q", stdout)
	}

	code, stdout, stderr = Invoke(t, "workspace", "path", "--workspace", dir)
	if code != 0 {
		t.Fatalf("path exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "kumonosu.workspace.yaml") {
		t.Fatalf("path stdout = %q", stdout)
	}
}

func TestWorkspaceMissingManifestFails(t *testing.T) {
	dir := t.TempDir()
	code, _, stderr := Invoke(t, "workspace", "show", "--workspace", dir)
	if code != 2 || !strings.Contains(stderr, "WORKSPACE_NOT_FOUND") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestSourceAddListShowRemove(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(t.TempDir(), "notes")
	writeNote(t, notes, "Alpha")

	if code, _, stderr := Invoke(t, "workspace", "init", dir); code != 0 {
		t.Fatalf("init: %s", stderr)
	}
	code, stdout, stderr := Invoke(t, "source", "add", "notes", notes, "--workspace", dir)
	if code != 0 {
		t.Fatalf("add exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "notes") {
		t.Fatalf("add stdout = %q", stdout)
	}

	code, stdout, stderr = Invoke(t, "source", "list", "--workspace", dir, "--json")
	if code != 0 {
		t.Fatalf("list exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, `"alias":"notes"`) || !strings.Contains(stdout, `"status":"active"`) {
		t.Fatalf("list json = %q", stdout)
	}

	code, stdout, stderr = Invoke(t, "source", "show", "notes", "--workspace", dir, "--json")
	if code != 0 {
		t.Fatalf("show exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, `"alias":"notes"`) {
		t.Fatalf("show json = %q", stdout)
	}

	code, _, stderr = Invoke(t, "source", "remove", "notes", "--workspace", dir)
	if code != 0 {
		t.Fatalf("remove exit=%d stderr=%q", code, stderr)
	}
	code, stdout, stderr = Invoke(t, "source", "list", "--workspace", dir, "--json")
	if code != 0 {
		t.Fatalf("list after remove exit=%d stderr=%q", code, stderr)
	}
	if strings.Contains(stdout, `"status":"active"`) {
		t.Fatalf("removed source still active: %q", stdout)
	}
}

func TestSourceAddRejectsDuplicates(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(t.TempDir(), "a")
	b := filepath.Join(t.TempDir(), "b")
	writeNote(t, a, "One")
	writeNote(t, b, "Two")

	Invoke(t, "workspace", "init", dir)
	Invoke(t, "source", "add", "docs", a, "--workspace", dir)

	code, _, stderr := Invoke(t, "source", "add", "docs", b, "--workspace", dir)
	if code != 2 || !strings.Contains(stderr, "WORKSPACE_INVALID") {
		t.Fatalf("duplicate alias exit=%d stderr=%q", code, stderr)
	}

	code, _, stderr = Invoke(t, "source", "add", "other", a, "--workspace", dir)
	if code != 2 || !strings.Contains(stderr, "WORKSPACE_INVALID") {
		t.Fatalf("duplicate path exit=%d stderr=%q", code, stderr)
	}
}

func TestSourceAddRejectsReservedAlias(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(t.TempDir(), "notes")
	writeNote(t, notes, "One")
	Invoke(t, "workspace", "init", dir)

	for _, alias := range []string{"contract", "kumonosu", "workspace", "Bad-Alias"} {
		code, _, stderr := Invoke(t, "source", "add", alias, notes, "--workspace", dir)
		if code != 2 || !strings.Contains(stderr, "INVALID_REQUEST") {
			t.Fatalf("alias %q exit=%d stderr=%q", alias, code, stderr)
		}
	}
}

func TestSourceRemoveUnknownAlias(t *testing.T) {
	dir := t.TempDir()
	Invoke(t, "workspace", "init", dir)
	code, _, stderr := Invoke(t, "source", "remove", "missing", "--workspace", dir)
	if code != 1 || !strings.Contains(stderr, "SOURCE_NOT_FOUND") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestIngestWorkspace(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(t.TempDir(), "notes")
	work := filepath.Join(t.TempDir(), "work")
	writeNote(t, notes, "Alpha")
	writeNote(t, work, "Beta")

	Invoke(t, "workspace", "init", dir)
	Invoke(t, "source", "add", "notes", notes, "--workspace", dir)
	Invoke(t, "source", "add", "work", work, "--workspace", dir)

	ws, err := loadWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := Invoke(t, "ingest", "--workspace", dir, "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, ws.Index) {
		t.Fatalf("ingest used the wrong database: %q", stdout)
	}
	if !strings.Contains(stdout, `"sources"`) ||
		!strings.Contains(stdout, `"source":"notes"`) ||
		!strings.Contains(stdout, `"source":"work"`) {
		t.Fatalf("ingest report = %q", stdout)
	}
}

func TestWorkspaceIngestLocked(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(t.TempDir(), "notes")
	writeNote(t, notes, "Alpha")
	Invoke(t, "workspace", "init", dir)
	Invoke(t, "source", "add", "notes", notes, "--workspace", dir)

	ws, err := loadWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := acquireWorkspaceLock(ws.Index)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()

	code, _, stderr := Invoke(t, "ingest", "--workspace", dir, "--json")
	if code != 1 || !strings.Contains(stderr, "INDEX_LOCKED") {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
}

func TestReconcileOnceAddsSource(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(t.TempDir(), "notes")
	work := filepath.Join(t.TempDir(), "work")
	writeNote(t, notes, "Alpha")
	writeNote(t, work, "Beta")

	Invoke(t, "workspace", "init", dir)
	Invoke(t, "source", "add", "notes", notes, "--workspace", dir)

	ws, err := loadWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	executor := operations.New("test", engine.Options{})
	server, err := mcp.New(executor, mcp.Options{
		Bundle:         ws.Sources[0].Path,
		Sources:        ws.Sources,
		SourceStatuses: sourceStatusMap(ws.Index),
		Workspace:      true,
		DB:             ws.Index,
	})
	if err != nil {
		t.Fatal(err)
	}

	file, _, err := loadWorkspaceFile(ws.Dir)
	if err != nil {
		t.Fatal(err)
	}
	file.Sources["work"] = workspaceSource{Path: work}
	if err := writeWorkspaceFile(ws.Dir, file); err != nil {
		t.Fatal(err)
	}

	if err := reconcileOnce(dir, server, io.Discard); err != nil {
		t.Fatal(err)
	}

	value, err := server.Call(context.Background(), "kumonosu_sources", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	payload := value.(map[string]any)
	items := payload["sources"].([]map[string]any)
	if len(items) != 2 {
		t.Fatalf("sources = %+v", items)
	}
	found := false
	for _, item := range items {
		if item["alias"] == "work" && item["status"] == "active" {
			found = true
		}
	}
	if !found {
		t.Fatalf("work not active: %+v", items)
	}
}

func workspaceTestServer(t *testing.T, dir string) (*mcp.Server, workspace) {
	t.Helper()
	ws, err := loadWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	executor := operations.New("test", engine.Options{})
	server, err := mcp.New(executor, mcp.Options{
		Bundle:         ws.Sources[0].Path,
		Sources:        ws.Sources,
		SourceStatuses: sourceStatusMap(ws.Index),
		Workspace:      true,
		DB:             ws.Index,
	})
	if err != nil {
		t.Fatal(err)
	}
	return server, ws
}

func TestReconcileMarksManifestRemovedSourceRemoved(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(t.TempDir(), "notes")
	work := filepath.Join(t.TempDir(), "work")
	writeNote(t, notes, "Alpha")
	writeNote(t, work, "Beta")
	Invoke(t, "workspace", "init", dir)
	Invoke(t, "source", "add", "notes", notes, "--workspace", dir)
	Invoke(t, "source", "add", "work", work, "--workspace", dir)
	server, ws := workspaceTestServer(t, dir)

	file, _, err := loadWorkspaceFile(ws.Dir)
	if err != nil {
		t.Fatal(err)
	}
	delete(file.Sources, "work")
	if err := writeWorkspaceFile(ws.Dir, file); err != nil {
		t.Fatal(err)
	}
	if err := reconcileOnce(dir, server, io.Discard); err != nil {
		t.Fatal(err)
	}
	record, ok, err := sourceRecord(ws.Index, "work")
	if err != nil || !ok {
		t.Fatalf("removed record missing: ok=%v err=%v", ok, err)
	}
	if record.Status != "removed" {
		t.Fatalf("removed source status = %q", record.Status)
	}
	if _, err := server.Call(context.Background(), "kumonosu_list", map[string]any{"source": "work"}); err == nil {
		t.Fatal("removed source still accepted by MCP lookup")
	}
}

func TestReconcileFailedFirstIndexStaysIndexing(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(t.TempDir(), "notes")
	writeNote(t, notes, "Alpha")
	Invoke(t, "workspace", "init", dir)
	Invoke(t, "source", "add", "notes", notes, "--workspace", dir)
	server, ws := workspaceTestServer(t, dir)

	file, _, err := loadWorkspaceFile(ws.Dir)
	if err != nil {
		t.Fatal(err)
	}
	file.Sources["bad"] = workspaceSource{Path: filepath.Join(t.TempDir(), "missing")}
	if err := writeWorkspaceFile(ws.Dir, file); err != nil {
		t.Fatal(err)
	}
	if err := reconcileOnce(dir, server, io.Discard); err == nil {
		t.Fatal("expected reconcile error for missing source root")
	}
	record, ok, err := sourceRecord(ws.Index, "bad")
	if err != nil || !ok {
		t.Fatalf("bad record missing: ok=%v err=%v", ok, err)
	}
	if record.Status != "indexing" {
		t.Fatalf("failed first index status = %q, want indexing", record.Status)
	}
	if _, err := server.Call(context.Background(), "kumonosu_list", map[string]any{"source": "bad"}); err == nil {
		t.Fatal("indexing source must not be served through an MCP source argument")
	}
	value, err := server.Call(context.Background(), "kumonosu_search", map[string]any{"query": "alpha", "mode": "keyword"})
	if err != nil {
		t.Fatal(err)
	}
	response := value.(contractv1.SearchResponse)
	if len(response.Keyword) == 0 {
		t.Fatal("healthy source stopped serving after failed reconcile")
	}
	for _, hit := range response.Keyword {
		if hit.Source == "bad" {
			t.Fatalf("indexing source appeared in search: %+v", hit)
		}
	}
}

func TestWorkspaceWatchSyncsEveryRoot(t *testing.T) {
	oldInterval := workspaceWatchInterval
	workspaceWatchInterval = 20 * time.Millisecond
	t.Cleanup(func() { workspaceWatchInterval = oldInterval })

	dir := t.TempDir()
	notes := filepath.Join(t.TempDir(), "notes")
	work := filepath.Join(t.TempDir(), "work")
	writeNote(t, notes, "Alpha")
	writeNote(t, work, "Beta")
	Invoke(t, "workspace", "init", dir)
	Invoke(t, "source", "add", "notes", notes, "--workspace", dir)
	Invoke(t, "source", "add", "work", work, "--workspace", dir)
	server, _ := workspaceTestServer(t, dir)
	state := newWorkspaceWatchState(dir)

	updated := "---\ntype: Note\ntitle: Beta\nkeywords:\n  - watchedword\n---\n\n# Beta\n\nwatchedword content\n"
	if err := os.WriteFile(filepath.Join(work, "Beta.md"), []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		reconcileWorkspaceLoop(ctx, dir, server, state, io.Discard)
	}()
	defer func() {
		cancel()
		<-done
	}()

	deadline := time.Now().Add(3 * time.Second)
	found := false
	for time.Now().Before(deadline) {
		value, err := server.Call(context.Background(), "kumonosu_search", map[string]any{
			"query": "watchedword", "mode": "keyword",
		})
		if err == nil {
			response, ok := value.(contractv1.SearchResponse)
			if ok {
				for _, hit := range response.Keyword {
					if hit.ID == "Beta" && hit.Source == "work" {
						found = true
					}
				}
			}
		}
		if found {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !found {
		t.Fatal("non-primary workspace source change was not synced by watch")
	}
}

func TestWorkspaceMCPWatchReportsIndexLocked(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(t.TempDir(), "notes")
	writeNote(t, notes, "Alpha")
	Invoke(t, "workspace", "init", dir)
	Invoke(t, "source", "add", "notes", notes, "--workspace", dir)
	ws, err := loadWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := acquireWorkspaceLock(ws.Index)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()

	code, _, stderr := Invoke(t, "mcp", "--workspace", dir, "--watch", "--stdio")
	if code != 1 || !strings.Contains(stderr, "INDEX_LOCKED") {
		t.Fatalf("mcp watch lock exit=%d stderr=%q", code, stderr)
	}
}
