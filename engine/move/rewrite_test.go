package move

import (
	"strings"
	"testing"
)

func testRewriteContext() rewriteContext {
	return rewriteContext{
		oldPath:    "notes/old.md",
		oldID:      "notes/old",
		newPath:    "notes/archive/old.md",
		newID:      "notes/archive/old",
		fileID:     "notes/home",
		resolveDir: "notes",
		outputDir:  "notes",
		ids: map[string]bool{
			"notes/old":   true,
			"notes/other": true,
			"notes/home":  true,
		},
	}
}

func TestRewriteDoesNotTouchFrontmatterLinks(t *testing.T) {
	content := "---\n" +
		"type: Concept\n" +
		"title: \"Index\"\n" +
		"source_link: \"[old](old.md)\"\n" +
		"keyword_note: \"[other](other.md)\"\n" +
		"---\n\n" +
		"See [old](old.md) and [other](other.md).\n"
	rewritten, count, err := rewriteDocument(content, testRewriteContext())
	if err != nil {
		t.Fatal(err)
	}
	frontmatterEnd := strings.Index(content[4:], "\n---") + 4 + len("\n---")
	if got, want := rewritten[:frontmatterEnd], content[:frontmatterEnd]; got != want {
		t.Fatalf("frontmatter changed:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	if !strings.Contains(rewritten, "See [old](archive/old.md) and [other](other.md).") {
		t.Fatalf("body links not rewritten:\n%s", rewritten)
	}
	if count != 1 {
		t.Fatalf("rewrite count = %d, want 1", count)
	}
}

func TestRewriteQuotedRelatedPreservesQuotes(t *testing.T) {
	content := "---\n" +
		"type: Concept\n" +
		"title: \"Index\"\n" +
		"related:\n" +
		"  - \"old\"\n" +
		"  - './notes/old'\n" +
		"  - \"notes/old.md\"\n" +
		"  - [\"old\", \"notes/other\"]\n" +
		"other: \"[old](old.md)\"\n" +
		"---\n\n" +
		"# Index\n"
	rewritten, count, err := rewriteDocument(content, testRewriteContext())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"  - \"notes/archive/old\"\n",
		"  - './notes/archive/old'\n",
		"  - \"notes/archive/old.md\"\n",
		"  - [\"notes/archive/old\", \"notes/other\"]\n",
		"other: \"[old](old.md)\"",
	} {
		if !strings.Contains(rewritten, want) {
			t.Fatalf("missing %q in:\n%s", want, rewritten)
		}
	}
	if strings.Contains(rewritten, "  - \"old\"") || strings.Contains(rewritten, "notes/old\"") {
		t.Fatalf("old related id remains:\n%s", rewritten)
	}
	if count != 4 {
		t.Fatalf("rewrite count = %d, want 4\n%s", count, rewritten)
	}
}

func TestRewriteQuotedScalarRelated(t *testing.T) {
	content := "---\ntype: Concept\ntitle: \"Index\"\nrelated: \"old\"\n---\n\n# Index\n"
	rewritten, count, err := rewriteDocument(content, testRewriteContext())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rewritten, "related: \"notes/archive/old\"\n") || count != 1 {
		t.Fatalf("quoted scalar related not rewritten (%d):\n%s", count, rewritten)
	}
}

func TestRewriteSkipsProtectedCodeAndComments(t *testing.T) {
	content := "---\ntype: Concept\ntitle: \"Index\"\n---\n\n" +
		"```md\n[old](old.md)\n```\n\n" +
		"Inline `[old](old.md)` stays.\n\n" +
		"<!-- [old](old.md) -->\n\n" +
		"[old](old.md)\n"
	rewritten, count, err := rewriteDocument(content, testRewriteContext())
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("rewrite count = %d, want 1\n%s", count, rewritten)
	}
	if !strings.Contains(rewritten, "```md\n[old](old.md)\n```") ||
		!strings.Contains(rewritten, "Inline `[old](old.md)` stays.") ||
		!strings.Contains(rewritten, "<!-- [old](old.md) -->") ||
		!strings.Contains(rewritten, "[old](archive/old.md)\n") {
		t.Fatalf("unexpected rewrite:\n%s", rewritten)
	}
}
