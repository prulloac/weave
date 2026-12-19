package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	contractv1 "github.com/prulloac/weave/contract/v1"
	"github.com/prulloac/weave/engine/privacy"
	sqlitestore "github.com/prulloac/weave/storage/sqlite"
)

type exportBlobMetadata struct {
	Path            string         `json:"path"`
	ContentKind     string         `json:"content_kind"`
	MediaType       string         `json:"media_type,omitempty"`
	BodyForm        string         `json:"body_form"`
	BodyCodec       string         `json:"body_codec,omitempty"`
	ContentHash     string         `json:"content_hash"`
	Size            int64          `json:"size"`
	StoredSize      int64          `json:"stored_size"`
	ContentMetadata map[string]any `json:"content_metadata,omitempty"`
}

type exportManifest struct {
	Contract      string               `json:"contract"`
	CLI           string               `json:"cli"`
	Format        string               `json:"format"`
	Source        string               `json:"source"`
	Documents     int                  `json:"documents"`
	Blobs         int                  `json:"blobs,omitempty"`
	BlobDocuments []exportBlobMetadata `json:"blob_documents,omitempty"`
	Encrypted     int                  `json:"encrypted"`
	Tokenized     int                  `json:"tokenized"`
	Hashed        int                  `json:"hashed"`
	ExtensionData int                  `json:"extension_data,omitempty"`
	GeneratedAt   string               `json:"generated_at"`
}

func existingExportSource(dir string) (string, bool, error) {
	data, err := os.ReadFile(filepath.Join(dir, "weave-export.json"))
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	var marker struct {
		Source string `json:"source"`
	}
	if err := json.Unmarshal(data, &marker); err != nil {
		return "", true, nil
	}
	return marker.Source, true, nil
}

