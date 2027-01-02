package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

const embeddingTextLimit = 8 << 10

func embeddingIndexTables(ctx context.Context, q queryer) ([]string, error) {
	rows, err := q.QueryContext(ctx, "SELECT table_name FROM embedding_indexes ORDER BY table_name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tables := make([]string, 0)
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			return nil, err
		}
		tables = append(tables, table)
	}
	return tables, rows.Err()
}

func deleteEmbeddingIndexRowsForDocument(ctx context.Context, tx *sql.Tx, root, docID string) error {
	tables, err := embeddingIndexTables(ctx, tx)
	if err != nil {
		return err
	}
	for _, table := range tables {
		if _, err := tx.ExecContext(ctx,
			"DELETE FROM "+table+" WHERE bundle_root = ? AND doc_id = ?", root, docID); err != nil {
			return err
		}
	}
	return nil
}

func deleteEmbeddingIndexRowsForFile(ctx context.Context, tx *sql.Tx, root, filePath string) error {
	tables, err := embeddingIndexTables(ctx, tx)
	if err != nil {
		return err
	}
	for _, table := range tables {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM `+table+`
			WHERE bundle_root = ? AND doc_id IN (
				SELECT id FROM documents WHERE bundle_root = ? AND file_path = ? AND origin = 'file'
			)`, root, root, filePath); err != nil {
			return err
		}
	}
	return nil
}

func deleteEmbeddingIndexRowsForOrigin(ctx context.Context, tx *sql.Tx, root, origin string) error {
	tables, err := embeddingIndexTables(ctx, tx)
	if err != nil {
		return err
	}
	for _, table := range tables {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM `+table+`
			WHERE bundle_root = ? AND doc_id IN (
				SELECT id FROM documents WHERE bundle_root = ? AND origin = ?
			)`, root, root, origin); err != nil {
			return err
		}
	}
	return nil
}

func deleteEmbeddingIndexRowsForRoot(ctx context.Context, tx *sql.Tx, root string) error {
	tables, err := embeddingIndexTables(ctx, tx)
	if err != nil {
		return err
	}
	for _, table := range tables {
		if _, err := tx.ExecContext(ctx,
			"DELETE FROM "+table+" WHERE bundle_root = ?", root); err != nil {
			return err
		}
	}
	return nil
}

// Embedding is one vector returned by an embedder.
type Embedding struct {
	Model  string
	Dim    int
	Vector []float32
}

// Embedder produces one embedding for text.
type Embedder func(ctx context.Context, text, mediaType string) (Embedding, error)

// SemanticRow is one vec0 KNN hit.
type SemanticRow struct {
	DocID       string
	ContentHash string
	Distance    float64
}

// EmbeddingSpace describes one registered vec0 space.
type EmbeddingSpace struct {
	Model       string
	Dim         int
	Metric      string
	ElementType string
	Table       string
	Active      bool
	Rows        int
}

func embeddingText(concept contractv1.OkfConcept) string {
	text := concept.Body
	if concept.ContentKind == "blob" && !concept.BodyText {
		text = ""
		if concept.ContentMetadata != nil {
			if value, ok := concept.ContentMetadata["text"].(string); ok {
				text = value
			}
		}
	}
	var builder strings.Builder
	if concept.Title != nil {
		builder.WriteString(*concept.Title)
		builder.WriteString("\n")
	}
	if concept.Description != nil {
		builder.WriteString(*concept.Description)
		builder.WriteString("\n")
	}
	builder.WriteString(text)
	value := builder.String()
	if len(value) > embeddingTextLimit {
		value = value[:embeddingTextLimit]
	}
	return value
}

func (s *Store) storeEmbedding(
	ctx context.Context,
	tx *sql.Tx,
	root string,
	concept contractv1.OkfConcept,
	embedder Embedder,
	now int64,
) (bool, error) {
	text := embeddingText(concept)
	if strings.TrimSpace(text) == "" {
		return false, nil
	}
	mediaType := concept.MediaType
	if mediaType == "" {
		mediaType = "text/markdown"
	}
	embedding, err := embedder(ctx, text, mediaType)
	if err != nil {
		return true, nil
	}
	return false, storeEmbeddingVector(ctx, tx, root, concept, embedding, now)
}

