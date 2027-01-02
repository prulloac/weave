// Package sqlite implements Kumonosu's persistent bundle storage.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
	_ "modernc.org/sqlite/vec"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/privacy"
)

var (
	// ErrBundleNotIndexed is returned when a bundle is absent from the database.
	ErrBundleNotIndexed = errors.New("bundle not indexed")
	// ErrIndexIncomplete is returned when an indexed bundle's persisted
	// derived structures are missing, outdated or incomplete and must be rebuilt.
	ErrIndexIncomplete = errors.New("bundle derived index incomplete")
)

// Store is a bundle-scoped SQLite index.
type Store struct {
	db        *sql.DB
	path      string
	Tokenizer *Tokenizer
}

// LoadOptions controls body decoders while loading a stored bundle.
type LoadOptions struct {
	Timeout time.Duration
}

// IngestOptions controls how a bundle is stored.
type IngestOptions struct {
	Mode       string   // strict | permissive
	Codec      string   // zstd | none | <name>
	CodecSet   bool     // --codec was explicitly provided
	AssetTypes []string // resolved blob filter
	Enricher   Enricher
	Embedder   Embedder
	Tokenizer  *Tokenizer
	Provider   privacy.Provider
	Artifacts  []ArtifactRecord
	// RelationDefaults are active extension default traversal kinds.
	RelationDefaults []string
	Timeout          time.Duration
}

// SyncOptions controls incremental synchronization.
type SyncOptions struct {
	Mode       string // empty keeps the stored mode
	Codec      string // zstd | none | <name> | empty inherits per row
	CodecSet   bool
	AssetTypes []string
	NoAssets   bool
	Enricher   Enricher
	Embedder   Embedder
	Tokenizer  *Tokenizer
	Provider   privacy.Provider
	Timeout    time.Duration
	// ProjectConcepts are precomputed code, symbol and external documents.
	ProjectConcepts []contractv1.OkfConcept
	// Artifacts replaces stored extension artifacts when ArtifactsSet is true.
	Artifacts    []ArtifactRecord
	ArtifactsSet bool
	// RelationDefaults replaces stored extension defaults when RelationDefaultsSet is true.
	RelationDefaults    []string
	RelationDefaultsSet bool
	// ValidateBundle checks the freshly parsed bundle before any write begins.
	// The bool reports whether the effective mode is permissive. A non-nil
	// error aborts Sync without changing the index.
	ValidateBundle func(*contractv1.Bundle, bool) error
}

// DefaultPath returns the default user database path, falling back to the legacy
// ~/.weave/index.db path if it exists and ~/.kumonosu/index.db does not.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	primary := filepath.Join(home, ".kumonosu", "index.db")
	if _, err := os.Stat(primary); err == nil {
		return primary, nil
	}
	legacy := filepath.Join(home, ".weave", "index.db")
	if _, err := os.Stat(legacy); err == nil {
		return legacy, nil
	}
	return primary, nil
}

// ExpandPath expands a leading ~ to the user home directory.
func ExpandPath(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if path == "~" {
			return home, nil
		}
		return filepath.Join(home, path[2:]), nil
	}
	return path, nil
}

// Open opens or creates the database and verifies the schema version.
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("database path is required")
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
	}
	return retryBusyStore(func() (*Store, error) {
		return openStore(path)
	})
}

func openStore(path string) (*Store, error) {
	db, err := openConnection(path)
	if err != nil {
		return nil, err
	}

	version, err := userVersion(db)
	if err != nil {
		db.Close()
		return nil, err
	}
	switch {
	case version == 0:
		if err := createSchema(db); err != nil {
			db.Close()
			return nil, err
		}
		if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
			db.Close()
			return nil, err
		}
	case version > schemaVersion:
		db.Close()
		return nil, fmt.Errorf("unsupported database schema version %d", version)
	case version < schemaVersion:
		for _, migration := range migrations {
			if version >= migration.version {
				continue
			}
			if err := migration.apply(db); err != nil {
				db.Close()
				return nil, fmt.Errorf("migrate schema to v%d: %w", migration.version, err)
			}
		}
		if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
			db.Close()
			return nil, err
		}
	}

	if version == schemaVersion {
		if err := ensureExtensionTables(db); err != nil {
			db.Close()
			return nil, err
		}
	}

	return &Store{db: db, path: path}, nil
}