func (e *Executor) export(ctx context.Context, request contractv1.OperationRequest) any {
	format := strings.ToLower(strings.TrimSpace(request.Format))
	if request.Out == "" {
		return failure(contractv1.ErrInvalidRequest, "export requires --out", nil)
	}
	if format != "raw" && format != "encrypted" {
		return failure(contractv1.ErrInvalidRequest, "format must be raw or encrypted", map[string]any{"format": request.Format})
	}
	if format == "raw" && !request.Confirmed && !request.DryRun {
		return failure(contractv1.ErrConfirmation, "raw export writes plaintext; pass --yes after confirming", nil)
	}
	if format == "encrypted" && request.KeyID == "" {
		return failure(contractv1.ErrInvalidRequest, "encrypted export requires --key-id", nil)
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

	root, err := filepath.Abs(request.Path)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"path": request.Path})
	}
	root = filepath.Clean(root)
	has, err := store.HasBundle(ctx, root)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"path": request.Path})
	}
	if !has {
		return failure(contractv1.ErrBundleNotIndexed, "bundle is not indexed; run: weave ingest "+request.Path, map[string]any{
			"path": request.Path,
		})
	}
	bundle, err := loadBundleForRequest(ctx, store, root, request)
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"path": request.Path})
	}
	extensionRecords, err := store.ListExtensionData(ctx, root, sqlitestore.ExtensionDataFilter{})
	if err != nil {
		code, message := mapStorageError(err)
		return failure(code, message, map[string]any{"path": request.Path})
	}
	provider, err := e.resolveProvider(root, request.Provider)
	if err != nil {
		return failure(providerFailureCode(err), err.Error(), map[string]any{"provider": request.Provider})
	}
	if provider != nil {
		defer provider.Close()
	}

	out, err := filepath.Abs(request.Out)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"out": request.Out})
	}
	out = filepath.Clean(out)
	if overlaps(root, out) {
		return failure(contractv1.ErrInvalidRequest, "export target must not overlap the source bundle", map[string]any{
			"path": root,
			"out":  out,
		})
	}
	if request.DryRun {
		report := contractv1.ExportReport{
			Source:    root,
			Out:       out,
			Format:    format,
			Documents: len(bundle.Concepts),
			DryRun:    true,
		}
		if format == "raw" {
			report.ExtensionData = len(extensionRecords)
		} else {
			report.ExtensionDataSkipped = len(extensionRecords)
		}
		for _, concept := range bundle.Concepts {
			if concept.ContentKind == "blob" {
				report.Blobs++
				if format == "encrypted" {
					report.Documents--
				}
				continue
			}
			switch conceptPolicy(concept) {
			case contractv1.PrivacyEncrypt:
				report.Encrypted++
			case contractv1.PrivacyTokenize:
				report.Tokenized++
			case contractv1.PrivacyHash:
				report.Hashed++
			}
		}
		return success(report)
	}

	if err := preflightExportKeys(root, bundle, format, request.KeyID, provider); err != nil {
		if errors.Is(err, privacy.ErrKeyUnavailable) {
			return failure(contractv1.ErrPrivacyKey, err.Error(), map[string]any{
				"path":     request.Path,
				"key_id":   request.KeyID,
				"provider": request.Provider,
			})
		}
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}

	target := out
	temporary := ""
	if info, err := os.Stat(out); err == nil {
		if !info.IsDir() {
			return failure(contractv1.ErrInvalidRequest, "export target is not a directory", map[string]any{"out": out})
		}
		if source, hasMarker, markerErr := existingExportSource(out); markerErr != nil {
			return failure(contractv1.ErrInvalidRequest, markerErr.Error(), map[string]any{"out": out})
		} else if hasMarker && source != root && !request.Force {
			return failure(contractv1.ErrInvalidRequest, "export target contains a weave-export.json from a different source; pass --force", map[string]any{"out": out})
		}
		entries, err := os.ReadDir(out)
		if err != nil {
			return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"out": out})
		}
		if len(entries) > 0 && !request.Force {
			return failure(contractv1.ErrInvalidRequest, "export target is not empty; pass --force", map[string]any{"out": out})
		}
	} else if os.IsNotExist(err) {
		temporary = fmt.Sprintf("%s.tmp-%d", out, os.Getpid())
		target = temporary
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"out": out})
		}
	} else {
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"out": out})
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return failure(contractv1.ErrInternal, err.Error(), map[string]any{"out": out})
	}
	cleanup := func() {
		if temporary != "" {
			_ = os.RemoveAll(temporary)
		}
	}
	// Never leave an old completion marker behind while rewriting in place.
	if err := os.Remove(filepath.Join(target, "weave-export.json")); err != nil && !os.IsNotExist(err) {
		cleanup()
		return failure(contractv1.ErrInternal, err.Error(), map[string]any{"out": out})
	}

	report := contractv1.ExportReport{
		Source:    root,
		Out:       out,
		Format:    format,
		Documents: len(bundle.Concepts),
	}
	blobDocuments := make([]exportBlobMetadata, 0)
	for _, concept := range bundle.Concepts {
		// Synthetic extension documents use declared "_" namespaces or symbol
		// content kinds; they are excluded from the raw file tree.
		if concept.ContentKind == "symbol" || strings.HasPrefix(concept.ID, "_") {
			report.Documents--
			e.warn("export: synthetic document excluded from file tree: %s", concept.ID)
			continue
		}
		if concept.ContentKind == "blob" {
			report.Blobs++
			if format == "encrypted" {
				report.Documents--
				if e.Warn != nil {
					e.Warn("blob skipped in encrypted export: " + concept.ID)
				}
				continue
			}
			path, err := exportPath(target, concept.Path)
			if err != nil {
				cleanup()
				return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"concept": concept.ID})
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				cleanup()
				return failure(contractv1.ErrInternal, err.Error(), nil)
			}
			if err := os.WriteFile(path, concept.BodyBytes, 0o644); err != nil {
				cleanup()
				return failure(contractv1.ErrInternal, err.Error(), nil)
			}
			blobDocuments = append(blobDocuments, exportBlobMetadata{
				Path:            concept.Path,
				ContentKind:     concept.ContentKind,
				MediaType:       concept.MediaType,
				BodyForm:        concept.BodyForm,
				BodyCodec:       concept.BodyCodec,
				ContentHash:     concept.ContentHash,
				Size:            concept.Size,
				StoredSize:      concept.StoredSize,
				ContentMetadata: concept.ContentMetadata,
			})
			continue
		}
		body := concept.Body
		switch conceptPolicy(concept) {
		case contractv1.PrivacyEncrypt:
			report.Encrypted++
		case contractv1.PrivacyTokenize:
			report.Tokenized++
		case contractv1.PrivacyHash:
			report.Hashed++
		}

		if format == "raw" {
			if conceptPolicy(concept) == contractv1.PrivacyEncrypt {
				plain, err := privacy.DecryptBodyWith(ctx, root, body, concept.Privacy, nil, provider)
				if err != nil {
					cleanup()
					return failure(exportPrivacyCode(err), err.Error(), map[string]any{
						"concept":  concept.ID,
						"key_id":   concept.Privacy.KeyID,
						"provider": request.Provider,
					})
				}
				body = plain
			}
		} else {
			if conceptPolicy(concept) == contractv1.PrivacyEncrypt {
				plain, err := privacy.DecryptBodyWith(ctx, root, body, concept.Privacy, nil, provider)
				if err != nil {
					cleanup()
					return failure(exportPrivacyCode(err), err.Error(), map[string]any{
						"concept":  concept.ID,
						"key_id":   concept.Privacy.KeyID,
						"provider": request.Provider,
					})
				}
				body = plain
			}
			encrypted, err := privacy.Apply(root, contractv1.OkfConcept{
				Body: body,
				Privacy: &contractv1.PrivacyDirective{
					Policy:   contractv1.PrivacyEncrypt,
					Provider: "aes-256-gcm",
					KeyID:    request.KeyID,
				},
			})
			if err != nil {
				cleanup()
				return failure(exportPrivacyCode(err), err.Error(), map[string]any{
					"concept":  concept.ID,
					"key_id":   request.KeyID,
					"provider": request.Provider,
				})
			}
			body = encrypted.Body
		}

		frontmatter := make(map[string]any, len(concept.Frontmatter)+2)
		for key, value := range concept.Frontmatter {
			frontmatter[key] = value
		}
		frontmatter["keywords"] = concept.Keywords
		if format == "encrypted" {
			frontmatter["privacy"] = map[string]any{
				"policy":   "encrypt",
				"provider": "aes-256-gcm",
				"key_id":   request.KeyID,
				"encoded":  true,
			}
		}

		path, err := exportPath(target, concept.Path)
		if err != nil {
			cleanup()
			return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"concept": concept.ID})
		}
		var content string
		if concept.Origin == "inline" {
			content = renderExportDocumentExact(frontmatter, body)
		} else {
			content = renderExportDocument(frontmatter, body)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			cleanup()
			return failure(contractv1.ErrInternal, err.Error(), nil)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			cleanup()
			return failure(contractv1.ErrInternal, err.Error(), nil)
		}
	}

	if len(bundle.Index) > 0 {
		if err := os.WriteFile(filepath.Join(target, "index.md"), []byte(renderExportIndex(bundle.Index)), 0o644); err != nil {
			cleanup()
			return failure(contractv1.ErrInternal, err.Error(), nil)
		}
	}

	if format == "raw" {
		if err := writeStoredArtifacts(ctx, target, store, root); err != nil {
			cleanup()
			return failure(contractv1.ErrInternal, err.Error(), nil)
		}
	}
	if format == "raw" {
		count, err := exportExtensionData(ctx, store, root, target, extensionRecords)
		if err != nil {
			cleanup()
			return failure(contractv1.ErrInternal, err.Error(), nil)
		}
		report.ExtensionData = count
	} else if len(extensionRecords) > 0 {
		report.ExtensionDataSkipped = len(extensionRecords)
		e.warn("export: extension data is omitted from encrypted exports")
	}
	manifest := exportManifest{
		Contract:      ContractVersion,
		CLI:           CLIVersion,
		Format:        format,
		Source:        root,
		Documents:     report.Documents,
		Blobs:         report.Blobs,
		BlobDocuments: blobDocuments,
		Encrypted:     report.Encrypted,
		Tokenized:     report.Tokenized,
		Hashed:        report.Hashed,
		ExtensionData: report.ExtensionData,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		cleanup()
		return failure(contractv1.ErrInternal, err.Error(), nil)
	}
	if err := writeExportManifest(filepath.Join(target, "weave-export.json"), append(manifestJSON, '\n')); err != nil {
		cleanup()
		return failure(contractv1.ErrInternal, err.Error(), nil)
	}

	if temporary != "" {
		if err := os.Rename(temporary, out); err != nil {
			cleanup()
			return failure(contractv1.ErrInternal, err.Error(), nil)
		}
	}
	return success(report)
}

