package cache_test

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prulloac/kumonosu/engine/cache"
)

type readModel struct {
	ID    string
	Items []int
}

func baseKey() cache.Key {
	return cache.Key{
		DBIdentity:          "/tmp/kumonosu/index.db",
		BundleRoot:          "/tmp/notes",
		SourceAlias:         "notes",
		SchemaVersion:       13,
		DerivedIndexVersion: 2,
		TokenizerIdentity:   "default",
		Generation:          "7",
	}
}

func TestKeyIdentityCoversEveryField(t *testing.T) {
	base := baseKey()
	mutations := map[string]cache.Key{
		"db identity":      func() cache.Key { k := base; k.DBIdentity = "/tmp/other.db"; return k }(),
		"bundle root":      func() cache.Key { k := base; k.BundleRoot = "/tmp/other"; return k }(),
		"source alias":     func() cache.Key { k := base; k.SourceAlias = "other"; return k }(),
		"schema version":   func() cache.Key { k := base; k.SchemaVersion = 14; return k }(),
		"derived version":  func() cache.Key { k := base; k.DerivedIndexVersion = 3; return k }(),
		"tokenizer":        func() cache.Key { k := base; k.TokenizerIdentity = "stemmer"; return k }(),
		"generation token": func() cache.Key { k := base; k.Generation = "8"; return k }(),
	}
	for name, mutated := range mutations {
		t.Run(name, func(t *testing.T) {
			c := cache.New[*readModel](cache.Options{})
			c.Put(base, &readModel{ID: "base"}, 10)
			if value, ok := c.Get(mutated); ok || value != nil {
				t.Fatalf("mutated key hit: got (%v, %v)", value, ok)
			}
			value, ok := c.Get(base)
			if !ok || value == nil || value.ID != "base" {
				t.Fatalf("base key miss: got (%v, %v)", value, ok)
			}
		})
	}
}

func TestPutGetMissAndStats(t *testing.T) {
	c := cache.New[*readModel](cache.Options{})
	key := baseKey()
	model := &readModel{ID: "m1", Items: []int{1, 2}}

	if value, ok := c.Get(key); ok || value != nil {
		t.Fatalf("empty cache hit: (%v, %v)", value, ok)
	}
	if !c.Put(key, model, 42) {
		t.Fatal("put returned false")
	}
	got, ok := c.Get(key)
	if !ok || got != model {
		t.Fatalf("get = (%p, %v), want (%p, true)", got, ok, model)
	}

	stats := c.Stats()
	if stats.Entries != 1 || stats.Bytes != 42 || stats.Hits != 1 || stats.Misses != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	// Eviction does not mutate the value a reader already holds.
	c.Clear()
	if got.ID != "m1" || len(got.Items) != 2 {
		t.Fatalf("held read model changed after clear: %+v", got)
	}
}

func TestValidationRunsBeforeServingHit(t *testing.T) {
	var calls atomic.Int64
	var valid atomic.Bool
	valid.Store(true)
	c := cache.New[int](cache.Options{
		Validate: func(cache.Key) bool {
			calls.Add(1)
			return valid.Load()
		},
	})
	key := baseKey()

	// Miss does not call the validator.
	if _, ok := c.Get(key); ok {
		t.Fatal("unexpected hit on empty cache")
	}
	if calls.Load() != 0 {
		t.Fatalf("validator called %d times on miss", calls.Load())
	}

	c.Put(key, 11, 4)
	if v, ok := c.Get(key); !ok || v != 11 {
		t.Fatalf("valid get = (%d, %v)", v, ok)
	}
	if calls.Load() != 1 {
		t.Fatalf("validator calls = %d, want 1", calls.Load())
	}

	valid.Store(false)
	if v, ok := c.Get(key); ok || v != 0 {
		t.Fatalf("invalid get = (%d, %v), want miss", v, ok)
	}
	if calls.Load() != 2 {
		t.Fatalf("validator calls = %d, want 2 (must validate on every hit)", calls.Load())
	}

	stats := c.Stats()
	if stats.Entries != 0 || stats.Bytes != 0 {
		t.Fatalf("failed validation left entry: %+v", stats)
	}
	if stats.Hits != 1 || stats.Misses != 2 || stats.Invalidations != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	// The stale entry was evicted, so another read misses without validating.
	if _, ok := c.Get(key); ok {
		t.Fatal("stale entry served after validation failure")
	}
	if calls.Load() != 2 {
		t.Fatalf("validator called on absent key: calls = %d", calls.Load())
	}
}

