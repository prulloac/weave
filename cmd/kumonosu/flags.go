package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/codecs"
)

type flags struct {
	json                 bool
	quiet                bool
	verbose              bool
	ascii                bool
	short                bool
	role                 string
	noCache              bool
	help                 bool
	limit                *int
	topK                 *int
	extensionParallelism *int
	mode                 contractv1.SearchMode
	types                []string
	keywords             []string
	tags                 []string
	status               string
	content              *string
	title                *string
	description          *string
	frontmatter          *string
	failOn               contractv1.AuditFailOn
	verifyKeys           bool
	decrypt              bool
	depth                *int
	direction            contractv1.RelateDirection
	relations            []string
	where                []string
	id                   string
	extensionName        string
	docID                string
	db                   string
	workspace            string
	strict               bool
	permissive           bool
	assets               bool
	noAssets             bool
	assetTypes           []string
	codec                string
	enricher             string
	withEmbedder         string
	embedder             string
	tokenizer            string
	rerank               string
	scorer               string
	scorerWeight         *float64
	candidateK           *int
	timeout              time.Duration
	timeoutSet           bool
	sources              []string
	git                  bool
	gitRef               string
	gitWorktree          bool
	gitSubmodules        bool
	gitLFS               bool
	gitHistory           bool
	gitHistoryLim        int
	providerOption       []string
	watch                bool
	events               bool
	out                  string
	format               string
	keyID                string
	force                bool
	yes                  bool
	provider             string
	dryRun               bool
	noInput              bool
	cacheDir             string
	configPath           string
	noConfig             bool
	strictConfig         bool
	model                string
	dim                  int
	keepSource           bool
	scope                string
	workspaceRoot        string
	sourceType           string
	sourceURI            string
	sensitive            *bool
	reveal               bool
	trash                *bool
	sessionID            string
	query                string
	cursor               string
	includeChunks        bool
	actor                string
	explicit             map[string]bool
	seen                 map[string]int
	positionals          []string
}

