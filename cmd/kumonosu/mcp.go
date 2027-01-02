package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/operations"
	"github.com/prulloac/kumonosu/mcp"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
	"github.com/prulloac/kumonosu/watch"
)

type mcpCLIOptions struct {
	bundle         string
	workspace      string
	db             string
	stdio          bool
	listen         string
	listenSet      bool
	token          string
	topKDefault    int
	allowSensitive bool
	readOnly       bool
	allowWrite     bool // deprecated compatibility no-op for --allow-write
	watch          bool
	sources        []string
	help           bool
}

func parseMCPOptions(args []string) (mcpCLIOptions, error) {
	options := mcpCLIOptions{listen: "127.0.0.1:7331", topKDefault: 10}
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch arg {
		case "--help", "-h":
			options.help = true
		case "--stdio":
			options.stdio = true
		case "--bundle":
			value, next, err := mcpFlagValue(args, index, "--bundle")
			if err != nil {
				return options, err
			}
			options.bundle = value
			index = next
		case "--workspace":
			value, next, err := mcpFlagValue(args, index, "--workspace")
			if err != nil {
				return options, err
			}
			options.workspace = value
			index = next
		case "--db":
			value, next, err := mcpFlagValue(args, index, "--db")
			if err != nil {
				return options, err
			}
			options.db = value
			index = next
		case "--listen":
			value, next, err := mcpFlagValue(args, index, "--listen")
			if err != nil {
				return options, err
			}
			options.listen = value
			options.listenSet = true
			index = next
		case "--token":
			value, next, err := mcpFlagValue(args, index, "--token")
			if err != nil {
				return options, err
			}
			options.token = value
			index = next
		case "--top-k-default":
			value, next, err := mcpFlagValue(args, index, "--top-k-default")
			if err != nil {
				return options, err
			}
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 1 || parsed > 100 {
				return options, fmt.Errorf("--top-k-default must be between 1 and 100")
			}
			options.topKDefault = parsed
			index = next
		case "--allow-sensitive":
			options.allowSensitive = true
		case "--read-only":
			options.readOnly = true
		case "--allow-write":
			// Deprecated compatibility no-op: bundle writes are enabled by default.
			options.allowWrite = true
		case "--no-db":
			return options, fmt.Errorf("%s", noDBRemovedMessage)
		case "--watch":
			options.watch = true
		case "--source":
			value, next, err := mcpFlagValue(args, index, "--source")
			if err != nil {
				return options, err
			}
			options.sources = append(options.sources, value)
			index = next
		default:
			return options, fmt.Errorf("unknown option: %s", arg)
		}
	}
	if options.help {
		return options, nil
	}
	if options.bundle == "" && options.workspace == "" {
		return options, fmt.Errorf("--bundle or --workspace is required")
	}
	if options.bundle != "" && options.workspace != "" {
		return options, fmt.Errorf("--bundle and --workspace are mutually exclusive")
	}
	if options.stdio && options.listenSet {
		return options, fmt.Errorf("--stdio and --listen are mutually exclusive")
	}
	if options.watch && options.db == "" && options.workspace == "" {
		return options, fmt.Errorf("--watch requires --db")
	}
	if !options.stdio && !isLoopbackListen(options.listen) && options.token == "" {
		return options, fmt.Errorf("--token is required for non-loopback --listen")
	}
	return options, nil
}

// resolveMCPDatabase applies the configured database fallback for bundle mode.
// The built-in default database never implicitly enables MCP persistence, and
// workspace mode keeps using the manifest index unless --db was explicit.
func resolveMCPDatabase(options *mcpCLIOptions, cfg appConfig) error {
	if options.db != "" || options.workspace != "" {
		return nil
	}
	if source := cfg.Sources["db"]; cfg.DB != "" && source != "" && source != "default" {
		options.db = cfg.DB
		return nil
	}
	return fmt.Errorf("--bundle requires a SQLite database; pass --db <file> or configure db in the config file or KUMONOSU_DB, then run `kumonosu ingest <path>` first")
}

func mcpFlagValue(args []string, index int, name string) (string, int, error) {
	if index+1 >= len(args) {
		return "", index, fmt.Errorf("%s requires a value", name)
	}
	return args[index+1], index + 1, nil
}

func isLoopbackListen(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	switch strings.ToLower(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
	}
}