func TestValidationFailureDoesNotRemoveReplacement(t *testing.T) {
	key := baseKey()
	entered := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	first := true
	c := cache.New[*readModel](cache.Options{
		Validate: func(cache.Key) bool {
			mu.Lock()
			isFirst := first
			first = false
			mu.Unlock()
			if isFirst {
				close(entered)
				<-release
				return false
			}
			return true
		},
	})

	oldValue := &readModel{ID: "old"}
	newValue := &readModel{ID: "new"}
	c.Put(key, oldValue, 4)

	result := make(chan *readModel, 1)
	go func() {
		if v, ok := c.Get(key); ok {
			result <- v
			return
		}
		result <- nil
	}()

	<-entered
	// Replace the entry while the old read is still validating.
	if !c.Put(key, newValue, 4) {
		t.Fatal("replacement put failed")
	}
	close(release)

	if v := <-result; v != nil {
		t.Fatalf("stale validation served %v", v)
	}
	got, ok := c.Get(key)
	if !ok || got != newValue {
		t.Fatalf("replacement lost: got (%v, %v)", got, ok)
	}
}

func TestInvalidateKeyPrefixRootAndSource(t *testing.T) {
	mk := func(db, root, alias, gen string) cache.Key {
		return cache.Key{
			DBIdentity:          db,
			BundleRoot:          root,
			SourceAlias:         alias,
			SchemaVersion:       13,
			DerivedIndexVersion: 2,
			TokenizerIdentity:   "default",
			Generation:          gen,
		}
	}
	seed := func() *cache.Cache[int] {
		c := cache.New[int](cache.Options{MaxEntries: 16})
		c.Put(mk("db1", "rootA", "a", "1"), 1, 1)
		c.Put(mk("db1", "rootA", "b", "2"), 2, 1)
		c.Put(mk("db1", "rootB", "c", "1"), 3, 1)
		c.Put(mk("db2", "rootA", "a", "1"), 4, 1)
		return c
	}

	c := seed()
	if !c.Invalidate(mk("db1", "rootA", "a", "1")) {
		t.Fatal("exact invalidate missed")
	}
	if c.Invalidate(mk("db1", "rootA", "a", "1")) {
		t.Fatal("second exact invalidate reported removal")
	}
	if _, ok := c.Get(mk("db1", "rootA", "a", "1")); ok {
		t.Fatal("exact invalidated entry present")
	}
	if c.Stats().Entries != 3 {
		t.Fatalf("entries = %d, want 3", c.Stats().Entries)
	}

	c = seed()
	if removed := c.InvalidatePrefix(cache.Key{DBIdentity: "db1", BundleRoot: "rootA"}); removed != 2 {
		t.Fatalf("prefix removed %d, want 2", removed)
	}
	if c.Stats().Entries != 2 {
		t.Fatalf("entries = %d, want 2", c.Stats().Entries)
	}
	for _, kept := range []cache.Key{mk("db1", "rootB", "c", "1"), mk("db2", "rootA", "a", "1")} {
		if _, ok := c.Get(kept); !ok {
			t.Fatalf("prefix removed unrelated key %+v", kept)
		}
	}

	c = seed()
	if removed := c.InvalidateRoot("db1", "rootA"); removed != 2 {
		t.Fatalf("root removed %d, want 2", removed)
	}
	if c.Stats().Entries != 2 {
		t.Fatalf("entries = %d, want 2", c.Stats().Entries)
	}

	c = seed()
	if removed := c.InvalidateSource("db1", "rootA", "b"); removed != 1 {
		t.Fatalf("source removed %d, want 1", removed)
	}
	if c.Stats().Entries != 3 {
		t.Fatalf("entries = %d, want 3", c.Stats().Entries)
	}

	c = seed()
	if removed := c.InvalidateOwnWrite("db1", "rootB"); removed != 1 {
		t.Fatalf("own-write removed %d, want 1", removed)
	}
	if removed := c.InvalidateOwnWriteSource("db2", "rootA", "a"); removed != 1 {
		t.Fatalf("own-write source removed %d, want 1", removed)
	}
	if c.Stats().Entries != 2 {
		t.Fatalf("entries = %d, want 2", c.Stats().Entries)
	}

	c = seed()
	if removed := c.Clear(); removed != 4 {
		t.Fatalf("clear removed %d, want 4", removed)
	}
	if stats := c.Stats(); stats.Entries != 0 || stats.Bytes != 0 {
		t.Fatalf("clear left state: %+v", stats)
	}
	if removed := c.Clear(); removed != 0 {
		t.Fatalf("second clear removed %d", removed)
	}
}

