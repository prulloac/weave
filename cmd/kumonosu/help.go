package main

import (
	"fmt"
	"io"
)

type commandHelp struct {
	Usage    string
	Summary  string
	Flags    []string
	Examples []string
}

var commandHelpText = map[string]commandHelp{
	"workspace": {
		Usage:   "kumonosu workspace init|show|path [flags]",
		Summary: "Create or inspect a workspace manifest and its index.",
		Flags: []string{
			"--workspace <dir>                  manifest directory or file",
			"--json                             one kumonosu.cli/v1 envelope",
		},
		Examples: []string{
			`kumonosu workspace init ~/kumonosu-workspace`,
			`kumonosu workspace show --workspace ~/kumonosu-workspace --json`,
		},
	},
	"source": {
		Usage:   "kumonosu source add|remove|list|show|diff [flags]",
		Summary: "Register, remove, inspect or compare workspace bundle sources.",
		Flags: []string{
			"--workspace <dir>                  manifest directory or file",
			"--from <ref>                       diff: source ref or commit",
			"--to <ref>                         diff: target ref or commit",
			"--format json|patch                diff: output format",
			"--path <glob>                      diff: filter changed paths",
			"--out <file>                       diff: write the patch to a file",
			"--prune                            delete index rows on remove",
			"--json                             one kumonosu.cli/v1 envelope",
		},
		Examples: []string{
			`kumonosu source add notes ~/notes --workspace ~/kumonosu-workspace`,
			`kumonosu source list --workspace ~/kumonosu-workspace --json`,
			`kumonosu source diff core --workspace ~/kumonosu-workspace --from v0.1.0 --to main --json`,
		},
	},
	"search": {
		Usage:   "kumonosu search <path> <query> [flags]",
		Summary: "Rank concepts with keyword, fuzzy, hybrid or BM25 search.",
		Flags: []string{
			"--mode hybrid|keyword|fuzzy|bm25|semantic   default hybrid",
			"--top-k <n>                        1..100, default 10",
			"--embedder <name>                  embedder for semantic search",
			"--tokenizer <name>                 tokenizer for keyword and BM25 terms",
			"--rerank <name>                    rerank with a kumonosu-<name> extension",
			"--scorer <name>                    score with a kumonosu-<name> extension",
			"--scorer-weight <0..1>             blend weight, default 0.5",
			"--candidate-k <n>                  candidates to score, 1..100, default 100",
			"--where <field>:<value>            filter by type, status, tag or keyword (repeatable)",
			"--source <alias=path>              add a bundle source (repeatable)",
			"--timeout <duration>               extension timeout, default 5s (scorer: 10s)",
			"--db <file>                        persistent SQLite database",
			"--json                             one kumonosu.cli/v1 envelope",
		},
		Examples: []string{
			`kumonosu search ~/notes "token rotation"`,
			`kumonosu search ~/notes "oauth tokn" --mode fuzzy --top-k 5`,
			`kumonosu search ~/notes "alpha" --mode bm25 --json`,
			`kumonosu search ~/notes "alpha" --scorer semantic --scorer-weight 0.8`,
		},
	},
	"ingest": {
		Usage:   "kumonosu ingest <path> [flags]",
		Summary: "Load a bundle into the persistent index.",
		Flags: []string{
			"--db <file>                        default ~/.kumonosu/index.db",
			"--strict | --permissive            validation mode",
			"--codec zstd|lz4|none|<name>       body compression",
			"--assets | --no-assets             include or drop blob documents",
			"--asset-types <mime,...>           blob media types (image/* supported)",
			"--with-enricher <name>             enrich documents during the write",
			"--tokenizer <name>                 tokenizer extension for keyword and BM25 terms",
			"--force                            ignore stored enrichment cache entries",
			"--extension-parallelism <n>        concurrent extension calls, 1..8 (default 1)",
			"--with-embedder <name>             generate document embeddings",
			"--dry-run                          preview counts without writing",
			"--provider <name>                  external crypto provider",
		},
		Examples: []string{
			`kumonosu ingest ~/notes --strict --json`,
			`kumonosu ingest ~/notes --codec zstd --with-enricher ai`,
		},
	},
	"rebuild": {
		Usage:   "kumonosu rebuild <path> [flags]",
		Summary: "Re-index one bundle, optionally changing the codec.",
		Flags: []string{
			"--db <file>                        persistent database",
			"--strict | --permissive            validation mode",
			"--codec zstd|lz4|none|<name>       re-encode binary bodies",
			"--assets | --no-assets             reuse or drop the stored asset filter",
			"--asset-types <mime,...>           replace the stored asset filter",
			"--with-enricher <name>             enrich documents during the rebuild",
			"--tokenizer <name>                 tokenizer extension for keyword and BM25 terms",
			"--force                            ignore stored enrichment cache entries",
			"--extension-parallelism <n>        concurrent extension calls, 1..8 (default 1)",
		},
		Examples: []string{`kumonosu rebuild ~/notes --codec zstd --json`},
	},
	"embeddings": {
		Usage:   "kumonosu embeddings list|rebuild|drop <path> [flags]",
		Summary: "Inspect, rebuild or drop embedding spaces.",
		Flags: []string{
			"--model <model>                    embedding model",
			"--dim <n>                          optional dimension override",
			"--keep-source                      drop only the vec0 index",
			"--with-embedder <name>             re-embed during rebuild",
			"--db <file>                        persistent database",
			"--json                             one kumonosu.cli/v1 envelope",
		},
		Examples: []string{
			`kumonosu embeddings list ~/notes --json`,
			`kumonosu embeddings rebuild ~/notes --model nomic-embed-text`,
		},
	},
	"codecs": {
		Usage:   "kumonosu codecs list [<path>] [--json]",
		Summary: "List built-in and kumonosu-codec-<name> extension codecs.",
		Flags: []string{
			"--json                             one kumonosu.cli/v1 envelope",
		},
		Examples: []string{`kumonosu codecs list ~/notes --json`},
	},
	"store": {
		Usage:   "kumonosu store <bundle-root> --type <type> --keyword <keyword>... --content <markdown> [flags]",
		Summary: "Store structured Markdown knowledge inline in the persistent index.",
		Flags: []string{
			"--type <type>                      required concept type",
			"--keyword <keyword>               required; repeatable",
			"--content <markdown>              required body; may be empty",
			"--id <id>                         explicit concept id; generated when omitted",
			"--title <title>                   optional title",
			"--description <text>              optional description",
			"--tag <tag>                       optional; repeatable",
			"--status draft|stable|deprecated  optional status",
			"--frontmatter <json>              optional extra frontmatter JSON object",
			"--db <file>                       persistent SQLite database",
			"--json                             one kumonosu.cli/v1 envelope",
		},
		Examples: []string{
			`kumonosu store ~/notes --type note --keyword oauth --keyword rotation --title "OAuth token rotation" --content "Rotate signing keys every 30 days." --db ~/.kumonosu/index.db --json`,
			`kumonosu store ~/notes --id oauth-rotation --type note --keyword oauth --content "# OAuth" --status draft`,
		},
	},
	"sync": {
		Usage:   "kumonosu sync <path> [flags]",
		Summary: "Incrementally update one bundle from content hashes.",
		Flags: []string{
			"--db <file>                        persistent database",
			"--codec zstd|lz4|none|<name>       override the stored codec",
			"--assets | --no-assets             reuse or drop the stored asset filter",
			"--asset-types <mime,...>           replace the stored asset filter",
			"--watch [--events]                 poll and sync; JSONL events with --json",
			"--with-enricher <name>             enrich changed documents",
			"--tokenizer <name>                 tokenizer extension for keyword and BM25 terms",
			"--force                            ignore stored enrichment cache entries",
			"--extension-parallelism <n>        concurrent extension calls, 1..8 (default 1)",
			"--with-embedder <name>             refresh changed embeddings",
			"--dry-run                          preview counts without writing",
		},
		Examples: []string{
			`kumonosu sync ~/notes --json`,
			`kumonosu sync ~/notes --db ~/.kumonosu/index.db --watch --json --events`,
		},
	},
	"mv": {
		Usage:   "kumonosu mv <path> <old-path> <new-path> [flags]",
		Summary: "Move one document and rewrite links and related ids that name it.",
		Flags: []string{
			"--db <file>                        persistent database to update",
			"--dry-run                          preview the move and rewrites without writing",
			"--json                             one kumonosu.cli/v1 envelope",
		},
		Examples: []string{
			`kumonosu mv ~/notes notes/old.md notes/archive/old.md --json`,
			`kumonosu mv ~/notes notes/old.md notes/archive/old.md --dry-run --json`,
		},
	},
	"show": {
		Usage:   "kumonosu show <path> <id|file> [flags]",
		Summary: "Show one concept, redacting encrypted bodies by default.",
		Flags: []string{
			"--out <file>                       write the exact body or blob bytes",
			"--force                            replace an existing --out file",
			"--decrypt                          decrypt encrypted content",
			"--provider <name>                  external crypto provider",
			"--json                             include privacy state",
		},
		Examples: []string{`kumonosu show ~/notes secret --decrypt --json`},
	},
	"list": {
		Usage:   "kumonosu list <path> [flags]",
		Summary: "List concepts filtered by metadata.",
		Flags: []string{
			"--type <t> / --tag <t>             repeatable filters",
			"--status <s>                       draft|stable|deprecated",
			"--limit <n>                        default 20",
		},
		Examples: []string{`kumonosu list ~/notes --type Concept --limit 5`},
	},
	"audit": {
		Usage:   "kumonosu audit <path> [flags]",
		Summary: "Report conformance, link and key-availability findings.",
		Flags: []string{
			"--fail-on error|warning|none       failure threshold",
			"--format sarif                     write a SARIF 2.1.0 log",
			"--out <file>                       write the SARIF log to a file",
			"--verify-keys                      report KEY_UNAVAILABLE findings",
			"--provider <name>                  external crypto provider",
		},
		Examples: []string{
			`kumonosu audit ~/notes --verify-keys --json`,
			`kumonosu audit ~/notes --format sarif --out audit.sarif`,
		},
	},
	"export": {
		Usage:   "kumonosu export <path> --out <dir> --format raw|encrypted [flags]",
		Summary: "Reconstruct bundle files from the index.",
		Flags: []string{
			"--format raw|encrypted             required",
			"--key-id <id>                      export key for encrypted format",
			"--yes                              confirm raw plaintext export",
			"--force                            write into a non-empty target",
			"--dry-run                          preview counts without writing",
			"--no-input                         fail instead of prompting",
			"--provider <name>                  external crypto provider",
		},
		Examples: []string{
			`kumonosu export ~/notes --out ./raw --format raw --yes`,
			`kumonosu export ~/notes --out ./sealed --format encrypted --key-id export-2026`,
		},
	},
	"completion": {
		Usage:   "kumonosu completion bash|zsh|fish",
		Summary: "Print a shell completion script.",
		Examples: []string{
			`kumonosu completion bash > ~/.local/share/bash-completion/completions/kumonosu`,
			`kumonosu completion zsh > "${fpath[1]}/_kumonosu"`,
		},
	},
	"config": {
		Usage:   "kumonosu config show|get|paths|path|init [flags]",
		Summary: "Inspect or initialize global configuration.",
		Flags: []string{
			"--config <file> / --no-config       select or ignore the file (KUMONOSU_CONFIG)",
			"--strict-config                    reject unknown config keys",
			"--force                            overwrite on init",
		},
		Examples: []string{
			`kumonosu config show --json`,
			`kumonosu config get top_k --json`,
			`kumonosu config paths --json`,
			`kumonosu config init`,
		},
	},
	"extensions": {
		Usage:   "kumonosu extensions list [<path>] [--short] [--json]\n  kumonosu extensions new --role <role> <name> [--out <dir>] [--json]\n  kumonosu extensions check <name> [<path>] [--timeout 5s] [--json]\n  kumonosu extensions describe <name> [<path>] [--timeout 5s] [--json]\n  kumonosu extensions trust <name> [<path>]\n  kumonosu extensions untrust <name>\n  kumonosu extensions trusted [<path>] [--json]\n  kumonosu extensions data list <path> [--extension <name>] [--doc <id>] [--json]\n  kumonosu extensions data get <path> <extension> <key> --out <file> [--force] [--json]\n  kumonosu extensions data gc <path> [--dry-run] [--json]",
		Summary: "List, scaffold, check conformance, manage trust and read extension-owned opaque data.",
		Flags: []string{
			"--short                            print extension names only",
			"--timeout                          bound each check invocation",
			"--role <role>                      new: enrichment, project, source, rerank, scorer, embedder, tokenizer",
			"--out <dir>                        new: target directory, default ./<name>",
		},
		Examples: []string{
			`kumonosu extensions list ~/notes --json`,
			`kumonosu extensions list ~/notes --short`,
			`kumonosu extensions new --role enrichment keywords`,
			`kumonosu extensions check ai ~/notes --json`,
			`kumonosu extensions data list ~/notes --extension images --json`,
			`kumonosu extensions data get ~/notes images images/architecture.png --out architecture.png --json`,
		},
	},
	"mcp": {
		Usage:   "kumonosu mcp --bundle <path> [flags]",
		Summary: "Serve MCP tools and resources over stdio or TCP.",
		Flags: []string{
			"--source <alias=path>              additional bundle sources",
			"--db <file>                        SQLite database (required unless configured)",
			"--watch                            poll and sync; requires --db",
			"--allow-sensitive                  decrypt encrypted show and concept/source resources",
			"--read-only                        omit kumonosu_store and reject store calls on bundle servers",
			"--allow-write                      deprecated no-op; bundle writes are enabled by default",
			"--stdio | --listen <addr>          transport",
		},
		Examples: []string{`kumonosu mcp --bundle ~/notes --db ~/.kumonosu/index.db --watch`},
	},
	"parse": {
		Usage:   "kumonosu parse <path> [--source ...] [--json]",
		Summary: "Parse a bundle and report validation and index state.",
	},
	"graph": {
		Usage:   "kumonosu graph <path> [--source ...] [--relation <kind,...>] [--format dot|mermaid|graphml] [--out <file>] [--json]",
		Summary: "Print nodes, edges and dangling links, or export the graph.",
		Flags: []string{
			"--relation <kind,...>              filter edges by relation kind",
			"--format <format>                  export as dot, mermaid or graphml",
			"--out <file>                       write the export to a file",
		},
		Examples: []string{
			`kumonosu graph ~/notes --format dot --out graph.dot`,
			`kumonosu graph ~/notes --format mermaid`,
		},
	},
	"backlinks": {
		Usage:   "kumonosu backlinks <path> <id|file> [--json]",
		Summary: "List incoming references for a concept.",
	},
	"path": {
		Usage:   "kumonosu path <path> <from> <to> [--relation <kind,...>] [--json]",
		Summary: "Find a shortest directed path.",
		Flags: []string{
			"--relation <kind,...>              override the default traversal set",
		},
	},
	"relate": {
		Usage:   "kumonosu relate <path> <id|file> [--depth <n>] [--direction out|in|both] [--relation <kind,...>]",
		Summary: "Show a bounded graph neighborhood.",
		Flags: []string{
			"--depth <n>                        0..5, default 1",
			"--direction out|in|both            default both",
			"--relation <kind,...>              override the default traversal set",
		},
	},
	"explain": {
		Usage:   "kumonosu explain <path> <query> [--id <id>] [--mode ...] [--scorer <name>]",
		Summary: "Explain ranking evidence for one result.",
	},
	"contract": {
		Usage:   "kumonosu contract [--json]",
		Summary: "Print contract versions, operations and error codes.",
	},
	"version": {
		Usage:   "kumonosu version [--json]",
		Summary: "Print the binary and contract versions.",
	},
}

