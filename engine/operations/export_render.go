package operations

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

func renderExportDocument(frontmatter map[string]any, body string) string {
	content := renderExportDocumentExact(frontmatter, "")
	var builder strings.Builder
	builder.WriteString(content)
	if !strings.HasPrefix(body, "\n") {
		builder.WriteString("\n")
	}
	builder.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		builder.WriteString("\n")
	}
	return builder.String()
}
func renderExportDocumentExact(frontmatter map[string]any, body string) string {
	var builder strings.Builder
	builder.WriteString("---\n")
	keys := make([]string, 0, len(frontmatter))
	for key := range frontmatter {
		keys = append(keys, key)
	}
	sortStrings(keys)
	for _, key := range keys {
		writeYAMLValue(&builder, key, frontmatter[key])
	}
	builder.WriteString("---\n")
	builder.WriteString(body)
	return builder.String()
}
func writeYAMLValue(builder *strings.Builder, key string, value any) {
	writeYAMLKeyValue(builder, "", key, value)
}
func writeYAMLKeyValue(builder *strings.Builder, indent, key string, value any) {
	switch typed := value.(type) {
	case map[string]any:
		if len(typed) == 0 {
			fmt.Fprintf(builder, "%s%s: {}\n", indent, key)
			return
		}
		fmt.Fprintf(builder, "%s%s:\n", indent, key)
		writeYAMLMapping(builder, indent+"  ", typed)
	case []string:
		items := make([]any, len(typed))
		for index, item := range typed {
			items[index] = item
		}
		writeYAMLSequenceKey(builder, indent, key, items)
	case []any:
		writeYAMLSequenceKey(builder, indent, key, typed)
	default:
		fmt.Fprintf(builder, "%s%s: %s\n", indent, key, yamlScalar(value))
	}
}
func writeYAMLMapping(builder *strings.Builder, indent string, value map[string]any) {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	sortStrings(keys)
	for _, key := range keys {
		writeYAMLKeyValue(builder, indent, key, value[key])
	}
}
func writeYAMLSequenceKey(builder *strings.Builder, indent, key string, items []any) {
	if len(items) == 0 {
		fmt.Fprintf(builder, "%s%s: []\n", indent, key)
		return
	}
	fmt.Fprintf(builder, "%s%s:\n", indent, key)
	writeYAMLSequence(builder, indent+"  ", items)
}
func writeYAMLSequence(builder *strings.Builder, indent string, items []any) {
	for _, item := range items {
		switch typed := item.(type) {
		case map[string]any:
			if len(typed) == 0 {
				fmt.Fprintf(builder, "%s- {}\n", indent)
				continue
			}
			fmt.Fprintf(builder, "%s-\n", indent)
			writeYAMLMapping(builder, indent+"  ", typed)
		case []any:
			if len(typed) == 0 {
				fmt.Fprintf(builder, "%s- []\n", indent)
				continue
			}
			fmt.Fprintf(builder, "%s-\n", indent)
			writeYAMLSequence(builder, indent+"  ", typed)
		case []string:
			if len(typed) == 0 {
				fmt.Fprintf(builder, "%s- []\n", indent)
				continue
			}
			items := make([]any, len(typed))
			for index, entry := range typed {
				items[index] = entry
			}
			fmt.Fprintf(builder, "%s-\n", indent)
			writeYAMLSequence(builder, indent+"  ", items)
		default:
			fmt.Fprintf(builder, "%s- %s\n", indent, yamlScalar(item))
		}
	}
}
func yamlScalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		return fmt.Sprintf("%q", typed)
	case bool:
		return fmt.Sprintf("%t", typed)
	case float64:
		return fmt.Sprintf("%v", typed)
	case float32:
		return fmt.Sprintf("%v", typed)
	case int:
		return fmt.Sprintf("%d", typed)
	case int64:
		return fmt.Sprintf("%d", typed)
	case json.Number:
		return string(typed)
	default:
		return fmt.Sprintf("%q", fmt.Sprint(typed))
	}
}
func writeExportManifest(path string, data []byte) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), ".kumonosu-export-manifest-*")
	if err != nil {
		return err
	}
	name := temporary.Name()
	defer os.Remove(name)
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Chmod(0o644); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
func renderExportIndex(entries []contractv1.IndexEntry) string {
	var builder strings.Builder
	builder.WriteString("# Index\n\n")
	for _, entry := range entries {
		fmt.Fprintf(&builder, "- [%s](%s)", entry.Title, entry.Target)
		if entry.Description != nil {
			fmt.Fprintf(&builder, " — %s", *entry.Description)
		}
		builder.WriteString("\n")
	}
	return builder.String()
}
func sortStrings(values []string) {
	for index := 1; index < len(values); index++ {
		for position := index; position > 0 && values[position] < values[position-1]; position-- {
			values[position], values[position-1] = values[position-1], values[position]
		}
	}
}
