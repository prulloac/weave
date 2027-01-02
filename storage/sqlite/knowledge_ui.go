package sqlite

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

// ErrDocumentNotFound is returned when a document does not exist in the bundle.
var ErrDocumentNotFound = errors.New("document not found")

// ErrInvalidKnowledgeRequest indicates a validation failure on a Knowledge UI operation.
type ErrInvalidKnowledgeRequest struct {
	Message string
}

func (e *ErrInvalidKnowledgeRequest) Error() string { return e.Message }

// KnowledgeDocMeta holds the schema v16 metadata columns for one document.
type KnowledgeDocMeta struct {
	ID               string
	Scope            string
	WorkspaceRoot    string
	SourceType       string
	SourceURI        string
	Sensitive        bool
	CreatedAt        int64
	UpdatedAt        int64
	DeletedAt        *int64
	DeletedScope     string
	DeletedSessionID string
	Revision         int64
}

// KnowledgeListFilter configures cursor-paginated filtered listing.
type KnowledgeListFilter struct {
	Types         []string
	Tags          []string
	Status        string
	Scope         string
	WorkspaceRoot string
	SourceType    string
	Sensitive     *bool
	Trash         bool
	SessionID     string
	Query         string
	Limit         int
	Cursor        string
}

// UpdateMetaInput describes a partial metadata update for one document.
type UpdateMetaInput struct {
	ID            string
	Title         *string
	Tags          []string
	TagsSet       bool
	Status        *string
	Scope         string
	WorkspaceRoot *string
	SourceType    *string
	SourceURI     *string
	Sensitive     *bool
	Actor         string
}

// DeleteInput describes a soft-delete request for one document.
type DeleteInput struct {
	ID               string
	DeletedScope     string
	DeletedSessionID string
	Actor            string
}

// ChunkMarkdown splits a Markdown document body into heading-aware chunks.
func ChunkMarkdown(docID, body string) []contractv1.DocumentChunk {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return []contractv1.DocumentChunk{}
	}
	lines := strings.Split(body, "\n")
	chunks := make([]contractv1.DocumentChunk, 0)
	var currentHeading string
	var buf []string

	flush := func() {
		text := strings.TrimSpace(strings.Join(buf, "\n"))
		if text == "" {
			buf = nil
			return
		}
		idx := len(chunks)
		chunks = append(chunks, contractv1.DocumentChunk{
			ID:      fmt.Sprintf("%s#%d", docID, idx),
			DocID:   docID,
			Index:   idx,
			Heading: currentHeading,
			Content: text,
		})
		buf = nil
	}

	for _, line := range lines {
		trimLine := strings.TrimSpace(line)
		if isMarkdownHeading(trimLine) {
			flush()
			currentHeading = strings.TrimSpace(strings.TrimLeft(trimLine, "#"))
			buf = append(buf, line)
			continue
		}
		buf = append(buf, line)
	}
	flush()
	return chunks
}

func isMarkdownHeading(line string) bool {
	if !strings.HasPrefix(line, "#") {
		return false
	}
	hashes := 0
	for hashes < len(line) && line[hashes] == '#' {
		hashes++
	}
	if hashes == 0 || hashes > 6 {
		return false
	}
	return hashes < len(line) && (line[hashes] == ' ' || line[hashes] == '\t')
}

func replaceDocumentChunksTx(ctx context.Context, tx *sql.Tx, root, docID, body string) error {
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM document_chunks WHERE bundle_root = ? AND doc_id = ?", root, docID); err != nil {
		return err
	}
	chunks := ChunkMarkdown(docID, body)
	for _, chunk := range chunks {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO document_chunks (id, bundle_root, doc_id, chunk_index, heading, content)
			VALUES (?, ?, ?, ?, ?, ?)`,
			chunk.ID, root, docID, chunk.Index, chunk.Heading, chunk.Content); err != nil {
			return err
		}
	}
	return nil
}

func bumpRevisionTx(ctx context.Context, tx *sql.Tx, root string, now int64) (int64, error) {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO bundle_revisions (bundle_root, revision, updated_at)
		VALUES (?, 1, ?)
		ON CONFLICT(bundle_root) DO UPDATE SET
			revision = bundle_revisions.revision + 1,
			updated_at = excluded.updated_at`, root, now); err != nil {
		return 0, err
	}
	var rev int64
	if err := tx.QueryRowContext(ctx,
		"SELECT revision FROM bundle_revisions WHERE bundle_root = ?", root).Scan(&rev); err != nil {
		return 0, err
	}
	return rev, nil
}

