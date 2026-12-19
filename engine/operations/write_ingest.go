package operations

import (
	"context"
	"errors"
	"os"

	contractv1 "github.com/prulloac/weave/contract/v1"
	"github.com/prulloac/weave/engine"
	"github.com/prulloac/weave/engine/assets"
	"github.com/prulloac/weave/engine/extensions"
	"github.com/prulloac/weave/engine/graph"
	"github.com/prulloac/weave/engine/privacy"
	sqlitestore "github.com/prulloac/weave/storage/sqlite"
)

func (e *Executor) ingest(ctx context.Context, request contractv1.OperationRequest) any {
	if request.NoDB {
		return failure(contractv1.ErrInvalidRequest, "--no-db cannot be used with ingest or rebuild", map[string]any{
			"op": request.Op,
		})
	}
	if request.Strict && request.Permissive {
		return failure(contractv1.ErrInvalidRequest, "--strict and --permissive are mutually exclusive", map[string]any{
			"op": request.Op,
		})
	}

	permissive := !request.Strict
	mode := "strict"
	if permissive {
		mode = "permissive"
	}
	if request.Source != nil {
		// Source snapshots are arbitrary repositories. Missing OKF metadata in
		// their Markdown is a warning, not a write failure.
		mode = "permissive"
	}
	codec := request.Codec
	if request.DryRun {
		dbPath, err := resolveDBPath(request.DB)
		if err != nil {
			return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
		}
		absRoot := absoluteRoot(request.Path)
		exists, isDir, statErr := statBundleRoot(absRoot)
		if statErr != nil {
			if errors.Is(statErr, os.ErrPermission) {
				return failure(contractv1.ErrPermissionDenied, "permission denied: "+statErr.Error(), map[string]any{"path": request.Path})
			}
			return failure(contractv1.ErrInvalidRoot, "cannot open bundle: "+statErr.Error(), map[string]any{"path": request.Path})
		}
		if exists && !isDir {
			return failure(contractv1.ErrInvalidRoot, "bundle root is not a directory: "+absRoot, map[string]any{"path": request.Path})
		}
		if !exists && existingBundleHasInline(ctx, request.DB, absRoot) {
			store, err := sqlitestore.OpenExisting(dbPath)
			if err == nil {
				bundle, loadErr := loadBundleForRequest(ctx, store, absRoot, request)
				store.Close()
				if loadErr == nil {
					if code, message, failed := e.typeSchemaFailure(request.Path, bundle, mode == "permissive"); failed {
						return failure(code, message, map[string]any{"path": request.Path})
					}
					eng := engine.FromBundle(bundle)
					defer eng.Close()
					return success(contractv1.IngestReport{
						DB:        dbPath,
						Bundle:    bundle.Root,
						Mode:      mode,
						Documents: len(bundle.Concepts),
						Edges:     len(graph.SortedEdges(eng.Graph())),
						Warnings:  len(bundle.Validation.Warnings),
						DryRun:    true,
					})
				}
			}
		}
		options := e.Options
		options.Permissive = permissive
		eng, err := engine.Open(ctx, request.Path, options)
		if err != nil {
			code, message := mapOpenError(err)
			return failure(code, message, map[string]any{"path": request.Path})
		}
		defer eng.Close()
		bundle := eng.Bundle()
		if code, message, failed := e.typeSchemaFailure(request.Path, bundle, mode == "permissive"); failed {
			return failure(code, message, map[string]any{"path": request.Path})
		}
		return success(contractv1.IngestReport{
			DB:        dbPath,
			Bundle:    bundle.Root,
			Mode:      mode,
			Documents: len(bundle.Concepts),
			Edges:     len(graph.SortedEdges(eng.Graph())),
			Warnings:  len(bundle.Validation.Warnings),
			DryRun:    true,
		})
	}
	projectExt, projectManifest, projectMode, err := e.projectExtension(ctx, request)
	if err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{
			"extension": request.Enricher,
		})
	}
	if err := validateActiveSourceAndProject(request.Source, projectManifest); err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{
			"extension": request.Enricher,
			"path":      request.Path,
		})
	}
	absRoot := absoluteRoot(request.Path)
	exists, isDir, statErr := statBundleRoot(absRoot)
	if statErr != nil {
		if errors.Is(statErr, os.ErrPermission) {
			return failure(contractv1.ErrPermissionDenied, "permission denied: "+statErr.Error(), map[string]any{"path": request.Path})
		}
		return failure(contractv1.ErrInvalidRoot, "cannot open bundle: "+statErr.Error(), map[string]any{"path": request.Path})
	}
	if exists && !isDir {
		return failure(contractv1.ErrInvalidRoot, "bundle root is not a directory: "+absRoot, map[string]any{"path": request.Path})
	}
	missingRootInline := false
	if !exists {
		if existingBundleHasInline(ctx, request.DB, absRoot) {
			missingRootInline = true
		} else {
			return failure(contractv1.ErrInvalidRoot, "path does not exist: "+request.Path, map[string]any{"path": request.Path})
		}
	}
	options := e.Options
	options.Permissive = permissive
	if request.Source != nil {
		// Source snapshots are arbitrary repositories, not OKF bundles. The
		// repository README is represented by the synthetic _repo node.
		options.Permissive = true
	}
	var eng *engine.Engine
	if missingRootInline {
		eng = engine.FromBundle(&contractv1.Bundle{
			Root:       absRoot,
			Concepts:   []contractv1.OkfConcept{},
			Validation: contractv1.Validation{Valid: true, Concepts: []contractv1.ConceptValidation{}, Warnings: []string{"empty bundle: no markdown files found"}},
		})
	} else {
		eng, err = engine.Open(ctx, request.Path, options)
		if err != nil {
			code, message := mapOpenError(err)
			return failure(code, message, map[string]any{"path": request.Path})
		}
	}
	defer eng.Close()
	if !missingRootInline {
		if code, message, failed := e.typeSchemaFailure(request.Path, eng.Bundle(), mode == "permissive"); failed {
			return failure(code, message, map[string]any{"path": request.Path})
		}
	}

	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"db": dbPath})
	}
	defer store.Close()

	var enricher sqlitestore.Enricher
	var enricherManifest extensions.Manifest
	if !projectMode {
		enricher, enricherManifest, err = e.newEnricher(ctx, store, request, eng.Bundle().Concepts)
		if err != nil {
			return failure(extensionErrorCode(err), err.Error(), map[string]any{
				"extension": request.Enricher,
			})
		}
	}
	embedder, err := e.newEmbedder(request)
	if err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{
			"extension": request.Embedder,
		})
	}
	provider, err := e.resolveProvider(request.Path, request.Provider)
	if err != nil {
		return failure(providerFailureCode(err), err.Error(), map[string]any{"provider": request.Provider})
	}
	if provider != nil {
		defer provider.Close()
	}

	assetTypes := request.AssetTypes
	if projectMode && len(assetTypes) == 0 {
		assetTypes = projectAssetTypes(projectManifest)
	}
	if len(assetTypes) == 0 && !request.NoAssets && !projectMode && len(enricherManifest.AssetTypes) > 0 {
		assetTypes = enricherManifest.AssetTypes
	}
	if len(assetTypes) == 0 && !request.NoAssets && !projectMode {
		stored, err := store.AssetTypes(ctx, request.Path)
		if err != nil {
			return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"path": request.Path})
		}
		assetTypes = stored
	}
	if request.NoAssets {
		assetTypes = nil
		projectMode = false
	}
	if request.Assets && len(assetTypes) == 0 && !projectMode {
		return failure(contractv1.ErrAssetTypesRequired, "asset scanning requires --asset-types", map[string]any{
			"path": request.Path,
		})
	}
	scannedConcepts := []contractv1.OkfConcept{}
	if len(assetTypes) > 0 && !missingRootInline {
		scanned, err := assets.Scan(ctx, request.Path, assets.Filter{Types: assetTypes})
		if err != nil {
			return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"path": request.Path})
		}
		scannedConcepts = scanned.Concepts
		eng.Bundle().Concepts = append(eng.Bundle().Concepts, scanned.Concepts...)
		eng.Bundle().Validation.Warnings = append(eng.Bundle().Validation.Warnings, scanned.Warnings...)
	}
	projectArtifacts := []extensions.SyntheticArtifact{}
	if projectMode && !missingRootInline {
		artifacts, err := e.applyProjectAnalysis(ctx, request, projectExt, projectManifest, eng, scannedConcepts)
		if err != nil {
			if request.Permissive && !errors.Is(err, extensions.ErrProtocol) {
				e.warn("project %s: %v", projectExt.Name, err)
			} else {
				return failure(extensionErrorCode(err), err.Error(), map[string]any{
					"extension": request.Enricher,
					"path":      request.Path,
				})
			}
		} else {
			projectArtifacts = artifacts
		}
	}
	if err := applySourceRepository(eng.Bundle(), request.Source); err != nil {
		return failure(contractv1.ErrExtensionProto, err.Error(), map[string]any{
			"path": request.Path,
		})
	}
	artifacts, err := artifactRecords(request.Source)
	if err != nil {
		return failure(contractv1.ErrExtensionProto, err.Error(), map[string]any{"path": request.Path})
	}
	projectRecords, err := artifactRecordsFrom(contractSyntheticArtifacts(projectArtifacts))
	if err != nil {
		return failure(contractv1.ErrExtensionProto, err.Error(), map[string]any{"path": request.Path})
	}
	artifacts, err = mergeArtifactRecords(artifacts, projectRecords)
	if err != nil {
		return failure(contractv1.ErrExtensionProto, err.Error(), map[string]any{"path": request.Path})
	}
	tokenizer, err := e.writeTokenizer(ctx, store, request, extensionTimeout(request))
	if err != nil {
		return failure(extensionErrorCode(err), err.Error(), map[string]any{"tokenizer": request.Tokenizer})
	}

	var report contractv1.IngestReport
	if request.Op == contractv1.OpRebuild {
		report, err = store.Rebuild(ctx, eng.Bundle(), sqlitestore.IngestOptions{Mode: mode, Codec: codec, CodecSet: request.CodecSet, AssetTypes: assetTypes, Enricher: enricher, Embedder: embedder, Tokenizer: tokenizer, Provider: provider, Artifacts: artifacts, RelationDefaults: activeRelationDefaults(request.Source, projectManifest), Timeout: extensionTimeout(request)})
	} else {
		report, err = store.Ingest(ctx, eng.Bundle(), sqlitestore.IngestOptions{Mode: mode, Codec: codec, CodecSet: request.CodecSet, AssetTypes: assetTypes, Enricher: enricher, Embedder: embedder, Tokenizer: tokenizer, Provider: provider, Artifacts: artifacts, RelationDefaults: activeRelationDefaults(request.Source, projectManifest), Timeout: extensionTimeout(request)})
	}
	if err != nil {
		if envelope, ok := conflictFailure(err, map[string]any{
			"path": request.Path,
			"db":   dbPath,
		}); ok {
			return envelope
		}
		if errors.Is(err, os.ErrPermission) {
			return failure(contractv1.ErrPermissionDenied, "permission denied: "+err.Error(), map[string]any{
				"path": request.Path,
				"db":   dbPath,
			})
		}
		if errors.Is(err, privacy.ErrKeyUnavailable) {
			return failure(contractv1.ErrPrivacyKey, err.Error(), map[string]any{
				"path": request.Path,
				"db":   dbPath,
			})
		}
		if errors.Is(err, privacy.ErrProvider) {
			return failure(contractv1.ErrPrivacyProvider, err.Error(), map[string]any{
				"path": request.Path,
				"db":   dbPath,
			})
		}
		if code, ok := codecErrorCode(err); ok {
			return failure(code, err.Error(), map[string]any{
				"path": request.Path,
				"db":   dbPath,
			})
		}
		if code, ok := tokenizerErrorCode(err); ok {
			return failure(code, err.Error(), map[string]any{
				"path": request.Path,
				"db":   dbPath,
			})
		}
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{
			"path": request.Path,
			"db":   dbPath,
		})
	}
	if err := recordSource(ctx, store, request.Source); err != nil {
		return failure(contractv1.ErrInternal, err.Error(), map[string]any{
			"path": request.Path,
			"db":   dbPath,
		})
	}
	return success(report)
}
