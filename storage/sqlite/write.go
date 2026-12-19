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
	"strings"
	"time"

	contractv1 "github.com/prulloac/weave/contract/v1"
	"github.com/prulloac/weave/engine/compression"
	"github.com/prulloac/weave/engine/extensions"
	"github.com/prulloac/weave/engine/graph"
	"github.com/prulloac/weave/engine/privacy"
)

func (s *Store) Ingest(
	ctx context.Context,
	bundle *contractv1.Bundle,
	options IngestOptions,
) (contractv1.IngestReport, error) {
	return s.writeBundle(ctx, bundle, options)
}

// Rebuild re-ingests one bundle without touching other bundles.
func (s *Store) Rebuild(
	ctx context.Context,
	bundle *contractv1.Bundle,
	options IngestOptions,
) (contractv1.IngestReport, error) {
	return s.writeBundle(ctx, bundle, options)
}

// Sync updates one indexed bundle from the filesystem using content hashes.

func (s *Store) writeBundle(
	ctx context.Context,
	bundle *contractv1.Bundle,
	options IngestOptions,
) (contractv1.IngestReport, error) {
	if bundle == nil {
		return contractv1.IngestReport{}, fmt.Errorf("bundle is required")
	}
	mode := options.Mode
	if mode == "" {
		mode = "strict"
	}
	if mode != "strict" && mode != "permissive" {
		return contractv1.IngestReport{}, fmt.Errorf("mode must be strict or permissive")
	}
	root, err := normalizeRoot(bundle.Root)
	if err != nil {
		return contractv1.IngestReport{}, err
	}
	codec := options.Codec
	if codec == "" {
		codec = string(compression.CodecZstd)
	}

	version := ""
	if bundle.OkfVersion != nil {
		version = string(*bundle.OkfVersion)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return contractv1.IngestReport{}, err
	}
	defer tx.Rollback()

	inlineRows, err := inlineDocumentRows(ctx, tx, root)
	if err != nil {
		return contractv1.IngestReport{}, err
	}
	for _, concept := range bundle.Concepts {
		if conflict := inlineConflictFor(concept.ID, concept.Path, inlineRows); conflict != nil {
			return contractv1.IngestReport{}, conflict
		}
	}
	inlineIDs := make([]string, 0, len(inlineRows))
	for _, row := range inlineRows {
		inlineIDs = append(inlineIDs, row.id)
	}
	var existingValidationJSON string
	bundleExists := false
	err = tx.QueryRowContext(ctx,
		"SELECT validation_json FROM bundles WHERE bundle_root = ?", root).Scan(&existingValidationJSON)
	switch {
	case err == nil:
		bundleExists = true
	case errors.Is(err, sql.ErrNoRows):
	default:
		return contractv1.IngestReport{}, err
	}
	validation, err := mergeValidationWithInline(bundle.Validation, existingValidationJSON, inlineIDs)
	if err != nil {
		return contractv1.IngestReport{}, err
	}
	indexJSON, err := json.Marshal(bundle.Index)
	if err != nil {
		return contractv1.IngestReport{}, err
	}
	validationJSON, err := json.Marshal(validation)
	if err != nil {
		return contractv1.IngestReport{}, err
	}
	assetTypesJSON, err := json.Marshal(options.AssetTypes)
	if err != nil {
		return contractv1.IngestReport{}, err
	}
	if options.AssetTypes == nil {
		assetTypesJSON = []byte("[]")
	}

	if err := deleteEmbeddingIndexRowsForOrigin(ctx, tx, root, "file"); err != nil {
		return contractv1.IngestReport{}, err
	}
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM documents WHERE bundle_root = ? AND origin = 'file'", root); err != nil {
		return contractv1.IngestReport{}, err
	}
	if options.Enricher == nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM extension_data WHERE bundle_root = ?", root); err != nil {
			return contractv1.IngestReport{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM extension_artifacts WHERE bundle_root = ?", root); err != nil {
		return contractv1.IngestReport{}, err
	}
	tokenizerName, tokenizerVersion, tokenizerCacheKey, tokenizerID := tokenizerColumns(options.Tokenizer)
	if bundleExists {
		if _, err := tx.ExecContext(ctx, `
			UPDATE bundles SET mode = ?, okf_version = ?, index_json = ?, validation_json = ?,
				asset_types_json = ?, tokenizer_name = ?, tokenizer_version = ?,
				tokenizer_cache_key = ?, tokenizer_id = ?, updated_at = ?
			WHERE bundle_root = ?`,
			mode, nullableString(version), string(indexJSON), string(validationJSON),
			string(assetTypesJSON), tokenizerName, tokenizerVersion, tokenizerCacheKey, tokenizerID,
			time.Now().Unix(), root); err != nil {
			return contractv1.IngestReport{}, err
		}
	} else if _, err := tx.ExecContext(ctx, `
		INSERT INTO bundles (bundle_root, mode, okf_version, index_json, validation_json, asset_types_json,
			tokenizer_name, tokenizer_version, tokenizer_cache_key, tokenizer_id, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		root, mode, nullableString(version), string(indexJSON), string(validationJSON),
		string(assetTypesJSON), tokenizerName, tokenizerVersion, tokenizerCacheKey, tokenizerID,
		time.Now().Unix()); err != nil {
		return contractv1.IngestReport{}, err
	}

	now := time.Now().Unix()
	codecWarnings := textCodecWarnings(bundle, options.CodecSet)
	prepared, skipped, err := prepareConcepts(ctx, root, bundle.Concepts, mode == "permissive", codec, options.Enricher, options.Tokenizer, options.Provider)
	if err != nil {
		return contractv1.IngestReport{}, err
	}
	embeddingWarnings := 0
	extensionWarnings := 0
	for _, item := range prepared {
		if err := insertConcept(ctx, tx, root, item, now, options.Timeout); err != nil {
			return contractv1.IngestReport{}, err
		}
		if options.Embedder != nil && !encryptedPrepared(item) {
			concept := item.concept
			concept.Body = item.body
			warn, err := s.storeEmbedding(ctx, tx, root, concept, options.Embedder, now)
			if err != nil {
				return contractv1.IngestReport{}, err
			}
			if warn {
				embeddingWarnings++
			}
		}
		if item.enricherID != "" && len(item.enrichment) > 0 {
			if err := insertEnrichment(ctx, tx, root, item.concept.ID, item.enricherID, item.enrichment); err != nil {
				return contractv1.IngestReport{}, err
			}
		}
		if item.extensionDataReady {
			if err := s.applyExtensionDataTx(ctx, tx, root, item.enricherID, item.concept.ID, item.extensionData); err != nil {
				if errors.Is(err, extensions.ErrDataQuota) || errors.Is(err, extensions.ErrDataInvalid) || errors.Is(err, extensions.ErrDataTooLarge) {
					extensionWarnings++
				} else {
					return contractv1.IngestReport{}, err
				}
			}
		}
	}

	inlineConcepts, err := loadConceptsByOrigin(ctx, tx, root, "inline", options.Timeout)
	if err != nil {
		return contractv1.IngestReport{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM extension_data
		WHERE bundle_root = ? AND doc_id NOT IN (
			SELECT id FROM documents WHERE bundle_root = ?
		)`, root, root); err != nil {
		return contractv1.IngestReport{}, err
	}
	combinedConcepts := make([]contractv1.OkfConcept, 0, len(bundle.Concepts)+len(inlineConcepts))
	combinedConcepts = append(combinedConcepts, bundle.Concepts...)
	combinedConcepts = append(combinedConcepts, inlineConcepts...)
	resolveConceptLinks(combinedConcepts)
	combinedBundle := &contractv1.Bundle{Root: root, Concepts: combinedConcepts}
	if _, err := tx.ExecContext(ctx, "DELETE FROM edges WHERE bundle_root = ?", root); err != nil {
		return contractv1.IngestReport{}, err
	}
	edges, err := collectEdges(combinedBundle)
	if err != nil {
		return contractv1.IngestReport{}, err
	}
	for _, edge := range edges {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO edges (bundle_root, source_id, target_id, edge_type, dangling)
			VALUES (?, ?, ?, ?, ?)`,
			root, edge.from, edge.to, edge.kind, boolInt(edge.dangling)); err != nil {
			return contractv1.IngestReport{}, err
		}
	}
	if err := populateFTSWithTokenizer(ctx, tx, root, options.Tokenizer); err != nil {
		return contractv1.IngestReport{}, err
	}
	if err := populateSearchTokens(ctx, tx, root, combinedBundle); err != nil {
		return contractv1.IngestReport{}, err
	}
	if err := replaceArtifactsTx(ctx, tx, root, options.Artifacts); err != nil {
		return contractv1.IngestReport{}, err
	}
	if err := replaceRelationDefaultsTx(ctx, tx, root, options.RelationDefaults); err != nil {
		return contractv1.IngestReport{}, err
	}

	if err := tx.Commit(); err != nil {
		return contractv1.IngestReport{}, err
	}
	_, _ = s.GCExtensionData(ctx, root)

	return contractv1.IngestReport{
		DB:        s.path,
		Bundle:    root,
		Mode:      mode,
		Documents: len(prepared) + len(inlineRows),
		Edges:     len(edges),
		Synthetic: syntheticCount(bundle, mode),
		Warnings:  warningCount(bundle) + skipped + codecWarnings + embeddingWarnings + extensionWarnings,
		Errors:    errorCount(bundle, mode),
	}, nil
}

func encryptedPrepared(item preparedConcept) bool {
	return item.directive != nil && item.directive.Policy == contractv1.PrivacyEncrypt
}

func textCodecWarnings(bundle *contractv1.Bundle, codecSet bool) int {
	if !codecSet || bundle == nil {
		return 0
	}
	count := 0
	for _, concept := range bundle.Concepts {
		if concept.ContentKind != "blob" {
			count++
		}
	}
	return count
}

func insertConcept(ctx context.Context, tx *sql.Tx, root string, item preparedConcept, now int64, timeout time.Duration) error {
	concept := item.concept
	frontmatter, err := json.Marshal(concept.Frontmatter)
	if err != nil {
		return err
	}
	keywords, err := json.Marshal(concept.Keywords)
	if err != nil {
		return err
	}
	searchKeywords, err := json.Marshal(item.searchKeywords)
	if err != nil {
		return err
	}
	tags, err := json.Marshal(concept.Tags)
	if err != nil {
		return err
	}
	links, err := json.Marshal(concept.Links)
	if err != nil {
		return err
	}
	spans, err := json.Marshal(item.spans)
	if err != nil {
		return err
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

	policy := "none"
	provider := ""
	keyID := ""
	if item.directive != nil {
		policy = string(item.directive.Policy)
		provider = item.directive.Provider
		keyID = item.directive.KeyID
		if policy == "mixed" && keyID == "" && len(item.spans) > 0 {
			keyID = item.spans[0].KeyID
		}
	}
	kind := concept.ContentKind
	if kind == "" {
		kind = "document"
	}
	mediaType := concept.MediaType
	if mediaType == "" {
		mediaType = "text/markdown"
	}
	metadata := concept.ContentMetadata
	if len(metadata) == 0 {
		metadata = map[string]any{"v": 1}
	}
	metadataJSON, err := json.Marshal(metadata)
	if err != nil {
		return err
	}

	var bodyRaw any
	var bodyCompressed any
	var bodyCodec any
	var size, storedSize int
	if kind == "blob" {
		data := concept.BodyBytes
		if data == nil {
			data = []byte(concept.Body)
		}
		if concept.BodyText {
			bodyRaw = concept.Body
			size = len(data)
			storedSize = len(data)
		} else {
			encoded, storedCodec, err := encodeStoredBody(ctx, root, item.codec, data, timeout)
			if err != nil {
				return err
			}
			bodyCompressed = encoded
			bodyCodec = storedCodec
			size = len(data)
			storedSize = len(encoded)
		}
	} else {
		bodyRaw = item.body
		size = len(item.body)
		storedSize = len(item.body)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO documents (
			bundle_root, id, file_path, origin, content_hash, title, description, doc_type,
			keywords_json, search_keywords_json, frontmatter_json, tags_json, status, links_json,
			content_kind, media_type, content_metadata, body_raw, body_compressed,
			body_codec, size, stored_size, privacy_policy, privacy_provider,
			privacy_key_id, privacy_provider_name, privacy_key_version, redacted,
			privacy_spans_json, updated_at
		) VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
		          ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		root, concept.ID, concept.Path, contentHash(root, concept), title, description, concept.Type,
		string(keywords), string(searchKeywords), string(frontmatter), string(tags), status, string(links),
		kind, mediaType, string(metadataJSON), bodyRaw, bodyCompressed, bodyCodec,
		size, storedSize, policy, provider, keyID, item.providerName, item.keyVersion,
		boolInt(item.redacted), string(spans), now)
	return err
}

func insertSyncedConcept(
	ctx context.Context,
	tx *sql.Tx,
	root string,
	concept contractv1.OkfConcept,
	codec string,
	enricher Enricher,
	tokenizer *Tokenizer,
	provider privacy.Provider,
	now int64,
	timeout time.Duration,
) (int, bool, preparedConcept, error) {
	result, err := privacy.ApplyWith(ctx, root, concept, provider)
	if err != nil {
		return 0, false, preparedConcept{}, err
	}
	item := preparedConcept{
		concept:      concept,
		body:         result.Body,
		codec:        codec,
		directive:    result.Directive,
		redacted:     result.Redacted,
		spans:        result.Spans,
		providerName: result.ProviderName,
		keyVersion:   result.KeyVersion,
	}
	warnings := 0
	if enricher != nil {
		apply, err := enricher(ctx, concept)
		if err != nil {
			warnings++
		} else {
			item.concept.Keywords = apply.Keywords
			applyEnrichmentMetadata(&item.concept, apply)
			item.enricherID = apply.Enricher
			item.enrichment = apply.Data
			item.extensionData = apply.ExtensionData
			item.extensionDataReady = apply.ExtensionReady
			warnings += apply.Warnings
		}
	}
	if tokenizer != nil {
		terms, _, err := tokenizer.Terms(ctx, strings.Join(item.concept.Keywords, " "), "index")
		if err != nil {
			return warnings, false, preparedConcept{}, err
		}
		item.searchKeywords = terms
	} else {
		item.searchKeywords = item.concept.Keywords
	}
	if err := insertConcept(ctx, tx, root, item, now, timeout); err != nil {
		return warnings, false, preparedConcept{}, err
	}
	if item.enricherID != "" && len(item.enrichment) > 0 {
		if err := insertEnrichment(ctx, tx, root, item.concept.ID, item.enricherID, item.enrichment); err != nil {
			return warnings, false, preparedConcept{}, err
		}
		return warnings, true, item, nil
	}
	return warnings, false, item, nil
}

func insertEnrichment(ctx context.Context, tx *sql.Tx, root, docID, enricherID string, data []byte) error {
	_, err := tx.ExecContext(ctx, `
		INSERT OR REPLACE INTO enrichments (bundle_root, doc_id, enricher_id, data_json)
		VALUES (?, ?, ?, ?)`, root, docID, enricherID, string(data))
	return err
}

type preparedConcept struct {
	concept            contractv1.OkfConcept
	searchKeywords     []string
	body               string
	codec              string
	directive          *contractv1.PrivacyDirective
	redacted           bool
	spans              []privacy.Span
	providerName       string
	keyVersion         int
	enricherID         string
	enrichment         []byte
	extensionData      []extensions.DataFile
	extensionDataReady bool
}

func prepareConcepts(
	ctx context.Context,
	root string,
	concepts []contractv1.OkfConcept,
	permissive bool,
	codec string,
	enricher Enricher,
	tokenizer *Tokenizer,
	provider privacy.Provider,
) ([]preparedConcept, int, error) {
	prepared := make([]preparedConcept, 0, len(concepts))
	warnings := 0
	for _, concept := range concepts {
		result, err := privacy.ApplyWith(ctx, root, concept, provider)
		if err != nil {
			if errors.Is(err, privacy.ErrKeyUnavailable) && permissive {
				warnings++
				continue
			}
			return nil, 0, err
		}
		item := preparedConcept{
			concept:      concept,
			body:         result.Body,
			codec:        codec,
			directive:    result.Directive,
			redacted:     result.Redacted,
			spans:        result.Spans,
			providerName: result.ProviderName,
			keyVersion:   result.KeyVersion,
		}
		if enricher != nil {
			apply, err := enricher(ctx, concept)
			if err != nil {
				warnings++
			} else {
				item.concept.Keywords = apply.Keywords
				applyEnrichmentMetadata(&item.concept, apply)
				item.enricherID = apply.Enricher
				item.enrichment = apply.Data
				item.extensionData = apply.ExtensionData
				item.extensionDataReady = apply.ExtensionReady
				warnings += apply.Warnings
			}
		}
		if tokenizer != nil {
			terms, _, err := tokenizer.Terms(ctx, strings.Join(item.concept.Keywords, " "), "index")
			if err != nil {
				return nil, warnings, err
			}
			item.searchKeywords = terms
		} else {
			item.searchKeywords = item.concept.Keywords
		}
		prepared = append(prepared, item)
	}
	return prepared, warnings, nil
}

func applyEnrichmentMetadata(concept *contractv1.OkfConcept, apply EnrichmentApply) {
	if apply.Title != "" && (concept.Title == nil || strings.TrimSpace(*concept.Title) == "") {
		value := apply.Title
		concept.Title = &value
	}
	if apply.Description != "" &&
		(concept.Description == nil || strings.TrimSpace(*concept.Description) == "") {
		value := apply.Description
		concept.Description = &value
	}
	if concept.ContentMetadata == nil {
		concept.ContentMetadata = map[string]any{"v": 1}
	}
	if _, ok := concept.ContentMetadata["v"]; !ok {
		concept.ContentMetadata["v"] = 1
	}
	for key, value := range apply.ContentMetadata {
		if key == "v" {
			continue
		}
		if key == "text" {
			if existing, _ := concept.ContentMetadata["text"].(string); existing != "" {
				continue
			}
		}
		concept.ContentMetadata[key] = value
	}
	if apply.Text != "" {
		if existing, _ := concept.ContentMetadata["text"].(string); existing == "" {
			concept.ContentMetadata["text"] = apply.Text
			if apply.TextSource != "" {
				concept.ContentMetadata["text_source"] = apply.TextSource
			}
		}
	}
}

type storedEdge struct {
	from     string
	to       string
	kind     string
	dangling bool
}

func collectEdges(bundle *contractv1.Bundle) ([]storedEdge, error) {
	view := graph.Build(bundle)
	edges := make([]storedEdge, 0, len(view.Outgoing))
	seen := make(map[string]bool)
	add := func(edge storedEdge) {
		key := edge.from + "\x00" + edge.to + "\x00" + edge.kind
		if seen[key] {
			return
		}
		seen[key] = true
		edges = append(edges, edge)
	}
	for _, concept := range bundle.Concepts {
		for _, link := range concept.Links {
			target := link.Target
			if link.Resolved != nil {
				target = strings.TrimSuffix(*link.Resolved, ".md")
			}
			add(storedEdge{
				from:     concept.ID,
				to:       target,
				kind:     "link",
				dangling: !link.ResolvesInBundle,
			})
		}
		for _, entry := range graph.RelatedEntries(concept.Frontmatter["related"]) {
			if entry == "" {
				continue
			}
			target, found := view.ResolveRelated(entry, concept.ID)
			if !found {
				target = entry
			}
			add(storedEdge{
				from:     concept.ID,
				to:       target,
				kind:     "related",
				dangling: !found,
			})
		}
		for _, relation := range concept.Relations {
			if relation.To == "" || relation.Kind == "" {
				continue
			}
			_, found := view.Nodes[relation.To]
			add(storedEdge{
				from:     concept.ID,
				to:       relation.To,
				kind:     string(relation.Kind),
				dangling: !found,
			})
		}
	}
	return edges, nil
}

func contentHash(root string, concept contractv1.OkfConcept) string {
	path := filepath.Join(root, filepath.FromSlash(concept.Path))
	if data, err := os.ReadFile(path); err == nil {
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}
	sum := sha256.Sum256([]byte(concept.ID + "\x00" + concept.Body))
	return hex.EncodeToString(sum[:])
}