func TestPrefixWildcardAndRootExactMatching(t *testing.T) {
	c := cache.New[int](cache.Options{})
	c.Put(cache.Key{DBIdentity: "db1", BundleRoot: "", SourceAlias: "a", SchemaVersion: 13}, 1, 1)
	c.Put(cache.Key{DBIdentity: "db1", BundleRoot: "root", SourceAlias: "a", SchemaVersion: 13}, 2, 1)

	// Empty string in a prefix is a wildcard.
	if removed := c.InvalidatePrefix(cache.Key{DBIdentity: "db1", BundleRoot: ""}); removed != 2 {
		t.Fatalf("wildcard prefix removed %d, want 2", removed)
	}

	// Root invalidation matches empty roots exactly rather than as a wildcard.
	c.Put(cache.Key{DBIdentity: "db1", BundleRoot: "", SourceAlias: "a"}, 1, 1)
	c.Put(cache.Key{DBIdentity: "db1", BundleRoot: "root", SourceAlias: "a"}, 2, 1)
	if removed := c.InvalidateRoot("db1", ""); removed != 1 {
		t.Fatalf("root invalidate removed %d, want 1", removed)
	}
	if _, ok := c.Get(cache.Key{DBIdentity: "db1", BundleRoot: "root", SourceAlias: "a"}); !ok {
		t.Fatal("root invalidate removed non-matching root")
	}
}

func TestLRUEvictionByEntryCount(t *testing.T) {
	c := cache.New[string](cache.Options{MaxEntries: 2})
	k1 := cache.Key{DBIdentity: "db", BundleRoot: "1"}
	k2 := cache.Key{DBIdentity: "db", BundleRoot: "2"}
	k3 := cache.Key{DBIdentity: "db", BundleRoot: "3"}

	c.Put(k1, "one", 1)
	c.Put(k2, "two", 1)
	if v, ok := c.Get(k1); !ok || v != "one" {
		t.Fatalf("get k1 = (%q, %v)", v, ok)
	}
	// k1 is now most recently used; inserting k3 evicts k2.
	c.Put(k3, "three", 1)
	if _, ok := c.Get(k2); ok {
		t.Fatal("k2 should have been evicted")
	}
	if v, ok := c.Get(k1); !ok || v != "one" {
		t.Fatalf("k1 lost: (%q, %v)", v, ok)
	}
	if v, ok := c.Get(k3); !ok || v != "three" {
		t.Fatalf("k3 lost: (%q, %v)", v, ok)
	}
	stats := c.Stats()
	if stats.Entries != 2 || stats.Bytes != 2 || stats.Evictions != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	// Replacing an existing key does not count as an eviction.
	c.Put(k1, "one-updated", 3)
	stats = c.Stats()
	if stats.Entries != 2 || stats.Bytes != 4 || stats.Evictions != 1 {
		t.Fatalf("replacement stats: %+v", stats)
	}
	if v, ok := c.Get(k1); !ok || v != "one-updated" {
		t.Fatalf("replaced value = (%q, %v)", v, ok)
	}
}

