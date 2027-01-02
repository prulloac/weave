package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/search"
)

func populateFTS(ctx context.Context, tx *sql.Tx, root string) error {
	return populateFTSWithTokenizer(ctx, tx, root, nil)
}

func populateFTSWithTokenizer(ctx context.Context, tx *sql.Tx, root string, tokenizer *Tokenizer) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM fts_documents WHERE bundle_root = ?", root); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT rowid, id, title, keywords_json, description, body_raw,
		       content_metadata, privacy_policy
		FROM documents WHERE bundle_root = ? ORDER BY id`, root)
	if err != nil {
		return err
	}
	type ftsRow struct {
		rowid                             int64
		id, title, keywords, body, policy string
		description                       sql.NullString
	}
	entries := make([]ftsRow, 0)
	for rows.Next() {
		var (
			entry    ftsRow
			bodyRaw  sql.NullString
			metadata string
		)
		if err := rows.Scan(&entry.rowid, &entry.id, &entry.title, &entry.keywords, &entry.description,
			&bodyRaw, &metadata, &entry.policy); err != nil {
			rows.Close()
			return err
		}
		entry.body = bodyRaw.String
		if !bodyRaw.Valid {
			entry.body = metadataText(metadata)
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, entry := range entries {
		if contractv1.PrivacyPolicy(entry.policy) == contractv1.PrivacyEncrypt {
			continue
		}
		var keywords []string
		if err := json.Unmarshal([]byte(entry.keywords), &keywords); err != nil {
			return err
		}
		title, err := tokenizedField(ctx, tokenizer, entry.title)
		if err != nil {
			return err
		}
		keywordText, err := tokenizedField(ctx, tokenizer, strings.Join(keywords, " "))
		if err != nil {
			return err
		}
		description, err := tokenizedField(ctx, tokenizer, entry.description.String)
		if err != nil {
			return err
		}
		body, err := tokenizedField(ctx, tokenizer, search.StripMarkdown(entry.body))
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO fts_documents (rowid, bundle_root, id, title, keywords, description, body)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			entry.rowid, root, entry.id, title, keywordText, description, body)
		if err != nil {
			return err
		}
	}
	return nil
}

func metadataText(value string) string {
	var metadata struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(value), &metadata); err != nil {
		return ""
	}
	return metadata.Text
}

func deleteFTSByPath(ctx context.Context, tx *sql.Tx, root, path string) error {
	var rowid int64
	err := tx.QueryRowContext(ctx,
		"SELECT rowid FROM documents WHERE bundle_root = ? AND file_path = ?", root, path).Scan(&rowid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM fts_documents WHERE rowid = ?", rowid)
	return err
}

func insertFTSDoc(ctx context.Context, tx *sql.Tx, root, id string, tokenizer *Tokenizer) error {
	var rowid int64
	var title, keywordsJSON, metadata, policy string
	var bodyRaw sql.NullString
	var description sql.NullString
	err := tx.QueryRowContext(ctx, `
		SELECT rowid, title, keywords_json, description, body_raw, content_metadata, privacy_policy
		FROM documents WHERE bundle_root = ? AND id = ?`, root, id).Scan(
		&rowid, &title, &keywordsJSON, &description, &bodyRaw, &metadata, &policy)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if contractv1.PrivacyPolicy(policy) == contractv1.PrivacyEncrypt {
		return nil
	}
	body := bodyRaw.String
	if !bodyRaw.Valid {
		body = metadataText(metadata)
	}
	var keywords []string
	if err := json.Unmarshal([]byte(keywordsJSON), &keywords); err != nil {
		return err
	}
	title, err = tokenizedField(ctx, tokenizer, title)
	if err != nil {
		return err
	}
	keywordText, err := tokenizedField(ctx, tokenizer, strings.Join(keywords, " "))
	if err != nil {
		return err
	}
	descriptionText, err := tokenizedField(ctx, tokenizer, description.String)
	if err != nil {
		return err
	}
	bodyText, err := tokenizedField(ctx, tokenizer, search.StripMarkdown(body))
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO fts_documents (rowid, bundle_root, id, title, keywords, description, body)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		rowid, root, id, title, keywordText, descriptionText, bodyText)
	return err
}

func tokenizedField(ctx context.Context, tokenizer *Tokenizer, text string) (string, error) {
	if tokenizer == nil || strings.TrimSpace(text) == "" {
		return text, nil
	}
	terms, _, err := tokenizer.Terms(ctx, text, "index")
	if err != nil {
		return "", err
	}
	return strings.Join(terms, " "), nil
}
