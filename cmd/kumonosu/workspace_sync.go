package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/operations"
	"github.com/prulloac/kumonosu/mcp"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

// reconcileOnce acquires the writer role, indexes new sources, marks
// manifest-removed aliases removed and swaps the served source set.
func reconcileOnce(workspaceArg string, server *mcp.Server, stderr io.Writer) error {
	ws, err := loadWorkspace(workspaceArg)
	if err != nil {
		return err
	}
	lock, err := acquireWorkspaceLock(ws.Index)
	if err != nil {
		return err
	}
	defer lock.Release()
	return reconcileOnceLocked(context.Background(), workspaceArg, server, stderr)
}
func reconcileOnceLocked(ctx context.Context, workspaceArg string, server *mcp.Server, stderr io.Writer) error {
	ws, err := loadWorkspace(workspaceArg)
	if err != nil {
		return err
	}
	manifestAliases := make(map[string]bool, len(ws.Sources))
	for _, source := range ws.Sources {
		manifestAliases[source.Alias] = true
	}
	if store, openErr := sqlitestore.OpenExisting(ws.Index); openErr == nil {
		records, _ := store.ListSources(ctx)
		for _, record := range records {
			if !manifestAliases[record.Alias] && record.Status != sqlitestore.SourceRemoved {
				_ = store.SetSourceStatus(ctx, record.Alias, sqlitestore.SourceRemoved)
			}
		}
		store.Close()
	}
	var firstErr error
	for _, source := range ws.Sources {
		record, ok, _ := sourceRecord(ws.Index, source.Alias)
		if !ok || record.Status == sqlitestore.SourceIndexing || record.Status == sqlitestore.SourceRemoved {
			if err := indexSourceUnlocked(ctx, ws.Index, source.Alias, source, ws.Dir); err != nil {
				fmt.Fprintf(stderr, "kumonosu mcp: reconcile %s: %v\n", source.Alias, err)
				if firstErr == nil {
					firstErr = err
				}
			}
		}
	}
	sources, provenance := resolvedWorkspaceSources(ws)
	if err := server.SetSources(sources, sourceStatusMap(ws.Index)); err != nil {
		return err
	}
	server.SetSourceProvenance(provenance)
	return firstErr
}

// workspaceWatchInterval controls workspace reconciliation polling. Tests may shorten it.
var workspaceWatchInterval = 2 * time.Second

type workspaceWatchState struct {
	manifestHash string
	sourceHashes map[string]string
}