func conceptPolicy(concept contractv1.OkfConcept) contractv1.PrivacyPolicy {
	if concept.Privacy == nil {
		return contractv1.PrivacyNone
	}
	return concept.Privacy.Policy
}

type extensionDataExportManifest struct {
	V     string                    `json:"v"`
	Items []extensionDataExportItem `json:"items"`
}

type extensionDataExportItem struct {
	Extension string          `json:"extension"`
	DocID     string          `json:"doc_id"`
	Key       string          `json:"key"`
	MediaType string          `json:"media_type,omitempty"`
	Size      int64           `json:"size"`
	SHA256    string          `json:"sha256"`
	Metadata  json.RawMessage `json:"metadata,omitempty"`
}

func exportExtensionData(
	ctx context.Context,
	store *sqlitestore.Store,
	root string,
	target string,
	records []sqlitestore.ExtensionDataRecord,
) (int, error) {
	if len(records) == 0 {
		return 0, nil
	}
	base := filepath.Join(target, "_extensions")
	manifest := extensionDataExportManifest{
		V:     "weave.extension-data/v1",
		Items: make([]extensionDataExportItem, 0, len(records)),
	}
	for _, record := range records {
		data, _, err := store.ReadExtensionData(ctx, root, record.Extension, record.DocID, record.Key)
		if err != nil {
			return 0, err
		}
		path := filepath.Join(base, record.Extension, filepath.FromSlash(record.Key))
		relative, err := filepath.Rel(base, path)
		if err != nil || strings.HasPrefix(relative, "..") || filepath.IsAbs(relative) {
			return 0, fmt.Errorf("invalid extension data key %q", record.Key)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return 0, err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return 0, err
		}
		manifest.Items = append(manifest.Items, extensionDataExportItem{
			Extension: record.Extension,
			DocID:     record.DocID,
			Key:       record.Key,
			MediaType: record.MediaType,
			Size:      record.Size,
			SHA256:    record.SHA256,
			Metadata:  record.Metadata,
		})
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(filepath.Join(base, "manifest.json"), append(encoded, '\n'), 0o644); err != nil {
		return 0, err
	}
	return len(records), nil
}

func preflightExportKeys(root string, bundle *contractv1.Bundle, format, keyID string, provider privacy.Provider) error {
	if format == "encrypted" {
		if _, err := privacy.ResolveKey(root, keyID); err != nil {
			return err
		}
	}
	for _, concept := range bundle.Concepts {
		policy := conceptPolicy(concept)
		if policy != contractv1.PrivacyEncrypt && policy != contractv1.PrivacyMixed {
			continue
		}
		if concept.Privacy == nil || concept.Privacy.KeyID == "" {
			continue
		}
		if concept.Privacy.ProviderName != "" {
			resolved := provider
			if resolved == nil || resolved.Name() != concept.Privacy.ProviderName {
				var err error
				resolved, err = privacy.ResolveProvider(root, concept.Privacy.ProviderName)
				if err != nil {
					return err
				}
				defer resolved.Close()
			}
			capabilities, err := resolved.Capabilities(context.Background())
			if err != nil {
				return err
			}
			if len(capabilities.KeyIDs) > 0 && !slices.Contains(capabilities.KeyIDs, concept.Privacy.KeyID) {
				return fmt.Errorf("%w: %s key %s", privacy.ErrKeyUnavailable, resolved.Name(), concept.Privacy.KeyID)
			}
			continue
		}
		if _, err := privacy.ResolveKey(root, concept.Privacy.KeyID); err != nil {
			return err
		}
	}
	return nil
}

func exportPrivacyCode(err error) contractv1.ErrorCode {
	switch {
	case errors.Is(err, privacy.ErrKeyUnavailable):
		return contractv1.ErrPrivacyKey
	case errors.Is(err, privacy.ErrDecrypt):
		return contractv1.ErrPrivacyDecrypt
	case errors.Is(err, privacy.ErrProvider):
		return contractv1.ErrPrivacyProvider
	default:
		return contractv1.ErrInvalidRequest
	}
}

func overlaps(root, out string) bool {
	rootWithSeparator := root + string(os.PathSeparator)
	outWithSeparator := out + string(os.PathSeparator)
	return root == out ||
		strings.HasPrefix(outWithSeparator, rootWithSeparator) ||
		strings.HasPrefix(rootWithSeparator, outWithSeparator)
}

func exportPath(target, conceptPath string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(conceptPath))
	if clean == "." || filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("invalid concept path %q", conceptPath)
	}
	return filepath.Join(target, clean), nil
}

