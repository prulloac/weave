package mcp_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/operations"
	"github.com/prulloac/kumonosu/mcp"
)

func knowledgeServer(t *testing.T, readOnly bool) (*mcp.Server, string, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "notes")
	db := filepath.Join(t.TempDir(), "index.db")
	exec := operations.New("test", engine.Options{})
	server, err := mcp.New(exec, mcp.Options{Bundle: root, DB: db, ReadOnly: readOnly})
	if err != nil {
		t.Fatal(err)
	}
	return server, root, db
}

func TestKnowledgeUIFullLifecycle(t *testing.T) {
	ctx := context.Background()
	server, _, _ := knowledgeServer(t, false)

	// 1. Create a sensitive workspace-scoped document via kumonosu_store.
	storedRaw, err := server.Call(ctx, "kumonosu_store", map[string]any{
		"id":             "secret-oauth",
		"title":          "OAuth Rotation",
		"type":           "note",
		"keywords":       []any{"oauth", "keys"},
		"tags":           []any{"Security", "auth"},
		"scope":          "workspace",
		"workspace_root": "/proj/navi",
		"source_type":    "note",
		"source_uri":     "navi://notes/oauth",
		"sensitive":      true,
		"content":        "# Overview\n\nPrimary token is TOPSECRET-123.\n\n## Rotation\n\nRotate every 30 days.",
	})
	if err != nil {
		t.Fatalf("kumonosu_store: %v", err)
	}
	stored := storedRaw.(contractv1.StoreResult)
	if stored.ID != "secret-oauth" || !stored.Created {
		t.Fatalf("unexpected store result: %+v", stored)
	}

	// Create a second global non-sensitive doc to test filtering and pagination.
	if _, err := server.Call(ctx, "kumonosu_store", map[string]any{
		"id":          "public-guide",
		"title":       "Public Guide",
		"type":        "note",
		"keywords":    []any{"guide"},
		"tags":        []any{"docs"},
		"scope":       "global",
		"source_type": "web",
		"sensitive":   false,
		"content":     "# Guide\n\nWelcome to Kumonosu.",
	}); err != nil {
		t.Fatalf("kumonosu_store public: %v", err)
	}

	// 2. Filtered list omits snippet for sensitive docs and supports pagination.
	pageRaw, err := server.Call(ctx, "kumonosu_list", map[string]any{
		"scope":          "workspace",
		"workspace_root": "/proj/navi",
		"tags":           []any{"security"},
		"source_type":    "note",
		"sensitive":      true,
		"limit":          10,
	})
	if err != nil {
		t.Fatalf("kumonosu_list filtered: %v", err)
	}
	page := pageRaw.(contractv1.ListPageResult)
	if len(page.Items) != 1 || page.Items[0].ID != "secret-oauth" {
		t.Fatalf("unexpected filtered page: %+v", page)
	}
	if page.Items[0].Snippet != "" {
		t.Fatalf("sensitive doc leaked snippet: %q", page.Items[0].Snippet)
	}
	if page.Items[0].ChunkCount == nil || *page.Items[0].ChunkCount != 2 {
		t.Fatalf("expected 2 chunks, got %+v", page.Items[0].ChunkCount)
	}

	// Pagination with limit=1 across both docs.
	p1Raw, err := server.Call(ctx, "kumonosu_list", map[string]any{"q": "", "limit": 1, "trash": false})
	if err != nil {
		t.Fatalf("kumonosu_list page 1: %v", err)
	}
	p1 := p1Raw.(contractv1.ListPageResult)
	if len(p1.Items) != 1 || p1.NextCursor == "" {
		t.Fatalf("expected 1 item + next_cursor, got %+v", p1)
	}
	p2Raw, err := server.Call(ctx, "kumonosu_list", map[string]any{"limit": 1, "cursor": p1.NextCursor})
	if err != nil {
		t.Fatalf("kumonosu_list page 2: %v", err)
	}
	p2 := p2Raw.(contractv1.ListPageResult)
	if len(p2.Items) != 1 || p2.Items[0].ID == p1.Items[0].ID {
		t.Fatalf("expected distinct second page item, p1=%s p2=%+v", p1.Items[0].ID, p2)
	}

	// 3. kumonosu_show masks sensitive doc by default and reveals when reveal=true.
	maskedRaw, err := server.Call(ctx, "kumonosu_show", map[string]any{"id": "secret-oauth"})
	if err != nil {
		t.Fatalf("kumonosu_show masked: %v", err)
	}
	masked := maskedRaw.(*contractv1.ShowResult)
	if masked.Masked == nil || !*masked.Masked || masked.Body != "" || len(masked.Chunks) != 0 {
		t.Fatalf("expected masked response, got %+v", masked)
	}
	revealedRaw, err := server.Call(ctx, "kumonosu_show", map[string]any{"id": "secret-oauth", "reveal": true})
	if err != nil {
		t.Fatalf("kumonosu_show reveal: %v", err)
	}
	revealed := revealedRaw.(*contractv1.ShowResult)
	if revealed.Masked == nil || *revealed.Masked || !strings.Contains(revealed.Body, "TOPSECRET-123") || len(revealed.Chunks) != 2 {
		t.Fatalf("expected revealed body + 2 chunks, got %+v", revealed)
	}

	// 4. Metadata-only update without re-sending content.
	updRaw, err := server.Call(ctx, "kumonosu_update", map[string]any{
		"id":    "secret-oauth",
		"title": "OAuth Key Rotation Updated",
		"tags":  []any{"security", "rotated"},
	})
	if err != nil {
		t.Fatalf("kumonosu_update: %v", err)
	}
	upd := updRaw.(contractv1.UpdateResult)
	if upd.Revision <= 0 {
		t.Fatalf("expected positive revision, got %+v", upd)
	}
	qRaw, err := server.Call(ctx, "kumonosu_list", map[string]any{"q": "rotated"})
	if err != nil {
		t.Fatalf("kumonosu_list q=rotated: %v", err)
	}
	qPage := qRaw.(contractv1.ListPageResult)
	if len(qPage.Items) != 1 || qPage.Items[0].ID != "secret-oauth" {
		t.Fatalf("expected updated tag to be searchable, got %+v", qPage)
	}

	// 5. Redact sensitive span and verify search no longer finds it.
	if _, err := server.Call(ctx, "kumonosu_redact", map[string]any{
		"id": "secret-oauth",
		"targets": []any{
			map[string]any{"span": "TOPSECRET-123", "chunk_id": "secret-oauth#0"},
		},
	}); err != nil {
		t.Fatalf("kumonosu_redact: %v", err)
	}
	afterRedactRaw, err := server.Call(ctx, "kumonosu_list", map[string]any{"q": "TOPSECRET-123"})
	if err != nil {
		t.Fatalf("kumonosu_list after redact: %v", err)
	}
	if len(afterRedactRaw.(contractv1.ListPageResult).Items) != 0 {
		t.Fatalf("redacted term should not match q filter")
	}
	// Invalid chunk_id fails cleanly.
	if _, err := server.Call(ctx, "kumonosu_redact", map[string]any{
		"id":      "secret-oauth",
		"targets": []any{map[string]any{"span": "x", "chunk_id": "secret-oauth#99"}},
	}); err == nil {
		t.Fatal("expected invalid chunk_id error")
	}

	// 6. Soft-delete (session-scoped) & restore.
	if _, err := server.Call(ctx, "kumonosu_delete", map[string]any{
		"id":                 "secret-oauth",
		"deleted_scope":      "session",
		"deleted_session_id": "sess-1",
	}); err != nil {
		t.Fatalf("kumonosu_delete: %v", err)
	}
	activeRaw, err := server.Call(ctx, "kumonosu_list", map[string]any{"trash": false, "session_id": "sess-1"})
	if err != nil {
		t.Fatalf("kumonosu_list active: %v", err)
	}
	if len(activeRaw.(contractv1.ListPageResult).Items) != 1 || activeRaw.(contractv1.ListPageResult).Items[0].ID != "public-guide" {
		t.Fatalf("session-deleted doc should be hidden in sess-1: %+v", activeRaw)
	}
	trashRaw, err := server.Call(ctx, "kumonosu_list", map[string]any{"trash": true, "session_id": "sess-1"})
	if err != nil {
		t.Fatalf("kumonosu_list trash: %v", err)
	}
	if len(trashRaw.(contractv1.ListPageResult).Items) != 1 || trashRaw.(contractv1.ListPageResult).Items[0].ID != "secret-oauth" {
		t.Fatalf("expected secret-oauth in sess-1 trash: %+v", trashRaw)
	}
	if _, err := server.Call(ctx, "kumonosu_restore", map[string]any{"id": "secret-oauth"}); err != nil {
		t.Fatalf("kumonosu_restore: %v", err)
	}
	restoredRaw, err := server.Call(ctx, "kumonosu_list", map[string]any{"trash": false})
	if err != nil {
		t.Fatalf("kumonosu_list restored: %v", err)
	}
	if len(restoredRaw.(contractv1.ListPageResult).Items) != 2 {
		t.Fatalf("expected 2 active docs after restore: %+v", restoredRaw)
	}

	// 7. Audit log records every lifecycle action without leaking secret text.
	auditRaw, err := server.Call(ctx, "kumonosu_audit_log", map[string]any{"limit": 50})
	if err != nil {
		t.Fatalf("kumonosu_audit_log: %v", err)
	}
	audit := auditRaw.(contractv1.AuditLogResult)
	seen := map[string]bool{}
	for _, entry := range audit.Entries {
		seen[entry.Action] = true
		if strings.Contains(entry.Detail, "TOPSECRET-123") {
			t.Fatalf("audit detail leaked secret: %+v", entry)
		}
	}
	for _, want := range []string{"create", "read_detail", "reveal_sensitive", "update", "redact", "soft_delete", "restore"} {
		if !seen[want] {
			t.Fatalf("missing audit action %q in %+v", want, audit.Entries)
		}
	}

	// 8. Changes cursor reports mutated docs.
	changesRaw, err := server.Call(ctx, "kumonosu_changes", map[string]any{"since": 0})
	if err != nil {
		t.Fatalf("kumonosu_changes: %v", err)
	}
	changes := changesRaw.(contractv1.ChangesResult)
	if changes.Revision <= 0 || len(changes.DocIDs) != 2 {
		t.Fatalf("unexpected changes result: %+v", changes)
	}
}

