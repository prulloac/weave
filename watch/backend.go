package watch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"
)

// eventBackend is the filesystem event source used by the watcher. The
// production implementation wraps fsnotify; tests may replace
// eventBackendFactory with an in-process fake.
type eventBackend interface {
	Add(path string) error
	Remove(path string) error
	Close() error
	Events() <-chan fsnotify.Event
	Errors() <-chan error
	Healthy() bool
}

var eventBackendFactory = newFSNotifyBackend

// forcePollingEnv is an optional test hook that forces the polling fallback
// without adding a CLI flag or changing the command contract.
const forcePollingEnv = "KUMONOSU_WATCH_FORCE_POLLING"

func newFSNotifyBackend() (eventBackend, error) {
	if os.Getenv(forcePollingEnv) != "" {
		return nil, errors.New("event backend disabled by " + forcePollingEnv)
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	return &fsNotifyBackend{watcher: watcher}, nil
}

type fsNotifyBackend struct {
	watcher *fsnotify.Watcher
	mu      sync.Mutex
	closed  bool
}

func (b *fsNotifyBackend) Add(path string) error    { return b.watcher.Add(path) }
func (b *fsNotifyBackend) Remove(path string) error { return b.watcher.Remove(path) }
func (b *fsNotifyBackend) Events() <-chan fsnotify.Event {
	return b.watcher.Events
}
func (b *fsNotifyBackend) Errors() <-chan error { return b.watcher.Errors }

func (b *fsNotifyBackend) Healthy() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return false
	}
	return b.watcher.WatchList() != nil
}

func (b *fsNotifyBackend) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	b.mu.Unlock()
	return b.watcher.Close()
}

// recursiveWatch tracks the non-ignored directories that have backend watches.
type recursiveWatch struct {
	backend eventBackend
	root    string
	mu      sync.Mutex
	watched map[string]bool
}

func newRecursiveWatch(backend eventBackend, root string) *recursiveWatch {
	return &recursiveWatch{
		backend: backend,
		root:    filepath.Clean(root),
		watched: make(map[string]bool),
	}
}

func (rw *recursiveWatch) registerRoot() error {
	return rw.addTree(rw.root)
}

// addTree registers watches for root and every non-ignored existing
// descendant directory. Paths that are already watched are left alone.
func (rw *recursiveWatch) addTree(root string) error {
	root = filepath.Clean(root)
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		clean := filepath.Clean(path)
		if clean != rw.root && ignoredDir(entry.Name()) {
			return filepath.SkipDir
		}
		rw.mu.Lock()
		already := rw.watched[clean]
		rw.mu.Unlock()
		if already {
			return nil
		}
		if addErr := rw.backend.Add(clean); addErr != nil {
			if errors.Is(addErr, os.ErrNotExist) {
				return nil
			}
			return addErr
		}
		rw.mu.Lock()
		rw.watched[clean] = true
		rw.mu.Unlock()
		return nil
	})
}

func (rw *recursiveWatch) isWatched(path string) bool {
	path = filepath.Clean(path)
	rw.mu.Lock()
	defer rw.mu.Unlock()
	return rw.watched[path]
}

func (rw *recursiveWatch) removeTree(path string) {
	path = filepath.Clean(path)
	prefix := path + string(filepath.Separator)
	rw.mu.Lock()
	targets := make([]string, 0)
	for watched := range rw.watched {
		if watched == path || strings.HasPrefix(watched, prefix) {
			targets = append(targets, watched)
			delete(rw.watched, watched)
		}
	}
	rw.mu.Unlock()
	for _, target := range targets {
		err := rw.backend.Remove(target)
		if err != nil &&
			!errors.Is(err, fsnotify.ErrNonExistentWatch) &&
			!errors.Is(err, fsnotify.ErrClosed) {
			// A watch that is already gone is harmless; removal failures do
			// not stop reconciliation because the snapshot remains authoritative.
			continue
		}
	}
}
