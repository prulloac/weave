// Package contractv1 contains the hand-written Go representation of the
// language-neutral Kumonosu contract v1. The JSON Schemas under schema/ are
// authoritative; these structs are validated against them in CI.
package contractv1

import (
	"encoding/json"
	"regexp"
)

var relationKindPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// ValidRelationKind reports whether a relation kind has a valid contract name.
func ValidRelationKind(kind RelationKind) bool {
	return relationKindPattern.MatchString(string(kind))
}

type OkfVersion string

const (
	OkfVersion02 OkfVersion = "0.2"
)

type ConceptStatus string

const (
	StatusDraft      ConceptStatus = "draft"
	StatusStable     ConceptStatus = "stable"
	StatusDeprecated ConceptStatus = "deprecated"
)

type SearchMode string

const (
	SearchKeyword  SearchMode = "keyword"
	SearchFuzzy    SearchMode = "fuzzy"
	SearchHybrid   SearchMode = "hybrid"
	SearchBM25     SearchMode = "bm25"
	SearchSemantic SearchMode = "semantic"
)

type SearchField string

const (
	FieldTitle       SearchField = "title"
	FieldKeywords    SearchField = "keywords"
	FieldDescription SearchField = "description"
	FieldBody        SearchField = "body"
)

type AuditFailOn string

const (
	AuditFailOnError   AuditFailOn = "error"
	AuditFailOnWarning AuditFailOn = "warning"
	AuditFailOnNone    AuditFailOn = "none"
)

type AuditSeverity string

const (
	AuditSeverityError   AuditSeverity = "error"
	AuditSeverityWarning AuditSeverity = "warning"
	AuditSeverityInfo    AuditSeverity = "info"
)

type AuditFindingCode string

const (
	AuditMissingFrontmatter     AuditFindingCode = "MISSING_FRONTMATTER"
	AuditMissingType            AuditFindingCode = "MISSING_TYPE"
	AuditMissingKeywords        AuditFindingCode = "MISSING_KEYWORDS"
	AuditBrokenLink             AuditFindingCode = "BROKEN_LINK"
	AuditBrokenRelated          AuditFindingCode = "BROKEN_RELATED"
	AuditMissingIndexTarget     AuditFindingCode = "MISSING_INDEX_TARGET"
	AuditUnindexedConcept       AuditFindingCode = "UNINDEXED_CONCEPT"
	AuditOrphanConcept          AuditFindingCode = "ORPHAN_CONCEPT"
	AuditUnsupportedOKFVersion  AuditFindingCode = "UNSUPPORTED_OKF_VERSION"
	AuditEmptyBundle            AuditFindingCode = "EMPTY_BUNDLE"
	AuditDanglingExternal       AuditFindingCode = "DANGLING_EXTERNAL"
	AuditKeyUnavailable         AuditFindingCode = "KEY_UNAVAILABLE"
	AuditCodecMissing           AuditFindingCode = "CODEC_MISSING"
	AuditTypeSchemaInvalid      AuditFindingCode = "TYPE_SCHEMA_INVALID"
	AuditTypeSchemaUnsupported  AuditFindingCode = "TYPE_SCHEMA_UNSUPPORTED"
	AuditEmbeddingStale         AuditFindingCode = "EMBEDDING_STALE"
	AuditEmbeddingIndexMismatch AuditFindingCode = "EMBEDDING_INDEX_MISMATCH"
)

type RelateDirection string

const (
	RelateOut  RelateDirection = "out"
	RelateIn   RelateDirection = "in"
	RelateBoth RelateDirection = "both"
)

type ErrorCode string

