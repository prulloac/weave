package audit

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

func renderFixture(t *testing.T) (sarifLog, []byte) {
	t.Helper()
	report := contractv1.AuditReport{
		Path: "/notes",
		Findings: []contractv1.AuditFinding{
			{Code: contractv1.AuditBrokenLink, Severity: contractv1.AuditSeverityError, Source: "docs/b.md", Message: "broken link"},
			{Code: contractv1.AuditMissingKeywords, Severity: contractv1.AuditSeverityWarning, Source: "docs/a.md", Message: "missing keywords"},
			{Code: contractv1.AuditBrokenLink, Severity: contractv1.AuditSeverityError, Source: "docs/a.md", Message: "another broken link"},
		},
	}
	data, err := RenderSARIF(report, "v0.13.0")
	if err != nil {
		t.Fatal(err)
	}
	var log sarifLog
	if err := json.Unmarshal(data, &log); err != nil {
		t.Fatalf("decode SARIF: %v\n%s", err, data)
	}
	return log, data
}

func TestSARIFShape(t *testing.T) {
	log, _ := renderFixture(t)
	if log.Version != "2.1.0" || log.Schema == "" {
		t.Fatalf("unexpected header: %+v", log)
	}
	if len(log.Runs) != 1 || log.Runs[0].Tool.Driver.Name != "kumonosu" || log.Runs[0].Tool.Driver.Version != "v0.13.0" {
		t.Fatalf("unexpected run: %+v", log.Runs)
	}
	if len(log.Runs[0].Tool.Driver.Rules) != 2 {
		t.Fatalf("rules = %+v", log.Runs[0].Tool.Driver.Rules)
	}
}

func TestSARIFLevelsAndOrder(t *testing.T) {
	log, _ := renderFixture(t)
	results := log.Runs[0].Results
	if len(results) != 3 {
		t.Fatalf("results = %+v", results)
	}
	if results[0].RuleID != "BROKEN_LINK" || results[0].Level != "error" || results[1].RuleID != "MISSING_KEYWORDS" {
		t.Fatalf("unexpected order: %+v", results)
	}
	if results[1].Level != "warning" {
		t.Fatalf("warning level missing: %+v", results[1])
	}
	if results[0].Locations[0].PhysicalLocation.ArtifactLocation.URI != "docs/a.md" {
		t.Fatalf("location = %+v", results[0].Locations)
	}
}

func TestSARIFDeterministic(t *testing.T) {
	_, first := renderFixture(t)
	_, second := renderFixture(t)
	if string(first) != string(second) {
		t.Fatal("SARIF output is not deterministic")
	}
}

func TestSARIFLevelsIncludeInfoAsNote(t *testing.T) {
	report := contractv1.AuditReport{
		Path: "/notes",
		Findings: []contractv1.AuditFinding{
			{Code: contractv1.AuditBrokenLink, Severity: contractv1.AuditSeverityInfo, Source: "docs/a.md", Message: "informational"},
		},
	}
	data, err := RenderSARIF(report, "v0.13.0")
	if err != nil {
		t.Fatal(err)
	}
	var log sarifLog
	if err := json.Unmarshal(data, &log); err != nil {
		t.Fatal(err)
	}
	if len(log.Runs) != 1 || len(log.Runs[0].Results) != 1 || log.Runs[0].Results[0].Level != "note" {
		t.Fatalf("info severity must map to note: %+v", log.Runs)
	}
}

func TestSARIFGolden(t *testing.T) {
	_, output := renderFixture(t)
	golden, err := os.ReadFile("testdata/renderFixture.sarif")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(output, golden) {
		t.Fatalf("SARIF output drifted from golden:\n--- got ---\n%s\n--- want ---\n%s", output, golden)
	}
}

func TestSARIFValidatesAgainstSchema(t *testing.T) {
	_, output := renderFixture(t)
	schemaData, err := os.ReadFile("testdata/sarif-2.1.0.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	schemaDoc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaData))
	if err != nil {
		t.Fatal(err)
	}
	root, ok := schemaDoc.(map[string]any)
	if !ok {
		t.Fatal("schema is not an object")
	}
	id, _ := root["$id"].(string)
	if id == "" {
		t.Fatal("schema is missing $id")
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource(id, schemaDoc); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile(id)
	if err != nil {
		t.Fatalf("compile SARIF schema: %v", err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(output))
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(doc); err != nil {
		t.Fatalf("SARIF output failed schema validation: %v", err)
	}
}
