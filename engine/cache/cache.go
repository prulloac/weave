package cache

import (
	"container/list"
	"sync"
)

const (
	// DefaultMaxEntries is the default per-process entry budget.
	DefaultMaxEntries = 16
	// DefaultMaxBytes is the default per-process approximate byte budget (64 MiB).
	DefaultMaxBytes int64 = 64 << 20
)

// Key identifies one cached read model.
//
// Every field participates in identity. A read model built for one database,
// bundle root or source alias, schema/derived-index version, tokenizer
// identity or committed generation must never be served for another.
type Key struct {
	// DBIdentity identifies the SQLite database, normally its normalized
	// absolute path. Changing the database path changes the key.
	DBIdentity string
	// BundleRoot is the normalized bundle root (or workspace source root).
	BundleRoot string
	// SourceAlias is the workspace source alias when the bundle is a source;
	// empty for a standalone bundle.
	SourceAlias string
	// SchemaVersion is the SQLite schema version the read model was built from.
	SchemaVersion int
	// DerivedIndexVersion identifies the derived index layout/version.
	DerivedIndexVersion int
	// TokenizerIdentity records the tokenizer identity used for keyword terms.
	TokenizerIdentity string
	// Generation is the committed generation or snapshot token the read model
	// was built from.
	Generation string
}

// matchesPrefix reports whether k matches a prefix filter. In a prefix, empty
// string fields and zero numeric fields are wildcards. Use Invalidate for an
// exact match when a field is legitimately zero or empty.
func (k Key) matchesPrefix(prefix Key) bool {
	return (prefix.DBIdentity == "" || k.DBIdentity == prefix.DBIdentity) &&
		(prefix.BundleRoot == "" || k.BundleRoot == prefix.BundleRoot) &&
		(prefix.SourceAlias == "" || k.SourceAlias == prefix.SourceAlias) &&
		(prefix.SchemaVersion == 0 || k.SchemaVersion == prefix.SchemaVersion) &&
		(prefix.DerivedIndexVersion == 0 || k.DerivedIndexVersion == prefix.DerivedIndexVersion) &&
		(prefix.TokenizerIdentity == "" || k.TokenizerIdentity == prefix.TokenizerIdentity) &&
		(prefix.Generation == "" || k.Generation == prefix.Generation)
}

// Validator checks that a cached entry still reflects committed state before
// it is served. It is called before every hit and may query SQLite (for
// example PRAGMA data_version or an explicit generation). Returning false
// evicts the entry and turns the read into a miss.
//
// A validator is called without holding the cache lock and may run
// concurrently from multiple readers, so it must be safe for concurrent use
// and must not mutate cache values. It may call cache invalidation methods.
type Validator func(Key) bool

// Options configures a Cache. Non-positive MaxEntries or MaxBytes select the
// package defaults.
type Options struct {
	// MaxEntries bounds the number of cached entries.
	MaxEntries int
	// MaxBytes bounds the sum of approximate entry sizes.
	MaxBytes int64
	// Validate checks coherence before serving a hit. A nil validator treats
	// every key-matched entry as valid; key identity still prevents serving an
	// entry across database, root, version, tokenizer or generation changes.
	Validate Validator
}

// Stats is a point-in-time copy of cache counters.
type Stats struct {
	// Entries is the current number of cached entries.
	Entries int
	// Bytes is the current sum of approximate entry sizes.
	Bytes int64
	// Hits counts reads served after successful validation.
	Hits uint64
	// Misses counts reads with no entry or an entry that failed validation.
	Misses uint64
	// Evictions counts entries removed to stay within entry or byte budgets.
	Evictions uint64
	// Invalidations counts entries removed by explicit invalidation,
	// validation failure or Clear.
	Invalidations uint64
	// Oversized counts puts skipped because the entry exceeded MaxBytes.
	Oversized uint64
}

type entry[V any] struct {
	key   Key
	value V
	size  int64
	elem  *list.Element
}

// Cache is a concurrency-safe, bounded LRU cache of derived read models.
type Cache[V any] struct {
	mu         sync.Mutex
	maxEntries int
	maxBytes   int64
	validate   Validator

	entries map[Key]*entry[V]
	lru     *list.List // front is most recently used; values are *entry[V]
	bytes   int64

	hits          uint64
	misses        uint64
	evictions     uint64
	invalidations uint64
	oversized     uint64
}

// New returns an empty cache using options, with zero values selecting the
// package defaults. It allocates no persistent state and starts no goroutines.
func New[V any](options Options) *Cache[V] {
	maxEntries := options.MaxEntries
	if maxEntries <= 0 {
		maxEntries = DefaultMaxEntries
	}
	maxBytes := options.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	return &Cache[V]{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		validate:   options.Validate,
		entries:    make(map[Key]*entry[V]),
		lru:        list.New(),
	}
}

// MaxEntries returns the configured entry budget.
func (c *Cache[V]) MaxEntries() int {
	return c.maxEntries
}

// MaxBytes returns the configured approximate byte budget.
func (c *Cache[V]) MaxBytes() int64 {
	return c.maxBytes
}

