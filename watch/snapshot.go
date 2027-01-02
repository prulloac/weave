package watch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"github.com/prulloac/kumonosu/engine/assets"
)

func snapshotBundle(ctx context.Context, root string, assetTypes []string) (map[string]string, error) {
	snapshot := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && ignoredDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if ignoredFile(entry.Name()) || !isMarkdownFile(entry.Name()) {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		snapshot[filepath.ToSlash(relative)] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(assetTypes) > 0 {
		scanned, err := assets.Scan(ctx, root, assets.Filter{Types: assetTypes})
		if err != nil {
			return nil, err
		}
		for _, concept := range scanned.Concepts {
			sum := sha256.Sum256(concept.BodyBytes)
			snapshot[concept.Path] = hex.EncodeToString(sum[:])
		}
	}
	return snapshot, nil
}

func isMarkdownFile(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), ".md")
}

func ignoredDir(name string) bool {
	switch name {
	case ".git", "node_modules", ".kumonosu":
		return true
	default:
		return strings.HasPrefix(name, ".") && name != "."
	}
}

func ignoredFile(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	return strings.HasSuffix(name, "~") ||
		strings.HasSuffix(name, ".tmp") ||
		strings.HasSuffix(name, ".swp") ||
		strings.HasSuffix(name, ".swo")
}

func hasIgnoredComponent(relativeSlash string) bool {
	if relativeSlash == "" || relativeSlash == "." {
		return false
	}
	for _, part := range strings.Split(relativeSlash, "/") {
		if ignoredDir(part) {
			return true
		}
	}
	return false
}

func eligibleFile(name string, assetTypes []string) bool {
	if ignoredFile(name) {
		return false
	}
	if isMarkdownFile(name) {
		return true
	}
	if len(assetTypes) == 0 {
		return false
	}
	mediaType := assets.MediaTypeForExtension(filepath.Ext(name))
	if mediaType == "" {
		// Unknown extensions may still be matched by content sniffing during
		// snapshotting; allow the snapshot to decide so it never triggers a
		// sync unless the eligible snapshot actually changes.
		return true
	}
	return (assets.Filter{Types: assetTypes}).Matches(mediaType)
}

func equalSnapshots(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for path, hash := range left {
		if right[path] != hash {
			return false
		}
	}
	return true
}