func parseFlags(args []string, command ...string) (flags, error) {
	result := flags{explicit: map[string]bool{}, seen: map[string]int{}}
	args = expandFlagEquals(args)
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if strings.HasPrefix(arg, "--") {
			result.explicit[arg] = true
			result.seen[arg]++
		}
		switch arg {
		case "--json":
			result.json = true
		case "--quiet":
			result.quiet = true
		case "--verbose":
			result.verbose = true
		case "--ascii":
			result.ascii = true
		case "--short":
			result.short = true
		case "--role":
			value, next, err := flagValue(args, index, "--role")
			if err != nil {
				return result, err
			}
			index = next
			result.role = value
		case "--no-cache":
			result.noCache = true
		case "--help", "-h":
			result.help = true
		case "--limit":
			value, next, err := flagValue(args, index, "--limit")
			if err != nil {
				return result, err
			}
			index = next
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 0 {
				return result, fmt.Errorf("--limit requires a non-negative number")
			}
			result.limit = &parsed
		case "--type":
			value, next, err := flagValue(args, index, "--type")
			if err != nil {
				return result, err
			}
			index = next
			result.types = append(result.types, value)
		case "--keyword":
			value, next, err := flagValue(args, index, "--keyword")
			if err != nil {
				return result, err
			}
			index = next
			result.keywords = append(result.keywords, value)
		case "--content":
			value, next, err := flagValue(args, index, "--content")
			if err != nil {
				return result, err
			}
			index = next
			result.content = &value
		case "--title":
			value, next, err := flagValue(args, index, "--title")
			if err != nil {
				return result, err
			}
			index = next
			result.title = &value
		case "--description":
			value, next, err := flagValue(args, index, "--description")
			if err != nil {
				return result, err
			}
			index = next
			result.description = &value
		case "--frontmatter":
			value, next, err := flagValue(args, index, "--frontmatter")
			if err != nil {
				return result, err
			}
			index = next
			result.frontmatter = &value
		case "--tag":
			value, next, err := flagValue(args, index, "--tag")
			if err != nil {
				return result, err
			}
			index = next
			result.tags = append(result.tags, value)
		case "--status":
			value, next, err := flagValue(args, index, "--status")
			if err != nil {
				return result, err
			}
			index = next
			result.status = value
		case "--mode":
			value, next, err := flagValue(args, index, "--mode")
			if err != nil {
				return result, err
			}
			index = next
			mode := contractv1.SearchMode(value)
			switch mode {
			case contractv1.SearchKeyword, contractv1.SearchFuzzy, contractv1.SearchHybrid,
				contractv1.SearchBM25, contractv1.SearchSemantic:
				result.mode = mode
			default:
				return result, fmt.Errorf("--mode must be hybrid, keyword, fuzzy, bm25 or semantic")
			}
		case "--top-k":
			value, next, err := flagValue(args, index, "--top-k")
			if err != nil {
				return result, err
			}
			index = next
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 1 || parsed > 100 {
				return result, fmt.Errorf("--top-k must be between 1 and 100")
			}
			result.topK = &parsed
		case "--extension-parallelism":
			value, next, err := flagValue(args, index, "--extension-parallelism")
			if err != nil {
				return result, err
			}
			index = next
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 1 || parsed > 8 {
				return result, fmt.Errorf("--extension-parallelism must be between 1 and 8")
			}
			result.extensionParallelism = &parsed
		case "--fail-on":
			value, next, err := flagValue(args, index, "--fail-on")
			if err != nil {
				return result, err
			}
			index = next
			failOn := contractv1.AuditFailOn(value)
			switch failOn {
			case contractv1.AuditFailOnError, contractv1.AuditFailOnWarning, contractv1.AuditFailOnNone:
				result.failOn = failOn
			default:
				return result, fmt.Errorf("--fail-on must be error, warning or none")
			}
		case "--verify-keys":
			result.verifyKeys = true
		case "--decrypt":
			result.decrypt = true
		case "--id":
			value, next, err := flagValue(args, index, "--id")
			if err != nil {
				return result, err
			}
			index = next
			result.id = value
		case "--extension":
			value, next, err := flagValue(args, index, "--extension")
			if err != nil {
				return result, err
			}
			index = next
			result.extensionName = value
		case "--doc":
			value, next, err := flagValue(args, index, "--doc")
			if err != nil {
				return result, err
			}
			index = next
			result.docID = value
		case "--db":
			value, next, err := flagValue(args, index, "--db")
			if err != nil {
				return result, err
			}
			index = next
			result.db = value
		case "--workspace":
			value, next, err := flagValue(args, index, "--workspace")
			if err != nil {
				return result, err
			}
			index = next
			result.workspace = value
		case "--no-db":
			return result, fmt.Errorf("%s", noDBRemovedMessage)
		case "--strict":
			result.strict = true
		case "--permissive":
			result.permissive = true
		case "--assets":
			result.assets = true
		case "--no-assets":
			result.noAssets = true
		case "--asset-types":
			value, next, err := flagValue(args, index, "--asset-types")
			if err != nil {
				return result, err
			}
			index = next
			for _, item := range strings.Split(value, ",") {
				item = strings.ToLower(strings.TrimSpace(item))
				if item != "" {
					result.assetTypes = append(result.assetTypes, item)
				}
			}
			if len(result.assetTypes) == 0 {
				return result, fmt.Errorf("--asset-types requires at least one MIME type")
			}
		case "--codec":
			value, next, err := flagValue(args, index, "--codec")
			if err != nil {
				return result, err
			}
			index = next
			if !codecs.ValidName(value) {
				return result, fmt.Errorf("--codec must be a valid codec name")
			}
			result.codec = value
		case "--with-enricher":
			value, next, err := flagValue(args, index, "--with-enricher")
			if err != nil {
				return result, err
			}
			index = next
			result.enricher = value
		case "--with-embedder":
			value, next, err := flagValue(args, index, "--with-embedder")
			if err != nil {
				return result, err
			}
			index = next
			result.withEmbedder = value
		case "--embedder":
			value, next, err := flagValue(args, index, "--embedder")
			if err != nil {
				return result, err
			}
			index = next
			result.embedder = value
		case "--tokenizer":
			value, next, err := flagValue(args, index, "--tokenizer")
			if err != nil {
				return result, err
			}
			index = next
			result.tokenizer = value
		case "--rerank":
			value, next, err := flagValue(args, index, "--rerank")
			if err != nil {
				return result, err
			}
			index = next
			result.rerank = value
		case "--scorer":
			value, next, err := flagValue(args, index, "--scorer")
			if err != nil {
				return result, err
			}
			index = next
			result.scorer = value
		case "--scorer-weight":
			value, next, err := flagValue(args, index, "--scorer-weight")
			if err != nil {
				return result, err
			}
			index = next
			parsed, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return result, fmt.Errorf("--scorer-weight requires a number between 0 and 1")
			}
			result.scorerWeight = &parsed
		case "--candidate-k":
			value, next, err := flagValue(args, index, "--candidate-k")
			if err != nil {
				return result, err
			}
			index = next
			parsed, err := strconv.Atoi(value)
			if err != nil {
				return result, fmt.Errorf("--candidate-k requires a number")
			}
			result.candidateK = &parsed
		case "--timeout":
			value, next, err := flagValue(args, index, "--timeout")
			if err != nil {
				return result, err
			}
			index = next
			duration, err := time.ParseDuration(value)
			if err != nil || duration <= 0 {
				return result, fmt.Errorf("--timeout requires a positive duration")
			}
			result.timeout = duration
			result.timeoutSet = true
		case "--source":
			value, next, err := flagValue(args, index, "--source")
			if err != nil {
				return result, err
			}
			index = next
			result.sources = append(result.sources, value)
		case "--git":
			result.git = true
		case "--ref":
			value, next, err := flagValue(args, index, "--ref")
			if err != nil {
				return result, err
			}
			index = next
			result.gitRef = value
		case "--worktree":
			result.gitWorktree = true
		case "--submodules":
			result.gitSubmodules = true
		case "--lfs":
			result.gitLFS = true
		case "--history":
			result.gitHistory = true
		case "--history-limit":
			value, next, err := flagValue(args, index, "--history-limit")
			if err != nil {
				return result, err
			}
			index = next
			limit, err := strconv.Atoi(value)
			if err != nil || limit < 1 || limit > 100 {
				return result, fmt.Errorf("--history-limit requires an integer between 1 and 100")
			}
			result.gitHistoryLim = limit
		case "--provider-option":
			value, next, err := flagValue(args, index, "--provider-option")
			if err != nil {
				return result, err
			}
			index = next
			if key, _, ok := strings.Cut(value, "="); !ok || strings.TrimSpace(key) == "" {
				return result, fmt.Errorf("--provider-option requires key=value")
			}
			result.providerOption = append(result.providerOption, value)
		case "--watch":
			result.watch = true
		case "--events":
			result.events = true
		case "--out":
			value, next, err := flagValue(args, index, "--out")
			if err != nil {
				return result, err
			}
			index = next
			result.out = value
		case "--format":
			value, next, err := flagValue(args, index, "--format")
			if err != nil {
				return result, err
			}
			index = next
			result.format = value
		case "--key-id":
			value, next, err := flagValue(args, index, "--key-id")
			if err != nil {
				return result, err
			}
			index = next
			result.keyID = value
		case "--force":
			result.force = true
		case "--yes":
			result.yes = true
		case "--provider":
			value, next, err := flagValue(args, index, "--provider")
			if err != nil {
				return result, err
			}
			index = next
			result.provider = value
		case "--model":
			value, next, err := flagValue(args, index, "--model")
			if err != nil {
				return result, err
			}
			index = next
			result.model = value
		case "--dim":
			value, next, err := flagValue(args, index, "--dim")
			if err != nil {
				return result, err
			}
			index = next
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed <= 0 {
				return result, fmt.Errorf("--dim requires a positive number")
			}
			result.dim = parsed
		case "--keep-source":
			result.keepSource = true
		case "--scope":
			value, next, err := flagValue(args, index, "--scope")
			if err != nil {
				return result, err
			}
			index = next
			result.scope = value
		case "--workspace-root":
			value, next, err := flagValue(args, index, "--workspace-root")
			if err != nil {
				return result, err
			}
			index = next
			result.workspaceRoot = value
		case "--source-type":
			value, next, err := flagValue(args, index, "--source-type")
			if err != nil {
				return result, err
			}
			index = next
			result.sourceType = value
		case "--source-uri":
			value, next, err := flagValue(args, index, "--source-uri")
			if err != nil {
				return result, err
			}
			index = next
			result.sourceURI = value
		case "--sensitive":
			b := true
			if index+1 < len(args) && (args[index+1] == "true" || args[index+1] == "false") {
				index++
				b = args[index] == "true"
			}
			result.sensitive = &b
		case "--reveal":
			result.reveal = true
		case "--trash":
			b := true
			if index+1 < len(args) && (args[index+1] == "true" || args[index+1] == "false") {
				index++
				b = args[index] == "true"
			}
			result.trash = &b
		case "--session-id":
			value, next, err := flagValue(args, index, "--session-id")
			if err != nil {
				return result, err
			}
			index = next
			result.sessionID = value
		case "--query":
			value, next, err := flagValue(args, index, "--query")
			if err != nil {
				return result, err
			}
			index = next
			result.query = value
		case "--cursor":
			value, next, err := flagValue(args, index, "--cursor")
			if err != nil {
				return result, err
			}
			index = next
			result.cursor = value
		case "--include-chunks":
			result.includeChunks = true
		case "--actor":
			value, next, err := flagValue(args, index, "--actor")
			if err != nil {
				return result, err
			}
			index = next
			result.actor = value
		case "--dry-run":
			result.dryRun = true
		case "--no-input":
			result.noInput = true
		case "--config":
			value, next, err := flagValue(args, index, "--config")
			if err != nil {
				return result, err
			}
			index = next
			result.configPath = value
		case "--no-config":
			result.noConfig = true
		case "--strict-config":
			result.strictConfig = true
		case "--depth":
			value, next, err := flagValue(args, index, "--depth")
			if err != nil {
				return result, err
			}
			index = next
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 0 || parsed > 5 {
				return result, fmt.Errorf("--depth must be between 0 and 5")
			}
			result.depth = &parsed
		case "--direction":
			value, next, err := flagValue(args, index, "--direction")
			if err != nil {
				return result, err
			}
			index = next
			direction := contractv1.RelateDirection(value)
			switch direction {
			case contractv1.RelateOut, contractv1.RelateIn, contractv1.RelateBoth:
				result.direction = direction
			default:
				return result, fmt.Errorf("--direction must be out, in or both")
			}
		case "--relation":
			value, next, err := flagValue(args, index, "--relation")
			if err != nil {
				return result, err
			}
			index = next
			for _, relation := range strings.Split(value, ",") {
				relation = strings.TrimSpace(relation)
				if relation == "" {
					return result, fmt.Errorf("--relation requires comma-separated relation kinds")
				}
				result.relations = append(result.relations, relation)
			}
		case "--where":
			value, next, err := flagValue(args, index, "--where")
			if err != nil {
				return result, err
			}
			index = next
			result.where = append(result.where, value)
		case "--":
			result.positionals = append(result.positionals, args[index+1:]...)
			return result, nil
		default:
			if strings.HasPrefix(arg, "-") {
				return result, fmt.Errorf("unknown option: %s", arg)
			}
			result.positionals = append(result.positionals, arg)
		}
	}

	if result.strict && result.permissive {
		return result, fmt.Errorf("--strict and --permissive are mutually exclusive")
	}
	if result.quiet && result.verbose {
		return result, fmt.Errorf("--quiet and --verbose are mutually exclusive")
	}
	cmd := ""
	if len(command) > 0 {
		cmd = command[0]
	}
	if result.timeoutSet && !timeoutAllowed(result, cmd) {
		return result, fmt.Errorf("--timeout requires an extension or codec option, a codec-capable command, or `extensions check`")
	}
	if (result.gitRef != "" || result.gitWorktree || result.gitSubmodules || result.gitLFS ||
		result.gitHistory || result.gitHistoryLim != 0) && !result.git {
		return result, fmt.Errorf("--ref, --worktree, --submodules, --lfs and --history require --git")
	}
	if len(result.providerOption) > 0 && !result.git {
		switch cmd {
		case "ingest", "rebuild", "sync":
		default:
			return result, fmt.Errorf("--provider-option requires --git or an ingest, rebuild, or sync command")
		}
	}
	if result.gitHistoryLim != 0 && !result.gitHistory {
		return result, fmt.Errorf("--history-limit requires --history")
	}
	return result, nil
}