const (
	ErrInvalidRequest        ErrorCode = "INVALID_REQUEST"
	ErrInvalidRoot           ErrorCode = "INVALID_ROOT"
	ErrPermissionDenied      ErrorCode = "PERMISSION_DENIED"
	ErrParseError            ErrorCode = "PARSE_ERROR"
	ErrConceptNotFound       ErrorCode = "CONCEPT_NOT_FOUND"
	ErrDocumentIDConflict    ErrorCode = "DOCUMENT_ID_CONFLICT"
	ErrDestinationExists     ErrorCode = "DESTINATION_EXISTS"
	ErrMoveFailed            ErrorCode = "MOVE_FAILED"
	ErrPathNotFound          ErrorCode = "PATH_NOT_FOUND"
	ErrBundleNotIndexed      ErrorCode = "BUNDLE_NOT_INDEXED"
	ErrPrivacyDirective      ErrorCode = "PRIVACY_DIRECTIVE_INVALID"
	ErrPrivacyKey            ErrorCode = "PRIVACY_KEY_UNAVAILABLE"
	ErrPrivacyProvider       ErrorCode = "PRIVACY_PROVIDER_UNSUPPORTED"
	ErrPrivacyDecrypt        ErrorCode = "PRIVACY_DECRYPT_FAILED"
	ErrConfirmation          ErrorCode = "CONFIRMATION_REQUIRED"
	ErrExtensionMissing      ErrorCode = "EXTENSION_NOT_FOUND"
	ErrExtensionRequirement  ErrorCode = "EXTENSION_REQUIREMENT_UNMET"
	ErrExtensionTimeout      ErrorCode = "EXTENSION_TIMEOUT"
	ErrExtensionFailed       ErrorCode = "EXTENSION_FAILED"
	ErrExtensionProto        ErrorCode = "EXTENSION_PROTOCOL"
	ErrExtensionUntrusted    ErrorCode = "EXTENSION_UNTRUSTED"
	ErrSourceNotFound        ErrorCode = "SOURCE_NOT_FOUND"
	ErrSourceUnsupported     ErrorCode = "SOURCE_UNSUPPORTED"
	ErrTypeSchemaInvalid     ErrorCode = "TYPE_SCHEMA_INVALID"
	ErrTypeSchemaUnsupported ErrorCode = "TYPE_SCHEMA_UNSUPPORTED"
	ErrTokenizerNotFound     ErrorCode = "TOKENIZER_NOT_FOUND"
	ErrTokenizerChanged      ErrorCode = "TOKENIZER_CHANGED"
	ErrTokenizerProtocol     ErrorCode = "TOKENIZER_PROTOCOL"
	ErrTokenizerTimeout      ErrorCode = "TOKENIZER_TIMEOUT"
	ErrExtensionDataInvalid  ErrorCode = "EXTENSION_DATA_INVALID"
	ErrExtensionDataTooLarge ErrorCode = "EXTENSION_DATA_TOO_LARGE"
	ErrExtensionDataQuota    ErrorCode = "EXTENSION_DATA_QUOTA"
	ErrExtensionDataNotFound ErrorCode = "EXTENSION_DATA_NOT_FOUND"
	ErrAssetTypesRequired    ErrorCode = "ASSET_TYPES_REQUIRED"
	ErrBlobsRequireDB        ErrorCode = "BLOBS_REQUIRE_DB"
	ErrCodecNotFound         ErrorCode = "CODEC_NOT_FOUND"
	ErrCodecUnavailable      ErrorCode = "CODEC_UNAVAILABLE"
	ErrCodecFailed           ErrorCode = "CODEC_FAILED"
	ErrCodecTimeout          ErrorCode = "CODEC_TIMEOUT"
	ErrCodecProtocol         ErrorCode = "CODEC_PROTOCOL"
	ErrBodyDecode            ErrorCode = "BODY_DECODE_FAILED"
	ErrInternal              ErrorCode = "INTERNAL"
)

type OperationName string

const (
	OpContract   OperationName = "contract"
	OpParse      OperationName = "parse"
	OpGraph      OperationName = "graph"
	OpSearch     OperationName = "search"
	OpList       OperationName = "list"
	OpShow       OperationName = "show"
	OpBacklinks  OperationName = "backlinks"
	OpPath       OperationName = "path"
	OpVersion    OperationName = "version"
	OpAudit      OperationName = "audit"
	OpRelate     OperationName = "relate"
	OpExplain    OperationName = "explain"
	OpIngest     OperationName = "ingest"
	OpRebuild    OperationName = "rebuild"
	OpSync       OperationName = "sync"
	OpMv         OperationName = "mv"
	OpStore      OperationName = "store"
	OpUpdate     OperationName = "update"
	OpRedact     OperationName = "redact"
	OpDelete     OperationName = "delete"
	OpRestore    OperationName = "restore"
	OpAuditLog   OperationName = "audit_log"
	OpChanges    OperationName = "changes"
	OpExtensions OperationName = "extensions"
	OpExport     OperationName = "export"
	OpCodecs     OperationName = "codecs"
)

// OkfLink is a single Markdown link extracted from a concept body.
type OkfLink struct {
	Raw              string  `json:"raw"`
	Target           string  `json:"target"`
	Resolved         *string `json:"resolved,omitempty"`
	ResolvesInBundle bool    `json:"resolves_in_bundle"`
}

