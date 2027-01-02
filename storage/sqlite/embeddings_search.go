package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/search"
)

// SemanticHits returns the bundle's KNN hits for one model and vector.
func (s *Store) SemanticHits(
	ctx context.Context,
	root string,
	model string,
	vector []float32,
	topK int,
) ([]SemanticRow, error) {
	return s.SemanticHitsWithFilters(ctx, root, model, vector, topK, nil)
}

// SemanticHitsWithFilters returns nearest neighbours with metadata filters applied before the cut.
func (s *Store) SemanticHitsWithFilters(
	ctx context.Context,
	root string,
	model string,
	vector []float32,
	topK int,
	filters []contractv1.SearchFilter,
) ([]SemanticRow, error) {
	filterSet, err := search.NewFilterSet(filters)
	if err != nil {
		return nil, err
	}
	root, err = normalizeRoot(root)
	if err != nil {
		return nil, err
	}
	if err := requireCurrentDerivedIndex(ctx, s.db, root); err != nil {
		return nil, err
	}
	if topK <= 0 {
		topK = 10
	}
	if topK > 100 {
		topK = 100
	}
	vector = normalizeVector(vector)
	if vector == nil {
		return nil, fmt.Errorf("invalid query vector")
	}
	var table string
	err = s.db.QueryRowContext(ctx, `
		SELECT table_name FROM embedding_indexes
		WHERE model = ? AND dim = ? AND metric = 'cosine' AND element_type = 'float32' AND active = 1`,
		model, len(vector)).Scan(&table)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("embedding space not found for model %q", model)
	}
	if err != nil {
		return nil, err
	}
	k := topK
	if !filterSet.Empty() {
		count := 0
		if err := s.db.QueryRowContext(ctx,
			`SELECT count(*) FROM `+table+` WHERE bundle_root = ?`, root).Scan(&count); err != nil {
			return nil, err
		}
		if count > k {
			k = count
		}
		if k > 10000 {
			k = 10000
		}
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT doc_id, content_hash, distance FROM `+table+`
		WHERE embedding MATCH vec_f32(?) AND bundle_root = ? AND k = ?`,
		encodeFloat32(vector), root, k)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var metadata map[string]search.FilterMeta
	if !filterSet.Empty() {
		metadata, err = s.searchMetadata(ctx, root)
		if err != nil {
			return nil, err
		}
	}
	hits := make([]SemanticRow, 0, topK)
	for rows.Next() {
		var hit SemanticRow
		if err := rows.Scan(&hit.DocID, &hit.ContentHash, &hit.Distance); err != nil {
			return nil, err
		}
		if !filterSet.Match(metadata[hit.DocID]) {
			continue
		}
		hits = append(hits, hit)
		if len(hits) == topK {
			break
		}
	}
	return hits, rows.Err()
}

// EmbeddingDim returns the dimension for a model, preferring source rows.
func (s *Store) EmbeddingDim(ctx context.Context, root, model string) (int, error) {
	root, err := normalizeRoot(root)
	if err != nil {
		return 0, err
	}
	var dim int
	err = s.db.QueryRowContext(ctx, `
		SELECT dim FROM document_embeddings
		WHERE bundle_root = ? AND model = ? ORDER BY created_at DESC LIMIT 1`,
		root, model).Scan(&dim)
	if err == nil {
		return dim, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	err = s.db.QueryRowContext(ctx, `
		SELECT dim FROM embedding_indexes
		WHERE model = ? AND metric = 'cosine' AND element_type = 'float32'
		ORDER BY created_at DESC LIMIT 1`, model).Scan(&dim)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("embedding space not found for model %q", model)
	}
	return dim, err
}

// EmbeddingFindings returns stale and mismatched embedding findings.
func (s *Store) EmbeddingFindings(ctx context.Context, root string) ([]contractv1.AuditFinding, error) {
	root, err := normalizeRoot(root)
	if err != nil {
		return nil, err
	}
	findings := make([]contractv1.AuditFinding, 0)
	rows, err := s.db.QueryContext(ctx, `
		SELECT e.doc_id, e.model
		FROM document_embeddings e
		JOIN documents d ON d.bundle_root = e.bundle_root AND d.id = e.doc_id
		WHERE e.bundle_root = ? AND e.content_hash != d.content_hash
		ORDER BY e.doc_id, e.model`, root)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var docID, model string
		if err := rows.Scan(&docID, &model); err != nil {
			rows.Close()
			return nil, err
		}
		findings = append(findings, contractv1.AuditFinding{
			Code: contractv1.AuditEmbeddingStale, Severity: contractv1.AuditSeverityWarning,
			Concept: docID, Target: model,
			Message: "embedding content hash differs from the document",
		})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	type space struct {
		model, table string
		dim          int
	}
	spaces := make([]space, 0)
	rows, err = s.db.QueryContext(ctx, `
		SELECT model, dim, table_name FROM embedding_indexes
		WHERE metric = 'cosine' AND element_type = 'float32'
		ORDER BY model, dim`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item space
		if err := rows.Scan(&item.model, &item.dim, &item.table); err != nil {
			rows.Close()
			return nil, err
		}
		spaces = append(spaces, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	for _, item := range spaces {
		var exists int
		if err := s.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
			item.table).Scan(&exists); err != nil {
			return nil, err
		}
		if exists == 0 {
			findings = append(findings, contractv1.AuditFinding{
				Code: contractv1.AuditEmbeddingIndexMismatch, Severity: contractv1.AuditSeverityWarning,
				Target: item.model, Message: "embedding index table is missing",
			})
			continue
		}
		var sourceCount, indexCount int
		if err := s.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM document_embeddings
			WHERE bundle_root = ? AND model = ? AND dim = ?`,
			root, item.model, item.dim).Scan(&sourceCount); err != nil {
			return nil, err
		}
		if err := s.db.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM "+item.table+" WHERE bundle_root = ?", root).Scan(&indexCount); err != nil {
			return nil, err
		}
		if sourceCount != indexCount {
			findings = append(findings, contractv1.AuditFinding{
				Code: contractv1.AuditEmbeddingIndexMismatch, Severity: contractv1.AuditSeverityWarning,
				Target:  item.model,
				Message: fmt.Sprintf("embedding index has %d rows for %d source vectors", indexCount, sourceCount),
			})
		}
	}
	return findings, nil
}

