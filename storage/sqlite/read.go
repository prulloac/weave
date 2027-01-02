package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/codecs"
)

func (s *Store) documentHashes(ctx context.Context, root string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT file_path, content_hash FROM documents WHERE bundle_root = ? AND origin = 'file'", root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hashes := make(map[string]string)
	for rows.Next() {
		var path, hash string
		if err := rows.Scan(&path, &hash); err != nil {
			return nil, err
		}
		hashes[path] = hash
	}
	return hashes, rows.Err()
}

func (s *Store) documentCodecs(ctx context.Context, root string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT file_path, body_codec FROM documents WHERE bundle_root = ? AND origin = 'file'", root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	codecs := make(map[string]string)
	for rows.Next() {
		var path string
		var codec sql.NullString
		if err := rows.Scan(&path, &codec); err != nil {
			return nil, err
		}
		codecs[path] = codec.String
	}
	return codecs, rows.Err()
}

// AssetTypes returns the stored blob filter for a bundle.
func (s *Store) AssetTypes(ctx context.Context, bundleRoot string) ([]string, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return nil, err
	}
	var encoded string
	err = s.db.QueryRowContext(ctx,
		"SELECT asset_types_json FROM bundles WHERE bundle_root = ?", root).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var types []string
	if encoded != "" {
		if err := json.Unmarshal([]byte(encoded), &types); err != nil {
			return nil, err
		}
	}
	return types, nil
}

func (s *Store) HasBundle(ctx context.Context, bundleRoot string) (bool, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return false, err
	}
	var found int
	err = s.db.QueryRowContext(ctx,
		"SELECT 1 FROM bundles WHERE bundle_root = ?", root).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// LoadBundle reconstructs a bundle from the database using the default codec timeout.
func (s *Store) LoadBundle(ctx context.Context, bundleRoot string) (*contractv1.Bundle, error) {
	return s.LoadBundleWithOptions(ctx, bundleRoot, LoadOptions{})
}

// LoadBundleSnapshot reconstructs a bundle and its committed state from one
// SQLite read transaction so the cached read model never mixes generations.
func (s *Store) LoadBundleSnapshot(ctx context.Context, bundleRoot string, options LoadOptions) (*contractv1.Bundle, BundleState, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return nil, BundleState{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, BundleState{}, err
	}
	defer tx.Rollback()
	state, err := bundleStateFrom(ctx, tx, root)
	if err != nil {
		return nil, BundleState{}, err
	}
	if state.DerivedIndexVersion != DerivedIndexVersion {
		return nil, state, derivedIndexIncompleteError(root)
	}
	bundle, err := loadBundleFrom(ctx, tx, root, options.Timeout)
	if err != nil {
		return nil, state, err
	}
	if err := tx.Commit(); err != nil {
		return nil, state, err
	}
	return bundle, state, nil
}

// LoadBundleWithOptions reconstructs a bundle with explicit decoder options.
func (s *Store) LoadBundleWithOptions(ctx context.Context, bundleRoot string, options LoadOptions) (*contractv1.Bundle, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return nil, err
	}
	return loadBundleFrom(ctx, s.db, root, options.Timeout)
}

