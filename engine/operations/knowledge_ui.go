package operations

import (
	"context"
	"errors"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func hasKnowledgeListFilters(req contractv1.OperationRequest) bool {
	return req.Scope != "" ||
		req.DocWorkspaceRoot != "" ||
		req.SourceType != "" ||
		req.Sensitive != nil ||
		req.Trash != nil ||
		req.SessionID != "" ||
		strings.TrimSpace(req.Query) != "" ||
		req.Cursor != ""
}

func mapKnowledgeStoreError(err error, details map[string]any) any {
	var invalidErr *sqlitestore.ErrInvalidKnowledgeRequest
	switch {
	case errors.Is(err, sqlitestore.ErrDocumentNotFound):
		return failure(contractv1.ErrConceptNotFound, err.Error(), details)
	case errors.As(err, &invalidErr):
		return failure(contractv1.ErrInvalidRequest, invalidErr.Message, details)
	default:
		return storeFailure(err, details)
	}
}

func (e *Executor) knowledgeList(ctx context.Context, request contractv1.OperationRequest) any {
	root, err := expandedAbsoluteRoot(request.Path)
	if err != nil {
		return failure(contractv1.ErrInvalidRoot, "invalid bundle root: "+err.Error(), map[string]any{"path": request.Path})
	}
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		return storeOpenFailure(err, dbPath, root)
	}
	defer store.Close()

	limit := 50
	if request.Limit != nil {
		limit = *request.Limit
	}
	trash := false
	if request.Trash != nil {
		trash = *request.Trash
	}
	page, err := store.ListKnowledge(ctx, root, sqlitestore.KnowledgeListFilter{
		Types:         request.Types,
		Tags:          request.Tags,
		Status:        request.Status,
		Scope:         request.Scope,
		WorkspaceRoot: request.DocWorkspaceRoot,
		SourceType:    request.SourceType,
		Sensitive:     request.Sensitive,
		Trash:         trash,
		SessionID:     request.SessionID,
		Query:         request.Query,
		Limit:         limit,
		Cursor:        request.Cursor,
	})
	if err != nil {
		return mapKnowledgeStoreError(err, map[string]any{"path": root, "db": dbPath})
	}
	return success(page)
}

func (e *Executor) update(ctx context.Context, request contractv1.OperationRequest) any {
	if len(request.Sources) > 0 || request.WorkspaceRoot != "" {
		return failure(contractv1.ErrInvalidRequest, "update does not support workspace or source targets", nil)
	}
	target := request.Target
	if target == "" {
		target = request.ID
	}
	if strings.TrimSpace(target) == "" {
		return failure(contractv1.ErrInvalidRequest, "id is required", nil)
	}
	root, err := expandedAbsoluteRoot(request.Path)
	if err != nil {
		return failure(contractv1.ErrInvalidRoot, "invalid bundle root: "+err.Error(), map[string]any{"path": request.Path})
	}
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		return storeOpenFailure(err, dbPath, root)
	}
	defer store.Close()

	var wsRoot, sourceType, sourceURI *string
	if request.DocWorkspaceRoot != "" {
		v := request.DocWorkspaceRoot
		wsRoot = &v
	}
	if request.SourceType != "" {
		v := request.SourceType
		sourceType = &v
	}
	if request.SourceURI != "" {
		v := request.SourceURI
		sourceURI = &v
	}
	var statusPtr *string
	if request.Status != "" {
		v := request.Status
		statusPtr = &v
	}
	res, err := store.UpdateDocumentMeta(ctx, root, sqlitestore.UpdateMetaInput{
		ID:            target,
		Title:         request.Title,
		Tags:          request.Tags,
		TagsSet:       request.TagsSet || request.Tags != nil,
		Status:        statusPtr,
		Scope:         request.Scope,
		WorkspaceRoot: wsRoot,
		SourceType:    sourceType,
		SourceURI:     sourceURI,
		Sensitive:     request.Sensitive,
		Actor:         request.Actor,
	})
	if err != nil {
		return mapKnowledgeStoreError(err, map[string]any{"id": target, "path": root, "db": dbPath})
	}
	return success(res)
}

