package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

// Behavior-level tests for .kumonosu/types schemas. See docs/bdd/per-type-schemas.md.

func writeTypeSchema(t *testing.T, root, name, body string) {
	t.Helper()
	dir := filepath.Join(root, ".kumonosu", "types")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeTypeDoc(t *testing.T, root, name, frontmatter string) {
	t.Helper()
	content := "---\n" + frontmatter + "---\n\n# Doc\n"
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func typeIngest(t *testing.T, root string, extra ...string) (int, string, string, string) {
	t.Helper()
	db := filepath.Join(t.TempDir(), "index.db")
	args := append([]string{"ingest", root, "--db", db, "--json"}, extra...)
	code, stdout, stderr := Invoke(t, args...)
	return code, stdout, stderr, db
}

func TestNoTypeSchemasUnchanged(t *testing.T) {
	root := t.TempDir()
	writeTypeDoc(t, root, "a.md", "type: Concept\nkeywords:\n  - alpha\n")
	code, _, stderr, _ := typeIngest(t, root, "--strict")
	if code != 0 {
		t.Fatalf("ingest failed: %s", stderr)
	}
	if strings.Contains(stderr, "type schema") {
		t.Fatalf("unexpected schema warning: %s", stderr)
	}
}

func TestTypeSchemaValidDocument(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","required":["status"]}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\nstatus: accepted\n")
	code, _, stderr, _ := typeIngest(t, root, "--strict")
	if code != 0 {
		t.Fatalf("ingest failed: %s", stderr)
	}
}

func TestTypeSchemaStrictFailure(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","required":["status"]}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	code, stdout, _, _ := typeIngest(t, root, "--strict")
	if code != 1 {
		t.Fatalf("expected exit 1, got %d stdout=%s", code, stdout)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != contractv1.ErrTypeSchemaInvalid {
		t.Fatalf("expected TYPE_SCHEMA_INVALID, got %+v", envelope.Error)
	}
	if !strings.Contains(envelope.Error.Message, "a.md") {
		t.Fatalf("violation does not name the document: %s", envelope.Error.Message)
	}
}

func TestTypeSchemaNoPartialWrite(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","required":["status"]}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	_, _, _, db := typeIngest(t, root, "--strict")
	store, err := sqlitestore.OpenExisting(db)
	if err != nil {
		return // no database was created
	}
	defer store.Close()
	if has, err := store.HasBundle(context.Background(), root); err != nil || has {
		t.Fatalf("partial index written: has=%v err=%v", has, err)
	}
}

func TestTypeSchemaPermissive(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","required":["status"]}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	code, _, stderr, db := typeIngest(t, root, "--permissive")
	if code != 0 {
		t.Fatalf("ingest failed: %s", stderr)
	}
	if !strings.Contains(stderr, "type schema") || !strings.Contains(stderr, "a.md") {
		t.Fatalf("missing schema warning: %s", stderr)
	}
	store, err := sqlitestore.OpenExisting(db)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if has, err := store.HasBundle(context.Background(), root); err != nil || !has {
		t.Fatalf("document was not indexed: has=%v err=%v", has, err)
	}
}

func TestTypeSchemaTypeIsolation(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","required":["status"]}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\nstatus: accepted\n")
	writeTypeDoc(t, root, "r.md", "type: runbook\nkeywords:\n  - ops\n")
	code, _, stderr, _ := typeIngest(t, root, "--strict")
	if code != 0 {
		t.Fatalf("runbook was validated: %s", stderr)
	}
}

func TestTypeSchemaAdditionalProperties(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","properties":{"status":{"type":"string"}},"additionalProperties":false}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\nstatus: accepted\nowner: team\n")
	code, _, _, _ := typeIngest(t, root, "--strict")
	if code != 1 {
		t.Fatalf("expected exit 1, got %d", code)
	}
}