func printStart(writer io.Writer) {
	fmt.Fprint(writer, `kumonosu — local-first related-document database

start here:
  kumonosu ingest ~/notes --strict
  kumonosu search ~/notes "token rotation"
  kumonosu config init

local-first: no telemetry, no network by default

more:
  kumonosu --help
  kumonosu help <command>
`)
}

func printHelp(writer io.Writer) {
	fmt.Fprint(writer, `kumonosu — local-first related-document database

usage:
  kumonosu <command> [arguments] [flags]
  kumonosu help <command>            detailed command help

read:
  parse graph search list show backlinks path relate explain audit
write:
  store ingest rebuild sync export
workspace:
  workspace source
configure & integrate:
  config codecs embeddings extensions completion mcp contract version

global flags:
  --json                  one kumonosu.cli/v1 envelope on stdout
  --quiet                 errors only; suppress human success output
  --verbose               print bundle, sources, database, cache and timing
  --ascii                 ASCII arrows and separators (NO_COLOR is accepted)
  --db <file>             persistent SQLite database (~/.kumonosu/index.db by default)
  --config <file>         global config file (KUMONOSU_CONFIG; see kumonosu config show)
  --no-config             ignore the config file; environment still applies
  --strict-config         reject unknown config keys
  --no-cache              disable the parse cache

examples:
  kumonosu ingest ~/notes --strict
  kumonosu search ~/notes "token rotation" --mode hybrid
  kumonosu config show --json

exit codes: 0 success | 1 runtime/no match | 2 usage/confirmation | 3 permission/privacy
local-first: no telemetry, no network by default
`)
}