// RelationKind is one graph relation kind.
type RelationKind string

const (
	RelationLink       RelationKind = "link"
	RelationRelated    RelationKind = "related"
	RelationImports    RelationKind = "imports"
	RelationDeclares   RelationKind = "declares"
	RelationReferences RelationKind = "references"
	RelationCalls      RelationKind = "calls"
	RelationInherits   RelationKind = "inherits"
	RelationImplements RelationKind = "implements"
	RelationContains   RelationKind = "contains"
	RelationDependsOn  RelationKind = "depends_on"
	RelationParentOf   RelationKind = "parent_of"
)

// ConceptRelation is one extension-provided relation from this concept to another.
type ConceptRelation struct {
	To   string       `json:"to"`
	Kind RelationKind `json:"kind"`
	Raw  *string      `json:"raw,omitempty"`
}

// OkfConcept is one parsed OKF concept document.
type OkfConcept struct {
	ID               string            `json:"id"`
	Path             string            `json:"path"`
	Origin           string            `json:"origin,omitempty"`
	Frontmatter      map[string]any    `json:"frontmatter"`
	Type             string            `json:"type"`
	Keywords         []string          `json:"keywords"`
	Title            *string           `json:"title,omitempty"`
	Description      *string           `json:"description,omitempty"`
	Tags             []string          `json:"tags,omitempty"`
	Status           *ConceptStatus    `json:"status,omitempty"`
	Body             string            `json:"body"`
	Links            []OkfLink         `json:"links"`
	Relations        []ConceptRelation `json:"relations,omitempty"`
	Privacy          *PrivacyDirective `json:"privacy,omitempty"`
	ContentKind      string            `json:"content_kind,omitempty"`
	MediaType        string            `json:"media_type,omitempty"`
	ContentMetadata  map[string]any    `json:"content_metadata,omitempty"`
	Scope            string            `json:"scope,omitempty"`
	DocWorkspaceRoot string            `json:"workspace_root,omitempty"`
	SourceType       string            `json:"source_type,omitempty"`
	SourceURI        string            `json:"source_uri,omitempty"`
	Sensitive        *bool             `json:"sensitive,omitempty"`
	CreatedAt        int64             `json:"created_at,omitempty"`
	UpdatedAt        int64             `json:"updated_at,omitempty"`
	DeletedAt        *int64            `json:"deleted_at,omitempty"`
	DeletedScope     string            `json:"deleted_scope,omitempty"`
	DeletedSessionID string            `json:"deleted_session_id,omitempty"`
	BodyBytes        []byte            `json:"-"`
	BodyText         bool              `json:"-"`
	BodyForm         string            `json:"-"`
	BodyCodec        string            `json:"-"`
	Size             int64             `json:"-"`
	StoredSize       int64             `json:"-"`
	ContentHash      string            `json:"-"`
}

// IndexEntry is one root index.md listing entry.
type IndexEntry struct {
	Title       string  `json:"title"`
	Target      string  `json:"target"`
	Description *string `json:"description,omitempty"`
}

// ConceptValidation records per-concept conformance.
type ConceptValidation struct {
	ID             string   `json:"id"`
	HasFrontmatter bool     `json:"has_frontmatter"`
	HasType        bool     `json:"has_type"`
	HasKeywords    bool     `json:"has_keywords"`
	Warnings       []string `json:"warnings"`
}

// Validation records bundle-level conformance.
type Validation struct {
	Valid      bool                `json:"valid"`
	Permissive bool                `json:"permissive,omitempty"`
	Concepts   []ConceptValidation `json:"concepts"`
	Warnings   []string            `json:"warnings"`
}

// Bundle is the parsed OKF bundle exposed by `kumonosu parse`.
type Bundle struct {
	Root       string       `json:"root"`
	OkfVersion *OkfVersion  `json:"okf_version,omitempty"`
	Concepts   []OkfConcept `json:"concepts"`
	Index      []IndexEntry `json:"index,omitempty"`
	Validation Validation   `json:"validation"`
}

// GraphNode is a concept node with degree metadata.
type GraphNode struct {
	ID        string         `json:"id"`
	Path      string         `json:"path"`
	Type      string         `json:"type"`
	Source    string         `json:"source,omitempty"`
	Title     string         `json:"title"`
	Keywords  []string       `json:"keywords"`
	Status    *ConceptStatus `json:"status,omitempty"`
	Tags      []string       `json:"tags,omitempty"`
	InDegree  int            `json:"in_degree"`
	OutDegree int            `json:"out_degree"`
}

