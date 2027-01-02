package privacy

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

type securityFile struct {
	Keys map[string]any `yaml:"keys"`
}

type securityFileCacheEntry struct {
	modTime time.Time
	size    int64
	keys    map[string]string
	err     error
}

type securityFileCache struct {
	mu      sync.Mutex
	entries map[string]securityFileCacheEntry
}

// securityFileCacheLimit bounds retained parsed key files in long-lived
// processes. Entries are cheap to rebuild from disk.
const securityFileCacheLimit = 32

var securityKeysCache = securityFileCache{
	entries: make(map[string]securityFileCacheEntry),
}

// ResolveKey resolves one key id from the environment or the bundle's
// .kumonosu/security.yaml. The returned material is never logged.
func ResolveKey(root, keyID string) ([]byte, error) {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return nil, fmt.Errorf("%w: missing key id", ErrKeyUnavailable)
	}
	if value, ok := os.LookupEnv("KUMONOSU_KEY_" + normalizeKeyID(keyID)); ok && strings.TrimSpace(value) != "" {
		return deriveKey(value), nil
	}
	keys, err := loadSecurityFile(root)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{keyID, normalizeKeyID(keyID)} {
		if material := keys[name]; material != "" {
			return deriveKey(material), nil
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrKeyUnavailable, keyID)
}

// HasKey reports whether a key id resolves without returning material.
func HasKey(root, keyID string) bool {
	_, err := ResolveKey(root, keyID)
	return err == nil
}

// SecurityFileWarning reports an overly permissive security file.
func SecurityFileWarning(root string) string {
	path := filepath.Join(root, ".kumonosu", "security.yaml")
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if info.Mode().Perm()&0o077 != 0 {
		return CodeKeyFileInsecure
	}
	return ""
}

func loadSecurityFile(root string) (map[string]string, error) {
	path := filepath.Join(root, ".kumonosu", "security.yaml")
	cacheKey := canonicalSecurityPath(root)
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			deleteSecurityFileCache(cacheKey)
			return nil, nil
		}
		return nil, fmt.Errorf("%w: %s", ErrKeyUnavailable, path)
	}

	securityKeysCache.mu.Lock()
	defer securityKeysCache.mu.Unlock()
	if entry, ok := securityKeysCache.entries[cacheKey]; ok &&
		entry.modTime.Equal(info.ModTime()) && entry.size == info.Size() {
		return entry.keys, entry.err
	}

	entry, cacheable := readSecurityFileEntry(path, info)
	if !cacheable {
		delete(securityKeysCache.entries, cacheKey)
		return entry.keys, entry.err
	}
	if len(securityKeysCache.entries) >= securityFileCacheLimit {
		for existing := range securityKeysCache.entries {
			delete(securityKeysCache.entries, existing)
			break
		}
	}
	securityKeysCache.entries[cacheKey] = entry
	return entry.keys, entry.err
}

func readSecurityFileEntry(path string, info os.FileInfo) (securityFileCacheEntry, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return securityFileCacheEntry{}, false
		}
		return securityFileCacheEntry{
			modTime: info.ModTime(),
			size:    info.Size(),
			err:     fmt.Errorf("%w: %s", ErrKeyUnavailable, path),
		}, false
	}
	var file securityFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return securityFileCacheEntry{
			modTime: info.ModTime(),
			size:    info.Size(),
			err:     fmt.Errorf("%w: %s: %v", ErrKeyUnavailable, path, err),
		}, true
	}
	keys := make(map[string]string, len(file.Keys))
	for name, value := range file.Keys {
		if material := keyValue(value); material != "" {
			keys[name] = material
		}
	}
	return securityFileCacheEntry{
		modTime: info.ModTime(),
		size:    info.Size(),
		keys:    keys,
	}, true
}

func deleteSecurityFileCache(cacheKey string) {
	securityKeysCache.mu.Lock()
	delete(securityKeysCache.entries, cacheKey)
	securityKeysCache.mu.Unlock()
}

func canonicalSecurityPath(root string) string {
	if absolute, err := filepath.Abs(root); err == nil {
		root = absolute
	} else {
		root = filepath.Clean(root)
	}
	return filepath.Join(root, ".kumonosu", "security.yaml")
}

func keyValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case map[string]any:
		if nested, ok := typed["value"].(string); ok {
			return nested
		}
	}
	return ""
}

func normalizeKeyID(keyID string) string {
	upper := strings.ToUpper(keyID)
	var builder strings.Builder
	for _, char := range upper {
		switch {
		case char >= 'A' && char <= 'Z', char >= '0' && char <= '9':
			builder.WriteRune(char)
		default:
			builder.WriteByte('_')
		}
	}
	return builder.String()
}

func deriveKey(value string) []byte {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) == 64 {
		if decoded, err := hex.DecodeString(trimmed); err == nil && len(decoded) == 32 {
			return decoded
		}
	}
	if decoded, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(decoded) == 32 {
		return decoded
	}
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}
