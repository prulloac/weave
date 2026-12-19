package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	contractv1 "github.com/prulloac/weave/contract/v1"
	"github.com/prulloac/weave/engine/assets"
	"github.com/prulloac/weave/engine/compression"
	"github.com/prulloac/weave/engine/extensions"
	"github.com/prulloac/weave/engine/okf"
	"github.com/prulloac/weave/engine/privacy"
)

func (s *Store) Sync(
	ctx context.Context,
	root string,
	options SyncOptions,
) (contractv1.SyncReport, error) {
	root, err := normalizeRoot(root)
	if err != nil {
		return contractv1.SyncReport{}, err
	}
	storedMode, err := s.bundleMode(ctx, root)
	if err != nil {
		return contractv1.SyncReport{}, err
	}
	mode := options.Mode
	if mode == "" {
		mode = storedMode
	}
	if mode != "strict" && mode != "permissive" {
		return contractv1.SyncReport{}, fmt.Errorf("mode must be strict or permissive")
	}
	permissive := mode == "permissive"

	existing, err := s.documentHashes(ctx, root)
	if err != nil {
		return contractv1.SyncReport{}, err
	}
	inlineCount, err := s.InlineDocumentCount(ctx, root)
	if err != nil {
		return contractv1.SyncReport{}, err
	}
	rootMissing := false
	scanned, err := scanBundleHashes(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && inlineCount > 0 {
			rootMissing = true
			scanned = map[string]string{}
		} else {
			return contractv1.SyncReport{}, err
		}
	}
	assetTypes := options.AssetTypes
	if assetTypes == nil && !options.NoAssets {
		assetTypes, err = s.AssetTypes(ctx, root)
		if err != nil {
			return contractv1.SyncReport{}, err
		}
	}
	if options.NoAssets {
		assetTypes = nil
	}
	scannedAssets := assets.Result{}
	if len(assetTypes) > 0 && !rootMissing {
		scannedAssets, err = assets.Scan(ctx, root, assets.Filter{Types: assetTypes})
		if err != nil {
			return contractv1.SyncReport{}, err
		}
		for _, concept := range scannedAssets.Concepts {
			scanned[concept.Path] = contentHash(root, concept)
		}
	}
	addedPaths, updatedPaths, removedPaths := changedPaths(existing, scanned)
	if len(addedPaths) == 0 && len(updatedPaths) == 0 && len(removedPaths) == 0 && len(options.ProjectConcepts) == 0 && !options.ArtifactsSet && !options.RelationDefaultsSet {
		return contractv1.SyncReport{
			DB:        s.path,
			Bundle:    root,
			Mode:      mode,
			Documents: len(existing) + inlineCount,
			Synthetic: s.storedSyntheticCount(ctx, root, mode),
			Skipped:   len(existing),
		}, nil
	}

	var bundle *contractv1.Bundle
	if rootMissing {
		bundle = &contractv1.Bundle{
			Root: root,
			Validation: contractv1.Validation{
				Valid:    true,
				Concepts: []contractv1.ConceptValidation{},
				Warnings: []string{"empty bundle: no markdown files found"},
			},
		}
	} else {
		bundle, err = okf.ParseBundle(ctx, root, okf.Options{Permissive: permissive})
		if err != nil {
			return contractv1.SyncReport{}, err
		}
	}
	if options.ValidateBundle != nil {
		if err := options.ValidateBundle(bundle, permissive); err != nil {
			return contractv1.SyncReport{}, err
		}
	}
	bundle.Concepts = append(bundle.Concepts, scannedAssets.Concepts...)
	bundle.Concepts = append(bundle.Concepts, options.ProjectConcepts...)
	bundle.Validation.Warnings = append(bundle.Validation.Warnings, scannedAssets.Warnings...)

	current := make(map[string]contractv1.OkfConcept, len(bundle.Concepts))
	for _, concept := range bundle.Concepts {
		current[concept.Path] = concept
	}

	codecs, err := s.documentCodecs(ctx, root)
	if err != nil {
		return contractv1.SyncReport{}, err
	}

	added, updated, removed, skipped := 0, 0, 0, 0
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return contractv1.SyncReport{}, err
	}
	defer tx.Rollback()

	inlineRows, err := inlineDocumentRows(ctx, tx, root)
	if err != nil {
		return contractv1.SyncReport{}, err
	}
	for _, concept := range bundle.Concepts {
		if conflict := inlineConflictFor(concept.ID, concept.Path, inlineRows); conflict != nil {
			return contractv1.SyncReport{}, conflict
		}
	}
	inlineIDs := make([]string, 0, len(inlineRows))
	for _, row := range inlineRows {
		inlineIDs = append(inlineIDs, row.id)
	}
	var existingValidationJSON string
	err = tx.QueryRowContext(ctx,
		"SELECT validation_json FROM bundles WHERE bundle_root = ?", root).Scan(&existingValidationJSON)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return contractv1.SyncReport{}, err
	}
	validation, err := mergeValidationWithInline(bundle.Validation, existingValidationJSON, inlineIDs)
	if err != nil {
		return contractv1.SyncReport{}, err
	}

	indexJSON, err := json.Marshal(bundle.Index)
	if err != nil {
		return contractv1.SyncReport{}, err
	}
	validationJSON, err := json.Marshal(validation)
	if err != nil {
		return contractv1.SyncReport{}, err
	}
	version := ""
	if bundle.OkfVersion != nil {
		version = string(*bundle.OkfVersion)
	}
	assetTypesJSON, err := json.Marshal(assetTypes)
	if err != nil {
		return contractv1.SyncReport{}, err
	}
	if assetTypes == nil {
		assetTypesJSON = []byte("[]")
	}
	if options.Tokenizer != nil {
		name, tokenizerVersion, cacheKey, id := tokenizerColumns(options.Tokenizer)
		if _, err := tx.ExecContext(ctx,
			"UPDATE bundles SET mode = ?, okf_version = ?, index_json = ?, validation_json = ?, asset_types_json = ?, tokenizer_name = ?, tokenizer_version = ?, tokenizer_cache_key = ?, tokenizer_id = ?, updated_at = ? WHERE bundle_root = ?",
			mode, nullableString(version), string(indexJSON), string(validationJSON), string(assetTypesJSON),
			name, tokenizerVersion, cacheKey, id, time.Now().Unix(), root); err != nil {
			return contractv1.SyncReport{}, err
		}
	} else if _, err := tx.ExecContext(ctx,
		"UPDATE bundles SET mode = ?, okf_version = ?, index_json = ?, validation_json = ?, asset_types_json = ?, updated_at = ? WHERE bundle_root = ?",
		mode, nullableString(version), string(indexJSON), string(validationJSON),
		string(assetTypesJSON), time.Now().Unix(), root); err != nil {
		return contractv1.SyncReport{}, err
	}

	now := time.Now().Unix()
	privacySkipped := 0
	embeddingWarnings := 0
	extensionWarnings := 0
	changedIDs := make([]string, 0, len(addedPaths)+len(updatedPaths))
	changedConcepts := make([]contractv1.OkfConcept, 0, len(addedPaths)+len(updatedPaths))
	for _, path := range append(append([]string{}, updatedPaths...), removedPaths...) {
		if err := deleteFTSByPath(ctx, tx, root, path); err != nil {
			return contractv1.SyncReport{}, err
		}
	}
	for path, concept := range current {
		hash := scanned[path]
		if hash == "" {
			hash = contentHash(root, concept)
		}
		oldHash, exists := existing[path]
		codec := options.Codec
		if codec == "" {
			if stored, ok := codecs[path]; ok && stored != "" {
				codec = stored
			} else {
				codec = string(compression.CodecZstd)
			}
		}
		switch {
		case !exists:
			warnings, _, item, err := insertSyncedConcept(ctx, tx, root, concept, codec, options.Enricher, options.Tokenizer, options.Provider, now, options.Timeout)
			privacySkipped += warnings
			if err != nil {
				if errors.Is(err, privacy.ErrKeyUnavailable) && mode == "permissive" {
					privacySkipped++
					continue
				}
				return contractv1.SyncReport{}, err
			}
			if options.Embedder != nil && !encryptedPrepared(item) {
				embeddingConcept := item.concept
				embeddingConcept.Body = item.body
				warn, err := s.storeEmbedding(ctx, tx, root, embeddingConcept, options.Embedder, now)
				if err != nil {
					return contractv1.SyncReport{}, err
				}
				if warn {
					embeddingWarnings++
				}
			}
			if item.extensionDataReady {
				if err := s.applyExtensionDataTx(ctx, tx, root, item.enricherID, concept.ID, item.extensionData); err != nil {
					if errors.Is(err, extensions.ErrDataQuota) || errors.Is(err, extensions.ErrDataInvalid) || errors.Is(err, extensions.ErrDataTooLarge) {
						extensionWarnings++
					} else {
						return contractv1.SyncReport{}, err
					}
				}
			}
			added++
			changedIDs = append(changedIDs, concept.ID)
			changedConcepts = append(changedConcepts, concept)
		case oldHash != hash:
			previous, err := loadEnrichments(ctx, tx, root, concept.ID)
			if err != nil {
				return contractv1.SyncReport{}, err
			}
			previousEmbeddings, err := loadSourceEmbeddings(ctx, tx, root, concept.ID)
			if err != nil {
				return contractv1.SyncReport{}, err
			}
			if _, err := tx.ExecContext(ctx,
				"DELETE FROM documents WHERE bundle_root = ? AND file_path = ? AND origin = 'file'", root, path); err != nil {
				return contractv1.SyncReport{}, err
			}
			warnings, enriched, item, err := insertSyncedConcept(ctx, tx, root, concept, codec, options.Enricher, options.Tokenizer, options.Provider, now, options.Timeout)
			privacySkipped += warnings
			if err != nil {
				if errors.Is(err, privacy.ErrKeyUnavailable) && mode == "permissive" {
					privacySkipped++
					continue
				}
				return contractv1.SyncReport{}, err
			}
			if err := restoreSourceEmbeddings(ctx, tx, root, concept.ID, previousEmbeddings); err != nil {
				return contractv1.SyncReport{}, err
			}
			if !enriched {
				for _, row := range previous {
					if err := insertEnrichment(ctx, tx, root, concept.ID, row.EnricherID, []byte(row.Data)); err != nil {
						return contractv1.SyncReport{}, err
					}
				}
			}
			if options.Embedder != nil && !encryptedPrepared(item) {
				embeddingConcept := item.concept
				embeddingConcept.Body = item.body
				warn, err := s.storeEmbedding(ctx, tx, root, embeddingConcept, options.Embedder, now)
				if err != nil {
					return contractv1.SyncReport{}, err
				}
				if warn {
					embeddingWarnings++
				}
			}
			if item.extensionDataReady {
				if err := s.applyExtensionDataTx(ctx, tx, root, item.enricherID, concept.ID, item.extensionData); err != nil {
					if errors.Is(err, extensions.ErrDataQuota) || errors.Is(err, extensions.ErrDataInvalid) || errors.Is(err, extensions.ErrDataTooLarge) {
						extensionWarnings++
					} else {
						return contractv1.SyncReport{}, err
					}
				}
			}
			updated++
			changedIDs = append(changedIDs, concept.ID)
			changedConcepts = append(changedConcepts, concept)
		default:
			skipped++
		}
	}
	for path := range existing {
		if _, ok := current[path]; ok {
			continue
		}
		if err := deleteEmbeddingIndexRowsForFile(ctx, tx, root, path); err != nil {
			return contractv1.SyncReport{}, err
		}
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM extension_data
			WHERE bundle_root = ? AND doc_id IN (
				SELECT id FROM documents WHERE bundle_root = ? AND file_path = ? AND origin = 'file'
			)`, root, root, path); err != nil {
			return contractv1.SyncReport{}, err
		}
		if _, err := tx.ExecContext(ctx,
			"DELETE FROM documents WHERE bundle_root = ? AND file_path = ? AND origin = 'file'", root, path); err != nil {
			return contractv1.SyncReport{}, err
		}
		removed++
	}

	inlineConcepts, err := loadConceptsByOrigin(ctx, tx, root, "inline", options.Timeout)
	if err != nil {
		return contractv1.SyncReport{}, err
	}
	combinedConcepts := make([]contractv1.OkfConcept, 0, len(bundle.Concepts)+len(inlineConcepts))
	combinedConcepts = append(combinedConcepts, bundle.Concepts...)
	combinedConcepts = append(combinedConcepts, inlineConcepts...)
	resolveConceptLinks(combinedConcepts)
	combinedBundle := &contractv1.Bundle{Root: root, Concepts: combinedConcepts}

	if _, err := tx.ExecContext(ctx, "DELETE FROM edges WHERE bundle_root = ?", root); err != nil {
		return contractv1.SyncReport{}, err
	}
	edges, err := collectEdges(combinedBundle)
	if err != nil {
		return contractv1.SyncReport{}, err
	}
	for _, edge := range edges {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO edges (bundle_root, source_id, target_id, edge_type, dangling)
			VALUES (?, ?, ?, ?, ?)`,
			root, edge.from, edge.to, edge.kind, boolInt(edge.dangling)); err != nil {
			return contractv1.SyncReport{}, err
		}
	}
	for _, id := range changedIDs {
		if err := insertFTSDoc(ctx, tx, root, id, options.Tokenizer); err != nil {
			return contractv1.SyncReport{}, err
		}
	}
	if added > 0 || removed > 0 {
		if err := populateSearchTokens(ctx, tx, root, combinedBundle); err != nil {
			return contractv1.SyncReport{}, err
		}
	} else if updated > 0 {
		if err := updateSearchTokens(ctx, tx, root, combinedBundle, changedConcepts); err != nil {
			return contractv1.SyncReport{}, err
		}
	}
	if options.ArtifactsSet {
		if err := replaceArtifactsTx(ctx, tx, root, options.Artifacts); err != nil {
			return contractv1.SyncReport{}, err
		}
	}
	if options.RelationDefaultsSet {
		if err := replaceRelationDefaultsTx(ctx, tx, root, options.RelationDefaults); err != nil {
			return contractv1.SyncReport{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return contractv1.SyncReport{}, err
	}
	_, _ = s.GCExtensionData(ctx, root)

	return contractv1.SyncReport{
		DB:        s.path,
		Bundle:    root,
		Mode:      mode,
		Documents: len(current) + len(inlineRows),
		Synthetic: syntheticCount(bundle, mode),
		Added:     added,
		Updated:   updated,
		Removed:   removed,
		Skipped:   skipped,
		Warnings:  warningCount(bundle) + privacySkipped + textCodecWarnings(bundle, options.CodecSet) + embeddingWarnings + extensionWarnings,
		Errors:    errorCount(bundle, mode),
	}, nil
}

func (s *Store) bundleMode(ctx context.Context, root string) (string, error) {
	var mode string
	err := s.db.QueryRowContext(ctx,
		"SELECT mode FROM bundles WHERE bundle_root = ?", root).Scan(&mode)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrBundleNotIndexed
	}
	if err != nil {
		return "", err
	}
	return mode, nil
}