// GraphEdge is a directed edge between concepts.
type GraphEdge struct {
	From   string  `json:"from"`
	To     string  `json:"to"`
	Source string  `json:"source"`
	Raw    *string `json:"raw,omitempty"`
}

// Graph is the full graph view, including dangling targets.
type Graph struct {
	Nodes    []GraphNode          `json:"nodes"`
	Edges    []GraphEdge          `json:"edges"`
	Dangling map[string][]OkfLink `json:"dangling"`
}

// PrivacyPolicy is one declared privacy treatment.
type PrivacyPolicy string

const (
	PrivacyNone     PrivacyPolicy = "none"
	PrivacyEncrypt  PrivacyPolicy = "encrypt"
	PrivacyTokenize PrivacyPolicy = "tokenize"
	PrivacyHash     PrivacyPolicy = "hash"
	PrivacyMixed    PrivacyPolicy = "mixed"
)

// PrivacyDirective is one declared policy from frontmatter or an inline comment.
type PrivacyDirective struct {
	Policy       PrivacyPolicy `json:"policy"`
	Provider     string        `json:"provider,omitempty"`
	KeyID        string        `json:"key_id,omitempty"`
	ProviderName string        `json:"provider_name,omitempty"`
	KeyVersion   int           `json:"key_version,omitempty"`
	Encoded      bool          `json:"encoded,omitempty"`
}

// PrivacyState is the stored privacy summary for one concept.
type PrivacyState struct {
	Policy    PrivacyPolicy `json:"policy"`
	Provider  string        `json:"provider,omitempty"`
	KeyID     string        `json:"key_id,omitempty"`
	Redacted  bool          `json:"redacted"`
	Decrypted bool          `json:"decrypted"`
}

// KeywordHit is a keyword-dimension search result.
type KeywordHit struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Path            string   `json:"path"`
	Type            string   `json:"type"`
	Source          string   `json:"source,omitempty"`
	Keywords        []string `json:"keywords"`
	MatchedKeywords []string `json:"matched_keywords"`
	Score           float64  `json:"score"`
	RerankScore     *float64 `json:"rerank_score,omitempty"`
	ScorerScore     *float64 `json:"scorer_score,omitempty"`
}

// FuzzyHit is a fuzzy-dimension search result.
type FuzzyHit struct {
	ID            string        `json:"id"`
	Title         string        `json:"title"`
	Path          string        `json:"path"`
	Type          string        `json:"type"`
	Source        string        `json:"source,omitempty"`
	Score         float64       `json:"score"`
	MatchedFields []SearchField `json:"matched_fields"`
	Snippet       *string       `json:"snippet,omitempty"`
	RerankScore   *float64      `json:"rerank_score,omitempty"`
	ScorerScore   *float64      `json:"scorer_score,omitempty"`
}

// HybridHit is a combined search result.
type HybridHit struct {
	ID              string        `json:"id"`
	Title           string        `json:"title"`
	Path            string        `json:"path"`
	Type            string        `json:"type"`
	Source          string        `json:"source,omitempty"`
	KeywordScore    float64       `json:"keyword_score"`
	LexicalScore    float64       `json:"lexical_score,omitempty"`
	FuzzyScore      float64       `json:"fuzzy_score"`
	TotalScore      float64       `json:"total_score"`
	MatchedKeywords []string      `json:"matched_keywords"`
	MatchedFields   []SearchField `json:"matched_fields"`
	Snippet         *string       `json:"snippet,omitempty"`
	RerankScore     *float64      `json:"rerank_score,omitempty"`
	ScorerScore     *float64      `json:"scorer_score,omitempty"`
}

// LexicalHit is one BM25 lexical search result.
type LexicalHit struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Path        string   `json:"path"`
	Type        string   `json:"type"`
	Source      string   `json:"source,omitempty"`
	RawScore    float64  `json:"raw_score"`
	Score       float64  `json:"score"`
	RerankScore *float64 `json:"rerank_score,omitempty"`
	ScorerScore *float64 `json:"scorer_score,omitempty"`
}

// SemanticHit is one semantic search result.
type SemanticHit struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Path           string   `json:"path"`
	Type           string   `json:"type"`
	Source         string   `json:"source,omitempty"`
	Keywords       []string `json:"keywords,omitempty"`
	MediaType      string   `json:"media_type,omitempty"`
	SemanticScore  float64  `json:"semantic_score"`
	EmbeddingModel string   `json:"embedding_model"`
	EmbeddingDim   int      `json:"embedding_dim"`
}

