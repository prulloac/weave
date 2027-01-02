package operations

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/okf"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

const (
	maxStoreContentBytes     = 1 << 20
	maxStoreFrontmatterBytes = 64 << 10
)

var (
	storeSegmentPattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	storeReservedFirstSegments = map[string]bool{
		".kumonosu":       true,
		".git":         true,
		"node_modules": true,
		"_extensions":  true,
	}
	storeReservedFrontmatterKeys = map[string]bool{
		"type":        true,
		"keywords":    true,
		"title":       true,
		"description": true,
		"tags":        true,
		"status":      true,
		"id":          true,
		"path":        true,
		"file_path":   true,
		"origin":      true,
		"privacy":     true,
	}
)

func (e *Executor) store(ctx context.Context, request contractv1.OperationRequest) any {
	if len(request.Sources) > 0 || request.WorkspaceRoot != "" {
		return failure(contractv1.ErrInvalidRequest, "store does not support workspace or source targets", map[string]any{
			"op": request.Op,
		})
	}
	if strings.TrimSpace(request.Path) == "" {
		return failure(contractv1.ErrInvalidRequest, "path is required for this operation", map[string]any{
			"op": request.Op,
		})
	}
	if request.Content == nil {
		return failure(contractv1.ErrInvalidRequest, "content is required", nil)
	}
	content := *request.Content
	if !utf8.ValidString(content) {
		return failure(contractv1.ErrInvalidRequest, "content must be valid UTF-8", nil)
	}
	if len(content) > maxStoreContentBytes {
		return failure(contractv1.ErrInvalidRequest, "content exceeds the 1 MiB limit", map[string]any{
			"bytes": len(content),
		})
	}
	isUINote := request.Scope != "" || request.DocWorkspaceRoot != "" ||
		request.SourceType != "" || request.SourceURI != "" || request.Sensitive != nil
	if request.Scope != "" && request.Scope != "global" && request.Scope != "workspace" {
		return failure(contractv1.ErrInvalidRequest, "scope must be 'global' or 'workspace'", nil)
	}
	if request.Scope == "workspace" && strings.TrimSpace(request.DocWorkspaceRoot) == "" {
		return failure(contractv1.ErrInvalidRequest, "workspace_root is required when scope is 'workspace'", nil)
	}
	storeType := request.Type
	if strings.TrimSpace(storeType) == "" {
		if isUINote {
			storeType = "note"
		} else {
			return failure(contractv1.ErrInvalidRequest, "type is required", nil)
		}
	}
	keywords := request.Keywords
	if len(keywords) == 0 {
		if isUINote {
			if len(request.Tags) > 0 {
				keywords = append([]string{}, request.Tags...)
			} else {
				keywords = []string{storeType}
			}
		} else {
			return failure(contractv1.ErrInvalidRequest, "keywords must contain at least one item", nil)
		}
	}
	for _, keyword := range keywords {
		if strings.TrimSpace(keyword) == "" {
			return failure(contractv1.ErrInvalidRequest, "keywords must be non-empty strings", nil)
		}
	}
	for _, tag := range request.Tags {
		if strings.TrimSpace(tag) == "" {
			return failure(contractv1.ErrInvalidRequest, "tags must be non-empty strings", nil)
		}
	}
	var status *contractv1.ConceptStatus
	if request.Status != "" {
		value := contractv1.ConceptStatus(request.Status)
		switch value {
		case contractv1.StatusDraft, contractv1.StatusStable, contractv1.StatusDeprecated:
			status = &value
		default:
			return failure(contractv1.ErrInvalidRequest, "status must be draft, stable or deprecated", map[string]any{
				"status": request.Status,
			})
		}
	}
	extra, err := parseStoreFrontmatter(request.Frontmatter)
	if err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), nil)
	}

	id := request.ID
	if id == "" {
		id = generateStoreID(storeType, request.Title, content)
	} else if err := validateStoreID(id); err != nil {
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"id": id})
	}

	root, err := expandedAbsoluteRoot(request.Path)
	if err != nil {
		return failure(contractv1.ErrInvalidRoot, "invalid bundle root: "+err.Error(), map[string]any{"path": request.Path})
	}
	if info, err := os.Stat(root); err == nil {
		if !info.IsDir() {
			return failure(contractv1.ErrInvalidRoot, "bundle root is not a directory: "+root, map[string]any{"path": root})
		}
	} else if errors.Is(err, os.ErrNotExist) {
		// The bundle root does not need to exist.
	} else if errors.Is(err, os.ErrPermission) {
		return failure(contractv1.ErrPermissionDenied, "permission denied: "+err.Error(), map[string]any{"path": root})
	} else {
		return failure(contractv1.ErrInvalidRoot, "cannot inspect bundle root: "+err.Error(), map[string]any{"path": root})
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

	existingIDs := map[string]bool{id: true}
	hasBundle, err := store.HasBundle(ctx, root)
	if err != nil {
		return storeFailure(err, map[string]any{"path": root, "db": dbPath})
	}
	if hasBundle {
		existing, err := loadBundleForRequest(ctx, store, root, request)
		if err != nil {
			return storeFailure(err, map[string]any{"path": root, "db": dbPath})
		}
		for _, concept := range existing.Concepts {
			existingIDs[concept.ID] = true
		}
	}

	conceptPath := id + ".md"
	links := okf.ExtractLinks(content)
	dir := path.Dir(conceptPath)
	for index := range links {
		okf.ResolveLink(&links[index], dir)
		if links[index].Resolved == nil {
			continue
		}
		target := strings.TrimSuffix(*links[index].Resolved, ".md")
		links[index].ResolvesInBundle = existingIDs[target]
	}

	frontmatter := make(map[string]any, len(extra)+6)
	for key, value := range extra {
		frontmatter[key] = value
	}
	frontmatter["type"] = storeType
	frontmatter["keywords"] = append([]string{}, keywords...)
	var title *string
	if request.Title != nil {
		value := *request.Title
		title = &value
		frontmatter["title"] = value
	}
	var description *string
	if request.Description != nil {
		value := *request.Description
		description = &value
		frontmatter["description"] = value
	}
	var tags []string
	if request.Tags != nil {
		tags = append([]string{}, request.Tags...)
		frontmatter["tags"] = tags
	}
	if status != nil {
		frontmatter["status"] = string(*status)
	}

	concept := contractv1.OkfConcept{
		ID:               id,
		Path:             conceptPath,
		Origin:           "inline",
		Frontmatter:      frontmatter,
		Scope:            request.Scope,
		DocWorkspaceRoot: request.DocWorkspaceRoot,
		SourceType:       request.SourceType,
		SourceURI:        request.SourceURI,
		Sensitive:        request.Sensitive,
		Type:             storeType,
		Keywords:         append([]string{}, request.Keywords...),
		Title:            title,
		Description:      description,
		Tags:             tags,
		Status:           status,
		Body:             content,
		Links:            links,
	}
	result, err := store.StoreInline(ctx, root, concept)
	if err != nil {
		return storeFailure(err, map[string]any{"path": root, "db": dbPath})
	}
	e.invalidateBundle(dbPath, root)
	return success(result)
}