func TestKnowledgeUIReadOnlyRejectsMutations(t *testing.T) {
	ctx := context.Background()
	server, _, _ := knowledgeServer(t, true)
	for _, tool := range []string{"kumonosu_update", "kumonosu_redact", "kumonosu_delete", "kumonosu_restore"} {
		if _, err := server.Call(ctx, tool, map[string]any{"id": "x"}); err == nil {
			t.Fatalf("read-only server must reject %s", tool)
		}
	}
	if _, err := server.Call(ctx, "kumonosu_audit_log", map[string]any{}); err != nil {
		t.Fatalf("read-only server must allow kumonosu_audit_log: %v", err)
	}
	if _, err := server.Call(ctx, "kumonosu_changes", map[string]any{}); err != nil {
		t.Fatalf("read-only server must allow kumonosu_changes: %v", err)
	}
}

func TestKnowledgeUIMutationNotifications(t *testing.T) {
	server, _, _ := knowledgeServer(t, false)
	transport := &mcp.Transport{Server: server, Version: "test", NotifyMutations: true}
	responses := stdioResponses(t, transport,
		initializeRequest(""),
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		requestLine(2, "tools/call", map[string]any{
			"name": "kumonosu_store",
			"arguments": map[string]any{
				"id":      "notify-note",
				"title":   "Notify Note",
				"scope":   "global",
				"content": "# Hello\n\nBody.",
			},
		}),
		requestLine(3, "tools/call", map[string]any{
			"name": "kumonosu_update",
			"arguments": map[string]any{
				"id":    "notify-note",
				"title": "Notify Note 2",
			},
		}),
	)
	if len(responses) != 5 {
		t.Fatalf("expected 5 frames (init + 2 responses + 2 notifications), got %d: %+v", len(responses), responses)
	}
	for _, idx := range []int{2, 4} {
		note := responses[idx]
		if note["method"] != "notifications/resources/updated" {
			t.Fatalf("frame %d = %+v, want notifications/resources/updated", idx, note)
		}
		params, _ := note["params"].(map[string]any)
		if params["uri"] != "kumonosu://concept/notify-note" {
			t.Fatalf("frame %d uri = %+v", idx, params["uri"])
		}
	}
}