func newWorkspaceWatchState(workspaceArg string) *workspaceWatchState {
	state := &workspaceWatchState{sourceHashes: map[string]string{}}
	if ws, err := loadWorkspace(workspaceArg); err == nil {
		state.manifestHash = workspaceManifestHash(ws.Dir)
		state.refreshSources(ws)
	}
	return state
}
func (s *workspaceWatchState) refreshSources(ws workspace) {
	active := make(map[string]bool, len(ws.Sources))
	for _, source := range ws.Sources {
		active[source.Alias] = true
		fingerprint, _ := sourceFingerprint(source.Path)
		s.sourceHashes[source.Alias] = fingerprint
	}
	for alias := range s.sourceHashes {
		if !active[alias] {
			delete(s.sourceHashes, alias)
		}
	}
}
func workspaceManifestHash(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, workspaceManifestName))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// sourceFingerprint hashes paths, sizes and modification times in one source root.
func sourceFingerprint(root string) (string, error) {
	hasher := sha256.New()
	err := filepath.WalkDir(root, func(file string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if file != root {
			name := entry.Name()
			if entry.IsDir() {
				if name == ".kumonosu" || name == ".git" || strings.HasPrefix(name, ".") {
					return filepath.SkipDir
				}
			} else if strings.HasPrefix(name, ".") || strings.HasSuffix(name, "~") ||
				strings.HasSuffix(strings.ToLower(name), ".tmp") {
				return nil
			}
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		fmt.Fprintf(hasher, "%s\x00%d\x00%d\n", filepath.ToSlash(rel), info.Size(), info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return "missing", err
	}
	return fmt.Sprintf("%x", hasher.Sum(nil)), nil
}
func syncWorkspaceSource(ctx context.Context, index string, source contractv1.SourceSpec, workspaceRoot string) error {
	executor := operations.New(version, engine.Options{})
	envelope := executor.Execute(ctx, contractv1.OperationRequest{
		Op:            contractv1.OpSync,
		Path:          source.Path,
		DB:            index,
		WorkspaceRoot: workspaceRoot,
	})
	status := sqlitestore.SourceActive
	failure, failed := envelope.(contractv1.FailureEnvelope)
	if failed {
		status = sqlitestore.SourceDegraded
	}
	store, err := sqlitestore.OpenExisting(index)
	if err == nil {
		_ = store.SetSourceStatus(ctx, source.Alias, status)
		store.Close()
	}
	if failed {
		return fmt.Errorf("%s: %s", failure.Error.Code, failure.Error.Message)
	}
	return nil
}

// reconcileWorkspace initializes, then watches the manifest and every active
// source root, reconciling changes while holding the writer role.
func reconcileWorkspace(ctx context.Context, workspaceArg, index string, server *mcp.Server, stderr io.Writer) {
	if err := reconcileOnceLocked(ctx, workspaceArg, server, stderr); err != nil {
		fmt.Fprintf(stderr, "kumonosu mcp: reconcile: %v\n", err)
	}
	state := newWorkspaceWatchState(workspaceArg)
	reconcileWorkspaceLoop(ctx, workspaceArg, server, state, stderr)
}
func reconcileWorkspaceLoop(ctx context.Context, workspaceArg string, server *mcp.Server, state *workspaceWatchState, stderr io.Writer) {
	ticker := time.NewTicker(workspaceWatchInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ws, err := loadWorkspace(workspaceArg)
			if err != nil {
				fmt.Fprintf(stderr, "kumonosu mcp: reconcile: %v\n", err)
				continue
			}
			hash := workspaceManifestHash(ws.Dir)
			if hash != "" && hash != state.manifestHash {
				state.manifestHash = hash
				if err := reconcileOnceLocked(ctx, workspaceArg, server, stderr); err != nil {
					fmt.Fprintf(stderr, "kumonosu mcp: reconcile: %v\n", err)
				}
				if ws, err = loadWorkspace(workspaceArg); err != nil {
					continue
				}
				state.refreshSources(ws)
				continue
			}
			updated := false
			for _, source := range ws.Sources {
				fingerprint, _ := sourceFingerprint(source.Path)
				previous, seen := state.sourceHashes[source.Alias]
				if !seen {
					state.sourceHashes[source.Alias] = fingerprint
					continue
				}
				if fingerprint == previous {
					continue
				}
				record, ok, _ := sourceRecord(ws.Index, source.Alias)
				if !ok || record.Status == sqlitestore.SourceIndexing || record.Status == sqlitestore.SourceRemoved {
					if err := indexSourceUnlocked(ctx, ws.Index, source.Alias, source, ws.Dir); err != nil {
						fmt.Fprintf(stderr, "kumonosu mcp: watch %s: %v\n", source.Alias, err)
					}
				} else if err := syncWorkspaceSource(ctx, ws.Index, source, ws.Dir); err != nil {
					fmt.Fprintf(stderr, "kumonosu mcp: watch %s: %v\n", source.Alias, err)
				}
				state.sourceHashes[source.Alias] = fingerprint
				updated = true
			}
			for alias := range state.sourceHashes {
				found := false
				for _, source := range ws.Sources {
					if source.Alias == alias {
						found = true
						break
					}
				}
				if !found {
					delete(state.sourceHashes, alias)
				}
			}
			if updated {
				sources, provenance := resolvedWorkspaceSources(ws)
				_ = server.SetSources(sources, sourceStatusMap(ws.Index))
				server.SetSourceProvenance(provenance)
			}
		}
	}
}
