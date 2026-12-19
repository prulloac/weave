// Command weave is the CLI entrypoint for parsing, searching and syncing
// bundles.
package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	contractv1 "github.com/prulloac/weave/contract/v1"
	"github.com/prulloac/weave/engine"
	auditpkg "github.com/prulloac/weave/engine/audit"
	"github.com/prulloac/weave/engine/extensions"
	graphpkg "github.com/prulloac/weave/engine/graph"
	"github.com/prulloac/weave/engine/operations"
	"github.com/prulloac/weave/engine/privacy"
	sqlitestore "github.com/prulloac/weave/storage/sqlite"
)

var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout io.Writer, stderr io.Writer) int {
	extensions.CoreVersion = version
	if len(args) == 0 {
		printStart(stdout)
		return 0
	}

	if args[0] == "--help" || args[0] == "-h" {
		printHelp(stdout)
		return 0
	}
	if args[0] == "help" {
		if len(args) > 1 {
			printCommandHelp(stdout, args[1])
			return 0
		}
		printHelp(stdout)
		return 0
	}
	if args[0] == "--version" || args[0] == "-v" {
		fmt.Fprintf(stdout, "weave %s (contract 1)\n", version)
		fmt.Fprintln(stdout, "local-first: no telemetry, no network by default")
		return 0
	}

	command := args[0]
	if command != "extensions" && contains(args[1:], "--short") &&
		!contains(args[1:], "--help") && !contains(args[1:], "-h") {
		return usageError(stdout, stderr, contains(args[1:], "--json"), "--short is only valid for extensions list")
	}
	isExtensionsNew := command == "extensions" && len(args) > 1 && args[1] == "new"
	if !isExtensionsNew && hasRoleFlag(args[1:]) &&
		!contains(args[1:], "--help") && !contains(args[1:], "-h") {
		return usageError(stdout, stderr, contains(args[1:], "--json"), "--role is only valid for extensions new")
	}
	if isExtensionsNew {
		return runExtensionNew(args[1:], stdout, stderr)
	}
	if command == "extensions" && len(args) > 1 && args[1] == "data" {
		return runExtensionData(args[2:], stdout, stderr)
	}
	if command == "extensions" && len(args) > 1 && args[1] == "check" {
		return runExtensionCheck(args[1:], stdout, stderr)
	}
	if command == "extensions" && len(args) > 1 {
		switch args[1] {
		case "trust", "untrust", "trusted":
			return runExtensionTrust(args[1:], stdout, stderr)
		}
	}
	if command == "config" {
		return runConfigCommand(args[1:], stdout, stderr)
	}
	if command == "completion" {
		return runCompletion(args[1:], stdout, stderr)
	}
	if command == "embeddings" {
		return runEmbeddings(args[1:], stdout, stderr)
	}
	if command == "workspace" {
		return runWorkspaceCommand(args[1:], stdout, stderr)
	}
	if command == "source" {
		return runSourceCommand(args[1:], stdout, stderr)
	}
	if command == "mcp" {
		configPath, noConfig, strict, err := scanConfigArgs(args[1:])
		if err != nil {
			return usageError(stdout, stderr, false, err.Error())
		}
		cfg, warnings, err := loadAppConfig(configPath, noConfig, strict)
		if err != nil {
			return usageError(stdout, stderr, false, err.Error())
		}
		for _, warning := range warnings {
			fmt.Fprintln(stderr, warning)
		}
		return runMCP(stripConfigArgs(args[1:]), stdout, stderr, cfg)
	}
	jsonMode := contains(args[1:], "--json")
	flags, err := parseFlags(args[1:], command)
	if err != nil {
		return usageError(stdout, stderr, jsonMode || flags.json, err.Error())
	}
	if flags.help {
		printCommandHelp(stdout, command)
		return 0
	}
	if (flags.scorer != "" || flags.scorerWeight != nil || flags.candidateK != nil) &&
		command != "search" && command != "explain" {
		return usageError(stdout, stderr, flags.json, "--scorer, --scorer-weight and --candidate-k are only valid for search and explain")
	}
	if flags.configPath != "" && flags.noConfig {
		return usageError(stdout, stderr, flags.json, "--config and --no-config are mutually exclusive")
	}
	cfg, warnings, err := loadAppConfig(flags.configPath, flags.noConfig, flags.strictConfig)
	if err != nil {
		return usageError(stdout, stderr, flags.json, err.Error())
	}
	for _, warning := range warnings {
		fmt.Fprintln(stderr, warning)
	}
	applyConfigToFlags(&flags, cfg, command)
	if command == "store" {
		if err := validateStoreFlags(flags); err != nil {
			return usageError(stdout, stderr, flags.json, err.Error())
		}
	}

	workspaceIndex := ""
	var request contractv1.OperationRequest
	if flags.workspace != "" {
		switch command {
		case "ingest", "rebuild", "sync":
		default:
			return usageError(stdout, stderr, flags.json, "--workspace is only valid for ingest, rebuild and sync")
		}
		if len(flags.positionals) > 0 {
			return usageError(stdout, stderr, flags.json, "--workspace and a bundle path are mutually exclusive")
		}
		if len(flags.sources) > 0 {
			return usageError(stdout, stderr, flags.json, "--workspace and --source are mutually exclusive")
		}
		ws, err := loadWorkspace(flags.workspace)
		if err != nil {
			return usageError(stdout, stderr, flags.json, err.Error())
		}
		if len(ws.Sources) == 0 {
			return usageError(stdout, stderr, flags.json, "workspace has no sources")
		}
		if !flags.explicit["--db"] {
			flags.db = ws.Index
		}
		workspaceIndex = ws.Index
		op := contractv1.OpIngest
		switch command {
		case "rebuild":
			op = contractv1.OpRebuild
		case "sync":
			op = contractv1.OpSync
		}
		request = contractv1.OperationRequest{Op: op, Path: ws.Sources[0].Path, Sources: ws.Sources, WorkspaceRoot: ws.Dir}
	} else {
		req, exitCode, err := buildRequest(command, flags)
		if err != nil {
			return usageError(stdout, stderr, flags.json, err.Error())
		}
		if exitCode != 0 {
			return exitCode
		}
		request = req
	}
	if flags.git {
		switch request.Op {
		case contractv1.OpIngest, contractv1.OpRebuild, contractv1.OpSync:
		default:
			return usageError(stdout, stderr, flags.json, "--git is only valid for ingest, rebuild and sync")
		}
		if flags.workspace != "" {
			return usageError(stdout, stderr, flags.json, "--git is not supported with --workspace")
		}
		if len(flags.sources) > 0 {
			return usageError(stdout, stderr, flags.json, "--git is not supported with --source")
		}
		alias, err := deriveSourceAlias(flags.positional(0))
		if err != nil {
			return usageError(stdout, stderr, flags.json, err.Error())
		}
		request.Sources = []contractv1.SourceSpec{{
			Alias:           alias,
			Path:            flags.positional(0),
			Provider:        "git",
			Ref:             flags.gitRef,
			Worktree:        flags.gitWorktree,
			Submodules:      flags.gitSubmodules,
			LFS:             flags.gitLFS,
			History:         flags.gitHistory,
			HistoryLimit:    flags.gitHistoryLim,
			ProviderOptions: providerOptionMap(flags.providerOption),
		}}
	}
	request.DB = flags.db
	request.NoDB = flags.noDB
	request.Strict = flags.strict
	request.Permissive = flags.permissive
	request.Codec = flags.codec
	request.CodecSet = flags.explicit["--codec"]
	request.Assets = flags.assets || len(flags.assetTypes) > 0
	request.NoAssets = flags.noAssets
	request.AssetTypes = flags.assetTypes
	request.Decrypt = flags.decrypt
	request.Enricher = flags.enricher
	request.Embedder = flags.embedder
	if flags.withEmbedder != "" {
		request.Embedder = flags.withEmbedder
	}
	request.Rerank = flags.rerank
	if flags.timeoutSet {
		request.TimeoutMS = flags.timeout.Milliseconds()
	}
	if request.Enricher != "" {
		switch request.Op {
		case contractv1.OpIngest, contractv1.OpRebuild, contractv1.OpSync:
		default:
			return usageError(stdout, stderr, flags.json, "--with-enricher is only valid for ingest, rebuild and sync")
		}
	}
	if request.Rerank != "" && request.Op != contractv1.OpSearch {
		return usageError(stdout, stderr, flags.json, "--rerank is only valid for search")
	}
	if flags.tokenizer != "" {
		switch request.Op {
		case contractv1.OpIngest, contractv1.OpRebuild, contractv1.OpSync, contractv1.OpSearch:
			request.Tokenizer = flags.tokenizer
		default:
			return usageError(stdout, stderr, flags.json, "--tokenizer is only valid for ingest, rebuild, sync and search")
		}
	}
	if flags.extensionParallelism != nil {
		switch request.Op {
		case contractv1.OpIngest, contractv1.OpRebuild, contractv1.OpSync:
			request.Parallelism = *flags.extensionParallelism
		default:
			return usageError(stdout, stderr, flags.json, "--extension-parallelism is only valid for ingest, rebuild and sync")
		}
	}
	if len(flags.where) > 0 && request.Op != contractv1.OpSearch {
		return usageError(stdout, stderr, flags.json, "--where is only valid for search")
	}
	if flags.withEmbedder != "" && flags.embedder != "" {
		return usageError(stdout, stderr, flags.json, "--with-embedder and --embedder are mutually exclusive")
	}
	if flags.withEmbedder != "" {
		switch request.Op {
		case contractv1.OpIngest, contractv1.OpRebuild, contractv1.OpSync:
		default:
			return usageError(stdout, stderr, flags.json, "--with-embedder is only valid for ingest, rebuild and sync")
		}
	}
	if flags.embedder != "" && request.Op != contractv1.OpSearch {
		return usageError(stdout, stderr, flags.json, "--embedder is only valid for search")
	}
	if request.Assets || request.NoAssets || len(request.AssetTypes) > 0 {
		switch request.Op {
		case contractv1.OpIngest, contractv1.OpRebuild, contractv1.OpSync:
		default:
			return usageError(stdout, stderr, flags.json, "--assets, --no-assets and --asset-types are only valid for ingest, rebuild and sync")
		}
	}
	if request.NoAssets && (request.Assets || len(request.AssetTypes) > 0) {
		return usageError(stdout, stderr, flags.json, "--no-assets conflicts with --assets and --asset-types")
	}
	if request.Assets && request.NoDB {
		return usageError(stdout, stderr, flags.json, "BLOBS_REQUIRE_DB: asset ingestion requires persistent storage")
	}
	if len(flags.sources) > 0 {
		switch request.Op {
		case contractv1.OpParse, contractv1.OpGraph, contractv1.OpSearch, contractv1.OpList,
			contractv1.OpShow, contractv1.OpBacklinks, contractv1.OpPath, contractv1.OpRelate,
			contractv1.OpExplain, contractv1.OpAudit, contractv1.OpIngest, contractv1.OpRebuild,
			contractv1.OpSync:
		default:
			return usageError(stdout, stderr, flags.json, "--source is not supported for this command")
		}
		specs, err := buildSourceSpecs(request.Path, flags.sources)
		if err != nil {
			return usageError(stdout, stderr, flags.json, err.Error())
		}
		request.Sources = specs
	}

	if flags.watch {
		if flags.workspace != "" {
			return usageError(stdout, stderr, flags.json, "--watch is not supported with --workspace; use weave mcp --workspace --watch")
		}
		if request.Op != contractv1.OpSync {
			return usageError(stdout, stderr, flags.json, "--watch is only valid for sync")
		}
		if flags.noDB || !flags.explicit["--db"] {
			return usageError(stdout, stderr, flags.json, "--watch requires --db")
		}
		if flags.events && !flags.json {
			return usageError(stdout, stderr, flags.json, "--events requires --json")
		}
		if flags.dryRun {
			return usageError(stdout, stderr, flags.json, "--watch does not support --dry-run")
		}
		if len(flags.sources) > 0 || flags.enricher != "" || flags.rerank != "" {
			return usageError(stdout, stderr, flags.json, "--watch does not support --source, --with-enricher or --rerank")
		}
	} else if flags.events {
		return usageError(stdout, stderr, flags.json, "--events requires --watch")
	}

	request.Out = flags.out
	request.Format = flags.format
	request.KeyID = flags.keyID
	request.Force = flags.force
	request.Confirmed = flags.yes
	request.Provider = flags.provider
	request.DryRun = flags.dryRun
	if flags.dryRun {
		switch request.Op {
		case contractv1.OpIngest, contractv1.OpRebuild, contractv1.OpSync, contractv1.OpExport, contractv1.OpMv:
		default:
			return usageError(stdout, stderr, flags.json, "--dry-run is only valid for ingest, rebuild, sync, export and mv")
		}
	}
	if flags.noInput && request.Op != contractv1.OpExport {
		return usageError(stdout, stderr, flags.json, "--no-input is only valid for export")
	}
	if flags.provider != "" {
		switch request.Op {
		case contractv1.OpIngest, contractv1.OpRebuild, contractv1.OpSync, contractv1.OpShow,
			contractv1.OpAudit, contractv1.OpExport:
		default:
			return usageError(stdout, stderr, flags.json, "--provider is not supported for this command")
		}
	}
	if request.Op == contractv1.OpGraph && flags.format != "" {
		format := strings.ToLower(strings.TrimSpace(flags.format))
		if !graphpkg.ValidExportFormat(format) {
			return usageError(stdout, stderr, flags.json, "--format must be dot, mermaid or graphml for graph")
		}
		if flags.json {
			return usageError(stdout, stderr, flags.json, "--format and --json are mutually exclusive")
		}
		if flags.keyID != "" || flags.force || flags.yes {
			return usageError(stdout, stderr, flags.json, "--key-id, --force and --yes are not valid for graph")
		}
		request.Format = format
	} else if request.Op == contractv1.OpAudit {
		if flags.format != "" {
			format := strings.ToLower(strings.TrimSpace(flags.format))
			if format != "sarif" {
				return usageError(stdout, stderr, flags.json, "--format must be sarif for audit")
			}
			if flags.json {
				return usageError(stdout, stderr, flags.json, "--format sarif and --json are mutually exclusive")
			}
			if flags.keyID != "" || flags.force || flags.yes {
				return usageError(stdout, stderr, flags.json, "--key-id, --force and --yes are not valid for audit")
			}
			request.Format = "sarif"
		} else if flags.out != "" {
			return usageError(stdout, stderr, flags.json, "--out requires --format sarif for audit")
		}
	} else if request.Op == contractv1.OpIngest || request.Op == contractv1.OpRebuild || request.Op == contractv1.OpSync {
		if flags.force && request.Enricher == "" {
			return usageError(stdout, stderr, flags.json, "--force requires --with-enricher")
		}
		if flags.out != "" || flags.format != "" || flags.keyID != "" || flags.yes {
			return usageError(stdout, stderr, flags.json, "--out, --format, --key-id and --yes are not valid for this command")
		}
	} else if request.Op != contractv1.OpExport && request.Op != contractv1.OpShow {
		if flags.out != "" || flags.format != "" || flags.keyID != "" || flags.force || flags.yes {
			return usageError(stdout, stderr, flags.json, "--out, --format, --key-id, --force and --yes are only valid for show, export and graph export")
		}
	} else if request.Op == contractv1.OpShow {
		if flags.format != "" || flags.keyID != "" || flags.yes {
			return usageError(stdout, stderr, flags.json, "--format, --key-id and --yes are only valid for export")
		}
	} else {
		format := strings.ToLower(strings.TrimSpace(flags.format))
		if format == "" {
			return usageError(stdout, stderr, flags.json, "export requires --format raw|encrypted")
		}
		if format != "raw" && format != "encrypted" {
			return usageError(stdout, stderr, flags.json, "--format must be raw or encrypted")
		}
		if format == "encrypted" && flags.keyID == "" {
			return usageError(stdout, stderr, flags.json, "encrypted export requires --key-id")
		}
		if format == "raw" && !flags.yes && !flags.dryRun && !flags.noInput && !flags.json && stdinIsTerminal() {
			fmt.Fprintf(stderr, "WARNING: raw export writes plaintext document bodies to %s\nContinue? [y/N] ", flags.out)
			answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			answer = strings.ToLower(strings.TrimSpace(answer))
			if answer != "y" && answer != "yes" {
				return usageError(stdout, stderr, false, "raw export cancelled")
			}
			request.Confirmed = true
		}
	}

	if flags.watch {
		mode := ""
		if flags.strict {
			mode = "strict"
		} else if flags.permissive {
			mode = "permissive"
		}
		watchContext, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return runSyncWatch(watchContext, syncWatchOptions{
			Root:     request.Path,
			DB:       flags.db,
			Mode:     mode,
			Codec:    flags.codec,
			Provider: flags.provider,
			Timeout:  flags.timeout,
			JSON:     flags.json,
			Events:   flags.events,
		}, stdout, stderr)
	}

	if !flags.json && !flags.quiet && request.Path != "" {
		if warning := privacy.SecurityFileWarning(request.Path); warning != "" {
			fmt.Fprintf(stderr, "weave: %s\n", warning)
		}
	}
	if flags.verbose {
		printVerbose(stderr, request, !flags.noCache)
	}

	executor := operations.New(version, engine.Options{Cache: !flags.noCache, CacheDir: flags.cacheDir})
	executor.Warn = func(message string) {
		if !flags.quiet {
			fmt.Fprintf(stderr, "weave: %s\n", message)
		}
	}
	if workspaceIndex != "" {
		lock, err := acquireWorkspaceLock(workspaceIndex)
		if err != nil {
			fmt.Fprintln(stderr, "weave: INDEX_LOCKED: another writer holds the index")
			return 1
		}
		defer lock.Release()
	}
	started := time.Now()
	stopProgress := startProgress(stderr, request.Op, !flags.json && !flags.quiet && writerIsTerminal(stderr))
	value := executor.Execute(context.Background(), request)
	stopProgress()
	if workspaceIndex != "" {
		recordWorkspaceReport(workspaceIndex, value)
	}
	if flags.verbose {
		fmt.Fprintf(stderr, "weave: elapsed: %s\n", time.Since(started).Round(time.Millisecond))
	}

	if request.Op == contractv1.OpAudit && request.Format == "sarif" {
		if envelope, ok := value.(contractv1.SuccessEnvelope); ok {
			if report, ok := envelope.Result.(contractv1.AuditReport); ok {
				data, err := auditpkg.RenderSARIF(report, version)
				if err != nil {
					fmt.Fprintf(stderr, "weave: %v\n", err)
					return 1
				}
				if request.Out != "" {
					if err := writeFileAtomic(request.Out, data); err != nil {
						fmt.Fprintf(stderr, "weave: %v\n", err)
						return 1
					}
					return auditSuccessExit(report)
				}
				fmt.Fprint(stdout, string(data))
				return auditSuccessExit(report)
			}
		}
	}

	if request.Op == contractv1.OpGraph && request.Format != "" {
		if envelope, ok := value.(contractv1.SuccessEnvelope); ok {
			if result, ok := envelope.Result.(contractv1.Graph); ok {
				data, err := graphpkg.RenderExport(result, request.Format)
				if err != nil {
					fmt.Fprintf(stderr, "weave: %v\n", err)
					return 1
				}
				dangling := 0
				for _, links := range result.Dangling {
					dangling += len(links)
				}
				if dangling > 0 && !flags.quiet {
					fmt.Fprintf(stderr, "weave: %d dangling link(s) omitted from the export\n", dangling)
				}
				if request.Out != "" {
					if err := writeFileAtomic(request.Out, data); err != nil {
						fmt.Fprintf(stderr, "weave: %v\n", err)
						return 1
					}
					return 0
				}
				fmt.Fprint(stdout, string(data))
				return 0
			}
		}
	}

	if request.Op == contractv1.OpShow && request.Out != "" {
		if envelope, ok := value.(contractv1.SuccessEnvelope); ok {
			if result, ok := envelope.Result.(*contractv1.ShowResult); ok {
				data := result.BodyBytes
				if data == nil {
					data = []byte(result.Body)
				}
				if _, err := os.Stat(request.Out); err == nil && !request.Force {
					return usageError(stdout, stderr, flags.json, "OUTPUT_EXISTS: "+request.Out+" already exists; use --force")
				}
				if err := os.WriteFile(request.Out, data, 0o644); err != nil {
					fmt.Fprintf(stderr, "weave: %v\n", err)
					return 1
				}
				result.Body = ""
				if flags.json {
					if err := writeJSON(stdout, envelope); err != nil {
						fmt.Fprintf(stderr, "weave: %v\n", err)
						return 1
					}
				} else if !flags.quiet {
					fmt.Fprintf(stdout, "wrote %s\n", request.Out)
				}
				return 0
			}
		}
	}

	switch envelope := value.(type) {
	case contractv1.SuccessEnvelope:
		if flags.json {
			if err := writeJSON(stdout, envelope); err != nil {
				fmt.Fprintf(stderr, "weave: %v\n", err)
				return 1
			}
			if exit := successExitCode(request.Op, envelope.Result); exit != 0 {
				return exit
			}
			if isEmptyResult(request.Op, envelope.Result) {
				if !flags.quiet {
					fmt.Fprintln(stderr, "weave: no matches")
				}
				return 1
			}
			return 0
		}
		if flags.quiet {
			if exit := successExitCode(request.Op, envelope.Result); exit != 0 {
				return exit
			}
			if isEmptyResult(request.Op, envelope.Result) {
				return 1
			}
			return 0
		}
		return printHuman(stdout, stderr, request.Op, envelope.Result, flags.ascii, flags.short)
	case contractv1.FailureEnvelope:
		if flags.json {
			if err := writeJSON(stdout, envelope); err != nil {
				fmt.Fprintf(stderr, "weave: %v\n", err)
			}
		}
		printOperationError(stderr, envelope.Error.Code, envelope.Error.Message)
		return exitCodeFor(envelope.Error.Code)
	default:
		fmt.Fprintln(stderr, "weave: internal error")
		return 1
	}
}