func appendAuditLogTx(ctx context.Context, tx *sql.Tx, root, action, docID, actor, detail string, now int64) error {
	if actor == "" {
		actor = "kumonosu"
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO audit_log (bundle_root, action, doc_id, actor, detail, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		root, action, docID, actor, detail, now)
	return err
}

// RecordAudit appends one sanitized audit event for a read or reveal action.
func (s *Store) RecordAudit(ctx context.Context, bundleRoot, action, docID, actor, detail string) error {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := appendAuditLogTx(ctx, tx, root, action, docID, actor, detail, time.Now().Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

// GetDocumentMeta loads the schema v16 metadata columns for one document.
func (s *Store) GetDocumentMeta(ctx context.Context, bundleRoot, docID string) (KnowledgeDocMeta, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return KnowledgeDocMeta{}, err
	}
	var meta KnowledgeDocMeta
	var sensitive int
	var deletedAt sql.NullInt64
	err = s.db.QueryRowContext(ctx, `
		SELECT id, scope, workspace_root, source_type, source_uri, sensitive,
		       created_at, updated_at, deleted_at, deleted_scope, deleted_session_id, revision
		FROM documents WHERE bundle_root = ? AND id = ?`, root, docID).Scan(
		&meta.ID, &meta.Scope, &meta.WorkspaceRoot, &meta.SourceType, &meta.SourceURI,
		&sensitive, &meta.CreatedAt, &meta.UpdatedAt, &deletedAt,
		&meta.DeletedScope, &meta.DeletedSessionID, &meta.Revision,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return KnowledgeDocMeta{}, ErrDocumentNotFound
	}
	if err != nil {
		return KnowledgeDocMeta{}, err
	}
	meta.Sensitive = sensitive != 0
	if deletedAt.Valid {
		v := deletedAt.Int64
		meta.DeletedAt = &v
	}
	return meta, nil
}

// GetDocumentChunks returns stored chunks for a document, deriving them from body_raw if absent.
func (s *Store) GetDocumentChunks(ctx context.Context, bundleRoot, docID string) ([]contractv1.DocumentChunk, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, doc_id, chunk_index, heading, content
		FROM document_chunks
		WHERE bundle_root = ? AND doc_id = ?
		ORDER BY chunk_index`, root, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	chunks := make([]contractv1.DocumentChunk, 0)
	for rows.Next() {
		var c contractv1.DocumentChunk
		if err := rows.Scan(&c.ID, &c.DocID, &c.Index, &c.Heading, &c.Content); err != nil {
			return nil, err
		}
		chunks = append(chunks, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(chunks) > 0 {
		return chunks, nil
	}
	var body sql.NullString
	err = s.db.QueryRowContext(ctx,
		"SELECT body_raw FROM documents WHERE bundle_root = ? AND id = ?", root, docID).Scan(&body)
	if err != nil || !body.Valid {
		return chunks, nil
	}
	return ChunkMarkdown(docID, body.String), nil
}

// UpdateDocumentMeta applies a partial metadata patch without requiring content.
func (s *Store) UpdateDocumentMeta(ctx context.Context, bundleRoot string, in UpdateMetaInput) (contractv1.UpdateResult, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return contractv1.UpdateResult{}, err
	}
	if strings.TrimSpace(in.ID) == "" {
		return contractv1.UpdateResult{}, &ErrInvalidKnowledgeRequest{Message: "document id is required"}
	}
	if in.Scope != "" && in.Scope != "global" && in.Scope != "workspace" {
		return contractv1.UpdateResult{}, &ErrInvalidKnowledgeRequest{Message: "scope must be 'global' or 'workspace'"}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return contractv1.UpdateResult{}, err
	}
	defer tx.Rollback()

	if in.Status != nil {
		switch contractv1.ConceptStatus(*in.Status) {
		case contractv1.StatusDraft, contractv1.StatusStable, contractv1.StatusDeprecated:
		default:
			return contractv1.UpdateResult{}, &ErrInvalidKnowledgeRequest{
				Message: "status must be draft, stable or deprecated",
			}
		}
	}
	var (
		title, tagsJSON, frontmatterJSON, scope, wsRoot, sourceType, sourceURI string
		statusNull                                                             sql.NullString
		sensitive                                                              int
	)
	err = tx.QueryRowContext(ctx, `
		SELECT title, tags_json, frontmatter_json, status, scope, workspace_root, source_type, source_uri, sensitive
		FROM documents WHERE bundle_root = ? AND id = ?`, root, in.ID).Scan(
		&title, &tagsJSON, &frontmatterJSON, &statusNull, &scope, &wsRoot, &sourceType, &sourceURI, &sensitive,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return contractv1.UpdateResult{}, ErrDocumentNotFound
	}
	if err != nil {
		return contractv1.UpdateResult{}, err
	}

	fm := map[string]any{}
	_ = json.Unmarshal([]byte(frontmatterJSON), &fm)
	changedFields := make([]string, 0)
	var statusVal any
	if statusNull.Valid {
		statusVal = statusNull.String
	}

	if in.Title != nil {
		title = *in.Title
		fm["title"] = title
		changedFields = append(changedFields, "title")
	}
	if in.Status != nil {
		statusVal = *in.Status
		fm["status"] = *in.Status
		changedFields = append(changedFields, "status")
	}
	if in.TagsSet {
		normalized := normalizeTags(in.Tags)
		raw, err := json.Marshal(normalized)
		if err != nil {
			return contractv1.UpdateResult{}, err
		}
		tagsJSON = string(raw)
		fm["tags"] = normalized
		changedFields = append(changedFields, "tags")
	}
	if in.Scope != "" {
		scope = in.Scope
		changedFields = append(changedFields, "scope")
	}
	if in.WorkspaceRoot != nil {
		wsRoot = *in.WorkspaceRoot
		changedFields = append(changedFields, "workspace_root")
	}
	if scope == "workspace" && strings.TrimSpace(wsRoot) == "" {
		return contractv1.UpdateResult{}, &ErrInvalidKnowledgeRequest{
			Message: "workspace_root is required when scope is 'workspace'",
		}
	}
	if in.SourceType != nil {
		sourceType = *in.SourceType
		changedFields = append(changedFields, "source_type")
	}
	if in.SourceURI != nil {
		sourceURI = *in.SourceURI
		changedFields = append(changedFields, "source_uri")
	}
	if in.Sensitive != nil {
		if *in.Sensitive {
			sensitive = 1
		} else {
			sensitive = 0
		}
		changedFields = append(changedFields, "sensitive")
	}

	fmBytes, err := json.Marshal(fm)
	if err != nil {
		return contractv1.UpdateResult{}, err
	}
	now := time.Now().Unix()
	rev, err := bumpRevisionTx(ctx, tx, root, now)
	if err != nil {
		return contractv1.UpdateResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE documents SET
			title = ?, tags_json = ?, frontmatter_json = ?, status = ?, scope = ?, workspace_root = ?,
			source_type = ?, source_uri = ?, sensitive = ?, revision = ?, updated_at = ?
		WHERE bundle_root = ? AND id = ?`,
		title, tagsJSON, string(fmBytes), statusVal, scope, wsRoot, sourceType, sourceURI,
		sensitive, rev, now, root, in.ID); err != nil {
		return contractv1.UpdateResult{}, err
	}

	if in.Title != nil || in.TagsSet {
		if err := deleteFTSByID(ctx, tx, root, in.ID); err != nil {
			return contractv1.UpdateResult{}, err
		}
		if _, err := tx.ExecContext(ctx,
			"DELETE FROM fts_trigrams WHERE bundle_root = ? AND id = ?", root, in.ID); err != nil {
			return contractv1.UpdateResult{}, err
		}
		if err := insertFTSDoc(ctx, tx, root, in.ID, nil); err != nil {
			return contractv1.UpdateResult{}, err
		}
		if err := populateSearchTokens(ctx, tx, root); err != nil {
			return contractv1.UpdateResult{}, err
		}
	}
	if err := bumpBundleGenerationTx(ctx, tx, root); err != nil {
		return contractv1.UpdateResult{}, err
	}
	detail := "fields=" + strings.Join(changedFields, ",")
	if err := appendAuditLogTx(ctx, tx, root, "update", in.ID, in.Actor, detail, now); err != nil {
		return contractv1.UpdateResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return contractv1.UpdateResult{}, err
	}
	return contractv1.UpdateResult{
		Bundle:    root,
		DB:        s.path,
		ID:        in.ID,
		UpdatedAt: now,
		Revision:  rev,
	}, nil
}

// RedactDocument replaces sensitive spans/ranges in a document body, re-chunks,
// refreshes FTS/trigram/token indexes, records a sanitized audit entry and bumps revision.
func (s *Store) RedactDocument(ctx context.Context, bundleRoot, docID string, targets []contractv1.RedactTarget, actor string) (contractv1.RedactResult, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return contractv1.RedactResult{}, err
	}
	if strings.TrimSpace(docID) == "" {
		return contractv1.RedactResult{}, &ErrInvalidKnowledgeRequest{Message: "document id is required"}
	}
	if len(targets) == 0 {
		return contractv1.RedactResult{}, &ErrInvalidKnowledgeRequest{Message: "at least one redaction target is required"}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return contractv1.RedactResult{}, err
	}
	defer tx.Rollback()

	var bodyNull sql.NullString
	err = tx.QueryRowContext(ctx,
		"SELECT body_raw FROM documents WHERE bundle_root = ? AND id = ?", root, docID).Scan(&bodyNull)
	if errors.Is(err, sql.ErrNoRows) {
		return contractv1.RedactResult{}, ErrDocumentNotFound
	}
	if err != nil {
		return contractv1.RedactResult{}, err
	}
	if !bodyNull.Valid {
		return contractv1.RedactResult{}, &ErrInvalidKnowledgeRequest{
			Message: "cannot redact a compressed or encrypted document body directly",
		}
	}

	body := bodyNull.String
	chunks := ChunkMarkdown(docID, body)
	replacements := 0

	for _, target := range targets {
		rep := target.Replacement
		if rep == "" {
			rep = "[REDACTED]"
		}
		if target.ChunkID != "" {
			found := false
			for i := range chunks {
				if chunks[i].ID != target.ChunkID {
					continue
				}
				found = true
				updated, count, err := applyRedaction(chunks[i].Content, target, rep)
				if err != nil {
					return contractv1.RedactResult{}, err
				}
				chunks[i].Content = updated
				replacements += count
				break
			}
			if !found {
				return contractv1.RedactResult{}, &ErrInvalidKnowledgeRequest{
					Message: fmt.Sprintf("chunk_id %q not found in document %q", target.ChunkID, docID),
				}
			}
			parts := make([]string, len(chunks))
			for i, c := range chunks {
				parts[i] = c.Content
			}
			body = strings.Join(parts, "\n\n")
			continue
		}
		updated, count, err := applyRedaction(body, target, rep)
		if err != nil {
			return contractv1.RedactResult{}, err
		}
		body = updated
		replacements += count
		chunks = ChunkMarkdown(docID, body)
	}

	now := time.Now().Unix()
	rev, err := bumpRevisionTx(ctx, tx, root, now)
	if err != nil {
		return contractv1.RedactResult{}, err
	}
	hash := sha256Hex(body)
	if _, err := tx.ExecContext(ctx, `
		UPDATE documents SET
			body_raw = ?, content_hash = ?, size = ?, stored_size = ?,
			revision = ?, updated_at = ?
		WHERE bundle_root = ? AND id = ?`,
		body, hash, len(body), len(body), rev, now, root, docID); err != nil {
		return contractv1.RedactResult{}, err
	}
	if err := replaceDocumentChunksTx(ctx, tx, root, docID, body); err != nil {
		return contractv1.RedactResult{}, err
	}
	newChunks := ChunkMarkdown(docID, body)

	if err := deleteFTSByID(ctx, tx, root, docID); err != nil {
		return contractv1.RedactResult{}, err
	}
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM fts_trigrams WHERE bundle_root = ? AND id = ?", root, docID); err != nil {
		return contractv1.RedactResult{}, err
	}
	if err := insertFTSDoc(ctx, tx, root, docID, nil); err != nil {
		return contractv1.RedactResult{}, err
	}
	if err := populateSearchTokens(ctx, tx, root); err != nil {
		return contractv1.RedactResult{}, err
	}
	if err := bumpBundleGenerationTx(ctx, tx, root); err != nil {
		return contractv1.RedactResult{}, err
	}
	detail := fmt.Sprintf("targets=%d,replacements=%d", len(targets), replacements)
	if err := appendAuditLogTx(ctx, tx, root, "redact", docID, actor, detail, now); err != nil {
		return contractv1.RedactResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return contractv1.RedactResult{}, err
	}
	return contractv1.RedactResult{
		Bundle:       root,
		DB:           s.path,
		ID:           docID,
		Replacements: replacements,
		ChunkCount:   len(newChunks),
		UpdatedAt:    now,
		Revision:     rev,
	}, nil
}

