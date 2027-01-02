package operations

import (
	"context"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

// loadBundleForRequest loads a stored bundle with the request's codec timeout.
func loadBundleForRequest(
	ctx context.Context,
	store *sqlitestore.Store,
	root string,
	request contractv1.OperationRequest,
) (*contractv1.Bundle, error) {
	return store.LoadBundleWithOptions(ctx, root, sqlitestore.LoadOptions{
		Timeout: extensionTimeout(request),
	})
}
