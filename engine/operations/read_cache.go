// Package-level cache integration notes:
//
// The in-memory read cache stores only loaded *engine.Engine read models built
// from committed SQLite snapshots. Cached paths are openEngine-based bundle
// reads (parse, graph, list, show, backlinks, path, audit, relate, fuzzy
// explain and rerank search), semantic metadata lookup, applyScorerFromStore
// and export bundle loading. Every hit validates the current SQLite generation,
// schema/derived marker and tokenizer identity before serving; own writes
// invalidate affected roots and generation bumps make external commits visible.
//
// Persistent search fast paths (searchPersistent, searchKeywordStore,
// searchBM25, searchHybridBM25, explainBM25, explainHybridBM25), embedding and
// extension-data queries, write preconditions and dry-run validation remain
// direct SQLite queries and are not cached. Query responses and per-request
// decrypted projections are never cached.
package operations

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/cache"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

// engineReadCache owns the lazily created per-executor read cache. It is
// initialized on first read so zero-value Executors and write-only executors
// allocate nothing.
type engineReadCache struct {
	once  sync.Once
	cache *cache.Cache[*engine.Engine]
}

func (c *engineReadCache) get(validate cache.Validator) *cache.Cache[*engine.Engine] {
	c.once.Do(func() {
		c.cache = cache.New[*engine.Engine](cache.Options{Validate: validate})
	})
	return c.cache
}

func (e *Executor) engineCache() *cache.Cache[*engine.Engine] {
	return e.readCache.get(e.validateCachedEngine)
}

func canonicalDBIdentity(path string) string {
	if path == ":memory:" || strings.TrimSpace(path) == "" {
		return path
	}
	if expanded, err := sqlitestore.ExpandPath(path); err == nil {
		path = expanded
	}
	if absolute, err := filepath.Abs(path); err == nil {
		return filepath.Clean(absolute)
	}
	return filepath.Clean(path)
}

func canonicalBundleRoot(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	if absolute, err := filepath.Abs(path); err == nil {
		return filepath.Clean(absolute)
	}
	return filepath.Clean(path)
}

func requestSourceAlias(request contractv1.OperationRequest) string {
	if request.Source != nil {
		return request.Source.Alias
	}
	return ""
}

func tokenizerIdentityKey(identity sqlitestore.TokenizerIdentity) string {
	return identity.Name + "\x00" + identity.Version + "\x00" + identity.CacheKey + "\x00" + identity.ID
}

func generationKey(generation int64) string {
	return strconv.FormatInt(generation, 10)
}

func engineCacheKey(dbIdentity, root, alias string, state sqlitestore.BundleState) cache.Key {
	return cache.Key{
		DBIdentity:          dbIdentity,
		BundleRoot:          root,
		SourceAlias:         alias,
		SchemaVersion:       state.SchemaVersion,
		DerivedIndexVersion: state.DerivedIndexVersion,
		TokenizerIdentity:   tokenizerIdentityKey(state.Tokenizer),
		Generation:          generationKey(state.Generation),
	}
}

// validateCachedEngine re-reads committed SQLite state for the key's database
// and bundle. Any generation, marker, tokenizer or schema change invalidates
// the entry, including commits made by other processes.
func (e *Executor) validateCachedEngine(key cache.Key) bool {
	store, err := sqlitestore.OpenExisting(key.DBIdentity)
	if err != nil {
		return false
	}
	defer store.Close()
	state, err := store.BundleState(context.Background(), key.BundleRoot)
	if err != nil {
		return false
	}
	if state.SchemaVersion != key.SchemaVersion ||
		state.DerivedIndexVersion != key.DerivedIndexVersion ||
		state.DerivedIndexVersion != sqlitestore.DerivedIndexVersion {
		return false
	}
	if tokenizerIdentityKey(state.Tokenizer) != key.TokenizerIdentity {
		return false
	}
	return generationKey(state.Generation) == key.Generation
}

// loadCachedEngine loads a persisted bundle read model through the executor
// cache. A hit is validated against committed SQLite state before it is
// served; a miss or stale entry loads one consistent SQLite snapshot. There is
// no Markdown fallback.
func (e *Executor) loadCachedEngine(
	ctx context.Context,
	store *sqlitestore.Store,
	dbPath string,
	root string,
	request contractv1.OperationRequest,
) (*engine.Engine, error) {
	dbIdentity := canonicalDBIdentity(dbPath)
	root = canonicalBundleRoot(root)
	alias := requestSourceAlias(request)

	state, err := store.BundleState(ctx, root)
	if err != nil {
		return nil, err
	}
	if state.DerivedIndexVersion != sqlitestore.DerivedIndexVersion {
		if err := store.CheckDerivedIndex(ctx, root); err != nil {
			return nil, err
		}
		return nil, sqlitestore.ErrIndexIncomplete
	}

	readCache := e.engineCache()
	key := engineCacheKey(dbIdentity, root, alias, state)
	if cached, ok := readCache.Get(key); ok {
		return cached, nil
	}

	bundle, snapshotState, err := store.LoadBundleSnapshot(ctx, root, sqlitestore.LoadOptions{
		Timeout: extensionTimeout(request),
	})
	if err != nil {
		return nil, err
	}
	eng := engine.FromBundle(bundle)
	snapshotKey := engineCacheKey(dbIdentity, root, alias, snapshotState)
	// Remove entries for other generations of the same bundle before storing
	// the newly loaded snapshot so stale entries do not occupy the budget.
	readCache.InvalidatePrefix(cache.Key{DBIdentity: dbIdentity, BundleRoot: root})
	readCache.Put(snapshotKey, eng, approximateEngineSize(eng))
	return eng, nil
}

func approximateEngineSize(eng *engine.Engine) int64 {
	if eng == nil {
		return 0
	}
	bundle := eng.Bundle()
	if bundle == nil {
		return 0
	}
	size := int64(256 + len(bundle.Index)*64 + len(bundle.Validation.Warnings)*64)
	for _, concept := range bundle.Concepts {
		size += int64(len(concept.ID) + len(concept.Path) + len(concept.Type) +
			len(concept.Body) + len(concept.BodyBytes) + len(concept.ContentHash) +
			len(concept.BodyCodec) + len(concept.BodyForm) + len(concept.MediaType) +
			len(concept.ContentKind))
		if concept.Title != nil {
			size += int64(len(*concept.Title))
		}
		if concept.Description != nil {
			size += int64(len(*concept.Description))
		}
		for _, keyword := range concept.Keywords {
			size += int64(len(keyword) + 16)
		}
		for _, tag := range concept.Tags {
			size += int64(len(tag) + 16)
		}
		for _, link := range concept.Links {
			size += int64(len(link.Raw) + len(link.Target) + 32)
		}
		for _, relation := range concept.Relations {
			size += int64(len(relation.To) + len(relation.Kind) + 32)
		}
		size += int64(len(concept.Frontmatter)*64 + len(concept.ContentMetadata)*64 + 256)
	}
	return size
}

func (e *Executor) invalidateBundle(dbPath, root string) {
	root = canonicalBundleRoot(root)
	if root == "" {
		return
	}
	e.engineCache().InvalidateOwnWrite(canonicalDBIdentity(dbPath), root)
}