func applyRedaction(text string, target contractv1.RedactTarget, replacement string) (string, int, error) {
	if target.Start != nil || target.End != nil {
		if target.Start == nil || target.End == nil {
			return "", 0, &ErrInvalidKnowledgeRequest{Message: "both start and end are required for range redaction"}
		}
		runes := []rune(text)
		start, end := *target.Start, *target.End
		if start < 0 || end < start || end > len(runes) {
			return "", 0, &ErrInvalidKnowledgeRequest{
				Message: fmt.Sprintf("invalid redaction range [%d, %d) for length %d", start, end, len(runes)),
			}
		}
		out := string(runes[:start]) + replacement + string(runes[end:])
		return out, 1, nil
	}
	if target.Span == "" {
		return "", 0, &ErrInvalidKnowledgeRequest{Message: "redaction target requires span or [start, end) range"}
	}
	count := strings.Count(text, target.Span)
	if count == 0 {
		return text, 0, nil
	}
	return strings.ReplaceAll(text, target.Span, replacement), count, nil
}

// SoftDeleteDocument marks a document as soft-deleted in either session or project scope.
func (s *Store) SoftDeleteDocument(ctx context.Context, bundleRoot string, in DeleteInput) (contractv1.DeleteResult, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return contractv1.DeleteResult{}, err
	}
	if strings.TrimSpace(in.ID) == "" {
		return contractv1.DeleteResult{}, &ErrInvalidKnowledgeRequest{Message: "document id is required"}
	}
	scope := in.DeletedScope
	if scope == "" {
		scope = "project"
	}
	if scope != "session" && scope != "project" {
		return contractv1.DeleteResult{}, &ErrInvalidKnowledgeRequest{
			Message: "deleted_scope must be 'session' or 'project'",
		}
	}
	if scope == "session" && strings.TrimSpace(in.DeletedSessionID) == "" {
		return contractv1.DeleteResult{}, &ErrInvalidKnowledgeRequest{
			Message: "deleted_session_id is required when deleted_scope is 'session'",
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return contractv1.DeleteResult{}, err
	}
	defer tx.Rollback()

	var exists string
	err = tx.QueryRowContext(ctx,
		"SELECT id FROM documents WHERE bundle_root = ? AND id = ?", root, in.ID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return contractv1.DeleteResult{}, ErrDocumentNotFound
	}
	if err != nil {
		return contractv1.DeleteResult{}, err
	}

	now := time.Now().Unix()
	rev, err := bumpRevisionTx(ctx, tx, root, now)
	if err != nil {
		return contractv1.DeleteResult{}, err
	}
	sessionID := ""
	if scope == "session" {
		sessionID = in.DeletedSessionID
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE documents SET
			deleted_at = ?, deleted_scope = ?, deleted_session_id = ?, revision = ?, updated_at = ?
		WHERE bundle_root = ? AND id = ?`,
		now, scope, sessionID, rev, now, root, in.ID); err != nil {
		return contractv1.DeleteResult{}, err
	}
	if err := bumpBundleGenerationTx(ctx, tx, root); err != nil {
		return contractv1.DeleteResult{}, err
	}
	detail := "scope=" + scope
	if sessionID != "" {
		detail += ",session_id=" + sessionID
	}
	if err := appendAuditLogTx(ctx, tx, root, "soft_delete", in.ID, in.Actor, detail, now); err != nil {
		return contractv1.DeleteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return contractv1.DeleteResult{}, err
	}
	return contractv1.DeleteResult{
		Bundle:           root,
		DB:               s.path,
		ID:               in.ID,
		DeletedAt:        now,
		DeletedScope:     scope,
		DeletedSessionID: sessionID,
		Revision:         rev,
	}, nil
}

// RestoreDocument clears soft-delete fields so the document returns to active queries.
func (s *Store) RestoreDocument(ctx context.Context, bundleRoot, docID, actor string) (contractv1.RestoreResult, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return contractv1.RestoreResult{}, err
	}
	if strings.TrimSpace(docID) == "" {
		return contractv1.RestoreResult{}, &ErrInvalidKnowledgeRequest{Message: "document id is required"}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return contractv1.RestoreResult{}, err
	}
	defer tx.Rollback()

	var exists string
	err = tx.QueryRowContext(ctx,
		"SELECT id FROM documents WHERE bundle_root = ? AND id = ?", root, docID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return contractv1.RestoreResult{}, ErrDocumentNotFound
	}
	if err != nil {
		return contractv1.RestoreResult{}, err
	}

	now := time.Now().Unix()
	rev, err := bumpRevisionTx(ctx, tx, root, now)
	if err != nil {
		return contractv1.RestoreResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE documents SET
			deleted_at = NULL, deleted_scope = '', deleted_session_id = '', revision = ?, updated_at = ?
		WHERE bundle_root = ? AND id = ?`,
		rev, now, root, docID); err != nil {
		return contractv1.RestoreResult{}, err
	}
	if err := bumpBundleGenerationTx(ctx, tx, root); err != nil {
		return contractv1.RestoreResult{}, err
	}
	if err := appendAuditLogTx(ctx, tx, root, "restore", docID, actor, "", now); err != nil {
		return contractv1.RestoreResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return contractv1.RestoreResult{}, err
	}
	return contractv1.RestoreResult{
		Bundle:    root,
		DB:        s.path,
		ID:        docID,
		UpdatedAt: now,
		Revision:  rev,
	}, nil
}

