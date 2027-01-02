package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

var (
	// ErrDocumentIDConflict marks an inline store or sync collision with a source-backed document.
	ErrDocumentIDConflict = errors.New("document id conflict")
)

// DocumentIDConflictError describes an inline id or path collision.
type DocumentIDConflictError struct {
	ID          string
	Path        string
	Origin      string
	ContentKind string
	Physical    bool
}

func (e *DocumentIDConflictError) Error() string {
	if e.Physical {
		return fmt.Sprintf("document id conflict: id %q path %q conflicts with an existing source file", e.ID, e.Path)
	}
	return fmt.Sprintf("document id conflict: id %q path %q is already used by a %s document (%s)",
		e.ID, e.Path, e.Origin, e.ContentKind)
}

func (e *DocumentIDConflictError) Unwrap() error { return ErrDocumentIDConflict }

// Details returns the stable conflict error details.
func (e *DocumentIDConflictError) Details() map[string]any {
	return map[string]any{
		"id":           e.ID,
		"path":         e.Path,
		"origin":       e.Origin,
		"content_kind": e.ContentKind,
		"physical":     e.Physical,
	}
}

// StoreInline persists one validated inline Markdown document in a single
// transaction. It never creates or writes files under bundleRoot.
func (s *Store) StoreInline(
	ctx context.Context,
	bundleRoot string,
	concept contractv1.OkfConcept,
) (contractv1.StoreResult, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return contractv1.StoreResult{}, err
	}
	if concept.ID == "" {
		return contractv1.StoreResult{}, fmt.Errorf("inline document id is required")
	}
	if concept.Path == "" {
		concept.Path = concept.ID + ".md"
	}
	if concept.Path != concept.ID+".md" {
		return contractv1.StoreResult{}, fmt.Errorf("inline document path must be %q", concept.ID+".md")
	}
	if concept.Frontmatter == nil {
		concept.Frontmatter = map[string]any{}
	}
	if concept.Keywords == nil {
		concept.Keywords = []string{}
	}
	if concept.Tags == nil {
		concept.Tags = []string{}
	}
	if concept.Links == nil {
		concept.Links = []contractv1.OkfLink{}
	}
	concept.Origin = "inline"
	contentHash := sha256Hex(concept.Body)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return contractv1.StoreResult{}, err
	}
	defer tx.Rollback()

	created := true
	var existingID, existingPath, existingOrigin, existingKind string
	err = tx.QueryRowContext(ctx, `
		SELECT id, file_path, origin, content_kind
		FROM documents WHERE bundle_root = ? AND id = ?`, root, concept.ID).
		Scan(&existingID, &existingPath, &existingOrigin, &existingKind)
	switch {
	case err == nil:
		if existingOrigin != "inline" {
			return contractv1.StoreResult{}, &DocumentIDConflictError{
				ID: existingID, Path: existingPath, Origin: existingOrigin, ContentKind: existingKind,
			}
		}
		created = false
	case errors.Is(err, sql.ErrNoRows):
	default:
		return contractv1.StoreResult{}, err
	}

	var pathID, pathOrigin, pathKind string
	err = tx.QueryRowContext(ctx, `
		SELECT id, origin, content_kind
		FROM documents WHERE bundle_root = ? AND file_path = ?`, root, concept.Path).
		Scan(&pathID, &pathOrigin, &pathKind)
	switch {
	case err == nil && pathID != concept.ID:
		return contractv1.StoreResult{}, &DocumentIDConflictError{
			ID: pathID, Path: concept.Path, Origin: pathOrigin, ContentKind: pathKind,
		}
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return contractv1.StoreResult{}, err
	}

	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(concept.Path))); err == nil {
		return contractv1.StoreResult{}, &DocumentIDConflictError{
			ID: concept.ID, Path: concept.Path, Origin: "file", ContentKind: "document", Physical: true,
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return contractv1.StoreResult{}, err
	}

	var bundleExists bool
	var existingValidation contractv1.Validation
	var validationJSON string
	err = tx.QueryRowContext(ctx,
		"SELECT validation_json FROM bundles WHERE bundle_root = ?", root).Scan(&validationJSON)
	switch {
	case err == nil:
		bundleExists = true
		if err := json.Unmarshal([]byte(validationJSON), &existingValidation); err != nil {
			return contractv1.StoreResult{}, err
		}
	case errors.Is(err, sql.ErrNoRows):
	default:
		return contractv1.StoreResult{}, err
	}

	frontmatterJSON, err := json.Marshal(concept.Frontmatter)
	if err != nil {
		return contractv1.StoreResult{}, err
	}
	keywordsJSON, err := json.Marshal(concept.Keywords)
	if err != nil {
		return contractv1.StoreResult{}, err
	}
	tagsJSON, err := json.Marshal(concept.Tags)
	if err != nil {
		return contractv1.StoreResult{}, err
	}
	linksJSON, err := json.Marshal(concept.Links)
	if err != nil {
		return contractv1.StoreResult{}, err
	}
	title := ""
	if concept.Title != nil {
		title = *concept.Title
	}
	var description any
	if concept.Description != nil {
		description = *concept.Description
	}
	var status any
	if concept.Status != nil {
		status = string(*concept.Status)
	}
	now := time.Now().Unix()
	validation := upsertConceptValidation(existingValidation, inlineConceptValidation(concept.ID))
	validationJSONBytes, err := json.Marshal(validation)
	if err != nil {
		return contractv1.StoreResult{}, err
	}
	if bundleExists {
		if _, err := tx.ExecContext(ctx,
			"UPDATE bundles SET validation_json = ?, derived_index_version = ?, updated_at = ? WHERE bundle_root = ?",
			string(validationJSONBytes), DerivedIndexVersion, now, root); err != nil {
			return contractv1.StoreResult{}, err
		}
		if err := bumpBundleGenerationTx(ctx, tx, root); err != nil {
			return contractv1.StoreResult{}, err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO bundles (
				bundle_root, mode, okf_version, index_json, validation_json, asset_types_json,
				tokenizer_name, tokenizer_version, tokenizer_cache_key, tokenizer_id,
				derived_index_version, updated_at
			) VALUES (?, 'strict', NULL, '[]', ?, '[]', '', '', '', '', ?, ?)`,
			root, string(validationJSONBytes), DerivedIndexVersion, now); err != nil {
			return contractv1.StoreResult{}, err
		}
	}

	scope := concept.Scope
	if scope == "" {
		scope = "global"
	}
	sensitive := 0
	if concept.Sensitive != nil && *concept.Sensitive {
		sensitive = 1
	}
	revision, err := bumpRevisionTx(ctx, tx, root, now)
	if err != nil {
		return contractv1.StoreResult{}, err
	}

	if created {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO documents (
				bundle_root, id, file_path, origin, content_hash, title, description, doc_type,
				keywords_json, search_keywords_json, frontmatter_json, tags_json, status, links_json,
				content_kind, media_type, content_metadata, body_raw, body_compressed,
				body_codec, size, stored_size, privacy_policy, privacy_provider,
				privacy_key_id, privacy_provider_name, privacy_key_version, redacted,
				privacy_spans_json, scope, workspace_root, source_type, source_uri,
				sensitive, created_at, deleted_at, deleted_scope, deleted_session_id,
				revision, updated_at
			) VALUES (?, ?, ?, 'inline', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
			          'document', 'text/markdown', '{"v":1}', ?, NULL, NULL, ?, ?,
			          'none', '', '', '', 0, 0, '[]', ?, ?, ?, ?, ?, ?, NULL, '', '', ?, ?)`,
			root, concept.ID, concept.Path, contentHash, title, description, concept.Type,
			string(keywordsJSON), string(keywordsJSON), string(frontmatterJSON), string(tagsJSON),
			status, string(linksJSON), concept.Body, len(concept.Body), len(concept.Body),
			scope, concept.DocWorkspaceRoot, concept.SourceType, concept.SourceURI,
			sensitive, now, revision, now)
	} else {
		_, err = tx.ExecContext(ctx, `
			UPDATE documents SET
				file_path = ?, origin = 'inline', content_hash = ?, title = ?, description = ?,
				doc_type = ?, keywords_json = ?, search_keywords_json = ?, frontmatter_json = ?,
				tags_json = ?, status = ?, links_json = ?, content_kind = 'document',
				media_type = 'text/markdown', content_metadata = '{"v":1}', body_raw = ?,
				body_compressed = NULL, body_codec = NULL, size = ?, stored_size = ?,
				privacy_policy = 'none', privacy_provider = '', privacy_key_id = '',
				privacy_provider_name = '', privacy_key_version = 0, redacted = 0,
				privacy_spans_json = '[]', scope = ?, workspace_root = ?, source_type = ?,
				source_uri = ?, sensitive = ?, revision = ?, updated_at = ?
			WHERE bundle_root = ? AND id = ?`,
			concept.Path, contentHash, title, description, concept.Type,
			string(keywordsJSON), string(keywordsJSON), string(frontmatterJSON),
			string(tagsJSON), status, string(linksJSON), concept.Body,
			len(concept.Body), len(concept.Body),
			scope, concept.DocWorkspaceRoot, concept.SourceType, concept.SourceURI,
			sensitive, revision, now, root, concept.ID)
	}
	if err != nil {
		return contractv1.StoreResult{}, err
	}
	if err := replaceDocumentChunksTx(ctx, tx, root, concept.ID, concept.Body); err != nil {
		return contractv1.StoreResult{}, err
	}
	action := "create"
	if !created {
		action = "update"
	}
	if err := appendAuditLogTx(ctx, tx, root, action, concept.ID, "kumonosu", "", now); err != nil {
		return contractv1.StoreResult{}, err
	}

	if err := deleteStaleInlineDerivedRows(ctx, tx, root, concept.ID); err != nil {
		return contractv1.StoreResult{}, err
	}

	combined, err := loadBundleFrom(ctx, tx, root, 0)
	if err != nil {
		return contractv1.StoreResult{}, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM edges WHERE bundle_root = ?", root); err != nil {
		return contractv1.StoreResult{}, err
	}
	edges, err := collectEdges(combined)
	if err != nil {
		return contractv1.StoreResult{}, err
	}
	for _, edge := range edges {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO edges (bundle_root, source_id, target_id, edge_type, dangling)
			VALUES (?, ?, ?, ?, ?)`,
			root, edge.from, edge.to, edge.kind, boolInt(edge.dangling)); err != nil {
			return contractv1.StoreResult{}, err
		}
	}

	if err := deleteFTSByID(ctx, tx, root, concept.ID); err != nil {
		return contractv1.StoreResult{}, err
	}
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM fts_trigrams WHERE bundle_root = ? AND id = ?", root, concept.ID); err != nil {
		return contractv1.StoreResult{}, err
	}
	if err := insertFTSDoc(ctx, tx, root, concept.ID, nil); err != nil {
		return contractv1.StoreResult{}, err
	}
	if err := populateSearchTokens(ctx, tx, root); err != nil {
		return contractv1.StoreResult{}, err
	}

	if err := tx.Commit(); err != nil {
		return contractv1.StoreResult{}, err
	}
	return contractv1.StoreResult{
		Bundle:      root,
		DB:          s.path,
		ID:          concept.ID,
		Path:        concept.Path,
		Origin:      "inline",
		Created:     created,
		Updated:     !created,
		ContentHash: contentHash,
	}, nil
}

type inlineDocumentRow struct {
	id, path, kind string
}

func inlineDocumentRows(ctx context.Context, q queryer, root string) ([]inlineDocumentRow, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, file_path, content_kind FROM documents
		WHERE bundle_root = ? AND origin = 'inline' ORDER BY id`, root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]inlineDocumentRow, 0)
	for rows.Next() {
		var row inlineDocumentRow
		if err := rows.Scan(&row.id, &row.path, &row.kind); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func inlineConflictFor(id, path string, rows []inlineDocumentRow) *DocumentIDConflictError {
	for _, row := range rows {
		if row.id == id || row.path == path {
			return &DocumentIDConflictError{
				ID: row.id, Path: row.path, Origin: "inline", ContentKind: row.kind,
			}
		}
	}
	return nil
}

func deleteStaleInlineDerivedRows(ctx context.Context, tx *sql.Tx, root, id string) error {
	for _, statement := range []string{
		"DELETE FROM enrichments WHERE bundle_root = ? AND doc_id = ?",
		"DELETE FROM document_embeddings WHERE bundle_root = ? AND doc_id = ?",
	} {
		if _, err := tx.ExecContext(ctx, statement, root, id); err != nil {
			return err
		}
	}
	return deleteEmbeddingIndexRowsForDocument(ctx, tx, root, id)
}

func deleteFTSByID(ctx context.Context, tx *sql.Tx, root, id string) error {
	var rowid int64
	err := tx.QueryRowContext(ctx,
		"SELECT rowid FROM documents WHERE bundle_root = ? AND id = ?", root, id).Scan(&rowid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM fts_documents WHERE rowid = ?", rowid)
	return err
}

func sha256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func inlineConceptValidation(id string) contractv1.ConceptValidation {
	return contractv1.ConceptValidation{
		ID:             id,
		HasFrontmatter: true,
		HasType:        true,
		HasKeywords:    true,
		Warnings:       []string{},
	}
}

func validationValid(concepts []contractv1.ConceptValidation) bool {
	for _, concept := range concepts {
		if !concept.HasFrontmatter || !concept.HasType || !concept.HasKeywords {
			return false
		}
	}
	return true
}

func upsertConceptValidation(
	existing contractv1.Validation,
	entry contractv1.ConceptValidation,
) contractv1.Validation {
	concepts := make([]contractv1.ConceptValidation, 0, len(existing.Concepts)+1)
	for _, concept := range existing.Concepts {
		if concept.ID == entry.ID {
			continue
		}
		if concept.Warnings == nil {
			concept.Warnings = []string{}
		}
		concepts = append(concepts, concept)
	}
	concepts = append(concepts, entry)
	sort.Slice(concepts, func(i, j int) bool { return concepts[i].ID < concepts[j].ID })
	warnings := existing.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return contractv1.Validation{
		Valid:      validationValid(concepts),
		Permissive: existing.Permissive,
		Concepts:   concepts,
		Warnings:   warnings,
	}
}

func extractValidationMap(validationJSON string) (map[string]contractv1.ConceptValidation, error) {
	entries := make(map[string]contractv1.ConceptValidation)
	if strings.TrimSpace(validationJSON) == "" {
		return entries, nil
	}
	var validation contractv1.Validation
	if err := json.Unmarshal([]byte(validationJSON), &validation); err != nil {
		return nil, err
	}
	for _, concept := range validation.Concepts {
		entries[concept.ID] = concept
	}
	return entries, nil
}

func mergeValidationWithInline(
	base contractv1.Validation,
	existingJSON string,
	inlineIDs []string,
) (contractv1.Validation, error) {
	existing, err := extractValidationMap(existingJSON)
	if err != nil {
		return contractv1.Validation{}, err
	}
	inlineSet := make(map[string]bool, len(inlineIDs))
	for _, id := range inlineIDs {
		inlineSet[id] = true
	}
	concepts := make([]contractv1.ConceptValidation, 0, len(base.Concepts)+len(inlineIDs))
	for _, concept := range base.Concepts {
		if inlineSet[concept.ID] {
			continue
		}
		if concept.Warnings == nil {
			concept.Warnings = []string{}
		}
		concepts = append(concepts, concept)
	}
	for _, id := range inlineIDs {
		entry, ok := existing[id]
		if !ok {
			entry = inlineConceptValidation(id)
		}
		if entry.Warnings == nil {
			entry.Warnings = []string{}
		}
		concepts = append(concepts, entry)
	}
	sort.Slice(concepts, func(i, j int) bool { return concepts[i].ID < concepts[j].ID })
	warnings := base.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return contractv1.Validation{
		Valid:      validationValid(concepts),
		Permissive: base.Permissive,
		Concepts:   concepts,
		Warnings:   warnings,
	}, nil
}

// InlineDocumentCount returns the number of inline documents stored for a bundle.
func (s *Store) InlineDocumentCount(ctx context.Context, bundleRoot string) (int, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return 0, err
	}
	var count int
	err = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM documents WHERE bundle_root = ? AND origin = 'inline'`, root).Scan(&count)
	return count, err
}

// HasInlineDocuments reports whether a bundle has at least one inline document.
func (s *Store) HasInlineDocuments(ctx context.Context, bundleRoot string) (bool, error) {
	count, err := s.InlineDocumentCount(ctx, bundleRoot)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// InlineDocumentID resolves an inline document id from a logical path or id.
func (s *Store) InlineDocumentID(ctx context.Context, bundleRoot, pathOrID string) (string, bool, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return "", false, err
	}
	candidate := strings.TrimPrefix(strings.TrimSpace(pathOrID), "./")
	candidateID := strings.TrimSuffix(candidate, ".md")
	var id string
	err = s.db.QueryRowContext(ctx, `
		SELECT id FROM documents
		WHERE bundle_root = ? AND origin = 'inline' AND (id = ? OR file_path = ?)`,
		root, candidateID, candidate).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}
