// Package watch keeps a persistent bundle current with event-driven sync and
// polling snapshots as a fallback.
package watch

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/okf"
	"github.com/prulloac/kumonosu/engine/privacy"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

const defaultInterval = 500 * time.Millisecond

// syncTestHook is an internal test hook invoked before each sync. It is nil in
// production and never changes the CLI or watch contract.
var syncTestHook func()

// Options configures a watcher.
type Options struct {
	Root     string
	Store    *sqlitestore.Store
	Mode     string
	Codec    string
	Provider privacy.Provider
	Timeout  time.Duration
	Interval time.Duration
	OnSync   func(contractv1.SyncReport)
	OnError  func(error)
	OnReady  func()
}

// Watcher watches a bundle and syncs changed snapshots.
type Watcher struct {
	root     string
	store    *sqlitestore.Store
	mode     string
	codec    string
	provider privacy.Provider
	timeout  time.Duration
	interval time.Duration
	onSync   func(contractv1.SyncReport)
	onError  func(error)
	onReady  func()
}

// New creates a watcher. New does not choose the event backend; Run does.
func New(options Options) (*Watcher, error) {
	if strings.TrimSpace(options.Root) == "" {
		return nil, fmt.Errorf("root is required")
	}
	if options.Store == nil {
		return nil, fmt.Errorf("store is required")
	}
	absolute, err := filepath.Abs(options.Root)
	if err != nil {
		return nil, err
	}
	if options.Interval <= 0 {
		options.Interval = defaultInterval
	}
	return &Watcher{
		root:     filepath.Clean(absolute),
		store:    options.Store,
		mode:     options.Mode,
		codec:    options.Codec,
		provider: options.Provider,
		timeout:  options.Timeout,
		interval: options.Interval,
		onSync:   options.OnSync,
		onError:  options.OnError,
		onReady:  options.OnReady,
	}, nil
}

// Run installs watches (or falls back to polling), performs the initial sync,
// and watches until the context is cancelled.
func (w *Watcher) Run(ctx context.Context) error {
	assetTypes, err := w.store.AssetTypes(ctx, w.root)
	if err != nil {
		return err
	}
	permissive := w.mode == "permissive"
	if w.mode == "" {
		if bundle, loadErr := w.store.LoadBundleWithOptions(ctx, w.root, sqlitestore.LoadOptions{Timeout: w.timeout}); loadErr == nil {
			permissive = bundle.Validation.Permissive
		}
	}

	session, backendErr := startEventSession(w.root, assetTypes)
	if backendErr != nil {
		w.reportError(fmt.Errorf("event backend unavailable; falling back to polling: %w", backendErr))
		session = nil
	}

	// Install watches and take the baseline snapshot before the initial sync.
	// Changes during startup or the initial sync remain newer than the
	// baseline and are reconciled by the follow-up snapshot below.
	baseline, err := snapshotBundle(ctx, w.root, assetTypes)
	if err != nil {
		if session != nil {
			_ = session.close()
		}
		return err
	}
	if err := w.sync(context.WithoutCancel(ctx)); err != nil {
		if session != nil {
			_ = session.close()
		}
		return err
	}
	if ctx.Err() != nil {
		if session != nil {
			_ = session.close()
		}
		return nil
	}

	state := &watchState{
		w:            w,
		assetTypes:   assetTypes,
		permissive:   permissive,
		lastSnapshot: baseline,
	}

	followUp := false
	fresh, snapshotErr := snapshotBundle(ctx, w.root, assetTypes)
	if snapshotErr != nil {
		if ctx.Err() != nil {
			if session != nil {
				_ = session.close()
			}
			return nil
		}
		w.reportError(fmt.Errorf("snapshot: %w", snapshotErr))
		followUp = true
	} else if !equalSnapshots(baseline, fresh) {
		followUp = true
	}

	if w.onReady != nil {
		w.onReady()
	}
	if session != nil {
		state.runEvents(ctx, session, followUp)
	} else {
		state.runPolling(ctx)
	}
	return nil
}

func (w *Watcher) sync(ctx context.Context) error {
	if syncTestHook != nil {
		syncTestHook()
	}
	report, err := w.store.Sync(ctx, w.root, sqlitestore.SyncOptions{Mode: w.mode, Codec: w.codec, Provider: w.provider, Timeout: w.timeout})
	if err != nil {
		return err
	}
	if w.onSync != nil {
		w.onSync(report)
	}
	return nil
}

func (w *Watcher) reportError(err error) {
	if w.onError != nil {
		w.onError(err)
	}
}

type watchState struct {
	w                *Watcher
	assetTypes       []string
	permissive       bool
	lastSnapshot     map[string]string
	rejectedSnapshot map[string]string
	overflowCount    int
}

type reconcileOutcome struct {
	followUp bool
	stop     bool
}

