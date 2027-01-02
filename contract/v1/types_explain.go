package contractv1

import ()

// ExplainKeywordToken is per-query-token keyword evidence.
type ExplainKeywordToken struct {
	QueryToken     string              `json:"query_token"`
	MatchedKeyword string              `json:"matched_keyword"`
	Match          ExplainKeywordMatch `json:"match"`
	Score          float64             `json:"score"`
}

// ExplainKeyword is the keyword component of an explanation.
type ExplainKeyword struct {
	Score           float64               `json:"score"`
	MatchedKeywords []string              `json:"matched_keywords"`
	Tokens          []ExplainKeywordToken `json:"tokens"`
}

// ExplainFuzzyField is one field's fuzzy score and weighted contribution.
type ExplainFuzzyField struct {
	Field        SearchField `json:"field"`
	Score        float64     `json:"score"`
	Weight       float64     `json:"weight"`
	Contribution float64     `json:"contribution"`
}

// ExplainFuzzyToken is per-query-token fuzzy evidence.
type ExplainFuzzyToken struct {
	QueryToken   string      `json:"query_token"`
	MatchedToken string      `json:"matched_token"`
	Field        SearchField `json:"field"`
	Similarity   float64     `json:"similarity"`
}

// ExplainFuzzy is the fuzzy component of an explanation.
type ExplainFuzzy struct {
	Score         float64             `json:"score"`
	MatchedFields []SearchField       `json:"matched_fields"`
	Fields        []ExplainFuzzyField `json:"fields"`
	Tokens        []ExplainFuzzyToken `json:"tokens"`
	Snippet       *string             `json:"snippet,omitempty"`
}

// ExplainHybrid is the hybrid component of an explanation.
type ExplainHybrid struct {
	KeywordWeight float64 `json:"keyword_weight"`
	LexicalWeight float64 `json:"lexical_weight,omitempty"`
	FuzzyWeight   float64 `json:"fuzzy_weight"`
	Total         float64 `json:"total"`
}

// ExplainLexicalToken is per-query-token BM25 evidence.
type ExplainLexicalToken struct {
	QueryToken   string  `json:"query_token"`
	Matched      bool    `json:"matched"`
	Contribution float64 `json:"contribution"`
}

// ExplainLexical is the BM25 component of an explanation.
type ExplainLexical struct {
	RawScore      float64               `json:"raw_score"`
	Score         float64               `json:"score"`
	MatchedFields []SearchField         `json:"matched_fields"`
	Tokens        []ExplainLexicalToken `json:"tokens"`
}

// ExplainResult is the result of `kumonosu explain`.
type ExplainResult struct {
	Query   string          `json:"query"`
	Mode    SearchMode      `json:"mode"`
	TopK    int             `json:"top_k"`
	ID      string          `json:"id"`
	Source  string          `json:"source,omitempty"`
	Rank    int             `json:"rank"`
	Found   bool            `json:"found"`
	Keyword ExplainKeyword  `json:"keyword"`
	Fuzzy   ExplainFuzzy    `json:"fuzzy"`
	Hybrid  ExplainHybrid   `json:"hybrid"`
	Lexical *ExplainLexical `json:"lexical,omitempty"`
	Scorer  *ExplainScorer  `json:"explain_scorer,omitempty"`
}

// ExplainScorer is the scorer evidence for one explained result.
type ExplainScorer struct {
	Name        string  `json:"name"`
	Weight      float64 `json:"weight"`
	CandidateK  int     `json:"candidate_k"`
	CoreScore   float64 `json:"core_score"`
	ScorerScore float64 `json:"scorer_score"`
	FinalScore  float64 `json:"final_score"`
}

// IngestReport is the result of `kumonosu ingest` or `kumonosu rebuild`.
type IngestReport struct {
	DB        string         `json:"db"`
	Bundle    string         `json:"bundle"`
	Mode      string         `json:"mode"`
	Documents int            `json:"documents"`
	Edges     int            `json:"edges"`
	Synthetic int            `json:"synthetic"`
	Warnings  int            `json:"warnings"`
	Errors    int            `json:"errors"`
	DryRun    bool           `json:"dry_run,omitempty"`
	Sources   []SourceReport `json:"sources,omitempty"`
}

// SyncReport is the result of `kumonosu sync`.
type SyncReport struct {
	DB        string         `json:"db"`
	Bundle    string         `json:"bundle"`
	Mode      string         `json:"mode"`
	Documents int            `json:"documents"`
	Synthetic int            `json:"synthetic,omitempty"`
	Added     int            `json:"added"`
	Updated   int            `json:"updated"`
	Removed   int            `json:"removed"`
	Skipped   int            `json:"skipped"`
	Warnings  int            `json:"warnings"`
	Errors    int            `json:"errors"`
	DryRun    bool           `json:"dry_run,omitempty"`
	Sources   []SourceReport `json:"sources,omitempty"`
}

// MoveRewrite counts the references changed in one file.
type MoveRewrite struct {
	Path       string `json:"path"`
	References int    `json:"references"`
}

// MoveResult is the result of `kumonosu mv`.
type MoveResult struct {
	From      string        `json:"from"`
	To        string        `json:"to"`
	DryRun    bool          `json:"dry_run"`
	Rewritten []MoveRewrite `json:"rewritten"`
}

