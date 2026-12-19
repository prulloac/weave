package main

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

func checkReferences(result *report, documents map[string]*document) {
	adrNumbers := make(map[string]bool)
	for rel := range documents {
		if !strings.HasPrefix(rel, "docs/architecture/adr/") {
			continue
		}
		match := adrNamePattern.FindStringSubmatch(filepath.Base(rel))
		if match != nil {
			adrNumbers[match[1]] = true
		}
	}
	for _, doc := range documents {
		for index, line := range strings.Split(doc.body, "\n") {
			line = inlineCode.ReplaceAllString(line, "")
			for _, match := range adrRefPattern.FindAllStringSubmatch(line, -1) {
				if !adrNumbers[match[1]] {
					result.Violations = append(result.Violations, violation{
						Rule:    "DL011",
						File:    doc.rel,
						Line:    doc.bodyLine + index,
						Message: fmt.Sprintf("ADR %s does not exist", match[1]),
					})
				}
			}
		}
	}
	roadmap := documents["ROADMAP.md"]
	if roadmap == nil {
		return
	}
	phases := make(map[string]bool)
	waves := make(map[string]bool)
	for _, line := range strings.Split(roadmap.body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "### Phase ") || strings.HasPrefix(trimmed, "## Phase ") {
			if match := phaseRefPattern.FindStringSubmatch(trimmed); match != nil {
				phases[match[1]] = true
			}
		}
		if strings.HasPrefix(trimmed, "**Wave ") || strings.HasPrefix(trimmed, "### Wave ") || strings.HasPrefix(trimmed, "## Wave ") {
			if match := waveRefPattern.FindStringSubmatch(trimmed); match != nil {
				waves[match[1]] = true
			}
		}
	}
	for index, line := range strings.Split(roadmap.body, "\n") {
		if match := phaseRefPattern.FindStringSubmatch(line); match != nil && !phases[match[1]] {
			result.Violations = append(result.Violations, violation{
				Rule:    "DL011",
				File:    roadmap.rel,
				Line:    roadmap.bodyLine + index,
				Message: fmt.Sprintf("Phase %s is referenced but not defined", match[1]),
			})
		}
		if match := waveRefPattern.FindStringSubmatch(line); match != nil && !waves[match[1]] {
			result.Violations = append(result.Violations, violation{
				Rule:    "DL011",
				File:    roadmap.rel,
				Line:    roadmap.bodyLine + index,
				Message: fmt.Sprintf("Wave %s is referenced but not defined", match[1]),
			})
		}
	}
}
func checkFences(result *report, documents map[string]*document) {
	for _, doc := range documents {
		inFence := false
		for _, line := range strings.Split(doc.body, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
				inFence = !inFence
			}
		}
		if inFence {
			result.Violations = append(result.Violations, violation{
				Rule:    "DL012",
				File:    doc.rel,
				Line:    doc.bodyLine,
				Message: "unclosed code fence",
			})
		}
	}
}

type tableRow struct {
	line  int
	cells []string
}

func (row tableRow) index(column int) int {
	return column
}

type parsedTable struct {
	line   int
	header []string
	rows   []tableRow
}

func (table *parsedTable) column(name string) int {
	for index, header := range table.header {
		if strings.EqualFold(strings.TrimSpace(header), name) {
			return index
		}
	}
	return -1
}
func parseTable(lines []string, start int) (*parsedTable, int) {
	index := start
	for index < len(lines) {
		if strings.HasPrefix(strings.TrimSpace(lines[index]), "|") &&
			index+1 < len(lines) &&
			isSeparator(lines[index+1]) {
			break
		}
		index++
	}
	if index >= len(lines) {
		return nil, start
	}
	header := splitRow(lines[index])
	table := &parsedTable{line: index + 1, header: header}
	index += 2
	for index < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[index]), "|") {
		table.rows = append(table.rows, tableRow{line: index + 1, cells: splitRow(lines[index])})
		index++
	}
	return table, index
}
func findTable(lines []string, start int) (*parsedTable, int) {
	return parseTable(lines, start)
}