func parseStoreFrontmatter(raw json.RawMessage) (map[string]any, error) {
	if raw == nil {
		return map[string]any{}, nil
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("frontmatter must be a JSON object")
	}
	if len(raw) > maxStoreFrontmatterBytes {
		return nil, errors.New("frontmatter exceeds the 64 KiB limit")
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("frontmatter must be a valid JSON object: %v", err)
	}
	object, ok := decoded.(map[string]any)
	if !ok {
		return nil, errors.New("frontmatter must be a JSON object")
	}
	for key := range object {
		if storeReservedFrontmatterKeys[key] {
			return nil, fmt.Errorf("frontmatter key %q is reserved", key)
		}
	}
	encoded, err := json.Marshal(object)
	if err != nil {
		return nil, fmt.Errorf("frontmatter must be a valid JSON object: %v", err)
	}
	if len(encoded) > maxStoreFrontmatterBytes {
		return nil, errors.New("frontmatter exceeds the 64 KiB limit")
	}
	return object, nil
}

func validateStoreID(id string) error {
	if len(id) == 0 || len(id) > 255 {
		return errors.New("id must be 1 to 255 bytes")
	}
	if !utf8.ValidString(id) {
		return errors.New("id must be valid UTF-8")
	}
	for _, char := range id {
		if char == '\\' || char < 0x20 || char == 0x7f {
			return errors.New("id must not contain backslashes or control characters")
		}
	}
	if strings.HasPrefix(id, "/") || strings.HasSuffix(id, "/") {
		return errors.New("id must not start or end with a slash")
	}
	segments := strings.Split(id, "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return errors.New("id must not contain empty, . or .. segments")
		}
		if !storeSegmentPattern.MatchString(segment) {
			return fmt.Errorf("invalid id segment %q", segment)
		}
	}
	if strings.HasSuffix(strings.ToLower(id), ".md") {
		return errors.New("id must not end in .md")
	}
	if id == "index" {
		return errors.New("id must not be the reserved root id index")
	}
	if storeReservedFirstSegments[segments[0]] {
		return fmt.Errorf("id must not start with reserved segment %q", segments[0])
	}
	return nil
}

