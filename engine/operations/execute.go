package operations

import (
	"context"
	"errors"
	"path/filepath"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

const (
	ContractVersion = "kumonosu.contract/v1"
	CLIVersion      = "kumonosu.cli/v1"
)

var operationDescriptors = []contractv1.OperationDescriptor{
	{Op: contractv1.OpContract, Fields: []string{}, Result: "ContractInfo"},
	{Op: contractv1.OpParse, Fields: []string{"path"}, Result: "Bundle|SourceBundles"},
	{Op: contractv1.OpGraph, Fields: []string{"path"}, Result: "Graph|SourceGraphs"},
	{Op: contractv1.OpSearch, Fields: []string{"path", "query", "mode", "top_k", "scorer", "scorer_weight", "candidate_k"}, Result: "SearchResponse"},
	{Op: contractv1.OpList, Fields: []string{"path", "types", "tags", "status", "limit"}, Result: "ListResults"},
	{Op: contractv1.OpShow, Fields: []string{"path", "target"}, Result: "ShowResult"},
	{Op: contractv1.OpBacklinks, Fields: []string{"path", "target"}, Result: "BacklinksResult"},
	{Op: contractv1.OpPath, Fields: []string{"path", "from", "to"}, Result: "PathResult"},
	{Op: contractv1.OpVersion, Fields: []string{}, Result: "VersionInfo"},
	{Op: contractv1.OpAudit, Fields: []string{"path", "fail_on", "verify_keys"}, Result: "AuditReport"},
	{Op: contractv1.OpRelate, Fields: []string{"path", "target", "depth", "direction"}, Result: "RelateResult"},
	{Op: contractv1.OpExplain, Fields: []string{"path", "query", "target", "mode", "top_k", "scorer", "scorer_weight", "candidate_k"}, Result: "ExplainResult"},
	{Op: contractv1.OpIngest, Fields: []string{"path", "db", "strict", "codec"}, Result: "IngestReport"},
	{Op: contractv1.OpRebuild, Fields: []string{"path", "db", "strict", "codec"}, Result: "IngestReport"},
	{Op: contractv1.OpSync, Fields: []string{"path", "db", "strict", "permissive", "codec"}, Result: "SyncReport"},
	{Op: contractv1.OpMv, Fields: []string{"path", "from", "to", "dry_run"}, Result: "MoveResult"},
	{Op: contractv1.OpStore, Fields: []string{"path", "db", "content", "type", "keywords", "id", "title", "description", "tags", "status", "frontmatter", "scope", "doc_workspace_root", "source_type", "source_uri", "sensitive"}, Result: "StoreResult"},
	{Op: contractv1.OpUpdate, Fields: []string{"path", "db", "target", "title", "tags", "scope", "doc_workspace_root", "source_type", "source_uri", "sensitive"}, Result: "UpdateResult"},
	{Op: contractv1.OpRedact, Fields: []string{"path", "db", "target", "redact_targets"}, Result: "RedactResult"},
	{Op: contractv1.OpDelete, Fields: []string{"path", "db", "target", "deleted_scope", "deleted_session_id"}, Result: "DeleteResult"},
	{Op: contractv1.OpRestore, Fields: []string{"path", "db", "target"}, Result: "RestoreResult"},
	{Op: contractv1.OpAuditLog, Fields: []string{"path", "db", "limit"}, Result: "AuditLogResult"},
	{Op: contractv1.OpChanges, Fields: []string{"path", "db", "since", "limit"}, Result: "ChangesResult"},
	{Op: contractv1.OpExtensions, Fields: []string{"path"}, Result: "ExtensionList"},
	{Op: contractv1.OpCodecs, Fields: []string{"path"}, Result: "CodecList"},
	{Op: contractv1.OpExport, Fields: []string{"path", "out", "format", "key_id", "db", "force", "confirmed"}, Result: "ExportReport"},
}

var operationErrors = []contractv1.ErrorCode{
	contractv1.ErrInvalidRequest,
	contractv1.ErrInvalidRoot,
	contractv1.ErrPermissionDenied,
	contractv1.ErrParseError,
	contractv1.ErrConceptNotFound,
	contractv1.ErrDocumentIDConflict,
	contractv1.ErrDestinationExists,
	contractv1.ErrMoveFailed,
	contractv1.ErrPathNotFound,
	contractv1.ErrBundleNotIndexed,
	contractv1.ErrPrivacyDirective,
	contractv1.ErrPrivacyKey,
	contractv1.ErrPrivacyProvider,
	contractv1.ErrPrivacyDecrypt,
	contractv1.ErrExtensionMissing,
	contractv1.ErrExtensionRequirement,
	contractv1.ErrExtensionUntrusted,
	contractv1.ErrExtensionTimeout,
	contractv1.ErrExtensionFailed,
	contractv1.ErrExtensionProto,
	contractv1.ErrSourceNotFound,
	contractv1.ErrSourceUnsupported,
	contractv1.ErrTypeSchemaInvalid,
	contractv1.ErrTypeSchemaUnsupported,
	contractv1.ErrTokenizerNotFound,
	contractv1.ErrTokenizerChanged,
	contractv1.ErrTokenizerProtocol,
	contractv1.ErrTokenizerTimeout,
	contractv1.ErrExtensionDataInvalid,
	contractv1.ErrExtensionDataTooLarge,
	contractv1.ErrExtensionDataQuota,
	contractv1.ErrExtensionDataNotFound,
	contractv1.ErrAssetTypesRequired,
	contractv1.ErrBlobsRequireDB,
	contractv1.ErrCodecNotFound,
	contractv1.ErrCodecUnavailable,
	contractv1.ErrCodecFailed,
	contractv1.ErrCodecTimeout,
	contractv1.ErrCodecProtocol,
	contractv1.ErrBodyDecode,
	contractv1.ErrConfirmation,
	contractv1.ErrInternal,
}

// Executor dispatches transport-neutral operations.
type Executor struct {
	Version   string
	Options   engine.Options
	Warn      func(message string)
	readCache engineReadCache
}

// New creates an executor with the default options.
func New(version string, options engine.Options) *Executor {
	return &Executor{
		Version: version,
		Options: options,
	}
}

type operationHandler func(*Executor, context.Context, contractv1.OperationRequest) any
type engineHandler func(*Executor, context.Context, *engine.Engine, contractv1.OperationRequest) any

var preflightHandlers = map[contractv1.OperationName]operationHandler{
	contractv1.OpContract:   (*Executor).contractInfo,
	contractv1.OpVersion:    (*Executor).versionInfo,
	contractv1.OpExtensions: (*Executor).extensionList,
	contractv1.OpCodecs:     (*Executor).codecList,
	contractv1.OpExport:     (*Executor).export,
	contractv1.OpStore:      (*Executor).store,
	contractv1.OpUpdate:     (*Executor).update,
	contractv1.OpRedact:     (*Executor).redact,
	contractv1.OpDelete:     (*Executor).softDelete,
	contractv1.OpRestore:    (*Executor).restore,
	contractv1.OpAuditLog:   (*Executor).auditLog,
	contractv1.OpChanges:    (*Executor).changes,
}

var requestHandlers = map[contractv1.OperationName]operationHandler{
	contractv1.OpIngest:  (*Executor).ingest,
	contractv1.OpRebuild: (*Executor).ingest,
	contractv1.OpSync:    (*Executor).sync,
	contractv1.OpMv:      (*Executor).move,
}

var engineHandlers = map[contractv1.OperationName]engineHandler{
	contractv1.OpParse:     (*Executor).readParse,
	contractv1.OpGraph:     (*Executor).readGraph,
	contractv1.OpSearch:    (*Executor).readSearch,
	contractv1.OpList:      (*Executor).readList,
	contractv1.OpShow:      (*Executor).readShow,
	contractv1.OpBacklinks: (*Executor).readBacklinks,
	contractv1.OpPath:      (*Executor).readPath,
	contractv1.OpAudit:     (*Executor).readAudit,
	contractv1.OpRelate:    (*Executor).readRelate,
	contractv1.OpExplain:   (*Executor).readExplain,
}

// Execute runs one operation and returns a success or failure envelope.
func (e *Executor) Execute(ctx context.Context, request contractv1.OperationRequest) any {
	if request.Op == "" {
		return failure(contractv1.ErrInvalidRequest, "operation is required", nil)
	}
	if request.Op == contractv1.OpExport {
		request = e.resolveReadPath(ctx, request)
	}

	if handler, ok := preflightHandlers[request.Op]; ok {
		return handler(e, ctx, request)
	}

	if len(request.Sources) > 1 ||
		(len(request.Sources) == 1 && request.Sources[0].Provider != "" && request.Sources[0].Provider != "path") {
		return e.executeMulti(ctx, request)
	}
	if len(request.Sources) == 1 {
		request.Path = request.Sources[0].Path
	}
	if request.Path == "" {
		return failure(contractv1.ErrInvalidRequest, "path is required for this operation", map[string]any{
			"op": request.Op,
		})
	}

	if handler, ok := requestHandlers[request.Op]; ok {
		return handler(e, ctx, request)
	}

	request = e.resolveReadPath(ctx, request)

	if request.Op == contractv1.OpSearch && request.Rerank == "" {
		switch request.Mode {
		case "", contractv1.SearchFuzzy, contractv1.SearchHybrid:
			return e.searchPersistent(ctx, request)
		}
	}
	if request.Op == contractv1.OpSearch && request.Mode == contractv1.SearchKeyword &&
		request.Rerank == "" {
		return e.searchKeywordStore(ctx, request)
	}
	if request.Op == contractv1.OpSearch && request.Mode == contractv1.SearchBM25 {
		return e.searchBM25(ctx, request)
	}
	if request.Op == contractv1.OpSearch && request.Mode == contractv1.SearchSemantic {
		return e.searchSemantic(ctx, request)
	}
	if request.Op == contractv1.OpSearch &&
		(request.Mode == contractv1.SearchHybrid || request.Mode == "") {
		return e.searchHybridBM25(ctx, request)
	}
	if request.Op == contractv1.OpExplain {
		mode := request.Mode
		if mode == "" {
			mode = contractv1.SearchHybrid
		}
		if mode == contractv1.SearchBM25 {
			return e.explainBM25(ctx, request)
		}
		if mode == contractv1.SearchHybrid {
			return e.explainHybridBM25(ctx, request)
		}
	}

	eng, cleanup, err := e.openEngine(ctx, request)
	if err != nil {
		return openFailure(request, err)
	}
	defer cleanup()

	if handler, ok := engineHandlers[request.Op]; ok {
		return handler(e, ctx, eng, request)
	}
	return failure(contractv1.ErrInvalidRequest, "unknown operation: "+string(request.Op), map[string]any{
		"op": request.Op,
	})
}

func (e *Executor) contractInfo(_ context.Context, _ contractv1.OperationRequest) any {
	return success(contractv1.ContractInfo{
		Contract:      ContractVersion,
		CLI:           CLIVersion,
		BinaryVersion: e.Version,
		Operations:    operationDescriptors,
		Errors:        operationErrors,
	})
}

func (e *Executor) versionInfo(_ context.Context, _ contractv1.OperationRequest) any {
	return success(contractv1.VersionInfo{
		BinaryVersion: e.Version,
		Contract:      ContractVersion,
		CLI:           CLIVersion,
	})
}

func (e *Executor) extensionList(_ context.Context, request contractv1.OperationRequest) any {
	return success(e.listExtensions(request.Path))
}

func openFailure(request contractv1.OperationRequest, err error) any {
	if errors.Is(err, sqlitestore.ErrBundleNotIndexed) {
		return failure(contractv1.ErrBundleNotIndexed, "bundle is not indexed; run: kumonosu ingest "+request.Path, map[string]any{
			"path": request.Path,
		})
	}
	code, message := mapStorageError(err)
	return failure(code, message, map[string]any{"path": request.Path})
}

func (e *Executor) resolveReadPath(ctx context.Context, request contractv1.OperationRequest) contractv1.OperationRequest {
	if request.Path == "" {
		return request
	}
	input := CanonicalSourceIdentity(request.Path)
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return request
	}
	store, err := sqlitestore.OpenExisting(dbPath)
	if err != nil {
		return request
	}
	defer store.Close()
	record, ok, err := store.SourceByInput(ctx, input)
	if err == nil && ok && record.Path != "" {
		request.Path = record.Path
	}
	return request
}

func (e *Executor) openEngine(
	ctx context.Context,
	request contractv1.OperationRequest,
) (*engine.Engine, func(), error) {
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return nil, func() {}, err
	}
	store, err := sqlitestore.OpenExisting(dbPath)
	if err != nil {
		return nil, func() {}, err
	}
	closeStore := func() { _ = store.Close() }

	root, err := filepath.Abs(request.Path)
	if err != nil {
		closeStore()
		return nil, func() {}, err
	}
	eng, err := e.loadCachedEngine(ctx, store, dbPath, root, request)
	if err != nil {
		closeStore()
		return nil, func() {}, err
	}
	return eng, closeStore, nil
}