func TestTypeSchemaLocalRef(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "common.schema.json", `{"type":"object","required":["status"]}`)
	writeTypeSchema(t, root, "adr.schema.json", `{"$ref":"common.schema.json"}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\nstatus: accepted\n")
	code, _, stderr, _ := typeIngest(t, root, "--strict")
	if code != 0 {
		t.Fatalf("local ref failed: %s", stderr)
	}
}

func TestTypeSchemaRemoteRef(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{"$ref":"https://example.com/schema.json"}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	code, stdout, _, _ := typeIngest(t, root, "--strict")
	if code != 1 {
		t.Fatalf("expected exit 1, got %d", code)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != contractv1.ErrTypeSchemaUnsupported {
		t.Fatalf("expected TYPE_SCHEMA_UNSUPPORTED, got %+v", envelope.Error)
	}
}

func TestTypeSchemaInvalidSchema(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{not json`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	code, stdout, _, _ := typeIngest(t, root, "--permissive")
	if code != 1 {
		t.Fatalf("expected exit 1, got %d", code)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != contractv1.ErrTypeSchemaInvalid {
		t.Fatalf("expected TYPE_SCHEMA_INVALID, got %+v", envelope.Error)
	}
}

func TestTypeSchemaAuditParity(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","required":["status"]}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	_, _, _, db := typeIngest(t, root, "--permissive")
	code, _, report := runAuditJSON(t, root, "--db", db, "--json")
	if code != 1 {
		t.Fatalf("expected audit gate to fail, got %d", code)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "TYPE_SCHEMA_INVALID" && finding.Concept == "a" {
			found = true
			if !strings.Contains(finding.Message, "a.md") {
				t.Fatalf("audit message does not name the document: %q", finding.Message)
			}
		}
	}
	if !found {
		t.Fatalf("TYPE_SCHEMA_INVALID finding missing: %+v", report.Findings)
	}
}

func TestTypeSchemaAuditUnsupportedRef(t *testing.T) {
	root := t.TempDir()
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	_, _, _, db := typeIngest(t, root, "--permissive")
	writeTypeSchema(t, root, "adr.schema.json", `{"$ref":"https://example.com/schema.json"}`)
	code, _, report := runAuditJSON(t, root, "--db", db, "--json")
	if code != 1 {
		t.Fatalf("expected audit gate to fail, got %d", code)
	}
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "TYPE_SCHEMA_UNSUPPORTED" {
			found = true
		}
	}
	if !found {
		t.Fatalf("TYPE_SCHEMA_UNSUPPORTED finding missing: %+v", report.Findings)
	}
}

func TestTypeSchemaPermissiveOneWarningPerDocument(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","required":["status","owner"]}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	code, _, stderr, _ := typeIngest(t, root, "--permissive")
	if code != 0 {
		t.Fatalf("permissive ingest exit=%d stderr=%q", code, stderr)
	}
	if count := strings.Count(stderr, "type schema:"); count != 1 {
		t.Fatalf("permissive warnings = %d, want 1: %q", count, stderr)
	}
	if !strings.Contains(stderr, "a.md") {
		t.Fatalf("warning does not name document: %q", stderr)
	}
}

func TestTypeSchemaSyncValidatesFreshDocuments(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(t.TempDir(), "index.db")
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","required":["status"]}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\nstatus: accepted\n")
	code, stdout, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	code, stdout, stderr = Invoke(t, "sync", root, "--db", db, "--strict", "--json")
	if code != 1 {
		t.Fatalf("sync exit=%d, want 1; stderr=%q stdout=%s", code, stderr, stdout)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != contractv1.ErrTypeSchemaInvalid {
		t.Fatalf("expected TYPE_SCHEMA_INVALID, got %+v", envelope.Error)
	}
	if !strings.Contains(envelope.Error.Message, "a.md") {
		t.Fatalf("sync schema error does not name document: %s", envelope.Error.Message)
	}
	store, err := sqlitestore.OpenExisting(db)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	stored, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, concept := range stored.Concepts {
		if concept.ID == "a" {
			found = true
			if concept.Frontmatter["status"] != "accepted" {
				t.Fatalf("failed sync changed stored document: %+v", concept.Frontmatter)
			}
		}
	}
	if !found {
		t.Fatal("stored valid document disappeared after failed sync")
	}
}

func TestTypeSchemaSyncPermissiveWarns(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(t.TempDir(), "index.db")
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","required":["status","owner"]}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\nstatus: accepted\nowner: team\n")
	code, stdout, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	code, stdout, stderr = Invoke(t, "sync", root, "--db", db, "--permissive", "--json")
	if code != 0 {
		t.Fatalf("permissive sync exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	if count := strings.Count(stderr, "type schema:"); count != 1 {
		t.Fatalf("permissive sync warnings = %d, want 1: %q", count, stderr)
	}
	if !strings.Contains(stderr, "a.md") {
		t.Fatalf("missing permissive sync warning: %q", stderr)
	}
	store, err := sqlitestore.OpenExisting(db)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	stored, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, concept := range stored.Concepts {
		if concept.ID == "a" {
			found = true
			if _, exists := concept.Frontmatter["status"]; exists {
				t.Fatalf("permissive sync did not index the invalid update: %+v", concept.Frontmatter)
			}
		}
	}
	if !found {
		t.Fatal("permissive sync did not index the invalid document")
	}
}