func TestByteBudgetEvictionAndAccounting(t *testing.T) {
	c := cache.New[int](cache.Options{MaxEntries: 10, MaxBytes: 10})
	a := cache.Key{DBIdentity: "db", BundleRoot: "a"}
	b := cache.Key{DBIdentity: "db", BundleRoot: "b"}
	d := cache.Key{DBIdentity: "db", BundleRoot: "d"}
	zero := cache.Key{DBIdentity: "db", BundleRoot: "zero"}

	c.Put(a, 1, 4)
	c.Put(b, 2, 4)
	c.Put(zero, 0, 0)
	if stats := c.Stats(); stats.Entries != 3 || stats.Bytes != 8 {
		t.Fatalf("stats = %+v", stats)
	}
	// Touch a so b is oldest; d needs 4 more bytes than available, evicting b.
	c.Get(a)
	c.Put(d, 4, 4)
	if _, ok := c.Get(b); ok {
		t.Fatal("oldest byte-budget entry b not evicted")
	}
	if _, ok := c.Get(d); !ok {
		t.Fatal("d not cached")
	}
	if stats := c.Stats(); stats.Entries != 3 || stats.Bytes != 8 || stats.Evictions != 1 {
		t.Fatalf("stats = %+v", stats)
	}

	// A large replacement evicts enough older entries to fit.
	e := cache.Key{DBIdentity: "db", BundleRoot: "e"}
	if !c.Put(e, 5, 9) {
		t.Fatal("put e failed")
	}
	if stats := c.Stats(); stats.Bytes != 9 || stats.Entries != 1 {
		t.Fatalf("large replacement stats = %+v", stats)
	}
	if _, ok := c.Get(e); !ok {
		t.Fatal("e missing")
	}

	// Replacing with smaller size updates accounting.
	c.Put(e, 5, 2)
	if stats := c.Stats(); stats.Bytes != 2 || stats.Entries != 1 {
		t.Fatalf("shrink stats = %+v", stats)
	}
}

func TestOversizedEntrySkipped(t *testing.T) {
	c := cache.New[string](cache.Options{MaxEntries: 4, MaxBytes: 10})
	key := cache.Key{DBIdentity: "db", BundleRoot: "big"}

	if c.Put(key, "too-big", 11) {
		t.Fatal("oversized entry was cached")
	}
	if stats := c.Stats(); stats.Entries != 0 || stats.Bytes != 0 || stats.Oversized != 1 || stats.Evictions != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if _, ok := c.Get(key); ok {
		t.Fatal("oversized entry readable")
	}

	// Exactly at the byte budget is accepted.
	if !c.Put(key, "fits", 10) {
		t.Fatal("entry at exact byte budget rejected")
	}
	if v, ok := c.Get(key); !ok || v != "fits" {
		t.Fatalf("boundary get = (%q, %v)", v, ok)
	}

	// An oversized replacement removes the previous value rather than
	// leaving stale data behind.
	if c.Put(key, "new-too-big", 11) {
		t.Fatal("oversized replacement cached")
	}
	if _, ok := c.Get(key); ok {
		t.Fatal("stale entry survived oversized replacement")
	}
	stats := c.Stats()
	if stats.Entries != 0 || stats.Bytes != 0 || stats.Oversized != 2 {
		t.Fatalf("stats after oversized replacement = %+v", stats)
	}
}

