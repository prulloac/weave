package release

import (
	"fmt"
	"strings"
)

// GroupReleaseNotes formats conventional commit subjects into release-note
// sections. Blank subjects, merge commits and non-conventional messages are
// ignored except for conventional types outside the four primary groups, which
// are listed under "Other changes".
func GroupReleaseNotes(subjects []string) string {
	type group struct {
		key   string
		title string
	}
	groups := []group{
		{"feat", "Features"},
		{"fix", "Fixes"},
		{"docs", "Documentation"},
		{"test", "Tests"},
		{"perf", "Performance"},
		{"other", "Other changes"},
	}
	entries := make(map[string][]string, len(groups))
	for _, raw := range subjects {
		subject := strings.TrimSpace(raw)
		if subject == "" || strings.HasPrefix(subject, "Merge ") {
			continue
		}
		key := "other"
		if conventionalType, ok := releaseNoteType(subject); ok {
			key = conventionalType
		}
		entries[key] = append(entries[key], subject)
	}
	var builder strings.Builder
	written := 0
	for _, item := range groups {
		lines := entries[item.key]
		if len(lines) == 0 {
			continue
		}
		if written > 0 {
			builder.WriteString("\n")
		}
		fmt.Fprintf(&builder, "### %s\n\n", item.title)
		for _, line := range lines {
			fmt.Fprintf(&builder, "- %s\n", line)
		}
		written++
	}
	if written == 0 {
		return "No changes recorded.\n"
	}
	return builder.String()
}

func releaseNoteType(subject string) (string, bool) {
	prefix := subject
	if end := strings.IndexAny(prefix, ":("); end >= 0 {
		prefix = prefix[:end]
	}
	prefix = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(prefix), "!"))
	switch prefix {
	case "feat", "fix", "docs", "test", "perf":
		return prefix, true
	default:
		return "other", false
	}
}
