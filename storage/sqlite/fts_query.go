package sqlite

import "strings"

func buildFTSQuery(query string) string {
	positives, negatives := splitFTSQuery(query)
	if len(positives) == 0 {
		return ""
	}
	expression := strings.Join(positives, " OR ")
	if len(positives) > 1 {
		expression = "(" + expression + ")"
	}
	if len(negatives) > 0 {
		expression += " NOT (" + strings.Join(negatives, " OR ") + ")"
	}
	return expression
}

func splitFTSQuery(query string) ([]string, []string) {
	query = strings.TrimSpace(query)
	positives := make([]string, 0)
	negatives := make([]string, 0)
	index := 0
	for index < len(query) {
		for index < len(query) && (query[index] == ' ' || query[index] == '\t') {
			index++
		}
		if index >= len(query) {
			break
		}
		negative := false
		if query[index] == '-' {
			negative = true
			index++
			if index >= len(query) {
				break
			}
		}
		start := index
		if query[index] == '"' {
			index++
			for index < len(query) && query[index] != '"' {
				index++
			}
			if index < len(query) {
				index++
			}
		} else {
			for index < len(query) && query[index] != ' ' && query[index] != '\t' {
				index++
			}
		}
		term := strings.TrimSpace(query[start:index])
		if term == "" || term == "-\"\"" {
			continue
		}
		term = quoteFTSTerm(term)
		if negative {
			negatives = append(negatives, term)
		} else {
			positives = append(positives, term)
		}
	}
	return positives, negatives
}

func quoteFTSTerm(term string) string {
	if strings.HasPrefix(term, "\"") {
		return term
	}
	// FTS5 treats punctuation such as "-" as an operator; quote literal terms
	// so hyphenated identifiers match as phrases.
	return `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
}