func renderExportDocument(frontmatter map[string]any, body string) string {
	content := renderExportDocumentExact(frontmatter, "")
	var builder strings.Builder
	builder.WriteString(content)
	if !strings.HasPrefix(body, "\n") {
		builder.WriteString("\n")
	}
	builder.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		builder.WriteString("\n")
	}
	return builder.String()
}

func renderExportDocumentExact(frontmatter map[string]any, body string) string {
	var builder strings.Builder
	builder.WriteString("---\n")
	keys := make([]string, 0, len(frontmatter))
	for key := range frontmatter {
		keys = append(keys, key)
	}
	sortStrings(keys)
	for _, key := range keys {
		writeYAMLValue(&builder, key, frontmatter[key])
	}
	builder.WriteString("---\n")
	builder.WriteString(body)
	return builder.String()
}

func writeYAMLValue(builder *strings.Builder, key string, value any) {
	writeYAMLKeyValue(builder, "", key, value)
}

func writeYAMLKeyValue(builder *strings.Builder, indent, key string, value any) {
	switch typed := value.(type) {
	case map[string]any:
		if len(typed) == 0 {
			fmt.Fprintf(builder, "%s%s: {}\n", indent, key)
			return
		}
		fmt.Fprintf(builder, "%s%s:\n", indent, key)
		writeYAMLMapping(builder, indent+"  ", typed)
	case []string:
		items := make([]any, len(typed))
		for index, item := range typed {
			items[index] = item
		}
		writeYAMLSequenceKey(builder, indent, key, items)
	case []any:
		writeYAMLSequenceKey(builder, indent, key, typed)
	default:
		fmt.Fprintf(builder, "%s%s: %s\n", indent, key, yamlScalar(value))
	}
}

