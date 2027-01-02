package operations

import (
	"context"
	"errors"
	"os"
	"path"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/move"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

// move implements `kumonosu mv`: plan the file rewrites, apply them, then update the index in one
// transaction. A failed index update restores every touched file.
func (e *Executor) move(ctx context.Context, request contractv1.OperationRequest) any {
	if inlineID, field, ok := e.inlineMoveTarget(ctx, request); ok {
		return failure(contractv1.ErrInvalidRequest, "cannot move inline document: "+inlineID, map[string]any{
			"from":   request.From,
			"to":     request.To,
			"id":     inlineID,
			"target": field,
		})
	}
	plan, err := move.Build(request.Path, request.From, request.To)
	if err != nil {
		return moveFailure(err, request)
	}
	result := contractv1.MoveResult{
		From:      plan.From,
		To:        plan.To,
		DryRun:    request.DryRun,
		Rewritten: plan.Rewritten,
	}
	if request.DryRun {
		return success(result)
	}

	dbPath, err := resolveDBPath(request.DB)
	if err == nil {
		if _, statErr := os.Stat(dbPath); statErr != nil {
			dbPath = ""
		}
	} else {
		dbPath = ""
	}
	applyErr := plan.Apply(func() error {
		if dbPath == "" {
			return nil
		}
		store, err := sqlitestore.OpenExisting(dbPath)
		if err != nil {
			return err
		}
		defer store.Close()
		indexed, err := store.HasBundle(ctx, request.Path)
		if err != nil {
			return err
		}
		if !indexed {
			return nil
		}
		tokenizer, err := e.writeTokenizer(ctx, store, request, extensionTimeout(request))
		if err != nil {
			return err
		}
		_, err = store.Sync(ctx, request.Path, sqlitestore.SyncOptions{Tokenizer: tokenizer, Timeout: extensionTimeout(request)})
		if err == nil {
			e.invalidateBundle(dbPath, request.Path)
		}
		return err
	})
	if applyErr != nil {
		if envelope, ok := conflictFailure(applyErr, map[string]any{
			"from": plan.From,
			"to":   plan.To,
		}); ok {
			return envelope
		}
		return failure(contractv1.ErrMoveFailed, applyErr.Error(), map[string]any{
			"from": plan.From,
			"to":   plan.To,
		})
	}
	return success(result)
}

func (e *Executor) inlineMoveTarget(ctx context.Context, request contractv1.OperationRequest) (string, string, bool) {
	dbPath, err := resolveDBPath(request.DB)
	if err != nil {
		return "", "", false
	}
	if dbPath != ":memory:" {
		if _, err := os.Stat(dbPath); err != nil {
			return "", "", false
		}
	}
	store, err := sqlitestore.OpenExisting(dbPath)
	if err != nil {
		return "", "", false
	}
	defer store.Close()
	has, err := store.HasBundle(ctx, request.Path)
	if err != nil || !has {
		return "", "", false
	}
	for _, candidate := range []struct {
		field string
		value string
	}{
		{"from", request.From},
		{"to", request.To},
	} {
		cleaned := cleanMoveCandidate(candidate.value)
		if cleaned == "" {
			continue
		}
		if id, ok, err := store.InlineDocumentID(ctx, request.Path, cleaned); err == nil && ok {
			return id, candidate.field, true
		}
	}
	return "", "", false
}

func cleanMoveCandidate(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	value = strings.ReplaceAll(value, "\\", "/")
	value = strings.TrimPrefix(value, "./")
	if value == "" || strings.HasPrefix(value, "/") {
		return ""
	}
	cleaned := path.Clean(value)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return ""
	}
	return cleaned
}

func moveFailure(err error, request contractv1.OperationRequest) any {
	details := map[string]any{"from": request.From, "to": request.To}
	switch {
	case errors.Is(err, move.ErrDestinationExists):
		return failure(contractv1.ErrDestinationExists, err.Error(), details)
	case errors.Is(err, move.ErrConceptNotFound):
		return failure(contractv1.ErrConceptNotFound, err.Error(), details)
	case errors.Is(err, move.ErrPrivacyDirective):
		return failure(contractv1.ErrPrivacyDirective, err.Error(), details)
	case errors.Is(err, move.ErrInvalidRequest):
		return failure(contractv1.ErrInvalidRequest, err.Error(), details)
	default:
		return failure(contractv1.ErrMoveFailed, err.Error(), details)
	}
}