// QueryAuditLog returns recent audit log entries in reverse chronological order.
func (s *Store) QueryAuditLog(ctx context.Context, bundleRoot string, limit int) (contractv1.AuditLogResult, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return contractv1.AuditLogResult{}, err
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, action, doc_id, actor, detail, created_at
		FROM audit_log
		WHERE bundle_root = ?
		ORDER BY id DESC
		LIMIT ?`, root, limit)
	if err != nil {
		return contractv1.AuditLogResult{}, err
	}
	defer rows.Close()
	entries := make([]contractv1.AuditLogEntry, 0)
	for rows.Next() {
		var e contractv1.AuditLogEntry
		if err := rows.Scan(&e.ID, &e.Action, &e.DocID, &e.Actor, &e.Detail, &e.CreatedAt); err != nil {
			return contractv1.AuditLogResult{}, err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return contractv1.AuditLogResult{}, err
	}
	return contractv1.AuditLogResult{Entries: entries, Limit: limit}, nil
}

// QueryChanges returns the current bundle revision and document IDs mutated after since.
func (s *Store) QueryChanges(ctx context.Context, bundleRoot string, since int64, limit int) (contractv1.ChangesResult, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return contractv1.ChangesResult{}, err
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	var current int64
	err = s.db.QueryRowContext(ctx,
		"SELECT revision FROM bundle_revisions WHERE bundle_root = ?", root).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return contractv1.ChangesResult{Revision: 0, Since: since, DocIDs: []string{}}, nil
	}
	if err != nil {
		return contractv1.ChangesResult{}, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM documents
		WHERE bundle_root = ? AND revision > ?
		ORDER BY revision ASC, id ASC
		LIMIT ?`, root, since, limit)
	if err != nil {
		return contractv1.ChangesResult{}, err
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return contractv1.ChangesResult{}, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return contractv1.ChangesResult{}, err
	}
	return contractv1.ChangesResult{Revision: current, Since: since, DocIDs: ids}, nil
}

