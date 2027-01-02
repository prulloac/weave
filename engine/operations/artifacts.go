package operations

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/prulloac/kumonosu/engine/extensions"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func mergeArtifactRecords(groups ...[]sqlitestore.ArtifactRecord) ([]sqlitestore.ArtifactRecord, error) {
	total := 0
	seen := make(map[string]bool)
	result := make([]sqlitestore.ArtifactRecord, 0)
	for _, group := range groups {
		for _, record := range group {
			path := strings.TrimSpace(record.Path)
			clean := filepath.ToSlash(filepath.Clean(path))
			if path == "" || filepath.IsAbs(path) || strings.Contains(path, "\\") ||
				clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
				return nil, fmt.Errorf("invalid artifact path %q", record.Path)
			}
			if seen[clean] {
				return nil, fmt.Errorf("duplicate artifact path %q", record.Path)
			}
			seen[clean] = true
			total += len(record.Content)
			if total > extensions.MaxArtifactTotalBytes {
				return nil, fmt.Errorf("artifacts exceed %d total bytes", extensions.MaxArtifactTotalBytes)
			}
			result = append(result, record)
		}
	}
	return result, nil
}

func writeStoredArtifacts(ctx context.Context, target string, store *sqlitestore.Store, root string) error {
	records, err := store.ListArtifacts(ctx, root)
	if err != nil {
		return err
	}
	for _, record := range records {
		relative := filepath.ToSlash(filepath.Clean(record.Path))
		if relative == "." || relative == ".." || strings.HasPrefix(relative, "../") || filepath.IsAbs(relative) {
			return fmt.Errorf("unsafe artifact path %q", record.Path)
		}
		path := filepath.Join(target, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		content := record.Content
		if len(content) == 0 {
			content = []byte("null")
		}
		if strings.HasPrefix(record.MediaType, "application/json") && (len(content) == 0 || content[len(content)-1] != '\n') {
			content = append(content, '\n')
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return err
		}
	}
	return nil
}