func printCommandHelp(writer io.Writer, command string) {
	help, ok := commandHelpText[command]
	if !ok {
		fmt.Fprintf(writer, "kumonosu %s: unknown command\n\nRun `kumonosu --help` for the command list.\n", command)
		return
	}
	fmt.Fprintf(writer, "kumonosu %s — %s\n\nusage:\n  %s\n", command, help.Summary, help.Usage)
	if len(help.Flags) > 0 {
		fmt.Fprint(writer, "\nflags:\n")
		for _, flag := range help.Flags {
			fmt.Fprintf(writer, "  %s\n", flag)
		}
	}
	if len(help.Examples) > 0 {
		fmt.Fprint(writer, "\nexamples:\n")
		for _, example := range help.Examples {
			fmt.Fprintf(writer, "  %s\n", example)
		}
	}
	fmt.Fprint(writer, "\nglobal: --json --quiet --verbose --ascii --db <file> --config <file> --no-config --strict-config\n")
}

func printConfigHelp(writer io.Writer) {
	fmt.Fprint(writer, `kumonosu config — inspect or initialize global configuration

usage:
  kumonosu config show [--json]
  kumonosu config get <key> [--json]
  kumonosu config paths [--json]
  kumonosu config path [--json]
  kumonosu config init [--force]

flags:
  --config <file>       select a config file
  --no-config           ignore the config file
  --strict-config       reject unknown keys
  --force               overwrite on init
  --json                machine-readable output

paths (Linux): XDG_CONFIG_HOME or ~/.config; macOS: Application Support;
Windows: %AppData%. KUMONOSU_CONFIG overrides the config file.
database: ~/.kumonosu/index.db in 0.7; use --db or KUMONOSU_DB to move it.
precedence: explicit CLI flag > KUMONOSU_* environment > config file > default
`)
}
