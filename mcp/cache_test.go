package mcp_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/operations"
	"github.com/prulloac/kumonosu/mcp"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func mcpCacheWrite(t *testing.T, root, name, keyword, body string) {
	t.Helper()
	content := "---\ntype: Concept\ntitle: \"" + name + "\"\nkeywords:\n  - \"" + keyword + "\"\n---\n\n# " + name + "\n\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(root, name+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mcpCacheIngest(t *testing.T, exec *operations.Executor, request contractv1.OperationRequest) {
	t.Helper()
	envelope := exec.Execute(context.Background(), request)
	if _, ok := envelope.(contractv1.SuccessEnvelope); !ok {
		t.Fatalf("ingest failed: %+v", envelope)
	}
}

func mcpCacheShow(t *testing.T, server *mcp.Server, id string, args map[string]any) *contractv1.ShowResult {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	args["id"] = id
	value, err := server.Call(context.Background(), "kumonosu_show", args)
	if err != nil {
		t.Fatalf("kumonosu_show %s: %v", id, err)
	}
	view, ok := value.(*contractv1.ShowResult)
	if !ok {
		t.Fatalf("unexpected show payload %T", value)
	}
	return view
}

func TestMCPCacheExternalWriterAndStoreInvalidation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mcpCacheWrite(t, root, "a", "alpha", "Alpha body v1.")
	db := filepath.Join(t.TempDir(), "index.db")
	exec := operations.New("test", engine.Options{})
	mcpCacheIngest(t, exec, contractv1.OperationRequest{
		Op: contractv1.OpIngest, Path: root, DB: db, Strict: true,
	})
	server, err := mcp.New(exec, mcp.Options{Bundle: root, DB: db})
	if err != nil {
		t.Fatal(err)
	}

	if view := mcpCacheShow(t, server, "a", nil); !strings.Contains(view.Body, "Alpha body v1") {
		t.Fatalf("initial show = %+v", view)
	}
	if view := mcpCacheShow(t, server, "a", nil); !strings.Contains(view.Body, "Alpha body v1") {
		t.Fatalf("cached show = %+v", view)
	}

	// An external store handle commits a sync; the existing MCP server must
	// validate the new committed generation on the next read.
	mcpCacheWrite(t, root, "a", "alpha", "Alpha body external.")
	store, err := sqlitestore.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Sync(ctx, root, sqlitestore.SyncOptions{}); err != nil {
		store.Close()
		t.Fatal(err)
	}
	store.Close()
	if view := mcpCacheShow(t, server, "a", nil); !strings.Contains(view.Body, "Alpha body external") {
		t.Fatalf("external writer not visible to MCP: %+v", view)
	}

	// MCP kumonosu_store create/update invalidate the cached read model.
	createResult, err := server.Call(ctx, "kumonosu_store", map[string]any{
		"id": "inline", "type": "note", "keywords": []any{"inline"}, "content": "MCP inline v1",
	})
	if err != nil {
		t.Fatalf("kumonosu_store create: %v", err)
	}
	if stored := createResult.(contractv1.StoreResult); !stored.Created {
		t.Fatalf("store create = %+v", stored)
	}
	if view := mcpCacheShow(t, server, "inline", nil); !strings.Contains(view.Body, "MCP inline v1") {
		t.Fatalf("post-store show = %+v", view)
	}
	updateResult, err := server.Call(ctx, "kumonosu_store", map[string]any{
		"id": "inline", "type": "note", "keywords": []any{"inline"}, "content": "MCP inline v2",
	})
	if err != nil {
		t.Fatalf("kumonosu_store update: %v", err)
	}
	if stored := updateResult.(contractv1.StoreResult); !stored.Updated {
		t.Fatalf("store update = %+v", stored)
	}
	if view := mcpCacheShow(t, server, "inline", nil); !strings.Contains(view.Body, "MCP inline v2") {
		t.Fatalf("post-store-update show = %+v", view)
	}
}