func writeYAMLMapping(builder *strings.Builder, indent string, value map[string]any) {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	sortStrings(keys)
	for _, key := range keys {
		writeYAMLKeyValue(builder, indent, key, value[key])
	}
}

func writeYAMLSequenceKey(builder *strings.Builder, indent, key string, items []any) {
	if len(items) == 0 {
		fmt.Fprintf(builder, "%s%s: []\n", indent, key)
		return
	}
	fmt.Fprintf(builder, "%s%s:\n", indent, key)
	writeYAMLSequence(builder, indent+"  ", items)
}

func writeYAMLSequence(builder *strings.Builder, indent string, items []any) {
	for _, item := range items {
		switch typed := item.(type) {
		case map[string]any:
			if len(typed) == 0 {
				fmt.Fprintf(builder, "%s- {}\n", indent)
				continue
			}
			fmt.Fprintf(builder, "%s-\n", indent)
			writeYAMLMapping(builder, indent+"  ", typed)
		case []any:
			if len(typed) == 0 {
				fmt.Fprintf(builder, "%s- []\n", indent)
				continue
			}
			fmt.Fprintf(builder, "%s-\n", indent)
			writeYAMLSequence(builder, indent+"  ", typed)
		case []string:
			if len(typed) == 0 {
				fmt.Fprintf(builder, "%s- []\n", indent)
				continue
			}
			items := make([]any, len(typed))
			for index, entry := range typed {
				items[index] = entry
			}
			fmt.Fprintf(builder, "%s-\n", indent)
			writeYAMLSequence(builder, indent+"  ", items)
		default:
			fmt.Fprintf(builder, "%s- %s\n", indent, yamlScalar(item))
		}
	}
}

func yamlScalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		return fmt.Sprintf("%q", typed)
	case bool:
		return fmt.Sprintf("%t", typed)
	case float64:
		return fmt.Sprintf("%v", typed)
	case float32:
		return fmt.Sprintf("%v", typed)
	case int:
		return fmt.Sprintf("%d", typed)
	case int64:
		return fmt.Sprintf("%d", typed)
	case json.Number:
		return string(typed)
	default:
		return fmt.Sprintf("%q", fmt.Sprint(typed))
	}
}

func writeExportManifest(path string, data []byte) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), ".weave-export-manifest-*")
	if err != nil {
		return err
	}
	name := temporary.Name()
	defer os.Remove(name)
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Chmod(0o644); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func renderExportIndex(entries []contractv1.IndexEntry) string {
	var builder strings.Builder
	builder.WriteString("# Index\n\n")
	for _, entry := range entries {
		fmt.Fprintf(&builder, "- [%s](%s)", entry.Title, entry.Target)
		if entry.Description != nil {
			fmt.Fprintf(&builder, " — %s", *entry.Description)
		}
		builder.WriteString("\n")
	}
	return builder.String()
}

func sortStrings(values []string) {
	for index := 1; index < len(values); index++ {
		for position := index; position > 0 && values[position] < values[position-1]; position-- {
			values[position], values[position-1] = values[position-1], values[position]
		}
	}
}
