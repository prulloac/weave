package watch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"
)

type eventSession struct {
	backend    eventBackend
	watches    *recursiveWatch
	root       string
	assetTypes []string
	dirty      chan struct{}
	errors     chan error
	fatal      chan error
	stop       chan struct{}
	done       chan struct{}
	closeOnce  sync.Once
	closeErr   error
}

func startEventSession(root string, assetTypes []string) (*eventSession, error) {
	backend, err := eventBackendFactory()
	if err != nil {
		return nil, err
	}
	watches := newRecursiveWatch(backend, root)
	if err := watches.registerRoot(); err != nil {
		_ = backend.Close()
		return nil, fmt.Errorf("recursive watch registration: %w", err)
	}
	session := &eventSession{
		backend:    backend,
		watches:    watches,
		root:       filepath.Clean(root),
		assetTypes: append([]string(nil), assetTypes...),
		dirty:      make(chan struct{}, 1),
		errors:     make(chan error, 64),
		fatal:      make(chan error, 1),
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
	}
	go session.pump()
	return session, nil
}

func (s *eventSession) close() error {
	s.closeOnce.Do(func() {
		close(s.stop)
		<-s.done
		s.closeErr = s.backend.Close()
	})
	return s.closeErr
}

func (s *eventSession) markDirty() {
	select {
	case s.dirty <- struct{}{}:
	default:
	}
}

func (s *eventSession) sendError(err error) {
	if err == nil {
		return
	}
	select {
	case <-s.stop:
		return
	default:
	}
	select {
	case s.errors <- err:
	case <-s.stop:
	default:
		s.markDirty()
	}
}

func (s *eventSession) sendFatal(err error) {
	if err == nil {
		return
	}
	select {
	case s.fatal <- err:
	case <-s.stop:
	default:
	}
}

func (s *eventSession) pump() {
	defer close(s.done)
	events := s.backend.Events()
	errorsCh := s.backend.Errors()
	fatalSent := false
	for {
		if events == nil && errorsCh == nil {
			return
		}
		select {
		case <-s.stop:
			return
		case event, ok := <-events:
			if !ok {
				events = nil
				if !fatalSent {
					fatalSent = true
					s.sendFatal(errors.New("event backend closed its events channel"))
				}
				continue
			}
			s.handleEvent(event)
		case err, ok := <-errorsCh:
			if !ok {
				errorsCh = nil
				if !fatalSent {
					fatalSent = true
					s.sendFatal(errors.New("event backend closed its errors channel"))
				}
				continue
			}
			s.sendError(err)
		}
	}
}

func (s *eventSession) handleEvent(event fsnotify.Event) {
	path := filepath.Clean(event.Name)
	relative, err := filepath.Rel(s.root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return
	}
	relativeSlash := filepath.ToSlash(relative)
	if relativeSlash != "." && hasIgnoredComponent(relativeSlash) {
		return
	}
	info, statErr := os.Stat(path)
	isDir := statErr == nil && info.IsDir()
	if isDir {
		if relativeSlash != "." && ignoredDir(filepath.Base(path)) {
			return
		}
		if err := s.watches.addTree(path); err != nil {
			s.sendFatal(fmt.Errorf("recursive watch registration for %s: %w", path, err))
		}
		s.markDirty()
		return
	}
	if s.watches.isWatched(path) {
		s.watches.removeTree(path)
		s.markDirty()
		return
	}
	base := filepath.Base(path)
	if ignoredFile(base) {
		return
	}
	if !eligibleFile(base, s.assetTypes) {
		return
	}
	s.markDirty()
}
