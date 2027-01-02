package operations

import (
	"context"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func (e *Executor) multiWrite(
	ctx context.Context,
	request contractv1.OperationRequest,
	sources []resolvedSource,
) any {
	if request.Op == contractv1.OpSync {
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
		for _, source := range sources {
			indexed, err := store.HasBundle(ctx, source.Path)
			if err != nil {
				code, message := mapStorageError(err)
				return failure(code, message, map[string]any{"source": source.Alias})
			}
			if !indexed {
				return failure(contractv1.ErrBundleNotIndexed,
					"source "+source.Alias+" is not indexed; run ingest or rebuild first",
					map[string]any{"source": source.Alias, "path": source.Path})
			}
		}
	}
	reports := make([]contractv1.SourceReport, 0, len(sources))
	var aggregate any
	for _, source := range sources {
		value, failed := unwrap(e.Execute(ctx, singleSourceRequest(request, source)))
		if failed != nil {
			return *failed
		}
		switch report := value.(type) {
		case contractv1.IngestReport:
			report.Sources = nil
			reports = append(reports, contractv1.SourceReport{
				Source:    source.Alias,
				Documents: report.Documents,
				Warnings:  report.Warnings,
				Errors:    report.Errors,
			})
			if aggregate == nil {
				report.Bundle = request.Path
				aggregate = report
			}
		case contractv1.SyncReport:
			report.Sources = nil
			reports = append(reports, contractv1.SourceReport{
				Source:    source.Alias,
				Documents: report.Documents,
				Added:     report.Added,
				Updated:   report.Updated,
				Removed:   report.Removed,
				Skipped:   report.Skipped,
				Warnings:  report.Warnings,
				Errors:    report.Errors,
			})
			if aggregate == nil {
				report.Bundle = request.Path
				aggregate = report
			}
		default:
			return failure(contractv1.ErrInternal, "unexpected write payload", nil)
		}
	}

	switch report := aggregate.(type) {
	case contractv1.IngestReport:
		report.Documents = 0
		report.Edges = 0
		report.Synthetic = 0
		report.Warnings = 0
		report.Errors = 0
		for _, part := range reports {
			report.Documents += part.Documents
			report.Warnings += part.Warnings
			report.Errors += part.Errors
		}
		report.Sources = reports
		return success(report)
	case contractv1.SyncReport:
		report.Documents = 0
		report.Added = 0
		report.Updated = 0
		report.Removed = 0
		report.Skipped = 0
		report.Warnings = 0
		report.Errors = 0
		for _, part := range reports {
			report.Documents += part.Documents
			report.Added += part.Added
			report.Updated += part.Updated
			report.Removed += part.Removed
			report.Skipped += part.Skipped
			report.Warnings += part.Warnings
			report.Errors += part.Errors
		}
		report.Sources = reports
		return success(report)
	default:
		return failure(contractv1.ErrInternal, "unexpected write payload", nil)
	}
}
