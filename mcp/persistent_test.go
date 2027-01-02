package mcp_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/operations"
	"github.com/prulloac/kumonosu/mcp"
)

func writableBundle(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	doc := "---\ntype: Concept\ntitle: \"A\"\nkeywords:\n  - \"alpha\"\n---\n\n# A\n\nalpha body\n"
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestMCPPersistentBindingE2E(t *testing.T) {
	root := writableBundle(t)
	db := filepath.Join(t.TempDir(), "index.db")
	executor := operations.New("test", engine.Options{})
	ingest := executor.Execute(context.Background(), contractv1.OperationRequest{
		Op: contractv1.OpIngest, Path: root, DB: db, Strict: true,
	})
	if envelope, ok := ingest.(contractv1.SuccessEnvelope); !ok || envelope.Result == nil {
		t.Fatalf("ingest failed: %+v", ingest)
	}
	server, err := mcp.New(executor, mcp.Options{Bundle: root, DB: db})
	if err != nil {
		t.Fatal(err)
	}

	// Modifying the source without syncing must not change persistent MCP reads.
	updated := "---\ntype: Concept\ntitle: \"A\"\nkeywords:\n  - \"reloaded\"\n---\n\n# A\n\nreloaded body\n"
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	value, err := server.Call(context.Background(), "kumonosu_search", map[string]any{"query": "reloaded", "mode": "keyword"})
	if err != nil {
		t.Fatal(err)
	}
	if hits := value.(contractv1.SearchResponse).Keyword; len(hits) != 0 {
		t.Fatalf("persistent server read un-synced source content: %+v", hits)
	}
	value, err = server.Call(context.Background(), "kumonosu_show", map[string]any{"id": "a"})
	if err != nil {
		t.Fatal(err)
	}
	if view := value.(*contractv1.ShowResult); !strings.Contains(view.Body, "alpha body") {
		t.Fatalf("persistent show lost stored body: %+v", view)
	}

	// A sync through another process/executor is visible to the existing server.
	envelope := executor.Execute(context.Background(), contractv1.OperationRequest{
		Op: contractv1.OpSync, Path: root, DB: db, Strict: true,
	})
	if success, ok := envelope.(contractv1.SuccessEnvelope); !ok {
		t.Fatalf("sync failed: %+v", envelope)
	} else {
		var report contractv1.SyncReport
		data, _ := json.Marshal(success.Result)
		_ = json.Unmarshal(data, &report)
		if report.Updated != 1 {
			t.Fatalf("unexpected sync report: %+v", report)
		}
	}
	value, err = server.Call(context.Background(), "kumonosu_search", map[string]any{"query": "reloaded", "mode": "keyword"})
	if err != nil {
		t.Fatal(err)
	}
	if hits := value.(contractv1.SearchResponse).Keyword; len(hits) != 1 || hits[0].ID != "a" {
		t.Fatalf("persistent server did not observe synced content: %+v", hits)
	}
}