func ensureExtensionTables(db *sql.DB) error {
	_, err := db.Exec(`
CREATE TABLE IF NOT EXISTS extension_artifacts (
    bundle_root TEXT NOT NULL,
    path TEXT NOT NULL,
    media_type TEXT NOT NULL DEFAULT 'application/json',
    content_json TEXT NOT NULL DEFAULT 'null',
    PRIMARY KEY (bundle_root, path)
);
CREATE TABLE IF NOT EXISTS extension_relations (
    bundle_root TEXT NOT NULL,
    kind TEXT NOT NULL,
    is_default INTEGER NOT NULL DEFAULT 0,
    extension TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (bundle_root, kind)
);`)
	return err
}

// OpenExisting opens an existing database without creating one.
func OpenExisting(path string) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("database path is required")
	}
	if path != ":memory:" {
		if _, err := os.Stat(path); err != nil {
			return nil, err
		}
	}
	return retryBusyStore(func() (*Store, error) {
		return openExistingStore(path)
	})
}

func openExistingStore(path string) (*Store, error) {
	db, err := openConnection(path)
	if err != nil {
		return nil, err
	}
	version, err := userVersion(db)
	if err != nil {
		db.Close()
		return nil, err
	}
	if version != schemaVersion {
		db.Close()
		return nil, fmt.Errorf("unsupported database schema version %d", version)
	}
	return &Store{db: db, path: path}, nil
}

func retryBusyStore(open func() (*Store, error)) (*Store, error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		store, err := open()
		if err == nil {
			return store, nil
		}
		if !isSQLiteBusy(err) || time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func isSQLiteBusy(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "SQLITE_BUSY") || strings.Contains(message, "database is locked")
}

func openConnection(path string) (*sql.DB, error) {
	dsn := path
	if path != ":memory:" {
		separator := "?"
		if strings.Contains(path, "?") {
			separator = "&"
		}
		dsn = path + separator + "_txlock=immediate&_busy_timeout=5000"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA foreign_keys=ON",
		"PRAGMA busy_timeout=5000",
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("pragma %s: %w", pragma, err)
		}
	}
	return db, nil
}

// Path returns the path supplied when the store was opened.
func (s *Store) Path() string { return s.path }

// Close closes the database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Ingest replaces one bundle's stored rows in a single transaction.

func normalizeRoot(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("bundle root is required")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	return filepath.Clean(absolute), nil
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (s *Store) storedSyntheticCount(ctx context.Context, root, mode string) int {
	if mode != "permissive" {
		return 0
	}
	var data string
	if err := s.db.QueryRowContext(ctx, "SELECT validation_json FROM bundles WHERE bundle_root = ?", root).Scan(&data); err != nil {
		return 0
	}
	var validation contractv1.Validation
	if json.Unmarshal([]byte(data), &validation) != nil {
		return 0
	}
	count := 0
	for _, concept := range validation.Concepts {
		if !concept.HasFrontmatter || !concept.HasType || !concept.HasKeywords {
			count++
		}
	}
	return count
}

func syntheticCount(bundle *contractv1.Bundle, mode string) int {
	if mode != "permissive" {
		return 0
	}
	count := 0
	for _, validation := range bundle.Validation.Concepts {
		if !validation.HasFrontmatter || !validation.HasType || !validation.HasKeywords {
			count++
		}
	}
	return count
}

func warningCount(bundle *contractv1.Bundle) int {
	count := len(bundle.Validation.Warnings)
	for _, validation := range bundle.Validation.Concepts {
		count += len(validation.Warnings)
	}
	return count
}

func errorCount(bundle *contractv1.Bundle, mode string) int {
	if mode == "permissive" {
		return 0
	}
	count := 0
	for _, validation := range bundle.Validation.Concepts {
		if !validation.HasFrontmatter || !validation.HasType || !validation.HasKeywords {
			count++
		}
	}
	return count
}
