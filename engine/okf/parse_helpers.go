package okf

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

var fallbackHeading = regexp.MustCompile(`(?m)^#\s+(.+?)\s*$`)

func fallbackTitle(body, rel string) *string {
	if match := fallbackHeading.FindStringSubmatch(body); match != nil {
		title := strings.TrimSpace(match[1])
		if title != "" {
			return &title
		}
	}
	base := filepath.Base(rel)
	title := strings.TrimSuffix(base, filepath.Ext(base))
	return &title
}
func fallbackDescription(body string) *string {
	lines := strings.Split(body, "\n")
	inFence := false
	paragraph := make([]string, 0)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if trimmed == "" {
			if len(paragraph) > 0 {
				break
			}
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			if len(paragraph) > 0 {
				break
			}
			continue
		}
		paragraph = append(paragraph, trimmed)
	}
	if len(paragraph) == 0 {
		return nil
	}
	text := strings.Join(paragraph, " ")
	runes := []rune(text)
	if len(runes) > 160 {
		text = string(runes[:160])
	}
	return &text
}
func parseIndexFile(ctx context.Context, fsys FileSystem, file string) fileOutcome {
	raw, err := readText(ctx, fsys, file)
	if err != nil {
		return fileOutcome{IndexError: "parse error: index.md (" + err.Error() + ")"}
	}

	frontmatter, body, ok, err := ExtractFrontmatter(raw)
	if err != nil {
		return fileOutcome{IndexError: "parse error: index.md (" + err.Error() + ")"}
	}
	if !ok {
		frontmatter = map[string]any{}
		body = raw
	}

	version := frontmatter["okf_version"]
	if version == nil {
		version = frontmatter["okfVersion"]
	}

	return fileOutcome{
		Index:    parseIndexBody(body),
		Version:  version,
		HasIndex: true,
	}
}
func parseIndexBody(body string) []contractv1.IndexEntry {
	entries := make([]contractv1.IndexEntry, 0)
	for _, line := range strings.Split(body, "\n") {
		match := indexEntryPattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		target := match[2]
		if target == "" {
			target = match[3]
		}
		target = strings.TrimPrefix(target, "/")
		if target == "" {
			continue
		}
		entry := contractv1.IndexEntry{Title: match[1], Target: target}
		if match[4] != "" {
			description := strings.TrimSpace(match[4])
			if description != "" {
				entry.Description = &description
			}
		}
		entries = append(entries, entry)
	}
	if len(entries) > 0 {
		return entries
	}

	for _, link := range ExtractLinks(body) {
		target := strings.TrimPrefix(link.Target, "/")
		entries = append(entries, contractv1.IndexEntry{
			Title:  LinkText(link.Raw),
			Target: target,
		})
	}
	return entries
}
func readText(ctx context.Context, fsys FileSystem, file string) (string, error) {
	data, err := fsys.ReadFile(ctx, file)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("invalid UTF-8")
	}
	return string(data), nil
}
func invalidOutcome(id string, warning string) fileOutcome {
	validation := contractv1.ConceptValidation{
		ID:             id,
		HasFrontmatter: false,
		HasType:        false,
		HasKeywords:    false,
		Warnings:       []string{warning},
	}
	return fileOutcome{Validation: &validation}
}
func conceptIDForFile(bundleRoot string, file string) string {
	rel, err := filepath.Rel(bundleRoot, file)
	if err != nil {
		return ""
	}
	return conceptID(filepath.ToSlash(rel))
}
func conceptID(rel string) string {
	if strings.HasSuffix(strings.ToLower(rel), ".md") {
		return rel[:len(rel)-3]
	}
	return rel
}
func validateConcept(concept contractv1.OkfConcept, warnings []string) contractv1.ConceptValidation {
	hasType := strings.TrimSpace(concept.Type) != ""
	hasKeywords := len(concept.Keywords) > 0
	result := contractv1.ConceptValidation{
		ID:             concept.ID,
		HasFrontmatter: true,
		HasType:        hasType,
		HasKeywords:    hasKeywords,
		Warnings:       warnings,
	}
	if !hasType {
		result.Warnings = append(result.Warnings, "missing type")
	}
	if !hasKeywords {
		result.Warnings = append(result.Warnings, "missing keywords")
	}
	if concept.Title == nil {
		result.Warnings = append(result.Warnings, "missing optional field: title")
	}
	if concept.Description == nil {
		result.Warnings = append(result.Warnings, "missing optional field: description")
	}
	if concept.Tags == nil {
		result.Warnings = append(result.Warnings, "missing optional field: tags")
	}
	if concept.Status == nil {
		result.Warnings = append(result.Warnings, "missing optional field: status")
	}
	return result
}
