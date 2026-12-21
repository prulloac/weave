// Package cache provides a bounded, generation-validated, per-process read
// cache for derived read models built from SQLite snapshots.
//
// The cache is strictly in memory and disposable: it owns no persistence, no
// daemon and no background cleanup. Evicting or clearing entries affects
// latency only. A miss is always resolved by the caller from SQLite; this
// package never parses Markdown and never falls back to another query backend.
//
// Entries hold the persisted representation of a read model (for example an
// engine built from stored rows). Per-request projections such as decrypted
// sensitive bodies must be applied after loading an entry and must never be
// stored here.
//
// Cache values are shared by reference across concurrent readers. Callers must
// treat a stored read model as immutable once inserted.
package cache