func (s *watchState) reconcile(ctx context.Context, checkAfterSync bool) reconcileOutcome {
	if ctx.Err() != nil {
		return reconcileOutcome{stop: true}
	}
	snapshot, err := snapshotBundle(ctx, s.w.root, s.assetTypes)
	if err != nil {
		if ctx.Err() != nil {
			return reconcileOutcome{stop: true}
		}
		s.w.reportError(fmt.Errorf("snapshot: %w", err))
		return reconcileOutcome{followUp: true}
	}
	if equalSnapshots(s.lastSnapshot, snapshot) {
		return reconcileOutcome{}
	}
	if s.rejectedSnapshot != nil && equalSnapshots(s.rejectedSnapshot, snapshot) {
		return reconcileOutcome{}
	}
	parseErrs, err := s.parseErrors(ctx, snapshot)
	if err != nil {
		if ctx.Err() != nil {
			return reconcileOutcome{stop: true}
		}
		s.w.reportError(fmt.Errorf("parse bundle: %w", err))
		return reconcileOutcome{followUp: true}
	}
	if len(parseErrs) > 0 {
		for _, parseErr := range parseErrs {
			s.w.reportError(parseErr)
		}
		s.rejectedSnapshot = snapshot
		return reconcileOutcome{}
	}
	s.rejectedSnapshot = nil
	if err := s.w.sync(context.WithoutCancel(ctx)); err != nil {
		s.w.reportError(err)
		return reconcileOutcome{followUp: true}
	}
	s.lastSnapshot = snapshot
	if ctx.Err() != nil {
		return reconcileOutcome{stop: true}
	}
	if !checkAfterSync {
		return reconcileOutcome{}
	}
	fresh, err := snapshotBundle(ctx, s.w.root, s.assetTypes)
	if err != nil {
		if ctx.Err() != nil {
			return reconcileOutcome{stop: true}
		}
		s.w.reportError(fmt.Errorf("snapshot: %w", err))
		return reconcileOutcome{followUp: true}
	}
	if equalSnapshots(snapshot, fresh) {
		return reconcileOutcome{}
	}
	return reconcileOutcome{followUp: true}
}

func (s *watchState) parseErrors(ctx context.Context, snapshot map[string]string) ([]error, error) {
	changedMarkdown := make(map[string]string)
	for path, hash := range snapshot {
		if !strings.HasSuffix(path, ".md") {
			continue
		}
		if old, ok := s.lastSnapshot[path]; ok && old == hash {
			continue
		}
		id := path[:len(path)-3]
		changedMarkdown[id] = path
	}
	if len(changedMarkdown) == 0 {
		return nil, nil
	}
	bundle, err := okf.ParseBundle(ctx, s.w.root, okf.Options{})
	if err != nil {
		return nil, err
	}
	warningsByID := make(map[string][]string)
	for _, validation := range bundle.Validation.Concepts {
		for _, warning := range validation.Warnings {
			if isParseFailureWarning(warning, s.permissive) {
				warningsByID[validation.ID] = append(warningsByID[validation.ID], warning)
			}
		}
	}
	if len(warningsByID) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(changedMarkdown))
	for id := range changedMarkdown {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var parseErrs []error
	for _, id := range ids {
		path := changedMarkdown[id]
		for _, warning := range warningsByID[id] {
			message := strings.TrimPrefix(warning, "parse error: ")
			parseErrs = append(parseErrs, fmt.Errorf("parse error in %s: %s", path, message))
		}
	}
	return parseErrs, nil
}

func isParseFailureWarning(warning string, permissive bool) bool {
	if strings.HasPrefix(warning, "parse error:") {
		return true
	}
	return !permissive && warning == "missing frontmatter"
}

func (s *watchState) handleBackendError(session *eventSession, err error) (fallback bool) {
	if errors.Is(err, fsnotify.ErrEventOverflow) {
		s.overflowCount++
		if s.overflowCount >= 2 {
			s.w.reportError(fmt.Errorf("event backend overflow repeated; falling back to polling: %w", err))
			return true
		}
		s.w.reportError(fmt.Errorf("event backend overflow; reconciling snapshot: %w", err))
		return false
	}
	var unrecoverable interface{ Unrecoverable() bool }
	if errors.As(err, &unrecoverable) && unrecoverable.Unrecoverable() {
		s.w.reportError(fmt.Errorf("event backend failed; falling back to polling: %w", err))
		return true
	}
	if !session.backend.Healthy() {
		s.w.reportError(fmt.Errorf("event backend failed; falling back to polling: %w", err))
		return true
	}
	s.w.reportError(fmt.Errorf("event backend error; reconciling snapshot: %w", err))
	return false
}

func (s *watchState) runEvents(ctx context.Context, session *eventSession, initialFollowUp bool) {
	defer session.close()

	var (
		timer  *time.Timer
		timerC <-chan time.Time
	)
	arm := func() {
		if timerC != nil {
			return
		}
		if timer == nil {
			timer = time.NewTimer(s.w.interval)
		} else {
			timer.Reset(s.w.interval)
		}
		timerC = timer.C
	}
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
		timerC = nil
	}
	defer stopTimer()

	if initialFollowUp {
		arm()
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-session.dirty:
			arm()
		case err := <-session.errors:
			if ctx.Err() != nil {
				return
			}
			if s.handleBackendError(session, err) {
				stopTimer()
				_ = session.close()
				s.runPolling(ctx)
				return
			}
			arm()
		case err := <-session.fatal:
			if ctx.Err() != nil {
				return
			}
			s.w.reportError(fmt.Errorf("event backend failed; falling back to polling: %w", err))
			stopTimer()
			_ = session.close()
			s.runPolling(ctx)
			return
		case <-timerC:
			timerC = nil
			if ctx.Err() != nil {
				return
			}
			outcome := s.reconcile(ctx, true)
			if outcome.stop || ctx.Err() != nil {
				return
			}
			if outcome.followUp {
				arm()
			}
		}
	}
}

func (s *watchState) runPolling(ctx context.Context) {
	ticker := time.NewTicker(s.w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			outcome := s.reconcile(ctx, false)
			if outcome.stop || ctx.Err() != nil {
				return
			}
		}
	}
}