func TestKnowledgeUIUpdateStatusAndStoreLinks(t *testing.T) {
	ctx := context.Background()
	server, _, _ := knowledgeServer(t, false)

	if _, err := server.Call(ctx, "kumonosu_store", map[string]any{
		"id":      "parent-note",
		"title":   "Parent",
		"scope":   "global",
		"status":  "stable",
		"content": "# Parent\n\nOriginal note.",
	}); err != nil {
		t.Fatalf("store parent: %v", err)
	}
	if _, err := server.Call(ctx, "kumonosu_store", map[string]any{
		"id":      "child-note",
		"title":   "Child",
		"scope":   "global",
		"links":   []any{"parent-note"},
		"content": "# Child\n\nSplit out from parent.",
	}); err != nil {
		t.Fatalf("store child: %v", err)
	}

	// Verify links populated frontmatter.related and graph backlinks.
	blRaw, err := server.Call(ctx, "kumonosu_graph", map[string]any{
		"operation": "backlinks",
		"id":        "parent-note",
	})
	if err != nil {
		t.Fatalf("kumonosu_graph backlinks: %v", err)
	}
	bl := blRaw.(*contractv1.BacklinksResult)
	if len(bl.Backlinks) != 1 || bl.Backlinks[0].From != "child-note" {
		t.Fatalf("expected backlink from child-note, got %+v", bl.Backlinks)
	}

	// Deprecate parent-note via kumonosu_update without re-sending body.
	if _, err := server.Call(ctx, "kumonosu_update", map[string]any{
		"id":     "parent-note",
		"status": "deprecated",
	}); err != nil {
		t.Fatalf("kumonosu_update status: %v", err)
	}
	showRaw, err := server.Call(ctx, "kumonosu_show", map[string]any{"id": "parent-note"})
	if err != nil {
		t.Fatalf("kumonosu_show parent: %v", err)
	}
	show := showRaw.(*contractv1.ShowResult)
	if show.Status == nil || *show.Status != contractv1.StatusDeprecated {
		t.Fatalf("expected status deprecated, got %+v", show.Status)
	}
	// Invalid status fails cleanly.
	if _, err := server.Call(ctx, "kumonosu_update", map[string]any{
		"id":     "parent-note",
		"status": "archived",
	}); err == nil {
		t.Fatal("expected invalid status error")
	}
	// Audit log records status field update.
	auditRaw, err := server.Call(ctx, "kumonosu_audit_log", map[string]any{"limit": 10})
	if err != nil {
		t.Fatalf("kumonosu_audit_log: %v", err)
	}
	foundStatus := false
	for _, entry := range auditRaw.(contractv1.AuditLogResult).Entries {
		if entry.Action == "update" && entry.DocID == "parent-note" && strings.Contains(entry.Detail, "status") {
			foundStatus = true
		}
	}
	if !foundStatus {
		t.Fatalf("expected audit entry recording status update, got %+v", auditRaw)
	}
}