// EmbeddingSpaces lists registered spaces with their bundle row counts.
func (s *Store) EmbeddingSpaces(ctx context.Context, root string) ([]EmbeddingSpace, error) {
	root, err := normalizeRoot(root)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT model, dim, metric, element_type, table_name, active
		FROM embedding_indexes ORDER BY model, dim`)
	if err != nil {
		return nil, err
	}
	spaces := make([]EmbeddingSpace, 0)
	for rows.Next() {
		var space EmbeddingSpace
		var active int
		if err := rows.Scan(&space.Model, &space.Dim, &space.Metric, &space.ElementType,
			&space.Table, &active); err != nil {
			rows.Close()
			return nil, err
		}
		space.Active = active != 0
		spaces = append(spaces, space)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for index := range spaces {
		if err := s.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM document_embeddings
			WHERE bundle_root = ? AND model = ? AND dim = ?`,
			root, spaces[index].Model, spaces[index].Dim).Scan(&spaces[index].Rows); err != nil {
			return nil, err
		}
	}
	return spaces, nil
}

// RebuildEmbeddingSpace re-inserts one bundle's source vectors into vec0.
func (s *Store) RebuildEmbeddingSpace(ctx context.Context, root, model string, dim int) error {
	root, err := normalizeRoot(root)
	if err != nil {
		return err
	}
	var table string
	err = s.db.QueryRowContext(ctx, `
		SELECT table_name FROM embedding_indexes
		WHERE model = ? AND dim = ? AND metric = 'cosine' AND element_type = 'float32'`,
		model, dim).Scan(&table)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("embedding space not found")
	}
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`CREATE VIRTUAL TABLE IF NOT EXISTS %s USING vec0(
		bundle_root TEXT PARTITION KEY,
		doc_key TEXT PRIMARY KEY,
		doc_id TEXT,
		content_hash TEXT,
		embedding float[%d] distance_metric=cosine)`, table, dim)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE bundle_root = ?", root); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT doc_id, vector, content_hash FROM document_embeddings
		WHERE bundle_root = ? AND model = ? AND dim = ?`, root, model, dim)
	if err != nil {
		return err
	}
	type source struct {
		id, hash string
		vector   []byte
	}
	items := make([]source, 0)
	for rows.Next() {
		var item source
		if err := rows.Scan(&item.id, &item.vector, &item.hash); err != nil {
			rows.Close()
			return err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(items) == 0 {
		return fmt.Errorf("embedding source rows not found for model %q; rebuild with --with-embedder to re-embed", model)
	}
	for _, item := range items {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO `+table+` (doc_key, bundle_root, doc_id, content_hash, embedding)
			VALUES (?, ?, ?, ?, vec_f32(?))`,
			root+"/"+item.id, root, item.id, item.hash, item.vector); err != nil {
			return err
		}
	}
	if err := bumpBundleGenerationTx(ctx, tx, root); err != nil {
		return err
	}
	return tx.Commit()
}

// DropEmbeddingSpace removes a bundle's source and index rows.
func (s *Store) DropEmbeddingSpace(ctx context.Context, root, model string, dim int, keepSource bool) error {
	root, err := normalizeRoot(root)
	if err != nil {
		return err
	}
	var table string
	err = s.db.QueryRowContext(ctx, `
		SELECT table_name FROM embedding_indexes
		WHERE model = ? AND dim = ? AND metric = 'cosine' AND element_type = 'float32'`,
		model, dim).Scan(&table)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if table != "" {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE bundle_root = ?", root); err != nil {
			return err
		}
	}
	if !keepSource {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM document_embeddings WHERE bundle_root = ? AND model = ? AND dim = ?`,
			root, model, dim); err != nil {
			return err
		}
	}
	if table != "" {
		var remaining int
		if err := tx.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM document_embeddings WHERE model = ? AND dim = ?",
			model, dim).Scan(&remaining); err != nil {
			return err
		}
		if remaining == 0 {
			if _, err := tx.ExecContext(ctx, "DROP TABLE IF EXISTS "+table); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `
				DELETE FROM embedding_indexes WHERE model = ? AND dim = ?
				  AND metric = 'cosine' AND element_type = 'float32'`, model, dim); err != nil {
				return err
			}
		}
	}
	if err := bumpBundleGenerationTx(ctx, tx, root); err != nil {
		return err
	}
	return tx.Commit()
}
