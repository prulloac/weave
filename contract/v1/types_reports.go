package contractv1

import (
	"encoding/json"
)

// SourceContext carries materialized source provenance through an in-process
// write. It is never serialized on the wire.
type SourceContext struct {
	Alias              string
	Provider           string
	URI                string
	Ref                string
	Commit             string
	SnapshotPath       string
	Worktree           bool
	Warnings           []string
	Documents          []SyntheticDocument
	Relations          []SyntheticRelation
	Artifacts          []SyntheticArtifact
	Metadata           map[string]any
	DocumentNamespaces []string
	ArtifactNamespaces []string
	RelationKinds      []string
	DefaultRelations   []string
}

// SyntheticDocument is one extension-owned synthetic graph document.
type SyntheticDocument struct {
	ID          string
	Path        string
	Type        string
	ContentKind string
	MediaType   string
	Title       string
	Description string
	Keywords    []string
	Body        string
	Metadata    map[string]any
	Scope       *string
	Consumes    []string
}

// SyntheticRelation is one extension-owned relation.
type SyntheticRelation struct {
	From   string
	To     string
	ToPath string
	Kind   RelationKind
	Raw    *string
}

// SyntheticArtifact is one extension-owned export artifact.
type SyntheticArtifact struct {
	Path      string
	MediaType string
	Content   any
}

// SourceBundle is one per-source parse result.
type SourceBundle struct {
	Source string  `json:"source"`
	Bundle *Bundle `json:"bundle"`
}

// SourceBundles is the result of a multi-source parse.
type SourceBundles struct {
	Sources []SourceBundle `json:"sources"`
}

// SourceGraph is one per-source graph result.
type SourceGraph struct {
	Source string `json:"source"`
	Graph  Graph  `json:"graph"`
}

// SourceGraphs is the result of a multi-source graph.
type SourceGraphs struct {
	Sources []SourceGraph `json:"sources"`
}

// SourceReport is one per-source write summary.
type SourceReport struct {
	Source    string `json:"source"`
	Documents int    `json:"documents"`
	Added     int    `json:"added,omitempty"`
	Updated   int    `json:"updated,omitempty"`
	Removed   int    `json:"removed,omitempty"`
	Skipped   int    `json:"skipped,omitempty"`
	Warnings  int    `json:"warnings"`
	Errors    int    `json:"errors"`
}

// ExportReport is the result of `kumonosu export`.
type ExportReport struct {
	Source               string `json:"source"`
	Out                  string `json:"out"`
	Format               string `json:"format"`
	Documents            int    `json:"documents"`
	Blobs                int    `json:"blobs,omitempty"`
	Encrypted            int    `json:"encrypted"`
	Tokenized            int    `json:"tokenized"`
	Hashed               int    `json:"hashed"`
	ExtensionData        int    `json:"extension_data,omitempty"`
	ExtensionDataSkipped int    `json:"extension_data_skipped,omitempty"`
	DryRun               bool   `json:"dry_run,omitempty"`
	Confirmation         bool   `json:"confirmation_required,omitempty"`
}

// StoreResult is the result of `kumonosu store` and the MCP `kumonosu_store` tool.
type StoreResult struct {
	Bundle      string `json:"bundle"`
	DB          string `json:"db"`
	ID          string `json:"id"`
	Path        string `json:"path"`
	Origin      string `json:"origin"`
	Created     bool   `json:"created"`
	Updated     bool   `json:"updated"`
	ContentHash string `json:"content_hash"`
}

// CodecInfo describes one available body codec.
type CodecInfo struct {
	Name          string `json:"name"`
	Source        string `json:"source"`
	Path          string `json:"path,omitempty"`
	CanCompress   bool   `json:"can_compress"`
	CanDecompress bool   `json:"can_decompress"`
}

// CodecList is the result of `kumonosu codecs list`.
type CodecList struct {
	Codecs []CodecInfo `json:"codecs"`
}