// ListKnowledge lists documents with Knowledge UI filters and deterministic cursor pagination.
func (s *Store) ListKnowledge(ctx context.Context, bundleRoot string, filter KnowledgeListFilter) (contractv1.ListPageResult, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return contractv1.ListPageResult{}, err
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}

	clauses := []string{"d.bundle_root = ?"}
	args := []any{root}

	if filter.Scope != "" {
		clauses = append(clauses, "d.scope = ?")
		args = append(args, filter.Scope)
	}
	if filter.WorkspaceRoot != "" {
		clauses = append(clauses, "d.workspace_root = ?")
		args = append(args, filter.WorkspaceRoot)
	}
	if filter.SourceType != "" {
		clauses = append(clauses, "d.source_type = ?")
		args = append(args, filter.SourceType)
	}
	if filter.Status != "" {
		clauses = append(clauses, "d.status = ?")
		args = append(args, filter.Status)
	}
	if filter.Sensitive != nil {
		if *filter.Sensitive {
			clauses = append(clauses, "d.sensitive = 1")
		} else {
			clauses = append(clauses, "d.sensitive = 0")
		}
	}
	if filter.Trash {
		if filter.SessionID != "" {
			clauses = append(clauses,
				"(d.deleted_at IS NOT NULL AND (d.deleted_scope = 'project' OR (d.deleted_scope = 'session' AND d.deleted_session_id = ?)))")
			args = append(args, filter.SessionID)
		} else {
			clauses = append(clauses, "d.deleted_at IS NOT NULL")
		}
	} else {
		if filter.SessionID != "" {
			clauses = append(clauses,
				"(d.deleted_at IS NULL OR (d.deleted_scope = 'session' AND d.deleted_session_id != ?))")
			args = append(args, filter.SessionID)
		} else {
			clauses = append(clauses, "d.deleted_at IS NULL")
		}
	}
	if len(filter.Types) > 0 {
		placeholders := make([]string, len(filter.Types))
		for i, t := range filter.Types {
			placeholders[i] = "?"
			args = append(args, t)
		}
		clauses = append(clauses, "d.doc_type IN ("+strings.Join(placeholders, ",")+")")
	}
	if filter.Cursor != "" {
		ts, id, err := decodeListCursor(filter.Cursor)
		if err != nil {
			return contractv1.ListPageResult{}, err
		}
		clauses = append(clauses, "(d.updated_at < ? OR (d.updated_at = ? AND d.id < ?))")
		args = append(args, ts, ts, id)
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		clauses = append(clauses,
			"(LOWER(d.title) LIKE ? OR LOWER(d.tags_json) LIKE ? OR LOWER(COALESCE(d.body_raw, '')) LIKE ?)")
		args = append(args, like, like, like)
	}

	query := `
		SELECT d.id, d.title, d.file_path, COALESCE(d.doc_type, ''), d.origin,
		       d.keywords_json, d.tags_json, d.status, d.content_kind, d.media_type,
		       d.scope, d.workspace_root, d.source_type, d.source_uri, d.sensitive,
		       d.created_at, d.updated_at, d.deleted_at, d.deleted_scope, d.deleted_session_id,
		       COALESCE(d.body_raw, ''),
		       (SELECT COUNT(*) FROM document_chunks c WHERE c.bundle_root = d.bundle_root AND c.doc_id = d.id)
		FROM documents d
		WHERE ` + strings.Join(clauses, " AND ") + `
		ORDER BY d.updated_at DESC, d.id DESC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return contractv1.ListPageResult{}, err
	}
	defer rows.Close()

	wantTags := normalizeTags(filter.Tags)
	items := make([]contractv1.ListResult, 0)
	hasMore := false
	for rows.Next() {
		var (
			item        contractv1.ListResult
			kwJSON      string
			tagsJSON    string
			statusNull  sql.NullString
			sensitive   int
			deletedNull sql.NullInt64
			bodyRaw     string
			chunkCount  int
		)
		if err := rows.Scan(
			&item.ID, &item.Title, &item.Path, &item.Type, &item.Origin,
			&kwJSON, &tagsJSON, &statusNull, &item.ContentKind, &item.MediaType,
			&item.Scope, &item.DocWorkspaceRoot, &item.SourceType, &item.SourceURI,
			&sensitive, &item.CreatedAt, &item.UpdatedAt, &deletedNull,
			&item.DeletedScope, &item.DeletedSessionID, &bodyRaw, &chunkCount,
		); err != nil {
			return contractv1.ListPageResult{}, err
		}
		if item.Origin == "file" {
			item.Origin = ""
		}
		_ = json.Unmarshal([]byte(kwJSON), &item.Keywords)
		if item.Keywords == nil {
			item.Keywords = []string{}
		}
		_ = json.Unmarshal([]byte(tagsJSON), &item.Tags)
		if len(wantTags) > 0 && !containsAllTags(item.Tags, wantTags) {
			continue
		}
		if statusNull.Valid && statusNull.String != "" {
			st := contractv1.ConceptStatus(statusNull.String)
			item.Status = &st
		}
		sensBool := sensitive != 0
		item.Sensitive = &sensBool
		if deletedNull.Valid {
			v := deletedNull.Int64
			item.DeletedAt = &v
		}
		item.ChunkCount = &chunkCount
		if !sensBool && bodyRaw != "" {
			item.Snippet = makeSnippet(bodyRaw, 160)
		}
		if len(items) == limit {
			hasMore = true
			break
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return contractv1.ListPageResult{}, err
	}
	next := ""
	if hasMore && len(items) > 0 {
		last := items[len(items)-1]
		next = encodeListCursor(last.UpdatedAt, last.ID)
	}
	return contractv1.ListPageResult{Items: items, NextCursor: next}, nil
}

func normalizeTags(tags []string) []string {
	if len(tags) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		tag := strings.ToLower(strings.TrimSpace(raw))
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	return out
}

func containsAllTags(have, want []string) bool {
	if len(want) == 0 {
		return true
	}
	set := make(map[string]struct{}, len(have))
	for _, t := range have {
		set[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}
	for _, w := range want {
		if _, ok := set[strings.ToLower(strings.TrimSpace(w))]; !ok {
			return false
		}
	}
	return true
}

func makeSnippet(body string, maxRunes int) string {
	s := strings.Join(strings.Fields(body), " ")
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}

func encodeListCursor(updatedAt int64, id string) string {
	raw := strconv.FormatInt(updatedAt, 10) + "\n" + id
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeListCursor(cursor string) (int64, string, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, "", &ErrInvalidKnowledgeRequest{Message: "invalid cursor"}
	}
	parts := strings.SplitN(string(decoded), "\n", 2)
	if len(parts) != 2 {
		return 0, "", &ErrInvalidKnowledgeRequest{Message: "invalid cursor"}
	}
	ts, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, "", &ErrInvalidKnowledgeRequest{Message: "invalid cursor"}
	}
	return ts, parts[1], nil
}