func printVerbose(writer io.Writer, request contractv1.OperationRequest, cache bool) {
	if request.Path != "" {
		fmt.Fprintf(writer, "weave: bundle: %s\n", request.Path)
	}
	for _, source := range request.Sources {
		fmt.Fprintf(writer, "weave: source %s: %s\n", source.Alias, source.Path)
	}
	if storageOperation(request.Op) {
		if request.NoDB {
			fmt.Fprintln(writer, "weave: db: disabled (--no-db)")
		} else {
			db := request.DB
			if db == "" {
				if path, err := sqlitestore.DefaultPath(); err == nil {
					db = path
				}
			}
			if db != "" {
				fmt.Fprintf(writer, "weave: db: %s\n", db)
			}
		}
		fmt.Fprintf(writer, "weave: cache: %t\n", cache)
	}
}

func storageOperation(op contractv1.OperationName) bool {
	switch op {
	case contractv1.OpParse, contractv1.OpGraph, contractv1.OpSearch, contractv1.OpList,
		contractv1.OpShow, contractv1.OpBacklinks, contractv1.OpPath, contractv1.OpAudit,
		contractv1.OpRelate, contractv1.OpExplain, contractv1.OpIngest, contractv1.OpRebuild,
		contractv1.OpSync, contractv1.OpExport, contractv1.OpStore:
		return true
	default:
		return false
	}
}

func validateStoreFlags(flags flags) error {
	allowed := map[string]bool{
		"--json": true, "--quiet": true, "--verbose": true, "--ascii": true,
		"--no-cache": true, "--config": true, "--no-config": true, "--strict-config": true,
		"--db": true, "--type": true, "--keyword": true, "--content": true,
		"--id": true, "--title": true, "--description": true, "--tag": true,
		"--status": true, "--frontmatter": true,
	}
	for name := range flags.explicit {
		if name == "--" || allowed[name] {
			continue
		}
		switch name {
		case "--no-db":
			return fmt.Errorf("--no-db cannot be used with store")
		case "--workspace", "--source":
			return fmt.Errorf("%s is not supported for store", name)
		default:
			return fmt.Errorf("%s is not valid for store", name)
		}
	}
	if flags.noDB {
		return fmt.Errorf("--no-db cannot be used with store")
	}
	return nil
}

func hasRoleFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--role" || strings.HasPrefix(arg, "--role=") {
			return true
		}
	}
	return false
}
