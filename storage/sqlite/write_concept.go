package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/extensions"
	"github.com/prulloac/kumonosu/engine/privacy"
)

func insertConcept(ctx context.Context, tx *sql.Tx, root string, item preparedConcept, now int64, timeout time.Duration) error {
	concept := item.concept
	frontmatter, err := json.Marshal(concept.Frontmatter)
	if err != nil {
		return err
	}
	keywords, err := json.Marshal(concept.Keywords)
	if err != nil {
		return err
	}
	searchKeywords, err := json.Marshal(item.searchKeywords)
	if err != nil {
		return err
	}
	tags, err := json.Marshal(concept.Tags)
	if err != nil {
		return err
	}
	links, err := json.Marshal(concept.Links)
	if err != nil {
		return err
	}
	spans, err := json.Marshal(item.spans)
	if err != nil {
		return err
	}

	title := ""
	if concept.Title != nil {
		title = *concept.Title
	}
	var description any
	if concept.Description != nil {
		description = *concept.Description
	}
	var status any
	if concept.Status != nil {
		status = string(*concept.Status)
	}

	policy := "none"
	provider := ""
	keyID := ""
	if item.directive != nil {
		policy = string(item.directive.Policy)
		provider = item.directive.Provider
		keyID = item.directive.KeyID
		if policy == "mixed" && keyID == "" && len(item.spans) > 0 {
			keyID = item.spans[0].KeyID
		}
	}
	kind := concept.ContentKind
	if kind == "" {
		kind = "document"
	}
	mediaType := concept.MediaType
	if mediaType == "" {
		mediaType = "text/markdown"
	}
	metadata := concept.ContentMetadata
	if len(metadata) == 0 {
		metadata = map[string]any{"v": 1}
	}
	metadataJSON, err := json.Marshal(metadata)
	if err != nil {
		return err
	}

	var bodyRaw any
	var bodyCompressed any
	var bodyCodec any
	var size, storedSize int
	if kind == "blob" {
		data := concept.BodyBytes
		if data == nil {
			data = []byte(concept.Body)
		}
		if concept.BodyText {
			bodyRaw = concept.Body
			size = len(data)
			storedSize = len(data)
		} else {
			encoded, storedCodec, err := encodeStoredBody(ctx, root, item.codec, data, timeout)
			if err != nil {
				return err
			}
			bodyCompressed = encoded
			bodyCodec = storedCodec
			size = len(data)
			storedSize = len(encoded)
		}
	} else {
		bodyRaw = item.body
		size = len(item.body)
		storedSize = len(item.body)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO documents (
			bundle_root, id, file_path, origin, content_hash, title, description, doc_type,
			keywords_json, search_keywords_json, frontmatter_json, tags_json, status, links_json,
			content_kind, media_type, content_metadata, body_raw, body_compressed,
			body_codec, size, stored_size, privacy_policy, privacy_provider,
			privacy_key_id, privacy_provider_name, privacy_key_version, redacted,
			privacy_spans_json, updated_at
		) VALUES (?, ?, ?, 'file', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
		          ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		root, concept.ID, concept.Path, contentHash(root, concept), title, description, concept.Type,
		string(keywords), string(searchKeywords), string(frontmatter), string(tags), status, string(links),
		kind, mediaType, string(metadataJSON), bodyRaw, bodyCompressed, bodyCodec,
		size, storedSize, policy, provider, keyID, item.providerName, item.keyVersion,
		boolInt(item.redacted), string(spans), now)
	return err
}
func insertSyncedConcept(
	ctx context.Context,
	tx *sql.Tx,
	root string,
	concept contractv1.OkfConcept,
	codec string,
	enricher Enricher,
	tokenizer *Tokenizer,
	provider privacy.Provider,
	now int64,
	timeout time.Duration,
) (int, bool, preparedConcept, error) {
	result, err := privacy.ApplyWith(ctx, root, concept, provider)
	if err != nil {
		return 0, false, preparedConcept{}, err
	}
	item := preparedConcept{
		concept:      concept,
		body:         result.Body,
		codec:        codec,
		directive:    result.Directive,
		redacted:     result.Redacted,
		spans:        result.Spans,
		providerName: result.ProviderName,
		keyVersion:   result.KeyVersion,
	}
	warnings := 0
	if enricher != nil {
		apply, err := enricher(ctx, concept)
		if err != nil {
			warnings++
		} else {
			item.concept.Keywords = apply.Keywords
			applyEnrichmentMetadata(&item.concept, apply)
			item.enricherID = apply.Enricher
			item.enrichment = apply.Data
			item.extensionData = apply.ExtensionData
			item.extensionDataReady = apply.ExtensionReady
			warnings += apply.Warnings
		}
	}
	if tokenizer != nil {
		terms, _, err := tokenizer.Terms(ctx, strings.Join(item.concept.Keywords, " "), "index")
		if err != nil {
			return warnings, false, preparedConcept{}, err
		}
		item.searchKeywords = terms
	} else {
		item.searchKeywords = item.concept.Keywords
	}
	if err := insertConcept(ctx, tx, root, item, now, timeout); err != nil {
		return warnings, false, preparedConcept{}, err
	}
	if item.enricherID != "" && len(item.enrichment) > 0 {
		if err := insertEnrichment(ctx, tx, root, item.concept.ID, item.enricherID, item.enrichment); err != nil {
			return warnings, false, preparedConcept{}, err
		}
		return warnings, true, item, nil
	}
	return warnings, false, item, nil
}
func insertEnrichment(ctx context.Context, tx *sql.Tx, root, docID, enricherID string, data []byte) error {
	_, err := tx.ExecContext(ctx, `
		INSERT OR REPLACE INTO enrichments (bundle_root, doc_id, enricher_id, data_json)
		VALUES (?, ?, ?, ?)`, root, docID, enricherID, string(data))
	return err
}

type preparedConcept struct {
	concept            contractv1.OkfConcept
	searchKeywords     []string
	body               string
	codec              string
	directive          *contractv1.PrivacyDirective
	redacted           bool
	spans              []privacy.Span
	providerName       string
	keyVersion         int
	enricherID         string
	enrichment         []byte
	extensionData      []extensions.DataFile
	extensionDataReady bool
}

func prepareConcepts(
	ctx context.Context,
	root string,
	concepts []contractv1.OkfConcept,
	permissive bool,
	codec string,
	enricher Enricher,
	tokenizer *Tokenizer,
	provider privacy.Provider,
) ([]preparedConcept, int, error) {
	prepared := make([]preparedConcept, 0, len(concepts))
	warnings := 0
	for _, concept := range concepts {
		result, err := privacy.ApplyWith(ctx, root, concept, provider)
		if err != nil {
			if errors.Is(err, privacy.ErrKeyUnavailable) && permissive {
				warnings++
				continue
			}
			return nil, 0, err
		}
		item := preparedConcept{
			concept:      concept,
			body:         result.Body,
			codec:        codec,
			directive:    result.Directive,
			redacted:     result.Redacted,
			spans:        result.Spans,
			providerName: result.ProviderName,
			keyVersion:   result.KeyVersion,
		}
		if enricher != nil {
			apply, err := enricher(ctx, concept)
			if err != nil {
				warnings++
			} else {
				item.concept.Keywords = apply.Keywords
				applyEnrichmentMetadata(&item.concept, apply)
				item.enricherID = apply.Enricher
				item.enrichment = apply.Data
				item.extensionData = apply.ExtensionData
				item.extensionDataReady = apply.ExtensionReady
				warnings += apply.Warnings
			}
		}
		if tokenizer != nil {
			terms, _, err := tokenizer.Terms(ctx, strings.Join(item.concept.Keywords, " "), "index")
			if err != nil {
				return nil, warnings, err
			}
			item.searchKeywords = terms
		} else {
			item.searchKeywords = item.concept.Keywords
		}
		prepared = append(prepared, item)
	}
	return prepared, warnings, nil
}
func applyEnrichmentMetadata(concept *contractv1.OkfConcept, apply EnrichmentApply) {
	if apply.Title != "" && (concept.Title == nil || strings.TrimSpace(*concept.Title) == "") {
		value := apply.Title
		concept.Title = &value
	}
	if apply.Description != "" &&
		(concept.Description == nil || strings.TrimSpace(*concept.Description) == "") {
		value := apply.Description
		concept.Description = &value
	}
	if concept.ContentMetadata == nil {
		concept.ContentMetadata = map[string]any{"v": 1}
	}
	if _, ok := concept.ContentMetadata["v"]; !ok {
		concept.ContentMetadata["v"] = 1
	}
	for key, value := range apply.ContentMetadata {
		if key == "v" {
			continue
		}
		if key == "text" {
			if existing, _ := concept.ContentMetadata["text"].(string); existing != "" {
				continue
			}
		}
		concept.ContentMetadata[key] = value
	}
	if apply.Text != "" {
		if existing, _ := concept.ContentMetadata["text"].(string); existing == "" {
			concept.ContentMetadata["text"] = apply.Text
			if apply.TextSource != "" {
				concept.ContentMetadata["text_source"] = apply.TextSource
			}
		}
	}
}