func runMCP(args []string, stdout io.Writer, stderr io.Writer, cfg appConfig) int {
	options, err := parseMCPOptions(args)
	if err != nil {
		fmt.Fprintf(stderr, "kumonosu mcp: %s\n", err)
		return 2
	}
	if options.help {
		printMCPHelp(stdout)
		return 0
	}
	if err := resolveMCPDatabase(&options, cfg); err != nil {
		fmt.Fprintf(stderr, "kumonosu mcp: INVALID_REQUEST: %s\n", err)
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	executor := operations.New(version, engine.Options{})
	var sources []contractv1.SourceSpec
	var sourceStatuses map[string]string
	var sourceProvenance map[string]mcp.SourceProvenance
	bundle := options.bundle
	workspaceMode := false

	if options.workspace != "" {
		workspaceMode = true
		ws, err := loadWorkspace(options.workspace)
		if err != nil {
			fmt.Fprintf(stderr, "kumonosu mcp: %s\n", err)
			return 2
		}
		sources, sourceProvenance = resolvedWorkspaceSources(ws)
		bundle = ""
		if len(sources) > 0 {
			bundle = sources[0].Path
			options.bundle = bundle
		}
		if options.db == "" {
			options.db = ws.Index
		}
		sourceStatuses = sourceStatusMap(ws.Index)
	} else if len(options.sources) > 0 {
		var err error
		sources, err = buildSourceSpecs(options.bundle, options.sources)
		if err != nil {
			fmt.Fprintf(stderr, "kumonosu mcp: %s\n", err)
			return 2
		}
	}

	server, err := mcp.New(executor, mcp.Options{
		Bundle:           bundle,
		Sources:          sources,
		SourceStatuses:   sourceStatuses,
		SourceProvenance: sourceProvenance,
		Workspace:        workspaceMode,
		DB:               options.db,
		TopKDefault:      options.topKDefault,
		AllowSensitive:   options.allowSensitive,
		ReadOnly:         options.readOnly,
		AllowWrite:       options.allowWrite,
	})
	if err != nil {
		fmt.Fprintf(stderr, "kumonosu mcp: %s\n", err)
		return 2
	}

	if workspaceMode && options.watch {
		if len(sources) == 0 {
			fmt.Fprintln(stderr, "kumonosu mcp: --watch requires at least one workspace source")
			return 2
		}
		lock, err := acquireWorkspaceLock(options.db)
		if err != nil {
			fmt.Fprintf(stderr, "kumonosu mcp: INDEX_LOCKED: another writer holds the index: %v\n", err)
			return 1
		}
		defer lock.Release()
		go reconcileWorkspace(ctx, options.workspace, options.db, server, stderr)
	}
	transport := &mcp.Transport{Server: server, Token: options.token, Version: version}

	if options.watch && !workspaceMode {
		dbPath, err := sqlitestore.ExpandPath(options.db)
		if err != nil {
			fmt.Fprintf(stderr, "kumonosu mcp: %s\n", err)
			return 2
		}
		store, err := sqlitestore.OpenExisting(dbPath)
		if err != nil {
			fmt.Fprintf(stderr, "kumonosu mcp: %s\n", err)
			return 1
		}
		defer store.Close()
		ready := make(chan struct{}, 1)
		watchErr := make(chan error, 1)
		watcher, err := watch.New(watch.Options{
			Root:  options.bundle,
			Store: store,
			OnSync: func(contractv1.SyncReport) {
				select {
				case ready <- struct{}{}:
				default:
				}
			},
			OnError: func(err error) {
				fmt.Fprintf(stderr, "kumonosu mcp: watch: %s\n", err)
			},
		})
		if err != nil {
			fmt.Fprintf(stderr, "kumonosu mcp: %s\n", err)
			return 2
		}
		go func() { watchErr <- watcher.Run(ctx) }()
		select {
		case <-ready:
		case err := <-watchErr:
			fmt.Fprintf(stderr, "kumonosu mcp: watch: %s\n", err)
			return 1
		case <-ctx.Done():
			return 0
		}
		go func() {
			if err := <-watchErr; err != nil {
				fmt.Fprintf(stderr, "kumonosu mcp: watch: %s\n", err)
			}
		}()
	}

	if options.stdio {
		if err := transport.ServeStdio(ctx, os.Stdin, stdout); err != nil {
			fmt.Fprintf(stderr, "kumonosu mcp: %s\n", err)
			return 1
		}
		return 0
	}

	listener, err := net.Listen("tcp", options.listen)
	if err != nil {
		fmt.Fprintf(stderr, "kumonosu mcp: %s\n", err)
		return 1
	}
	defer listener.Close()
	go func() {
		<-ctx.Done()
		_ = listener.Close()
	}()
	fmt.Fprintf(stderr, "kumonosu mcp: listening on %s\n", listener.Addr().String())
	if err := transport.Serve(ctx, listener); err != nil {
		fmt.Fprintf(stderr, "kumonosu mcp: %s\n", err)
		return 1
	}
	return 0
}

func printMCPHelp(writer io.Writer) {
	fmt.Fprint(writer, `kumonosu mcp — serve Kumonosu over the Model Context Protocol

usage:
  kumonosu mcp --bundle <path> [--source <alias=path> ...] [--db <file>] [--top-k-default <n>] [--allow-sensitive] [--read-only]
  kumonosu mcp --bundle <path> --db <file> [--stdio|--listen <addr>] [--token <t>]
  kumonosu mcp --workspace <dir|file> [--db <file>] [--watch] [--stdio|--listen <addr>] [--token <t>]
  kumonosu mcp --bundle <path> [--source ...] --stdio [--token <token>]
  kumonosu mcp --bundle <path> [--source ...] --listen 127.0.0.1:7331 [--token <token>]

Bundle servers expose kumonosu_store by default; writes store inline documents in
SQLite only and never modify Markdown files. Workspace and --source servers remain
read-only.

flags:
  --bundle <path>       primary bundle root (required unless --workspace)
  --workspace <dir|file> workspace manifest directory or file
  --source <alias=path> additional bundle source; repeatable
  --db <file>           SQLite database path (required for --bundle unless configured)
  --stdio               newline-delimited JSON-RPC over stdin/stdout
  --listen <addr>       TCP listen address (default 127.0.0.1:7331)
  --token <token>       required for non-loopback binds
  --top-k-default <n>   default top-K (default 10)
  --allow-sensitive     decrypt encrypted show and concept/source resources
  --read-only           omit kumonosu_store from bundle servers and reject store calls
  --allow-write         deprecated compatibility no-op; bundle writes are enabled by default
  --watch               poll and sync the bundle; requires --db
`)
}