func loadBundleFrom(ctx context.Context, q queryer, root string, timeout time.Duration) (*contractv1.Bundle, error) {
	var version sql.NullString
	var mode string
	var indexJSON, validationJSON string
	var derivedVersion int
	err := q.QueryRowContext(ctx,
		"SELECT okf_version, mode, index_json, validation_json, derived_index_version FROM bundles WHERE bundle_root = ?",
		root).Scan(&version, &mode, &indexJSON, &validationJSON, &derivedVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBundleNotIndexed
	}
	if err != nil {
		return nil, err
	}
	if derivedVersion != DerivedIndexVersion {
		return nil, derivedIndexIncompleteError(root)
	}

	rows, err := q.QueryContext(ctx, `
		SELECT id, file_path, title, description, doc_type, keywords_json,
		       frontmatter_json, tags_json, status, links_json, content_kind,
		       media_type, content_metadata, body_raw, body_compressed, body_codec,
		       size, stored_size, content_hash, privacy_policy, privacy_provider,
		       privacy_key_id, privacy_provider_name, privacy_key_version, origin
		FROM documents WHERE bundle_root = ? ORDER BY id`, root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	concepts := make([]contractv1.OkfConcept, 0)
	for rows.Next() {
		concept, err := scanConcept(ctx, rows, root, timeout)
		if err != nil {
			return nil, err
		}
		concepts = append(concepts, concept)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := mergeEnrichmentKeywords(ctx, q, root, concepts); err != nil {
		return nil, err
	}
	resolveConceptLinks(concepts)

	conceptIndexByID := make(map[string]int, len(concepts))
	for conceptIndex := range concepts {
		conceptIndexByID[concepts[conceptIndex].ID] = conceptIndex
	}
	relationRows, err := q.QueryContext(ctx, `
		SELECT source_id, target_id, edge_type
		FROM edges
		WHERE bundle_root = ?
		ORDER BY source_id, target_id, edge_type`, root)
	if err != nil {
		return nil, err
	}
	for relationRows.Next() {
		var sourceID, targetID, edgeType string
		if err := relationRows.Scan(&sourceID, &targetID, &edgeType); err != nil {
			relationRows.Close()
			return nil, err
		}
		if edgeType == string(contractv1.RelationLink) || edgeType == string(contractv1.RelationRelated) {
			continue
		}
		conceptIndex, ok := conceptIndexByID[sourceID]
		if !ok {
			continue
		}
		concepts[conceptIndex].Relations = append(concepts[conceptIndex].Relations, contractv1.ConceptRelation{
			To:   targetID,
			Kind: contractv1.RelationKind(edgeType),
		})
	}
	if err := relationRows.Err(); err != nil {
		relationRows.Close()
		return nil, err
	}
	relationRows.Close()

	var index []contractv1.IndexEntry
	if err := json.Unmarshal([]byte(indexJSON), &index); err != nil {
		return nil, err
	}
	var validation contractv1.Validation
	if err := json.Unmarshal([]byte(validationJSON), &validation); err != nil {
		return nil, err
	}
	validation.Permissive = mode == "permissive"

	bundle := &contractv1.Bundle{
		Root:       root,
		Concepts:   concepts,
		Index:      index,
		Validation: validation,
	}
	if version.Valid && version.String != "" {
		value := contractv1.OkfVersion(version.String)
		bundle.OkfVersion = &value
	}
	return bundle, nil
}

func loadConceptsByOrigin(
	ctx context.Context,
	q queryer,
	root string,
	origin string,
	timeout time.Duration,
) ([]contractv1.OkfConcept, error) {
	query := `
		SELECT id, file_path, title, description, doc_type, keywords_json,
		       frontmatter_json, tags_json, status, links_json, content_kind,
		       media_type, content_metadata, body_raw, body_compressed, body_codec,
		       size, stored_size, content_hash, privacy_policy, privacy_provider,
		       privacy_key_id, privacy_provider_name, privacy_key_version, origin
		FROM documents WHERE bundle_root = ?`
	args := []any{root}
	if origin != "" {
		query += " AND origin = ?"
		args = append(args, origin)
	}
	query += " ORDER BY id"
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	concepts := make([]contractv1.OkfConcept, 0)
	for rows.Next() {
		concept, err := scanConcept(ctx, rows, root, timeout)
		if err != nil {
			return nil, err
		}
		concepts = append(concepts, concept)
	}
	return concepts, rows.Err()
}

func resolveConceptLinks(concepts []contractv1.OkfConcept) {
	ids := make(map[string]bool, len(concepts))
	for _, concept := range concepts {
		ids[concept.ID] = true
	}
	for conceptIndex := range concepts {
		for linkIndex := range concepts[conceptIndex].Links {
			link := &concepts[conceptIndex].Links[linkIndex]
			if link.Resolved == nil {
				link.ResolvesInBundle = false
				continue
			}
			target := strings.TrimSuffix(*link.Resolved, ".md")
			link.ResolvesInBundle = ids[target]
		}
	}
}

func scanConcept(ctx context.Context, rows *sql.Rows, root string, timeout time.Duration) (contractv1.OkfConcept, error) {
	var (
		concept                                            contractv1.OkfConcept
		title                                              string
		description, docType, status                       sql.NullString
		policy, provider, keyID                            sql.NullString
		providerName                                       sql.NullString
		keyVersion                                         sql.NullInt64
		bodyRaw, codec                                     sql.NullString
		kind, mediaType, metadata, contentHash             string
		size, storedSize                                   int64
		keywordsJSON, frontmatterJSON, tagsJSON, linksJSON string
		bodyCompressed                                     []byte
		origin                                             string
	)
	if err := rows.Scan(
		&concept.ID, &concept.Path, &title, &description, &docType,
		&keywordsJSON, &frontmatterJSON, &tagsJSON, &status, &linksJSON, &kind,
		&mediaType, &metadata, &bodyRaw, &bodyCompressed, &codec, &size, &storedSize,
		&contentHash, &policy, &provider, &keyID, &providerName, &keyVersion, &origin,
	); err != nil {
		return contractv1.OkfConcept{}, err
	}
	if origin == "inline" {
		concept.Origin = "inline"
	}
	form := ""
	switch {
	case bodyRaw.Valid:
		concept.Body = bodyRaw.String
		concept.BodyBytes = []byte(bodyRaw.String)
		concept.BodyText = true
		form = "raw"
	case codec.Valid:
		decoded, err := decodeStoredBody(ctx, root, codec.String, bodyCompressed, timeout)
		if err != nil {
			return contractv1.OkfConcept{}, err
		}
		concept.BodyBytes = decoded
		if kind != "blob" {
			concept.Body = string(decoded)
			concept.BodyText = true
		}
		form = "compressed"
	default:
		return contractv1.OkfConcept{}, &codecs.Error{Code: "BODY_DECODE_FAILED", Message: "stored document body is missing"}
	}
	concept.ContentKind = kind
	concept.MediaType = mediaType
	if kind == "blob" && metadata != "" {
		if err := json.Unmarshal([]byte(metadata), &concept.ContentMetadata); err != nil {
			return contractv1.OkfConcept{}, err
		}
	}
	concept.BodyForm = form
	concept.BodyCodec = codec.String
	concept.Size = size
	concept.StoredSize = storedSize
	concept.ContentHash = contentHash
	concept.Title = optionalString(title)
	concept.Description = optionalString(description.String)
	concept.Type = docType.String
	if policy.Valid && policy.String != "" && policy.String != "none" {
		concept.Privacy = &contractv1.PrivacyDirective{
			Policy:       contractv1.PrivacyPolicy(policy.String),
			Provider:     provider.String,
			KeyID:        keyID.String,
			ProviderName: providerName.String,
			KeyVersion:   int(keyVersion.Int64),
		}
	}
	if err := json.Unmarshal([]byte(keywordsJSON), &concept.Keywords); err != nil {
		return contractv1.OkfConcept{}, err
	}
	if err := json.Unmarshal([]byte(frontmatterJSON), &concept.Frontmatter); err != nil {
		return contractv1.OkfConcept{}, err
	}
	if err := json.Unmarshal([]byte(tagsJSON), &concept.Tags); err != nil {
		return contractv1.OkfConcept{}, err
	}
	if err := json.Unmarshal([]byte(linksJSON), &concept.Links); err != nil {
		return contractv1.OkfConcept{}, err
	}
	if status.Valid && status.String != "" {
		value := contractv1.ConceptStatus(status.String)
		concept.Status = &value
	}
	return concept, nil
}
