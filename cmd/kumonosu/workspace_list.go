package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/mcp"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func listSources(workspaceArg string, jsonOut bool, stdout, stderr io.Writer) int {
	ws, err := loadWorkspace(workspaceArg)
	if err != nil {
		fmt.Fprintf(stderr, "kumonosu: %v\n", err)
		return 2
	}
	records := []sqlitestore.SourceRecord{}
	if store, openErr := sqlitestore.OpenExisting(ws.Index); openErr == nil {
		records, _ = store.ListSources(context.Background())
		store.Close()
	}

	if jsonOut {
		items := make([]map[string]any, 0, len(records))
		for _, record := range records {
			items = append(items, sourceListItem(record))
		}
		if err := writeJSON(stdout, contractv1.SuccessEnvelope{
			Contract: "kumonosu.contract/v1", CLI: "kumonosu.cli/v1", OK: true,
			Result: map[string]any{"sources": items},
		}); err != nil {
			return 1
		}
		return 0
	}
	for _, record := range records {
		fmt.Fprintf(stdout, "%s\t%s\t%s\n", record.Alias, record.Status, record.Path)
	}
	return 0
}
func sourceListItem(record sqlitestore.SourceRecord) map[string]any {
	return map[string]any{
		"alias":    record.Alias,
		"path":     record.Path,
		"status":   string(record.Status),
		"provider": sourceProvider(record),
		"uri":      sourceURI(record),
		"ref":      sourceMetadata(record, "ref_name"),
		"commit":   sourceMetadata(record, "commit_sha"),
		"metadata": sourceMetadataValues(record),
	}
}
func sourceProvider(record sqlitestore.SourceRecord) string {
	if strings.TrimSpace(record.Provider) == "" {
		return "path"
	}
	return record.Provider
}
func sourceURI(record sqlitestore.SourceRecord) string {
	if value := sourceMetadata(record, "uri"); value != "" {
		return value
	}
	return record.Path
}
func sourceMetadata(record sqlitestore.SourceRecord, key string) string {
	value, _ := sourceMetadataValues(record)[key].(string)
	return value
}
func sourceMetadataValues(record sqlitestore.SourceRecord) map[string]any {
	if len(record.Metadata) == 0 {
		return nil
	}
	var values map[string]any
	if json.Unmarshal(record.Metadata, &values) != nil {
		return nil
	}
	return values
}
func showSource(alias, workspaceArg string, jsonOut bool, stdout, stderr io.Writer) int {
	ws, err := loadWorkspace(workspaceArg)
	if err != nil {
		fmt.Fprintf(stderr, "kumonosu: %v\n", err)
		return 2
	}
	record, ok, err := sourceRecord(ws.Index, alias)
	if err != nil {
		fmt.Fprintf(stderr, "kumonosu: %v\n", err)
		return 1
	}
	if !ok {
		fmt.Fprintf(stderr, "kumonosu: SOURCE_NOT_FOUND: %s\n", alias)
		return 1
	}
	if jsonOut {
		if err := writeJSON(stdout, contractv1.SuccessEnvelope{
			Contract: "kumonosu.contract/v1", CLI: "kumonosu.cli/v1", OK: true,
			Result: sourceListItem(record),
		}); err != nil {
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "%s\t%s\t%s\n", record.Alias, record.Status, record.Path)
	return 0
}
func sourceRecord(index, alias string) (sqlitestore.SourceRecord, bool, error) {
	store, err := sqlitestore.OpenExisting(index)
	if err != nil {
		return sqlitestore.SourceRecord{}, false, nil
	}
	defer store.Close()
	return store.SourceByAlias(context.Background(), alias)
}

// recordWorkspaceReport updates registry statuses from a multi-source write report.
func recordWorkspaceReport(index string, value any) {
	envelope, ok := value.(contractv1.SuccessEnvelope)
	if !ok {
		return
	}
	errorsByAlias := map[string]int{}
	switch report := envelope.Result.(type) {
	case contractv1.IngestReport:
		for _, source := range report.Sources {
			errorsByAlias[source.Source] = source.Errors
		}
	case contractv1.SyncReport:
		for _, source := range report.Sources {
			errorsByAlias[source.Source] = source.Errors
		}
	default:
		return
	}
	store, err := sqlitestore.OpenExisting(index)
	if err != nil {
		return
	}
	defer store.Close()
	for alias, failures := range errorsByAlias {
		status := sqlitestore.SourceActive
		if failures > 0 {
			status = sqlitestore.SourceDegraded
		}
		_ = store.SetSourceStatus(context.Background(), alias, status)
	}
}
func sourceStatusMap(index string) map[string]string {
	statuses := map[string]string{}
	store, err := sqlitestore.OpenExisting(index)
	if err != nil {
		return statuses
	}
	defer store.Close()
	records, err := store.ListSources(context.Background())
	if err != nil {
		return statuses
	}
	for _, record := range records {
		statuses[record.Alias] = string(record.Status)
	}
	return statuses
}

// resolvedWorkspaceSources maps manifest sources to their indexed snapshot paths and provenance.
func resolvedWorkspaceSources(ws workspace) ([]contractv1.SourceSpec, map[string]mcp.SourceProvenance) {
	specs := append([]contractv1.SourceSpec(nil), ws.Sources...)
	provenance := make(map[string]mcp.SourceProvenance, len(specs))
	records := map[string]sqlitestore.SourceRecord{}
	if store, err := sqlitestore.OpenExisting(ws.Index); err == nil {
		if values, listErr := store.ListSources(context.Background()); listErr == nil {
			for _, record := range values {
				records[record.Alias] = record
			}
		}
		store.Close()
	}
	for index := range specs {
		spec := &specs[index]
		provider := spec.Provider
		if provider == "" {
			provider = "path"
		}
		value := mcp.SourceProvenance{Provider: provider}
		if record, ok := records[spec.Alias]; ok {
			if record.Path != "" {
				spec.Path = record.Path
			}
			value.Provider = sourceProvider(record)
			value.Metadata = sourceMetadataValues(record)
		}
		if value.Provider == "" {
			value.Provider = "path"
		}
		provenance[spec.Alias] = value
	}
	return specs, provenance
}