func storeEmbeddingVector(
	ctx context.Context,
	tx *sql.Tx,
	root string,
	concept contractv1.OkfConcept,
	embedding Embedding,
	now int64,
) error {
	if embedding.Dim <= 0 || len(embedding.Vector) != embedding.Dim || embedding.Model == "" {
		return fmt.Errorf("invalid embedding metadata")
	}
	normalized := normalizeVector(embedding.Vector)
	if normalized == nil {
		return fmt.Errorf("invalid embedding vector")
	}
	table, err := ensureEmbeddingSpace(ctx, tx, embedding.Model, embedding.Dim, now)
	if err != nil {
		return err
	}
	docKey := root + "/" + concept.ID
	if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE doc_key = ?", docKey); err != nil {
		return err
	}
	vector := encodeFloat32(normalized)
	hash := concept.ContentHash
	if hash == "" {
		hash = contentHash(root, concept)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT OR REPLACE INTO document_embeddings
			(bundle_root, doc_id, model, dim, vector, content_hash, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		root, concept.ID, embedding.Model, embedding.Dim, vector, hash, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO `+table+` (doc_key, bundle_root, doc_id, content_hash, embedding)
		VALUES (?, ?, ?, ?, vec_f32(?))`,
		docKey, root, concept.ID, hash, vector); err != nil {
		return err
	}
	return nil
}

type sourceEmbedding struct {
	model, hash string
	dim         int
	vector      []byte
	createdAt   int64
}

func loadSourceEmbeddings(ctx context.Context, tx *sql.Tx, root, docID string) ([]sourceEmbedding, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT model, dim, vector, content_hash, created_at FROM document_embeddings
		WHERE bundle_root = ? AND doc_id = ?`, root, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]sourceEmbedding, 0)
	for rows.Next() {
		var item sourceEmbedding
		if err := rows.Scan(&item.model, &item.dim, &item.vector, &item.hash, &item.createdAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func restoreSourceEmbeddings(ctx context.Context, tx *sql.Tx, root, docID string, items []sourceEmbedding) error {
	for _, item := range items {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR REPLACE INTO document_embeddings
				(bundle_root, doc_id, model, dim, vector, content_hash, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			root, docID, item.model, item.dim, item.vector, item.hash, item.createdAt); err != nil {
			return err
		}
	}
	return nil
}

// ReembedBundle re-embeds every concept for a requested model.
func (s *Store) ReembedBundle(
	ctx context.Context,
	root string,
	model string,
	embedder Embedder,
) (int, error) {
	return s.ReembedBundleWithOptions(ctx, root, model, embedder, LoadOptions{})
}

// ReembedBundleWithOptions re-embeds every concept using decoder options while
// loading the stored bundle, replacing that bundle's rows for the model.
func (s *Store) ReembedBundleWithOptions(
	ctx context.Context,
	root string,
	model string,
	embedder Embedder,
	options LoadOptions,
) (int, error) {
	root, err := normalizeRoot(root)
	if err != nil {
		return 0, err
	}
	bundle, err := s.LoadBundleWithOptions(ctx, root, options)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := deleteBundleModelEmbeddings(ctx, tx, root, model); err != nil {
		return 0, err
	}
	now := time.Now().Unix()
	count := 0
	for _, concept := range bundle.Concepts {
		text := embeddingText(concept)
		if strings.TrimSpace(text) == "" {
			continue
		}
		mediaType := concept.MediaType
		if mediaType == "" {
			mediaType = "text/markdown"
		}
		embedding, err := embedder(ctx, text, mediaType)
		if err != nil {
			return 0, err
		}
		if model != "" && embedding.Model != model {
			return 0, fmt.Errorf("embedder returned model %q, want %q", embedding.Model, model)
		}
		if err := storeEmbeddingVector(ctx, tx, root, concept, embedding, now); err != nil {
			return 0, err
		}
		count++
	}
	if err := bumpBundleGenerationTx(ctx, tx, root); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return count, nil
}

// deleteBundleModelEmbeddings removes one bundle's source rows and vec0 rows
// for a model before a full re-embed, so removed or empty concepts do not
// leave stale vectors behind.
func deleteBundleModelEmbeddings(ctx context.Context, tx *sql.Tx, root, model string) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT dim FROM document_embeddings
		WHERE bundle_root = ? AND model = ?`, root, model)
	if err != nil {
		return err
	}
	dims := make([]int, 0)
	for rows.Next() {
		var dim int
		if err := rows.Scan(&dim); err != nil {
			rows.Close()
			return err
		}
		dims = append(dims, dim)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, dim := range dims {
		var table string
		err := tx.QueryRowContext(ctx, `
			SELECT table_name FROM embedding_indexes
			WHERE model = ? AND dim = ? AND metric = 'cosine' AND element_type = 'float32'`,
			model, dim).Scan(&table)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE bundle_root = ?", root); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `
		DELETE FROM document_embeddings
		WHERE bundle_root = ? AND model = ?`, root, model)
	return err
}

func ensureEmbeddingSpace(ctx context.Context, tx *sql.Tx, model string, dim int, now int64) (string, error) {
	const metric = "cosine"
	const elementType = "float32"
	var table string
	err := tx.QueryRowContext(ctx, `
		SELECT table_name FROM embedding_indexes
		WHERE model = ? AND dim = ? AND metric = ? AND element_type = ?`,
		model, dim, metric, elementType).Scan(&table)
	if err == nil {
		return table, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	hash := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%s\x00%s", model, dim, metric, elementType)))
	table = fmt.Sprintf("vec_embeddings_%s_%d", hex.EncodeToString(hash[:6]), dim)
	statement := fmt.Sprintf(`CREATE VIRTUAL TABLE IF NOT EXISTS %s USING vec0(
		bundle_root TEXT PARTITION KEY,
		doc_key TEXT PRIMARY KEY,
		doc_id TEXT,
		content_hash TEXT,
		embedding float[%d] distance_metric=%s)`, table, dim, metric)
	if _, err := tx.ExecContext(ctx, statement); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO embedding_indexes
			(model, dim, metric, element_type, table_name, active, created_at)
		VALUES (?, ?, ?, ?, ?, 1, ?)`,
		model, dim, metric, elementType, table, now); err != nil {
		return "", err
	}
	return table, nil
}

func normalizeVector(vector []float32) []float32 {
	var sum float64
	for _, value := range vector {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return nil
		}
		sum += float64(value) * float64(value)
	}
	if sum == 0 {
		return nil
	}
	norm := math.Sqrt(sum)
	result := make([]float32, len(vector))
	for index, value := range vector {
		result[index] = float32(float64(value) / norm)
	}
	return result
}

func encodeFloat32(vector []float32) []byte {
	data := make([]byte, 4*len(vector))
	for index, value := range vector {
		binary.LittleEndian.PutUint32(data[index*4:], math.Float32bits(value))
	}
	return data
}
