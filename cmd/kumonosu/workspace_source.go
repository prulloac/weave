package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/operations"
	"github.com/prulloac/kumonosu/internal/lockfile"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func runSourceCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		printCommandHelp(stdout, "source")
		return 0
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, "source requires a subcommand: add, remove, list, show or diff")
		return 2
	}
	subcommand := args[0]
	rest := args[1:]

	workspaceArg := ""
	jsonOut := false
	prune := false
	gitSource := false
	gitRef := ""
	gitWorktree := false
	gitSubmodules := false
	gitLFS := false
	gitHistory := false
	gitHistoryLim := 0
	diffFrom := ""
	diffTo := ""
	diffFormat := ""
	diffPath := ""
	outFile := ""
	timeout := time.Duration(0)
	positionals := make([]string, 0)
	for index := 0; index < len(rest); index++ {
		arg := rest[index]
		switch arg {
		case "--json":
			jsonOut = true
		case "--prune":
			prune = true
		case "--git":
			gitSource = true
		case "--from":
			if index+1 >= len(rest) {
				fmt.Fprintln(stderr, "--from requires a value")
				return 2
			}
			diffFrom = rest[index+1]
			index++
		case "--to":
			if index+1 >= len(rest) {
				fmt.Fprintln(stderr, "--to requires a value")
				return 2
			}
			diffTo = rest[index+1]
			index++
		case "--format":
			if index+1 >= len(rest) {
				fmt.Fprintln(stderr, "--format requires a value")
				return 2
			}
			diffFormat = rest[index+1]
			index++
		case "--path":
			if index+1 >= len(rest) {
				fmt.Fprintln(stderr, "--path requires a value")
				return 2
			}
			diffPath = rest[index+1]
			index++
		case "--out":
			if index+1 >= len(rest) {
				fmt.Fprintln(stderr, "--out requires a value")
				return 2
			}
			outFile = rest[index+1]
			index++
		case "--timeout":
			if index+1 >= len(rest) {
				fmt.Fprintln(stderr, "--timeout requires a value")
				return 2
			}
			parsed, err := time.ParseDuration(rest[index+1])
			if err != nil || parsed <= 0 {
				fmt.Fprintln(stderr, "--timeout requires a positive duration")
				return 2
			}
			timeout = parsed
			index++
		case "--ref":
			if index+1 >= len(rest) {
				fmt.Fprintln(stderr, "--ref requires a value")
				return 2
			}
			gitRef = rest[index+1]
			index++
		case "--worktree":
			gitWorktree = true
		case "--submodules":
			gitSubmodules = true
		case "--lfs":
			gitLFS = true
		case "--history":
			gitHistory = true
		case "--history-limit":
			if index+1 >= len(rest) {
				fmt.Fprintln(stderr, "--history-limit requires a value")
				return 2
			}
			limit, err := strconv.Atoi(rest[index+1])
			if err != nil || limit < 1 || limit > 100 {
				fmt.Fprintln(stderr, "--history-limit requires an integer between 1 and 100")
				return 2
			}
			gitHistoryLim = limit
			index++
		case "--workspace":
			if index+1 >= len(rest) {
				fmt.Fprintln(stderr, "--workspace requires a value")
				return 2
			}
			workspaceArg = rest[index+1]
			index++
		default:
			if strings.HasPrefix(arg, "-") {
				fmt.Fprintf(stderr, "unknown option: %s\n", arg)
				return 2
			}
			positionals = append(positionals, arg)
		}
	}

	if subcommand != "diff" && (diffFrom != "" || diffTo != "" || diffFormat != "" || diffPath != "" || outFile != "" || timeout > 0) {
		fmt.Fprintln(stderr, "--from, --to, --format, --path, --out and --timeout are only valid for source diff")
		return 2
	}

	switch subcommand {
	case "add":
		if len(positionals) != 2 {
			fmt.Fprintln(stderr, "source add requires <alias> <path>")
			return 2
		}
		return addSource(positionals[0], positionals[1], firstNonEmpty(workspaceArg, "."), gitSource, gitRef, gitWorktree, gitSubmodules, gitLFS, gitHistory, gitHistoryLim, jsonOut, stdout, stderr)
	case "remove":
		if len(positionals) != 1 {
			fmt.Fprintln(stderr, "source remove requires <alias>")
			return 2
		}
		return removeSource(positionals[0], firstNonEmpty(workspaceArg, "."), prune, jsonOut, stdout, stderr)
	case "list":
		return listSources(firstNonEmpty(workspaceArg, "."), jsonOut, stdout, stderr)
	case "show":
		if len(positionals) != 1 {
			fmt.Fprintln(stderr, "source show requires <alias>")
			return 2
		}
		return showSource(positionals[0], firstNonEmpty(workspaceArg, "."), jsonOut, stdout, stderr)
	case "diff":
		if len(positionals) != 1 {
			fmt.Fprintln(stderr, "source diff requires <alias>")
			return 2
		}
		return runSourceDiff(positionals[0], firstNonEmpty(workspaceArg, "."), diffFrom, diffTo, diffFormat, diffPath, outFile, timeout, jsonOut, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown source subcommand: %s\n", subcommand)
		return 2
	}
}
func addSource(alias, rawPath, workspaceArg string, gitSource bool, gitRef string, gitWorktree bool, gitSubmodules bool, gitLFS bool, gitHistory bool, gitHistoryLim int, jsonOut bool, stdout, stderr io.Writer) int {
	if !validSourceAlias(alias) || isReservedSourceAlias(alias) {
		fmt.Fprintf(stderr, "kumonosu: INVALID_REQUEST: invalid source alias %q\n", alias)
		return 2
	}
	if gitRef != "" || gitWorktree || gitSubmodules || gitLFS || gitHistory || gitHistoryLim != 0 {
		if !gitSource {
			fmt.Fprintln(stderr, "kumonosu: --ref, --worktree, --submodules, --lfs and --history require --git")
			return 2
		}
	}
	if gitHistoryLim != 0 && !gitHistory {
		fmt.Fprintln(stderr, "kumonosu: --history-limit requires --history")
		return 2
	}
	ws, err := loadWorkspace(workspaceArg)
	if err != nil {
		fmt.Fprintf(stderr, "kumonosu: %v\n", err)
		return 2
	}
	file, _, err := loadWorkspaceFile(ws.Dir)
	if err != nil {
		fmt.Fprintf(stderr, "kumonosu: %v\n", err)
		return 2
	}
	if _, exists := file.Sources[alias]; exists {
		fmt.Fprintf(stderr, "kumonosu: WORKSPACE_INVALID: duplicate source alias %q\n", alias)
		return 2
	}
	spec := contractv1.SourceSpec{Alias: alias, Path: rawPath}
	var source workspaceSource
	identity := ""
	if gitSource {
		rawPath = strings.TrimSpace(rawPath)
		if rawPath == "" {
			fmt.Fprintln(stderr, "kumonosu: source URI is required")
			return 2
		}
		spec = contractv1.SourceSpec{Alias: alias, Path: rawPath, Provider: "git", Ref: gitRef, Worktree: gitWorktree, Submodules: gitSubmodules, LFS: gitLFS, History: gitHistory, HistoryLimit: gitHistoryLim}
		source = workspaceSource{Git: rawPath, Ref: gitRef, Worktree: gitWorktree, Submodules: gitSubmodules, LFS: gitLFS, History: gitHistory, HistoryLim: gitHistoryLim}
		identity = rawPath
	} else {
		resolved, err := resolveSourcePath(ws.Dir, rawPath)
		if err != nil {
			fmt.Fprintf(stderr, "kumonosu: %v\n", err)
			return 2
		}
		spec.Path = resolved
		source = workspaceSource{Path: rawPath}
		identity = resolved
	}
	for otherAlias, other := range file.Sources {
		otherIdentity := other.Git
		if otherIdentity == "" {
			otherResolved, _ := resolveSourcePath(ws.Dir, other.Path)
			otherIdentity = otherResolved
		}
		if otherIdentity == identity {
			fmt.Fprintf(stderr, "kumonosu: WORKSPACE_INVALID: aliases %q and %q share source %q\n", otherAlias, alias, identity)
			return 2
		}
	}
	file.Sources[alias] = source
	if err := writeWorkspaceFile(ws.Dir, file); err != nil {
		fmt.Fprintf(stderr, "kumonosu: %v\n", err)
		return 1
	}

	if err := indexSource(ws.Index, alias, spec, ws.Dir); err != nil {
		fmt.Fprintf(stderr, "kumonosu: SOURCE_DEGRADED: %s: %v\n", alias, err)
	}

	if jsonOut {
		if err := writeJSON(stdout, contractv1.SuccessEnvelope{
			Contract: "kumonosu.contract/v1", CLI: "kumonosu.cli/v1", OK: true,
			Result: map[string]any{"alias": alias, "path": spec.Path},
		}); err != nil {
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "added source %s -> %s\n", alias, spec.Path)
	return 0
}
func resolveSourcePath(dir, rawPath string) (string, error) {
	expanded, err := expandTilde(rawPath)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(expanded) {
		expanded = filepath.Join(dir, expanded)
	}
	return filepath.Abs(expanded)
}

// acquireWorkspaceLock takes the single-writer lock for an index database.
func acquireWorkspaceLock(index string) (*lockfile.Lock, error) {
	if err := os.MkdirAll(filepath.Dir(index), 0o700); err != nil {
		return nil, err
	}
	return lockfile.Acquire(index + ".lock")
}

// indexSource ingests one source into the workspace index while electing the single writer.
func indexSource(index, alias string, spec contractv1.SourceSpec, workspaceRoot string) error {
	lock, err := acquireWorkspaceLock(index)
	if err != nil {
		return err
	}
	defer lock.Release()
	return indexSourceUnlocked(context.Background(), index, alias, spec, workspaceRoot)
}

// indexSourceUnlocked ingests one source while the caller already holds the writer role.
func indexSourceUnlocked(ctx context.Context, index, alias string, spec contractv1.SourceSpec, workspaceRoot string) error {
	executor := operations.New(version, engine.Options{})
	envelope := executor.Execute(ctx, contractv1.OperationRequest{
		Op:            contractv1.OpIngest,
		Path:          spec.Path,
		Sources:       []contractv1.SourceSpec{spec},
		WorkspaceRoot: workspaceRoot,
		DB:            index,
	})
	failure, failed := envelope.(contractv1.FailureEnvelope)

	store, err := sqlitestore.Open(index)
	if err != nil {
		return err
	}
	defer store.Close()

	existing, exists, err := store.SourceByAlias(ctx, alias)
	if err != nil {
		return err
	}
	status := sqlitestore.SourceActive
	if failed {
		// A failed first index stays indexing and is never served; a later
		// failure keeps the last snapshot served as degraded.
		status = sqlitestore.SourceIndexing
		if exists && (existing.Status == sqlitestore.SourceActive || existing.Status == sqlitestore.SourceDegraded) {
			status = sqlitestore.SourceDegraded
		}
	}
	if exists {
		if err := store.SetSourceStatus(ctx, alias, status); err != nil {
			return err
		}
	} else if err := store.UpsertSource(ctx, sqlitestore.SourceRecord{
		Alias: alias, Path: spec.Path, Status: status, Generation: 1, Provider: spec.Provider,
		LastSynced: time.Now().Unix(),
	}); err != nil {
		return err
	}
	if failed {
		return fmt.Errorf("%s: %s", failure.Error.Code, failure.Error.Message)
	}
	return nil
}
func removeSource(alias, workspaceArg string, prune bool, jsonOut bool, stdout, stderr io.Writer) int {
	ws, err := loadWorkspace(workspaceArg)
	if err != nil {
		fmt.Fprintf(stderr, "kumonosu: %v\n", err)
		return 2
	}
	file, _, err := loadWorkspaceFile(ws.Dir)
	if err != nil {
		fmt.Fprintf(stderr, "kumonosu: %v\n", err)
		return 2
	}
	if _, exists := file.Sources[alias]; !exists {
		fmt.Fprintf(stderr, "kumonosu: SOURCE_NOT_FOUND: %s\n", alias)
		return 1
	}
	delete(file.Sources, alias)
	if err := writeWorkspaceFile(ws.Dir, file); err != nil {
		fmt.Fprintf(stderr, "kumonosu: %v\n", err)
		return 1
	}

	if store, openErr := sqlitestore.OpenExisting(ws.Index); openErr == nil {
		if prune {
			_ = store.PruneSource(context.Background(), alias)
		} else {
			_ = store.RemoveSource(context.Background(), alias)
		}
		store.Close()
	}

	if jsonOut {
		if err := writeJSON(stdout, contractv1.SuccessEnvelope{
			Contract: "kumonosu.contract/v1", CLI: "kumonosu.cli/v1", OK: true,
			Result: map[string]any{"alias": alias},
		}); err != nil {
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "removed source %s\n", alias)
	return 0
}