func TestTypeSchemaRebuildValidatesFreshDocuments(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(t.TempDir(), "index.db")
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","required":["status"]}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\nstatus: accepted\n")
	code, stdout, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	code, stdout, stderr = Invoke(t, "rebuild", root, "--db", db, "--strict", "--json")
	if code != 1 {
		t.Fatalf("rebuild exit=%d, want 1; stderr=%q stdout=%s", code, stderr, stdout)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != contractv1.ErrTypeSchemaInvalid {
		t.Fatalf("expected TYPE_SCHEMA_INVALID, got %+v", envelope.Error)
	}
	if !strings.Contains(envelope.Error.Message, "a.md") {
		t.Fatalf("rebuild schema error does not name document: %s", envelope.Error.Message)
	}
	store, err := sqlitestore.OpenExisting(db)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	stored, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	for _, concept := range stored.Concepts {
		if concept.ID == "a" && concept.Frontmatter["status"] != "accepted" {
			t.Fatalf("failed rebuild changed stored document: %+v", concept.Frontmatter)
		}
	}
}

func TestTypeSchemaDryRunValidates(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","required":["status"]}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	db := filepath.Join(t.TempDir(), "index.db")

	code, stdout, _ := Invoke(t, "ingest", root, "--db", db, "--strict", "--dry-run", "--json")
	if code != 1 {
		t.Fatalf("strict dry-run ingest exit=%d, want 1", code)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != contractv1.ErrTypeSchemaInvalid {
		t.Fatalf("expected TYPE_SCHEMA_INVALID, got %+v", envelope.Error)
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("failed dry-run created database: %v", err)
	}

	code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("default dry-run ingest exit=%d stderr=%q", code, stderr)
	}
	if count := strings.Count(stderr, "type schema:"); count != 1 || !strings.Contains(stderr, "a.md") {
		t.Fatalf("default dry-run warning = %q", stderr)
	}

	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\nstatus: accepted\n")
	code, stdout, stderr = Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	code, stdout, _ = Invoke(t, "sync", root, "--db", db, "--strict", "--dry-run", "--json")
	if code != 1 {
		t.Fatalf("strict dry-run sync exit=%d, want 1", code)
	}
	envelope = decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != contractv1.ErrTypeSchemaInvalid {
		t.Fatalf("expected TYPE_SCHEMA_INVALID, got %+v", envelope.Error)
	}
	code, _, stderr = Invoke(t, "sync", root, "--db", db, "--permissive", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("permissive dry-run sync exit=%d stderr=%q", code, stderr)
	}
	if count := strings.Count(stderr, "type schema:"); count != 1 {
		t.Fatalf("permissive dry-run warnings = %d, want 1: %q", count, stderr)
	}
	store, err := sqlitestore.OpenExisting(db)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	stored, err := store.LoadBundle(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	for _, concept := range stored.Concepts {
		if concept.ID == "a" && concept.Frontmatter["status"] != "accepted" {
			t.Fatalf("dry-run sync changed stored document: %+v", concept.Frontmatter)
		}
	}
}

func TestTypeSchemaAuditGate(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object","required":["status"]}`)
	writeTypeDoc(t, root, "a.md", "type: adr\nkeywords:\n  - adr\n")
	_, _, _, db := typeIngest(t, root, "--permissive")
	code, _, _ := runAuditJSON(t, root, "--db", db, "--fail-on", "none", "--json")
	if code != 0 {
		t.Fatalf("fail-on none returned %d", code)
	}
}

func TestTypeSchemaBaseProfile(t *testing.T) {
	root := t.TempDir()
	writeTypeSchema(t, root, "adr.schema.json", `{"type":"object"}`)
	writeTypeDoc(t, root, "a.md", "type: adr\n")
	_, _, report := runAuditJSON(t, root, "--json")
	found := false
	for _, finding := range report.Findings {
		if finding.Code == "MISSING_KEYWORDS" {
			found = true
		}
	}
	if !found {
		t.Fatalf("base profile was relaxed: %+v", report.Findings)
	}
}