// ScorerInfo describes the scorer applied to one search response.
type ScorerInfo struct {
	Name       string  `json:"name"`
	Weight     float64 `json:"weight"`
	CandidateK int     `json:"candidate_k"`
}

// SearchResponse contains the keyword, fuzzy, hybrid, lexical and semantic top-K lists.
// SearchFilter is one metadata filter applied to a search.
type SearchFilter struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// SearchResponse is the result of one search invocation.
type SearchResponse struct {
	Query    string         `json:"query"`
	Mode     SearchMode     `json:"mode"`
	TopK     int            `json:"top_k"`
	Filters  []SearchFilter `json:"filters,omitempty"`
	Keyword  []KeywordHit   `json:"keyword"`
	Fuzzy    []FuzzyHit     `json:"fuzzy"`
	Hybrid   []HybridHit    `json:"hybrid"`
	Lexical  []LexicalHit   `json:"lexical,omitempty"`
	Semantic []SemanticHit  `json:"semantic,omitempty"`
	Scorer   *ScorerInfo    `json:"scorer,omitempty"`
}

// ListResult is one metadata-filtered concept.
type ListResult struct {
	ID               string         `json:"id"`
	Title            string         `json:"title"`
	Path             string         `json:"path"`
	Type             string         `json:"type"`
	Source           string         `json:"source,omitempty"`
	Origin           string         `json:"origin,omitempty"`
	Keywords         []string       `json:"keywords"`
	Status           *ConceptStatus `json:"status,omitempty"`
	Tags             []string       `json:"tags,omitempty"`
	ContentKind      string         `json:"content_kind,omitempty"`
	MediaType        string         `json:"media_type,omitempty"`
	Scope            string         `json:"scope,omitempty"`
	DocWorkspaceRoot string         `json:"workspace_root,omitempty"`
	SourceType       string         `json:"source_type,omitempty"`
	SourceURI        string         `json:"source_uri,omitempty"`
	Sensitive        *bool          `json:"sensitive,omitempty"`
	CreatedAt        int64          `json:"created_at,omitempty"`
	UpdatedAt        int64          `json:"updated_at,omitempty"`
	DeletedAt        *int64         `json:"deleted_at,omitempty"`
	DeletedScope     string         `json:"deleted_scope,omitempty"`
	DeletedSessionID string         `json:"deleted_session_id,omitempty"`
	ChunkCount       *int           `json:"chunk_count,omitempty"`
	Snippet          string         `json:"snippet,omitempty"`
	Score            *float64       `json:"score,omitempty"`
}

type ListResults []ListResult

// ShowLink is an outbound link on a concept page.
type ShowLink struct {
	Raw              string `json:"raw"`
	Target           string `json:"target"`
	ResolvesInBundle bool   `json:"resolves_in_bundle"`
}

// ShowResult is the detailed concept view.
type ShowResult struct {
	ID               string             `json:"id"`
	Path             string             `json:"path"`
	Type             string             `json:"type"`
	Source           string             `json:"source,omitempty"`
	Origin           string             `json:"origin,omitempty"`
	Keywords         []string           `json:"keywords"`
	Title            *string            `json:"title,omitempty"`
	Description      *string            `json:"description,omitempty"`
	Tags             []string           `json:"tags,omitempty"`
	Status           *ConceptStatus     `json:"status,omitempty"`
	Frontmatter      map[string]any     `json:"frontmatter,omitempty"`
	Body             string             `json:"body"`
	Links            []ShowLink         `json:"links"`
	Backlinks        []string           `json:"backlinks"`
	Privacy          *PrivacyState      `json:"privacy,omitempty"`
	ExtensionData    []ExtensionDataRef `json:"extension_data,omitempty"`
	ContentKind      string             `json:"content_kind,omitempty"`
	MediaType        string             `json:"media_type,omitempty"`
	ContentMetadata  map[string]any     `json:"content_metadata,omitempty"`
	BodyForm         string             `json:"body_form,omitempty"`
	BodyCodec        string             `json:"body_codec,omitempty"`
	Size             int64              `json:"size,omitempty"`
	StoredSize       int64              `json:"stored_size,omitempty"`
	ContentHash      string             `json:"content_hash,omitempty"`
	BlobURI          string             `json:"blob_uri,omitempty"`
	Scope            string             `json:"scope,omitempty"`
	DocWorkspaceRoot string             `json:"workspace_root,omitempty"`
	SourceType       string             `json:"source_type,omitempty"`
	SourceURI        string             `json:"source_uri,omitempty"`
	Sensitive        *bool              `json:"sensitive,omitempty"`
	Masked           *bool              `json:"masked,omitempty"`
	CreatedAt        int64              `json:"created_at,omitempty"`
	UpdatedAt        int64              `json:"updated_at,omitempty"`
	DeletedAt        *int64             `json:"deleted_at,omitempty"`
	DeletedScope     string             `json:"deleted_scope,omitempty"`
	DeletedSessionID string             `json:"deleted_session_id,omitempty"`
	Chunks           []DocumentChunk    `json:"chunks,omitempty"`
	BodyBytes        []byte             `json:"-"`
}