type backlogRow struct {
	tier  string
	specs []string
}

func parseBacklog(doc *document) (map[string]bool, []backlogRow) {
	tiers := make(map[string]bool)
	if doc == nil {
		return tiers, nil
	}
	lines := strings.Split(doc.raw, "\n")
	currentTier := ""
	var rows []backlogRow
	for index := 0; index < len(lines); index++ {
		if match := tierHeading.FindStringSubmatch(strings.TrimSpace(lines[index])); match != nil {
			currentTier = "Tier " + match[1]
			tiers[currentTier] = true
			continue
		}
		if currentTier == "" || !strings.HasPrefix(strings.TrimSpace(lines[index]), "|") {
			continue
		}
		if index+1 < len(lines) && isSeparator(lines[index+1]) {
			index += 2
			for index < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[index]), "|") {
				cells := splitRow(lines[index])
				if len(cells) > 1 {
					// Store spec links relative to docs/backlog.md.
					for _, link := range linkedMarkdown(cells[1]) {
						if strings.HasSuffix(strings.ToLower(strings.SplitN(link, "#", 2)[0]), ".md") {
							relative := filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(doc.rel), filepath.FromSlash(strings.SplitN(link, "#", 2)[0]))))
							rows = append(rows, backlogRow{tier: currentTier, specs: []string{relative}})
						}
					}
				}
				index++
			}
			index--
		}
	}
	return tiers, rows
}
func splitRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	parts := strings.Split(line, "|")
	for index := range parts {
		parts[index] = strings.TrimSpace(parts[index])
	}
	return parts
}
func isSeparator(line string) bool {
	line = strings.TrimSpace(line)
	return strings.HasPrefix(line, "|") && tableSeparator.MatchString(line)
}
func linkedMarkdown(cell string) []string {
	var links []string
	for _, match := range linkPattern.FindAllStringSubmatch(cell, -1) {
		links = append(links, strings.Trim(strings.TrimSpace(match[1]), "<>"))
	}
	return links
}
func resolveDocument(root string, source *document, target string, documents map[string]*document) (*document, bool) {
	_, relative, ok := resolvePath(root, source, target)
	if !ok {
		return nil, false
	}
	targetDoc, exists := documents[relative]
	return targetDoc, exists
}
func resolvePath(root string, source *document, target string) (string, string, bool) {
	pathPart, _ := splitLinkTarget(target)
	if pathPart == "" {
		return source.abs, source.rel, true
	}
	pathPart, err := url.PathUnescape(pathPart)
	if err != nil {
		return "", "", false
	}
	var absolute string
	if strings.HasPrefix(pathPart, "/") {
		absolute = filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(pathPart, "/")))
	} else {
		absolute = filepath.Join(filepath.Dir(source.abs), filepath.FromSlash(pathPart))
	}
	absolute = filepath.Clean(absolute)
	relative, err := filepath.Rel(root, absolute)
	if err != nil {
		return "", "", false
	}
	return absolute, filepath.ToSlash(relative), true
}
func splitLinkTarget(target string) (string, string) {
	pathPart, fragment, found := strings.Cut(target, "#")
	if !found {
		return pathPart, ""
	}
	return pathPart, fragment
}
func isExternal(target string) bool {
	for _, prefix := range externalPrefixes {
		if strings.HasPrefix(target, prefix) {
			return true
		}
	}
	return false
}
func isSpec(rel string) bool {
	return strings.HasPrefix(rel, "docs/specs/") &&
		strings.HasSuffix(rel, ".md") &&
		filepath.Base(rel) != "README.md"
}
func isADR(rel string) bool {
	return strings.HasPrefix(rel, "docs/architecture/adr/") &&
		strings.HasSuffix(rel, ".md") &&
		filepath.Base(rel) != "README.md"
}
func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