// Get returns the cached read model for key when it is present and passes the
// configured validation callback. On a miss or failed validation it returns
// the zero value and false; the caller must load from SQLite. Validation runs
// before serving a hit and without holding the cache lock.
func (c *Cache[V]) Get(key Key) (V, bool) {
	var zero V

	c.mu.Lock()
	e, ok := c.entries[key]
	if !ok {
		c.misses++
		c.mu.Unlock()
		return zero, false
	}
	c.mu.Unlock()

	if c.validate != nil && !c.validate(key) {
		c.mu.Lock()
		if current, ok := c.entries[key]; ok && current == e {
			c.removeLocked(current)
			c.invalidations++
		}
		c.misses++
		c.mu.Unlock()
		return zero, false
	}

	c.mu.Lock()
	current, ok := c.entries[key]
	if !ok || current != e {
		// The entry was evicted, invalidated or replaced while validating.
		c.misses++
		c.mu.Unlock()
		return zero, false
	}
	c.lru.MoveToFront(current.elem)
	c.hits++
	value := current.value
	c.mu.Unlock()
	return value, true
}

// Put stores value for key with an approximate size in bytes and returns
// whether it was cached. Negative sizes are treated as zero. An entry larger
// than MaxBytes is not cached and increments Stats.Oversized; any existing
// entry for key is removed so a stale value cannot be served. Replacing an
// existing key installs a new entry and updates byte accounting.
//
// Entries are evicted least-recently-used until both budgets fit. Readers
// already holding a value keep their own reference; eviction only removes the
// cache's ownership.
func (c *Cache[V]) Put(key Key, value V, size int64) bool {
	if size < 0 {
		size = 0
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// A replacement always drops the previous entry, including when the new
	// value is rejected as oversized.
	if existing, ok := c.entries[key]; ok {
		c.removeLocked(existing)
	}

	if size > c.maxBytes {
		c.oversized++
		return false
	}

	for c.lru.Len() >= c.maxEntries || c.bytes+size > c.maxBytes {
		oldest := c.lru.Back()
		if oldest == nil {
			break
		}
		c.removeLocked(oldest.Value.(*entry[V]))
		c.evictions++
	}

	e := &entry[V]{key: key, value: value, size: size}
	e.elem = c.lru.PushFront(e)
	c.entries[key] = e
	c.bytes += size
	return true
}

// Invalidate removes the exact key and reports whether an entry was removed.
func (c *Cache[V]) Invalidate(key Key) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return false
	}
	c.removeLocked(e)
	c.invalidations++
	return true
}

// InvalidatePrefix removes every entry matching prefix and returns the number
// removed. Empty string and zero numeric fields in prefix are wildcards; see
// Key.matchesPrefix.
func (c *Cache[V]) InvalidatePrefix(prefix Key) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	removed := 0
	for key, e := range c.entries {
		if key.matchesPrefix(prefix) {
			c.removeLocked(e)
			removed++
		}
	}
	c.invalidations += uint64(removed)
	return removed
}

// InvalidateRoot removes every entry for one database and normalized bundle
// root, across source aliases, versions, tokenizers and generations. Both
// arguments are matched exactly.
func (c *Cache[V]) InvalidateRoot(dbIdentity, bundleRoot string) int {
	return c.invalidateWhere(func(key Key) bool {
		return key.DBIdentity == dbIdentity && key.BundleRoot == bundleRoot
	})
}

// InvalidateSource removes every entry for one database, bundle root and
// source alias. All arguments are matched exactly.
func (c *Cache[V]) InvalidateSource(dbIdentity, bundleRoot, sourceAlias string) int {
	return c.invalidateWhere(func(key Key) bool {
		return key.DBIdentity == dbIdentity && key.BundleRoot == bundleRoot && key.SourceAlias == sourceAlias
	})
}

// InvalidateOwnWrite is the invalidation helper for own writes: ingest, store,
// rebuild, sync, mv, workspace reconcile and watch commits call it before
// returning so affected entries are gone before the next read. It removes all
// entries for the database and bundle root.
func (c *Cache[V]) InvalidateOwnWrite(dbIdentity, bundleRoot string) int {
	return c.InvalidateRoot(dbIdentity, bundleRoot)
}

// InvalidateOwnWriteSource is the source-scoped own-write helper. It removes
// all entries for the database, bundle root and source alias.
func (c *Cache[V]) InvalidateOwnWriteSource(dbIdentity, bundleRoot, sourceAlias string) int {
	return c.InvalidateSource(dbIdentity, bundleRoot, sourceAlias)
}

// Clear removes every entry and returns the number removed.
func (c *Cache[V]) Clear() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	removed := len(c.entries)
	for _, e := range c.entries {
		c.removeLocked(e)
	}
	c.invalidations += uint64(removed)
	return removed
}

// Stats returns a snapshot of current occupancy and counters.
func (c *Cache[V]) Stats() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Stats{
		Entries:       len(c.entries),
		Bytes:         c.bytes,
		Hits:          c.hits,
		Misses:        c.misses,
		Evictions:     c.evictions,
		Invalidations: c.invalidations,
		Oversized:     c.oversized,
	}
}

// ResetStats zeroes hit, miss, eviction, invalidation and oversized counters
// while preserving current entries and byte accounting.
func (c *Cache[V]) ResetStats() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hits = 0
	c.misses = 0
	c.evictions = 0
	c.invalidations = 0
	c.oversized = 0
}

func (c *Cache[V]) invalidateWhere(match func(Key) bool) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	removed := 0
	for key, e := range c.entries {
		if match(key) {
			c.removeLocked(e)
			removed++
		}
	}
	c.invalidations += uint64(removed)
	return removed
}

func (c *Cache[V]) removeLocked(e *entry[V]) {
	delete(c.entries, e.key)
	c.lru.Remove(e.elem)
	c.bytes -= e.size
	if c.bytes < 0 {
		c.bytes = 0
	}
}