// ExtensionDataRef is one opaque extension-owned artifact bound to a document.
type ExtensionDataRef struct {
	Extension string         `json:"extension"`
	Key       string         `json:"key"`
	MediaType string         `json:"media_type,omitempty"`
	Size      int64          `json:"size"`
	SHA256    string         `json:"sha256"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

// ExtensionDataItem is one CLI extension-data result with its document binding.
type ExtensionDataItem struct {
	Extension string          `json:"extension"`
	DocID     string          `json:"doc_id"`
	Key       string          `json:"key"`
	MediaType string          `json:"media_type,omitempty"`
	Size      int64           `json:"size"`
	SHA256    string          `json:"sha256"`
	Metadata  json.RawMessage `json:"metadata,omitempty"`
}

// ExtensionDataListResult is the result of `kumonosu extensions data list --json`.
type ExtensionDataListResult struct {
	Data []ExtensionDataItem `json:"data"`
}

// Backlink is a concept that references another concept.
type Backlink struct {
	From  string `json:"from"`
	Title string `json:"title"`
}

// BacklinksResult lists incoming references.
type BacklinksResult struct {
	ID        string     `json:"id"`
	Backlinks []Backlink `json:"backlinks"`
}

// PathResult is a shortest directed path, or null when disconnected.
type PathResult struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Source string   `json:"source,omitempty"`
	Path   []string `json:"path"`
}

// AuditFinding is one conformance or graph-quality issue.
type AuditFinding struct {
	Code     AuditFindingCode `json:"code"`
	Severity AuditSeverity    `json:"severity"`
	Source   string           `json:"source,omitempty"`
	Concept  string           `json:"concept,omitempty"`
	Target   string           `json:"target,omitempty"`
	Message  string           `json:"message"`
}

// AuditSummary contains deterministic counts for an audit report.
type AuditSummary struct {
	Concepts            int  `json:"concepts"`
	Valid               bool `json:"valid"`
	Edges               int  `json:"edges"`
	Orphans             int  `json:"orphans"`
	BrokenLinks         int  `json:"broken_links"`
	MissingKeywords     int  `json:"missing_keywords"`
	MissingIndexTargets int  `json:"missing_index_targets"`
	UnindexedConcepts   int  `json:"unindexed_concepts"`
}

// AuditReport is the result of `kumonosu audit`.
type AuditReport struct {
	Path     string         `json:"path"`
	OK       bool           `json:"ok"`
	FailOn   AuditFailOn    `json:"fail_on"`
	Summary  AuditSummary   `json:"summary"`
	Findings []AuditFinding `json:"findings"`
}

// RelateEdge is a traversed graph edge annotated with its hop depth.
type RelateEdge struct {
	From   string  `json:"from"`
	To     string  `json:"to"`
	Source string  `json:"source"`
	Raw    *string `json:"raw,omitempty"`
	Depth  int     `json:"depth"`
}

// RelateResult is the bounded graph neighborhood returned by `kumonosu relate`.
type RelateResult struct {
	Root      string          `json:"root"`
	Source    string          `json:"source,omitempty"`
	Direction RelateDirection `json:"direction"`
	Depth     int             `json:"depth"`
	Nodes     []GraphNode     `json:"nodes"`
	Edges     []RelateEdge    `json:"edges"`
}

type ExplainKeywordMatch string

const (
	ExplainMatchExact  ExplainKeywordMatch = "exact"
	ExplainMatchPrefix ExplainKeywordMatch = "prefix"
	ExplainMatchNone   ExplainKeywordMatch = "none"
)
