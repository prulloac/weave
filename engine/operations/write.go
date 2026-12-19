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

func (e *Executor) sync(ctx context.Context, request contractv1.OperationRequest) any {
	if request.NoDB {
		return failure(contractv1.ErrInvalidRequest, "--no-db cannot be used with sync", map[string]any{
			"op": request.Op,
		})
	}
	if request.Strict && request.Permissive {
		return failure(contractv1.ErrInvalidRequest, "--strict and --permissive are mutually exclusive", map[string]any{
			"op": request.Op,
		})
	}
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	store, err := sqlitestore.OpenExisting(dbPath)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"db": dbPath})
	}
	defer store.Close()

	mode := ""
	if request.Strict {
		mode = "strict"
	} else if request.Permissive {
		mode = "permissive"
	}

	absRoot := absoluteRoot(request.Path)
	rootExists, rootIsDir, statErr := statBundleRoot(absRoot)
	if statErr != nil {
		if errors.Is(statErr, os.ErrPermission) {
			return failure(contractv1.ErrPermissionDenied, "permission denied: "+statErr.Error(), map[string]any{"path": request.Path})
		}
		return failure(contractv1.ErrInvalidRoot, "cannot open bundle: "+statErr.Error(), map[string]any{"path": request.Path})
	}
	if rootExists && !rootIsDir {
		return failure(contractv1.ErrInvalidRoot, "bundle root is not a directory: "+absRoot, map[string]any{"path": request.Path})
	}
	missingRoot := !rootExists
	if missingRoot {
		has, err := store.HasBundle(ctx, absRoot)
		if err != nil {
			code, message := mapStorageError(err)
			return failure(code, message, map[string]any{"path": request.Path})
		}
		if !has {
			return failure(contractv1.ErrBundleNotIndexed, "bundle is not indexed; run: weave ingest "+request.Path, map[string]any{
				"path": request.Path,
			})
		}
		inlineCount, err := store.InlineDocumentCount(ctx, absRoot)
		if err != nil {
			code, message := mapStorageError(err)
			return failure(code, message, map[string]any{"path": request.Path})
		}
		if inlineCount == 0 {
			return failure(contractv1.ErrInvalidRoot, "path does not exist: "+request.Path, map[string]any{"path": request.Path})
		}
	}

	if request.DryRun {
		if missingRoot {
			bundle, err := loadBundleForRequest(ctx, store, absRoot, request)
			if err != nil {
				code, message := mapStorageError(err)
				return failure(code, message, map[string]any{"path": request.Path})
			}
			permissive := request.Permissive
			if !request.Strict && !request.Permissive {
				permissive = bundle.Validation.Permissive
			}
			if code, message, failed := e.typeSchemaFailure(request.Path, bundle, permissive); failed {
				return failure(code, message, map[string]any{"path": request.Path})
			}
			return success(contractv1.SyncReport{
				DB:        dbPath,
				Bundle:    bundle.Root,
				Mode:      mode,
				Documents: len(bundle.Concepts),
				Synthetic: bundleSyntheticCount(bundle, mode),
				Warnings:  len(bundle.Validation.Warnings),
				DryRun:    true,
			})
		}
		permissive := request.Permissive
		if !request.Strict && !request.Permissive {
			has, err := store.HasBundle(ctx, absRoot)
			if err != nil {
				code, message := mapStorageError(err)
				return failure(code, message, map[string]any{"path": request.Path})
			}
			if has {
				stored, err := loadBundleForRequest(ctx, store, absRoot, request)
				if err != nil {
					code, message := mapStorageError(err)
					return failure(code, message, map[string]any{"path": request.Path})
				}
				permissive = stored.Validation.Permissive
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
		if code, message, failed := e.typeSchemaFailure(request.Path, bundle, permissive); failed {
			return failure(code, message, map[string]any{"path": request.Path})
		}
		return success(contractv1.SyncReport{
			DB:        dbPath,
			Bundle:    bundle.Root,
			Mode:      mode,
			Documents: len(bundle.Concepts),
			Synthetic: bundleSyntheticCount(bundle, mode),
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
	if projectMode {
		has, err := store.HasBundle(ctx, request.Path)
		if err != nil {
			code, message := mapStorageError(err)
			return failure(code, message, map[string]any{"path": request.Path})
		}
		if !has {
			return failure(contractv1.ErrBundleNotIndexed, "bundle is not indexed; run: weave ingest "+request.Path, map[string]any{
				"path": request.Path,
			})
		}
	}
	var enricher sqlitestore.Enricher
	var enricherManifest extensions.Manifest
	if !projectMode && request.Enricher != "" {
		bundleForEnrichment, err := loadBundleForRequest(ctx, store, request.Path, request)
		if err != nil {
			code, message := mapStorageError(err)
			return failure(code, message, map[string]any{"path": request.Path})
		}
		enricher, enricherManifest, err = e.newEnricher(ctx, nil, request, bundleForEnrichment.Concepts)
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
	if len(assetTypes) == 0 && !request.NoAssets {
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
	projectConcepts := []contractv1.OkfConcept{}
	projectArtifacts := []extensions.SyntheticArtifact{}
	if projectMode && len(assetTypes) > 0 && !missingRoot {
		scanned, err := assets.Scan(ctx, request.Path, assets.Filter{Types: assetTypes})
		if err != nil {
			return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"path": request.Path})
		}
		response, err := e.runProjectAnalysis(ctx, request, projectExt, projectManifest, scanned.Concepts)
		if err != nil {
			if request.Permissive && !errors.Is(err, extensions.ErrProtocol) {
				e.warn("project %s: %v", projectExt.Name, err)
				bundle := &contractv1.Bundle{Root: absoluteRoot(request.Path), Concepts: scanned.Concepts}
				if err := applySourceRepository(bundle, request.Source); err != nil {
					return failure(contractv1.ErrExtensionProto, err.Error(), map[string]any{"path": request.Path})
				}
				projectConcepts = bundle.Concepts
			} else {
				return failure(extensionErrorCode(err), err.Error(), map[string]any{
					"extension": request.Enricher,
					"path":      request.Path,
				})
			}
		} else {
			bundle := &contractv1.Bundle{Root: absoluteRoot(request.Path), Concepts: scanned.Concepts}
			if err := applyProjectResponse(bundle, response, scanned.Concepts); err != nil {
				return failure(contractv1.ErrExtensionProto, err.Error(), map[string]any{"path": request.Path})
			}
			if err := applySourceRepository(bundle, request.Source); err != nil {
				return failure(contractv1.ErrExtensionProto, err.Error(), map[string]any{"path": request.Path})
			}
			projectConcepts = bundle.Concepts
			projectArtifacts = response.Artifacts
		}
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
	report, err := store.Sync(ctx, request.Path, sqlitestore.SyncOptions{
		Mode:                mode,
		Codec:               request.Codec,
		CodecSet:            request.CodecSet,
		AssetTypes:          assetTypes,
		NoAssets:            request.NoAssets,
		Enricher:            enricher,
		Embedder:            embedder,
		Tokenizer:           tokenizer,
		Provider:            provider,
		Timeout:             extensionTimeout(request),
		ProjectConcepts:     projectConcepts,
		Artifacts:           artifacts,
		ArtifactsSet:        true,
		RelationDefaults:    activeRelationDefaults(request.Source, projectManifest),
		RelationDefaultsSet: true,
		ValidateBundle: func(bundle *contractv1.Bundle, permissive bool) error {
			if code, message, failed := e.typeSchemaFailure(request.Path, bundle, permissive); failed {
				return &codedError{code: code, message: message}
			}
			return nil
		},
	})
	if err != nil {
		if errors.Is(err, sqlitestore.ErrBundleNotIndexed) {
			return failure(contractv1.ErrBundleNotIndexed, "bundle is not indexed; run: weave ingest "+request.Path, map[string]any{
				"path": request.Path,
			})
		}
		if envelope, ok := conflictFailure(err, map[string]any{
			"path": request.Path,
			"db":   dbPath,
		}); ok {
			return envelope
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
		var schemaErr *codedError
		if errors.As(err, &schemaErr) {
			return failure(schemaErr.code, schemaErr.message, map[string]any{
				"path": request.Path,
				"db":   dbPath,
			})
		}
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{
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
	if request.Source != nil {
		report.Warnings += len(request.Source.Warnings)
	}
	return success(report)
}

func bundleSyntheticCount(bundle *contractv1.Bundle, mode string) int {
	if bundle == nil {
		return 0
	}
	if mode == "" && bundle.Validation.Permissive {
		mode = "permissive"
	}
	if mode != "permissive" {
		return 0
	}
	count := 0
	for _, validation := range bundle.Validation.Concepts {
		if !validation.HasFrontmatter || !validation.HasType || !validation.HasKeywords {
			count++
		}
	}
	return count
}
