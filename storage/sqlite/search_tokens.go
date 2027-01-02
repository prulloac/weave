package sqlite

import (
	"context"
	"database/sql"
	"encoding/binary"
	"sort"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/search"
)

// populateSearchTokens rebuilds a bundle's fuzzy postings from the committed
// stored documents. Positions are assigned in the same sorted searchable ID
// order as searchDocumentIDs (privacy_policy = 'none'), so protected documents
// never contribute plaintext tokens and postings always align with fuzzy IDs.
func populateSearchTokens(
	ctx context.Context,
	tx *sql.Tx,
	root string,
) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM search_tokens WHERE bundle_root = ?", root); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id, title, description, body_raw, content_metadata
		FROM documents
		WHERE bundle_root = ? AND privacy_policy = 'none'
		ORDER BY id`, root)
	if err != nil {
		return err
	}
	type searchTokenDocument struct {
		title, description, body string
	}
	documents := make([]searchTokenDocument, 0)
	for rows.Next() {
		var id, title, metadata string
		var description, bodyRaw sql.NullString
		if err := rows.Scan(&id, &title, &description, &bodyRaw, &metadata); err != nil {
			rows.Close()
			return err
		}
		body := bodyRaw.String
		if !bodyRaw.Valid {
			body = metadataText(metadata)
		}
		if title == "" {
			title = id
		}
		documents = append(documents, searchTokenDocument{
			title:       title,
			description: description.String,
			body:        search.StripMarkdown(body),
		})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	postings := map[string]map[string][]int32{
		string(contractv1.FieldTitle):       {},
		string(contractv1.FieldDescription): {},
		string(contractv1.FieldBody):        {},
	}
	for position, document := range documents {
		texts := map[string]string{
			string(contractv1.FieldTitle):       document.title,
			string(contractv1.FieldDescription): document.description,
			string(contractv1.FieldBody):        document.body,
		}
		for _, field := range []string{
			string(contractv1.FieldTitle),
			string(contractv1.FieldDescription),
			string(contractv1.FieldBody),
		} {
			for _, token := range uniqueTokens(search.Tokenize(texts[field])) {
				postings[field][token] = append(postings[field][token], int32(position))
			}
		}
	}

	for _, field := range []string{
		string(contractv1.FieldTitle),
		string(contractv1.FieldDescription),
		string(contractv1.FieldBody),
	} {
		tokens := make([]string, 0, len(postings[field]))
		for token := range postings[field] {
			tokens = append(tokens, token)
		}
		sort.Strings(tokens)
		for _, token := range tokens {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO search_tokens (bundle_root, field, token, postings)
				VALUES (?, ?, ?, ?)`,
				root, field, token, encodePostings(postings[field][token])); err != nil {
				return err
			}
		}
	}
	return nil
}

func uniqueTokens(tokens []string) []string {
	seen := make(map[string]bool, len(tokens))
	result := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if token == "" || seen[token] {
			continue
		}
		seen[token] = true
		result = append(result, token)
	}
	return result
}

func encodePostings(values []int32) []byte {
	data := make([]byte, 0, len(values))
	var previous int32
	for _, value := range values {
		data = binary.AppendUvarint(data, uint64(uint32(value-previous)))
		previous = value
	}
	return data
}

func decodePostings(data []byte) []int32 {
	values := make([]int32, 0, len(data))
	var previous int32
	for len(data) > 0 {
		delta, read := binary.Uvarint(data)
		if read <= 0 {
			break
		}
		previous += int32(delta)
		values = append(values, previous)
		data = data[read:]
	}
	return values
}