func TestZeroNegativeSizeAndDefaultOptions(t *testing.T) {
	defaults := cache.New[int](cache.Options{})
	if defaults.MaxEntries() != cache.DefaultMaxEntries || defaults.MaxBytes() != cache.DefaultMaxBytes {
		t.Fatalf("defaults = (%d, %d)", defaults.MaxEntries(), defaults.MaxBytes())
	}
	if cache.DefaultMaxEntries != 16 || cache.DefaultMaxBytes != 64<<20 {
		t.Fatalf("default constants changed: %d, %d", cache.DefaultMaxEntries, cache.DefaultMaxBytes)
	}

	neg := cache.New[int](cache.Options{MaxEntries: -1, MaxBytes: -5})
	if neg.MaxEntries() != cache.DefaultMaxEntries || neg.MaxBytes() != cache.DefaultMaxBytes {
		t.Fatalf("negative options not defaulted: (%d, %d)", neg.MaxEntries(), neg.MaxBytes())
	}

	custom := cache.New[int](cache.Options{MaxEntries: 3, MaxBytes: 99})
	if custom.MaxEntries() != 3 || custom.MaxBytes() != 99 {
		t.Fatalf("custom options = (%d, %d)", custom.MaxEntries(), custom.MaxBytes())
	}

	// Negative sizes are treated as zero and still bounded by entry count.
	sized := cache.New[int](cache.Options{MaxEntries: 2, MaxBytes: 100})
	for i := 0; i < 4; i++ {
		key := cache.Key{DBIdentity: "db", BundleRoot: fmt.Sprint(i)}
		if !sized.Put(key, i, -10) {
			t.Fatalf("put %d failed", i)
		}
	}
	stats := sized.Stats()
	if stats.Entries != 2 || stats.Bytes != 0 || stats.Evictions != 2 {
		t.Fatalf("negative-size stats = %+v", stats)
	}

	// Empty cache operations are safe.
	if _, ok := defaults.Get(baseKey()); ok {
		t.Fatal("empty cache hit")
	}
	if defaults.Invalidate(baseKey()) {
		t.Fatal("invalidate on empty reported removal")
	}
	if removed := defaults.InvalidatePrefix(cache.Key{}); removed != 0 {
		t.Fatalf("prefix on empty removed %d", removed)
	}
	if removed := defaults.InvalidateRoot("db", "root"); removed != 0 {
		t.Fatalf("root on empty removed %d", removed)
	}
	if removed := defaults.Clear(); removed != 0 {
		t.Fatalf("clear on empty removed %d", removed)
	}
	if stats := defaults.Stats(); stats.Entries != 0 || stats.Bytes != 0 || stats.Hits != 0 || stats.Misses != 1 {
		t.Fatalf("empty cache stats = %+v", stats)
	}
}

func TestResetStatsKeepsEntries(t *testing.T) {
	c := cache.New[int](cache.Options{MaxEntries: 1, MaxBytes: 4})
	key := baseKey()
	c.Put(key, 1, 4)
	c.Get(key)
	c.Get(cache.Key{DBIdentity: "other"})
	c.Put(cache.Key{DBIdentity: "db", BundleRoot: "big"}, 2, 5)
	c.Put(cache.Key{DBIdentity: "db", BundleRoot: "new"}, 3, 4)

	before := c.Stats()
	if before.Entries != 1 || before.Bytes != 4 {
		t.Fatalf("occupancy before reset = %+v", before)
	}
	c.ResetStats()
	after := c.Stats()
	if after.Entries != before.Entries || after.Bytes != before.Bytes {
		t.Fatalf("reset changed occupancy: %+v", after)
	}
	if after.Hits != 0 || after.Misses != 0 || after.Evictions != 0 || after.Invalidations != 0 || after.Oversized != 0 {
		t.Fatalf("reset left counters: %+v", after)
	}
}