// OperationRequest is the transport-neutral request shape for stdio/MCP.
type OperationRequest struct {
	ID               string          `json:"id,omitempty"`
	Op               OperationName   `json:"op"`
	Path             string          `json:"path,omitempty"`
	Content          *string         `json:"content,omitempty"`
	Type             string          `json:"type,omitempty"`
	Keywords         []string        `json:"keywords,omitempty"`
	Title            *string         `json:"title,omitempty"`
	Description      *string         `json:"description,omitempty"`
	Frontmatter      json.RawMessage `json:"frontmatter,omitempty"`
	Query            string          `json:"query,omitempty"`
	Mode             SearchMode      `json:"mode,omitempty"`
	TopK             *int            `json:"top_k,omitempty"`
	Filters          []SearchFilter  `json:"filters,omitempty"`
	Parallelism      int             `json:"parallelism,omitempty"`
	Tokenizer        string          `json:"tokenizer,omitempty"`
	Target           string          `json:"target,omitempty"`
	From             string          `json:"from,omitempty"`
	To               string          `json:"to,omitempty"`
	Types            []string        `json:"types,omitempty"`
	Tags             []string        `json:"tags,omitempty"`
	Status           string          `json:"status,omitempty"`
	Limit            *int            `json:"limit,omitempty"`
	FailOn           AuditFailOn     `json:"fail_on,omitempty"`
	VerifyKeys       bool            `json:"verify_keys,omitempty"`
	Decrypt          bool            `json:"decrypt,omitempty"`
	Depth            *int            `json:"depth,omitempty"`
	Direction        RelateDirection `json:"direction,omitempty"`
	Relations        []RelationKind  `json:"relations,omitempty"`
	DB               string          `json:"db,omitempty"`
	Strict           bool            `json:"strict,omitempty"`
	Permissive       bool            `json:"permissive,omitempty"`
	Assets           bool            `json:"assets,omitempty"`
	NoAssets         bool            `json:"no_assets,omitempty"`
	AssetTypes       []string        `json:"asset_types,omitempty"`
	Codec            string          `json:"codec,omitempty"`
	CodecSet         bool            `json:"codec_set,omitempty"`
	Enricher         string          `json:"enricher,omitempty"`
	Embedder         string          `json:"embedder,omitempty"`
	Rerank           string          `json:"rerank,omitempty"`
	Scorer           string          `json:"scorer,omitempty"`
	ScorerWeight     *float64        `json:"scorer_weight,omitempty"`
	CandidateK       *int            `json:"candidate_k,omitempty"`
	TimeoutMS        int64           `json:"timeout_ms,omitempty"`
	Sources          []SourceSpec    `json:"sources,omitempty"`
	Source           *SourceContext  `json:"-"`
	WorkspaceRoot    string          `json:"-"`
	Out              string          `json:"out,omitempty"`
	Format           string          `json:"format,omitempty"`
	KeyID            string          `json:"key_id,omitempty"`
	Provider         string          `json:"provider,omitempty"`
	Force            bool            `json:"force,omitempty"`
	Confirmed        bool            `json:"confirmed,omitempty"`
	DryRun           bool            `json:"dry_run,omitempty"`
	Scope            string          `json:"scope,omitempty"`
	DocWorkspaceRoot string          `json:"doc_workspace_root,omitempty"`
	SourceType       string          `json:"source_type,omitempty"`
	SourceURI        string          `json:"source_uri,omitempty"`
	Sensitive        *bool           `json:"sensitive,omitempty"`
	Reveal           bool            `json:"reveal,omitempty"`
	Trash            *bool           `json:"trash,omitempty"`
	SessionID        string          `json:"session_id,omitempty"`
	Cursor           string          `json:"cursor,omitempty"`
	DeletedScope     string          `json:"deleted_scope,omitempty"`
	DeletedSessionID string          `json:"deleted_session_id,omitempty"`
	RedactTargets    []RedactTarget  `json:"redact_targets,omitempty"`
	Actor            string          `json:"actor,omitempty"`
	Since            *int64          `json:"since,omitempty"`
	IncludeChunks    bool            `json:"include_chunks,omitempty"`
	TagsSet          bool            `json:"-"`
}

// OperationError is the stable error shape shared by CLI and future transports.
type OperationError struct {
	Code    ErrorCode      `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// SuccessEnvelope is a successful machine response.
type SuccessEnvelope struct {
	ID       string `json:"id,omitempty"`
	Contract string `json:"contract"`
	CLI      string `json:"cli"`
	OK       bool   `json:"ok"`
	Result   any    `json:"result"`
}

// FailureEnvelope is a failed machine response.
type FailureEnvelope struct {
	ID       string         `json:"id,omitempty"`
	Contract string         `json:"contract"`
	CLI      string         `json:"cli"`
	OK       bool           `json:"ok"`
	Error    OperationError `json:"error"`
}