func (e *Executor) redact(ctx context.Context, request contractv1.OperationRequest) any {
	if len(request.Sources) > 0 || request.WorkspaceRoot != "" {
		return failure(contractv1.ErrInvalidRequest, "redact does not support workspace or source targets", nil)
	}
	target := request.Target
	if target == "" {
		target = request.ID
	}
	if strings.TrimSpace(target) == "" {
		return failure(contractv1.ErrInvalidRequest, "id is required", nil)
	}
	root, err := expandedAbsoluteRoot(request.Path)
	if err != nil {
		return failure(contractv1.ErrInvalidRoot, "invalid bundle root: "+err.Error(), map[string]any{"path": request.Path})
	}
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		return storeOpenFailure(err, dbPath, root)
	}
	defer store.Close()

	res, err := store.RedactDocument(ctx, root, target, request.RedactTargets, request.Actor)
	if err != nil {
		return mapKnowledgeStoreError(err, map[string]any{"id": target, "path": root, "db": dbPath})
	}
	return success(res)
}

func (e *Executor) softDelete(ctx context.Context, request contractv1.OperationRequest) any {
	if len(request.Sources) > 0 || request.WorkspaceRoot != "" {
		return failure(contractv1.ErrInvalidRequest, "delete does not support workspace or source targets", nil)
	}
	target := request.Target
	if target == "" {
		target = request.ID
	}
	if strings.TrimSpace(target) == "" {
		return failure(contractv1.ErrInvalidRequest, "id is required", nil)
	}
	root, err := expandedAbsoluteRoot(request.Path)
	if err != nil {
		return failure(contractv1.ErrInvalidRoot, "invalid bundle root: "+err.Error(), map[string]any{"path": request.Path})
	}
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		return storeOpenFailure(err, dbPath, root)
	}
	defer store.Close()

	res, err := store.SoftDeleteDocument(ctx, root, sqlitestore.DeleteInput{
		ID:               target,
		DeletedScope:     request.DeletedScope,
		DeletedSessionID: request.DeletedSessionID,
		Actor:            request.Actor,
	})
	if err != nil {
		return mapKnowledgeStoreError(err, map[string]any{"id": target, "path": root, "db": dbPath})
	}
	return success(res)
}

func (e *Executor) restore(ctx context.Context, request contractv1.OperationRequest) any {
	if len(request.Sources) > 0 || request.WorkspaceRoot != "" {
		return failure(contractv1.ErrInvalidRequest, "restore does not support workspace or source targets", nil)
	}
	target := request.Target
	if target == "" {
		target = request.ID
	}
	if strings.TrimSpace(target) == "" {
		return failure(contractv1.ErrInvalidRequest, "id is required", nil)
	}
	root, err := expandedAbsoluteRoot(request.Path)
	if err != nil {
		return failure(contractv1.ErrInvalidRoot, "invalid bundle root: "+err.Error(), map[string]any{"path": request.Path})
	}
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		return storeOpenFailure(err, dbPath, root)
	}
	defer store.Close()

	res, err := store.RestoreDocument(ctx, root, target, request.Actor)
	if err != nil {
		return mapKnowledgeStoreError(err, map[string]any{"id": target, "path": root, "db": dbPath})
	}
	return success(res)
}

func (e *Executor) auditLog(ctx context.Context, request contractv1.OperationRequest) any {
	root, err := expandedAbsoluteRoot(request.Path)
	if err != nil {
		return failure(contractv1.ErrInvalidRoot, "invalid bundle root: "+err.Error(), map[string]any{"path": request.Path})
	}
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		return storeOpenFailure(err, dbPath, root)
	}
	defer store.Close()

	limit := 50
	if request.Limit != nil {
		limit = *request.Limit
	}
	res, err := store.QueryAuditLog(ctx, root, limit)
	if err != nil {
		return mapKnowledgeStoreError(err, map[string]any{"path": root, "db": dbPath})
	}
	return success(res)
}

func (e *Executor) changes(ctx context.Context, request contractv1.OperationRequest) any {
	root, err := expandedAbsoluteRoot(request.Path)
	if err != nil {
		return failure(contractv1.ErrInvalidRoot, "invalid bundle root: "+err.Error(), map[string]any{"path": request.Path})
	}
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}
	store, err := sqlitestore.Open(dbPath)
	if err != nil {
		return storeOpenFailure(err, dbPath, root)
	}
	defer store.Close()

	var since int64
	if request.Since != nil {
		since = *request.Since
	}
	limit := 100
	if request.Limit != nil {
		limit = *request.Limit
	}
	res, err := store.QueryChanges(ctx, root, since, limit)
	if err != nil {
		return mapKnowledgeStoreError(err, map[string]any{"path": root, "db": dbPath})
	}
	return success(res)
}
