package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func derivedIndexIncompleteError(root string) error {
	return fmt.Errorf("%w: bundle %s; run: weave rebuild %s", ErrIndexIncomplete, root, root)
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