func TestValidatorCanInvalidateWithoutDeadlock(t *testing.T) {
	key := baseKey()
	var c *cache.Cache[int]
	c = cache.New[int](cache.Options{
		Validate: func(cache.Key) bool {
			c.Invalidate(key)
			return true
		},
	})
	c.Put(key, 5, 1)

	done := make(chan struct{})
	var value int
	var ok bool
	go func() {
		value, ok = c.Get(key)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("validator invalidating cache deadlocked")
	}
	if ok || value != 0 {
		t.Fatalf("entry invalidated during validation was served: (%d, %v)", value, ok)
	}
	if stats := c.Stats(); stats.Entries != 0 || stats.Misses != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestConcurrentReadersWritersAndEviction(t *testing.T) {
	const (
		workers    = 8
		iterations = 500
		keyCount   = 12
	)

	var currentGeneration atomic.Int64
	currentGeneration.Store(1)
	var invalidAll atomic.Bool

	c := cache.New[*readModel](cache.Options{
		MaxEntries: 5,
		MaxBytes:   64,
		Validate: func(key cache.Key) bool {
			if invalidAll.Load() {
				return false
			}
			return key.Generation == fmt.Sprint(currentGeneration.Load())
		},
	})

	keys := make([]cache.Key, keyCount)
	for i := range keys {
		keys[i] = cache.Key{
			DBIdentity:          "/tmp/index.db",
			BundleRoot:          fmt.Sprintf("/tmp/bundle-%d", i%4),
			SourceAlias:         fmt.Sprintf("alias-%d", i%3),
			SchemaVersion:       13,
			DerivedIndexVersion: 2,
			TokenizerIdentity:   "default",
			Generation:          "1",
		}
	}

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		w := w
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				key := keys[(w+i)%keyCount]
				switch (w + i) % 7 {
				case 0:
					gen := int(currentGeneration.Add(1))
					key.Generation = fmt.Sprint(gen)
					c.Put(key, &readModel{ID: key.BundleRoot}, 16)
					c.InvalidateOwnWrite(key.DBIdentity, key.BundleRoot)
				case 1:
					c.InvalidatePrefix(cache.Key{DBIdentity: key.DBIdentity, BundleRoot: key.BundleRoot})
				case 2:
					invalidAll.Store(i%2 == 0)
				case 3:
					c.InvalidateSource(key.DBIdentity, key.BundleRoot, key.SourceAlias)
				default:
					if value, ok := c.Get(key); ok {
						if value == nil || value.ID != key.BundleRoot {
							t.Errorf("corrupt cached value: %+v for %+v", value, key)
							return
						}
					} else {
						c.Put(key, &readModel{ID: key.BundleRoot}, 16)
					}
				}
			}
		}()
	}
	wg.Wait()
	invalidAll.Store(false)

	stats := c.Stats()
	if stats.Entries > 5 {
		t.Fatalf("entries %d exceed budget", stats.Entries)
	}
	if stats.Bytes > 64 {
		t.Fatalf("bytes %d exceed budget", stats.Bytes)
	}
	if stats.Entries < 0 || stats.Misses == 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	// Final consistency: a fresh put/get round trip still works.
	finalKey := cache.Key{
		DBIdentity:          "/tmp/index.db",
		BundleRoot:          "/tmp/final",
		SchemaVersion:       13,
		DerivedIndexVersion: 2,
		TokenizerIdentity:   "default",
		Generation:          fmt.Sprint(currentGeneration.Load()),
	}
	if !c.Put(finalKey, &readModel{ID: "final"}, 8) {
		t.Fatal("final put failed")
	}
	if v, ok := c.Get(finalKey); !ok || v.ID != "final" {
		t.Fatalf("final get = (%v, %v)", v, ok)
	}
}

func TestConcurrentValidationDoesNotServeEvictedEntry(t *testing.T) {
	key := baseKey()
	entered := make(chan struct{})
	release := make(chan struct{})
	c := cache.New[string](cache.Options{
		Validate: func(cache.Key) bool {
			close(entered)
			<-release
			return true
		},
	})
	c.Put(key, "value", 5)
	result := make(chan string, 1)
	go func() {
		if v, ok := c.Get(key); ok {
			result <- v
			return
		}
		result <- ""
	}()
	<-entered
	c.Clear()
	close(release)
	if v := <-result; v != "" {
		t.Fatalf("evicted entry served during validation: %q", v)
	}
}