func TestMCPCachePrivacyPerRequestProjection(t *testing.T) {
	sensitiveKeys(t)
	root, db := sensitiveFixture(t)
	exec := operations.New("test", engine.Options{})
	allowServer, err := mcp.New(exec, mcp.Options{
		Bundle: root, DB: db, AllowSensitive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	redactedServer, err := mcp.New(exec, mcp.Options{
		Bundle: root, DB: db, AllowSensitive: false,
	})
	if err != nil {
		t.Fatal(err)
	}

	allowed := mcpCacheShow(t, allowServer, "secret", nil)
	if !strings.Contains(allowed.Body, "zanzibar-secret") {
		t.Fatalf("allow-sensitive show missing plaintext: %+v", allowed)
	}
	// The same cached executor must not reuse the decrypted projection for a
	// later request without allow-sensitive.
	redacted := mcpCacheShow(t, redactedServer, "secret", nil)
	if redacted.Body != "" || strings.Contains(redacted.Body, "zanzibar-secret") {
		t.Fatalf("decrypted body leaked into redacted request: %+v", redacted)
	}
	if redacted.Privacy == nil || !redacted.Privacy.Redacted {
		t.Fatalf("privacy state lost on cached read: %+v", redacted.Privacy)
	}
	content, err := redactedServer.ReadResource(context.Background(), "kumonosu://concept/secret")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(content.Text, "zanzibar-secret") {
		t.Fatalf("redacted resource leaked plaintext: %s", content.Text)
	}
	// Tokenized aliases remain stored forms regardless of cache state.
	for _, server := range []*mcp.Server{allowServer, redactedServer} {
		view := mcpCacheShow(t, server, "tenant", nil)
		if strings.Contains(view.Body, "internal-client-alpha") {
			t.Fatalf("tokenized body leaked plaintext: %q", view.Body)
		}
		if !strings.Contains(view.Body, "tok") {
			t.Fatalf("tokenized aliases missing: %q", view.Body)
		}
	}
}

func TestMCPCacheWorkspaceSourceInvalidation(t *testing.T) {
	ctx := context.Background()
	rootA := t.TempDir()
	rootB := t.TempDir()
	mcpCacheWrite(t, rootA, "one", "alpha", "Source A body v1.")
	mcpCacheWrite(t, rootB, "two", "beta", "Source B body v1.")
	db := filepath.Join(t.TempDir(), "index.db")
	exec := operations.New("test", engine.Options{})
	sources := []contractv1.SourceSpec{
		{Alias: "docs", Path: rootA},
		{Alias: "notes", Path: rootB},
	}
	mcpCacheIngest(t, exec, contractv1.OperationRequest{
		Op: contractv1.OpIngest, Path: rootA, DB: db, Sources: sources,
	})
	server, err := mcp.New(exec, mcp.Options{
		Bundle: rootA, DB: db, Workspace: true, Sources: sources,
	})
	if err != nil {
		t.Fatal(err)
	}

	if view := mcpCacheShow(t, server, "one", map[string]any{"source": "docs"}); !strings.Contains(view.Body, "Source A body v1") {
		t.Fatalf("source A show = %+v", view)
	}
	if view := mcpCacheShow(t, server, "two", map[string]any{"source": "notes"}); !strings.Contains(view.Body, "Source B body v1") {
		t.Fatalf("source B show = %+v", view)
	}
	if view := mcpCacheShow(t, server, "one", map[string]any{"source": "docs"}); !strings.Contains(view.Body, "Source A body v1") {
		t.Fatalf("source A cached show = %+v", view)
	}
	if view := mcpCacheShow(t, server, "two", map[string]any{"source": "notes"}); !strings.Contains(view.Body, "Source B body v1") {
		t.Fatalf("source B cached show = %+v", view)
	}

	mcpCacheWrite(t, rootA, "one", "alpha", "Source A body v2.")
	mcpCacheIngest(t, exec, contractv1.OperationRequest{
		Op: contractv1.OpSync, Path: rootA, DB: db, Sources: sources,
	})
	if view := mcpCacheShow(t, server, "one", map[string]any{"source": "docs"}); !strings.Contains(view.Body, "Source A body v2") {
		t.Fatalf("source A post-sync show = %+v", view)
	}
	if view := mcpCacheShow(t, server, "two", map[string]any{"source": "notes"}); !strings.Contains(view.Body, "Source B body v1") {
		t.Fatalf("source B should be unchanged: %+v", view)
	}

	// Pruning a source's persisted rows must never serve a stale cache entry.
	store, err := sqlitestore.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSource(ctx, sqlitestore.SourceRecord{
		Alias: "notes", Path: rootB, Status: sqlitestore.SourceActive, Generation: 1,
	}); err != nil {
		store.Close()
		t.Fatal(err)
	}
	if err := store.PruneSource(ctx, "notes"); err != nil {
		store.Close()
		t.Fatal(err)
	}
	store.Close()
	_, err = server.Call(ctx, "kumonosu_show", map[string]any{"id": "two", "source": "notes"})
	if err == nil {
		t.Fatal("expected pruned source read to fail")
	}
	if _, ok := err.(*mcp.Error); !ok {
		t.Fatalf("expected mcp.Error, got %T: %v", err, err)
	}
}

func TestMCPCacheConcurrentCalls(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mcpCacheWrite(t, root, "a", "alpha", "Alpha body.")
	mcpCacheWrite(t, root, "b", "beta", "Beta body.")
	db := filepath.Join(t.TempDir(), "index.db")
	exec := operations.New("test", engine.Options{})
	mcpCacheIngest(t, exec, contractv1.OperationRequest{
		Op: contractv1.OpIngest, Path: root, DB: db, Strict: true,
	})
	server, err := mcp.New(exec, mcp.Options{Bundle: root, DB: db})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 16)
	for worker := 0; worker < 6; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				switch (worker + i) % 3 {
				case 0:
					if _, err := server.Call(ctx, "kumonosu_show", map[string]any{"id": "a"}); err != nil {
						errCh <- err
						return
					}
				case 1:
					if _, err := server.Call(ctx, "kumonosu_list", map[string]any{}); err != nil {
						errCh <- err
						return
					}
				default:
					if _, err := server.Call(ctx, "kumonosu_audit", map[string]any{}); err != nil {
						errCh <- err
						return
					}
				}
			}
		}(worker)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 6; i++ {
			_, err := server.Call(ctx, "kumonosu_store", map[string]any{
				"id": "concurrent", "type": "note", "keywords": []any{"concurrent"},
				"content": fmt.Sprintf("Concurrent body %d", i),
			})
			if err != nil {
				errCh <- err
				return
			}
		}
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	if view := mcpCacheShow(t, server, "concurrent", nil); !strings.Contains(view.Body, "Concurrent body 5") {
		t.Fatalf("final concurrent show = %+v", view)
	}
}