func generateStoreID(storeType string, title *string, content string) string {
	slugSource := storeType
	titleValue := ""
	if title != nil {
		titleValue = *title
		if strings.TrimSpace(titleValue) != "" {
			slugSource = titleValue
		}
	}
	slug := storeSlug(slugSource)
	var encoded strings.Builder
	encoded.WriteString("kumonosu-store-v1\n")
	writeLengthPrefixed(&encoded, storeType)
	writeLengthPrefixed(&encoded, titleValue)
	writeLengthPrefixed(&encoded, content)
	sum := sha256.Sum256([]byte(encoded.String()))
	hash := hex.EncodeToString(sum[:])[:12]
	return "knowledge-" + slug + "-" + hash
}

func writeLengthPrefixed(builder *strings.Builder, value string) {
	builder.WriteString(strconv.Itoa(len(value)))
	builder.WriteByte(':')
	builder.WriteString(value)
}

func storeSlug(source string) string {
	var builder strings.Builder
	pendingDash := false
	for index := 0; index < len(source); index++ {
		char := source[index]
		if char >= 'A' && char <= 'Z' {
			char = char - 'A' + 'a'
		}
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') {
			if pendingDash && builder.Len() > 0 {
				builder.WriteByte('-')
			}
			pendingDash = false
			builder.WriteByte(char)
			continue
		}
		if builder.Len() > 0 {
			pendingDash = true
		}
	}
	slug := builder.String()
	if len(slug) > 48 {
		slug = slug[:48]
	}
	slug = strings.TrimRight(slug, "-")
	if slug == "" {
		return "note"
	}
	return slug
}

func expandedAbsoluteRoot(value string) (string, error) {
	expanded, err := sqlitestore.ExpandPath(value)
	if err != nil {
		return "", err
	}
	absolute, err := filepath.Abs(expanded)
	if err != nil {
		return "", err
	}
	return filepath.Clean(absolute), nil
}

func statBundleRoot(root string) (exists bool, isDir bool, err error) {
	info, err := os.Stat(root)
	if err == nil {
		return true, info.IsDir(), nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, false, nil
	}
	return false, false, err
}

func existingBundleHasInline(ctx context.Context, dbPath, root string) bool {
	resolved, err := resolveDBPath(dbPath)
	if err != nil {
		return false
	}
	if resolved != ":memory:" {
		if _, err := os.Stat(resolved); err != nil {
			return false
		}
	}
	store, err := sqlitestore.OpenExisting(resolved)
	if err != nil {
		return false
	}
	defer store.Close()
	has, err := store.HasInlineDocuments(ctx, root)
	return err == nil && has
}

func conflictFailure(err error, details map[string]any) (any, bool) {
	var conflict *sqlitestore.DocumentIDConflictError
	if !errors.As(err, &conflict) {
		return nil, false
	}
	merged := conflict.Details()
	for key, value := range details {
		if _, exists := merged[key]; !exists {
			merged[key] = value
		}
	}
	return failure(contractv1.ErrDocumentIDConflict, conflict.Error(), merged), true
}

func storeOpenFailure(err error, dbPath, root string) any {
	if code, ok := codecErrorCode(err); ok {
		return failure(code, err.Error(), map[string]any{"db": dbPath, "path": root})
	}
	switch {
	case errors.Is(err, os.ErrPermission):
		return failure(contractv1.ErrPermissionDenied, "permission denied: "+err.Error(), map[string]any{"db": dbPath})
	case strings.Contains(err.Error(), "unsupported database schema version"):
		return failure(contractv1.ErrInvalidRequest, err.Error(), map[string]any{"db": dbPath})
	default:
		return failure(contractv1.ErrInternal, err.Error(), map[string]any{"db": dbPath, "path": root})
	}
}

func storeFailure(err error, details map[string]any) any {
	if envelope, ok := conflictFailure(err, details); ok {
		return envelope
	}
	if code, ok := codecErrorCode(err); ok {
		return failure(code, err.Error(), details)
	}
	if errors.Is(err, os.ErrPermission) {
		return failure(contractv1.ErrPermissionDenied, "permission denied: "+err.Error(), details)
	}
	return failure(contractv1.ErrInternal, err.Error(), details)
}