// OperationDescriptor describes one machine operation for discovery.
type OperationDescriptor struct {
	Op     OperationName `json:"op"`
	Fields []string      `json:"fields"`
	Result string        `json:"result"`
}

// ExtensionInfo is one discovered kumonosu-<name> binary.
type ExtensionInfo struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Source string `json:"source"`
}

// ExtensionList is the result of `kumonosu extensions list`.
type ExtensionList struct {
	Extensions  []ExtensionInfo `json:"extensions"`
	SearchPaths []string        `json:"search_paths,omitempty"`
}

// ExtensionCheckStatus is the outcome of one conformance check.
type ExtensionCheckStatus string

const (
	ExtensionCheckPass ExtensionCheckStatus = "pass"
	ExtensionCheckFail ExtensionCheckStatus = "fail"
)

// ExtensionCheckResult is one manifest, requirement or role conformance check.
type ExtensionCheckResult struct {
	Check   string               `json:"check"`
	Status  ExtensionCheckStatus `json:"status"`
	Code    ErrorCode            `json:"code,omitempty"`
	Message string               `json:"message,omitempty"`
}

// ExtensionCheckReport is the result of `kumonosu extensions check`.
type ExtensionCheckReport struct {
	V         string                 `json:"v"`
	Extension string                 `json:"extension"`
	OK        bool                   `json:"ok"`
	Checks    []ExtensionCheckResult `json:"checks"`
}

// ContractInfo is returned by `kumonosu contract --json`.
type ContractInfo struct {
	Contract      string                `json:"contract"`
	CLI           string                `json:"cli"`
	BinaryVersion string                `json:"binary_version"`
	Operations    []OperationDescriptor `json:"operations"`
	Errors        []ErrorCode           `json:"errors"`
}

// VersionInfo is returned by `kumonosu version --json`.
type VersionInfo struct {
	BinaryVersion string `json:"binary_version"`
	Contract      string `json:"contract"`
	CLI           string `json:"cli"`
}

// ConfigEntry is one resolved configuration key with provenance.
type ConfigEntry struct {
	Key    string `json:"key"`
	Value  any    `json:"value"`
	Source string `json:"source"`
	Origin string `json:"origin,omitempty"`
}

// ConfigShow is the typed result of `kumonosu config show --json`.
type ConfigShow struct {
	ConfigPath string        `json:"config_path"`
	Exists     bool          `json:"exists"`
	Entries    []ConfigEntry `json:"entries"`
}

// ConfigGet is the typed result of `kumonosu config get <key> --json`.
type ConfigGet struct {
	Key    string `json:"key"`
	Value  any    `json:"value"`
	Source string `json:"source"`
	Origin string `json:"origin,omitempty"`
}

// ConfigPath is the typed result of `kumonosu config path --json`.
type ConfigPath struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
}

// ConfigInit is the typed result of `kumonosu config init --json`.
type ConfigInit struct {
	Path        string `json:"path"`
	Created     bool   `json:"created"`
	NextCommand string `json:"next_command,omitempty"`
}

// ConfigPaths is the typed result of `kumonosu config paths --json`.
type ConfigPaths struct {
	Config     string   `json:"config"`
	Database   string   `json:"database"`
	Cache      string   `json:"cache"`
	Keys       []string `json:"keys"`
	Extensions []string `json:"extensions"`
}

// WatchEvent is one JSONL event emitted by `kumonosu sync --watch --events --json`.
type WatchEvent struct {
	Event   string `json:"event"`
	At      string `json:"at"`
	Added   int    `json:"added"`
	Updated int    `json:"updated"`
	Removed int    `json:"removed"`
	Errors  int    `json:"errors"`
}

// SourceSpec is one bundle source passed to a multi-source invocation.
// SourceDiffChange is one file change between two source snapshots.
type SourceDiffChange struct {
	Kind         string `json:"kind"`
	Path         string `json:"path"`
	PreviousPath string `json:"previous_path,omitempty"`
	Binary       bool   `json:"binary,omitempty"`
	Patch        string `json:"patch,omitempty"`
}

// SourceDiffResult is the result of one snapshot comparison.
type SourceDiffResult struct {
	From      string             `json:"from"`
	To        string             `json:"to"`
	Truncated bool               `json:"truncated,omitempty"`
	Changes   []SourceDiffChange `json:"changes"`
}

// SourceSpec is one source selected for a write.
type SourceSpec struct {
	Alias      string `json:"alias"`
	Path       string `json:"path"`
	Provider   string `json:"provider,omitempty"`
	Ref        string `json:"ref,omitempty"`
	Worktree   bool   `json:"worktree,omitempty"`
	Submodules bool   `json:"submodules,omitempty"`
	LFS        bool   `json:"lfs,omitempty"`
	History    bool   `json:"history,omitempty"`
	// HistoryLimit bounds the opt-in commit window; zero uses the provider default.
	HistoryLimit int `json:"history_limit,omitempty"`
	// ProviderOptions are opaque keys interpreted only by the selected provider.
	ProviderOptions map[string]any `json:"provider_options,omitempty"`
}
