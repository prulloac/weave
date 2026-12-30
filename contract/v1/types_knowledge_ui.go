package contractv1

// DocumentChunk is one heading-aware chunk derived from a document body.
type DocumentChunk struct {
	ID      string `json:"id"`
	DocID   string `json:"doc_id"`
	Index   int    `json:"index"`
	Heading string `json:"heading,omitempty"`
	Content string `json:"content"`
}

// RedactTarget describes one redaction replacement against a document or chunk.
type RedactTarget struct {
	Span        string `json:"span,omitempty"`
	Start       *int   `json:"start,omitempty"`
	End         *int   `json:"end,omitempty"`
	ChunkID     string `json:"chunk_id,omitempty"`
	Replacement string `json:"replacement,omitempty"`
}

// AuditLogEntry is one append-only lifecycle audit event.
type AuditLogEntry struct {
	ID        int64  `json:"id"`
	Action    string `json:"action"`
	DocID     string `json:"doc_id"`
	Actor     string `json:"actor"`
	Detail    string `json:"detail,omitempty"`
	CreatedAt int64  `json:"created_at"`
}

// AuditLogResult is the result of querying the append-only audit log.
type AuditLogResult struct {
	Entries []AuditLogEntry `json:"entries"`
	Limit   int             `json:"limit"`
}

// ChangesResult reports documents mutated since a monotonic revision cursor.
type ChangesResult struct {
	Revision int64    `json:"revision"`
	Since    int64    `json:"since"`
	DocIDs   []string `json:"doc_ids"`
}

// UpdateResult is the result of a partial metadata update.
type UpdateResult struct {
	Bundle    string `json:"bundle"`
	DB        string `json:"db"`
	ID        string `json:"id"`
	UpdatedAt int64  `json:"updated_at"`
	Revision  int64  `json:"revision"`
}

// RedactResult is the result of redacting spans from a document.
type RedactResult struct {
	Bundle       string `json:"bundle"`
	DB           string `json:"db"`
	ID           string `json:"id"`
	Replacements int    `json:"replacements"`
	ChunkCount   int    `json:"chunk_count"`
	UpdatedAt    int64  `json:"updated_at"`
	Revision     int64  `json:"revision"`
}

// DeleteResult is the result of soft-deleting a document.
type DeleteResult struct {
	Bundle           string `json:"bundle"`
	DB               string `json:"db"`
	ID               string `json:"id"`
	DeletedAt        int64  `json:"deleted_at"`
	DeletedScope     string `json:"deleted_scope"`
	DeletedSessionID string `json:"deleted_session_id,omitempty"`
	Revision         int64  `json:"revision"`
}

// RestoreResult is the result of restoring a soft-deleted document.
type RestoreResult struct {
	Bundle    string `json:"bundle"`
	DB        string `json:"db"`
	ID        string `json:"id"`
	UpdatedAt int64  `json:"updated_at"`
	Revision  int64  `json:"revision"`
}

// ListPageResult is a cursor-paginated list response.
type ListPageResult struct {
	Items      []ListResult `json:"items"`
	NextCursor string       `json:"next_cursor,omitempty"`
}
