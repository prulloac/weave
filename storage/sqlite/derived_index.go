package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// BundleState is the committed state of one persisted bundle used for cache
// identity and coherence validation.
type BundleState struct {
	Root                string
	Generation          int64
	DerivedIndexVersion int
	Tokenizer           TokenizerIdentity
	SchemaVersion       int
}

func bundleStateFrom(ctx context.Context, q queryer, root string) (BundleState, error) {
	state := BundleState{Root: root, SchemaVersion: schemaVersion}
	err := q.QueryRowContext(ctx, `
		SELECT generation, derived_index_version, tokenizer_name, tokenizer_version,
		       tokenizer_cache_key, tokenizer_id
		FROM bundles WHERE bundle_root = ?`, root).Scan(
		&state.Generation, &state.DerivedIndexVersion, &state.Tokenizer.Name,
		&state.Tokenizer.Version, &state.Tokenizer.CacheKey, &state.Tokenizer.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return BundleState{}, ErrBundleNotIndexed
	}
	if err != nil {
		return BundleState{}, err
	}
	return state, nil
}

// BundleState returns the committed generation, derived-index marker,
// tokenizer identity and schema version for one indexed bundle.
func (s *Store) BundleState(ctx context.Context, bundleRoot string) (BundleState, error) {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return BundleState{}, err
	}
	return bundleStateFrom(ctx, s.db, root)
}

func derivedIndexIncompleteError(root string) error {
	return fmt.Errorf("%w: bundle %s; run: kumonosu rebuild %s", ErrIndexIncomplete, root, root)
}

func requireCurrentDerivedIndex(ctx context.Context, q queryer, root string) error {
	var version int
	err := q.QueryRowContext(ctx,
		"SELECT derived_index_version FROM bundles WHERE bundle_root = ?", root).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrBundleNotIndexed
	}
	if err != nil {
		return err
	}
	if version != DerivedIndexVersion {
		return derivedIndexIncompleteError(root)
	}
	return nil
}

// bumpBundleGenerationTx increments a bundle's committed generation inside the
// caller's write transaction. A no-op write must not call it.
func bumpBundleGenerationTx(ctx context.Context, tx *sql.Tx, root string) error {
	_, err := tx.ExecContext(ctx,
		"UPDATE bundles SET generation = generation + 1 WHERE bundle_root = ?", root)
	return err
}

// CheckDerivedIndex verifies that a bundle row exists and was written with the
// current derived-index version. It returns ErrBundleNotIndexed for a missing
// bundle and ErrIndexIncomplete for an outdated or incomplete derived index.
func (s *Store) CheckDerivedIndex(ctx context.Context, bundleRoot string) error {
	root, err := normalizeRoot(bundleRoot)
	if err != nil {
		return err
	}
	return requireCurrentDerivedIndex(ctx, s.db, root)
}
