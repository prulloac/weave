package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

const imageEnricherProgram = `package main

import (
	"encoding/json"
	"image"
	_ "image/png"
	"os"
	"path/filepath"
)

type request struct {
	V          string         ` + "`json:\"v\"`" + `
	Type       string         ` + "`json:\"type\"`" + `
	DocID      string         ` + "`json:\"doc_id\"`" + `
	DocPath    string         ` + "`json:\"doc_path\"`" + `
	BundleRoot string         ` + "`json:\"bundle_root\"`" + `
	MediaType  string         ` + "`json:\"media_type\"`" + `
	Title      string         ` + "`json:\"title\"`" + `
	Frontmatter map[string]any ` + "`json:\"frontmatter\"`" + `
	Body       string         ` + "`json:\"body\"`" + `
}

type response struct {
	V                       string         ` + "`json:\"v\"`" + `
	InferredTitle           string         ` + "`json:\"inferred_title,omitempty\"`" + `
	InferredDescription     string         ` + "`json:\"inferred_description,omitempty\"`" + `
	InferredText            string         ` + "`json:\"inferred_text,omitempty\"`" + `
	InferredTextSource      string         ` + "`json:\"inferred_text_source,omitempty\"`" + `
	InferredContentMetadata map[string]any ` + "`json:\"inferred_content_metadata,omitempty\"`" + `
	InferredKeywords        []string       ` + "`json:\"inferred_keywords,omitempty\"`" + `
	Warnings                []string       ` + "`json:\"warnings,omitempty\"`" + `
	CustomMetadata          map[string]any ` + "`json:\"custom_metadata,omitempty\"`" + `
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--describe" {
		os.Stdout.WriteString(` + "`" + `{"v":"kumonosu.extension/v1","name":"image","requires":[{"name":"kumonosu","min_version":"0.8.0"}],"asset_types":["image/jpeg","image/png","image/webp","image/gif"],"capabilities":["vision","ocr","exif"]}` + "`" + `)
		return
	}
	var req request
	if json.NewDecoder(os.Stdin).Decode(&req) != nil {
		os.Exit(1)
	}
	if logPath := os.Getenv("KUMONOSU_IMAGE_TEST_LOG"); logPath != "" {
		entry, _ := json.Marshal(req)
		file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err == nil {
			file.Write(append(entry, '\n'))
			file.Close()
		}
	}
	if req.MediaType == "text/markdown" || req.MediaType == "" {
		os.Stdout.WriteString(` + "`" + `{"v":"kumonosu.cli/v1"}` + "`" + `)
		return
	}
	path := filepath.Join(req.BundleRoot, filepath.FromSlash(req.DocPath))
	file, err := os.Open(path)
	if err != nil {
		os.Exit(1)
	}
	cfg, _, err := image.DecodeConfig(file)
	file.Close()
	if err != nil {
		os.Exit(1)
	}
	out := response{
		V: "kumonosu.cli/v1",
		InferredTitle: "Fixture photo",
		InferredDescription: "Fixture description",
		InferredText: "pixel",
		InferredTextSource: "ocr",
		InferredContentMetadata: map[string]any{
			"v": 1,
			"text": "pixel",
			"text_source": "ocr",
			"attributes": map[string]any{"width": cfg.Width, "height": cfg.Height},
		},
		InferredKeywords: []string{"image-fixture"},
		CustomMetadata: map[string]any{"provider": "kumonosu-ai", "source": "mixed"},
	}
	if warning := os.Getenv("KUMONOSU_IMAGE_TEST_WARNING"); warning != "" {
		out.Warnings = []string{warning}
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}
`

func imageBundle(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "note.md"), []byte(`---
type: Note
title: "Note"
keywords:
  - note
---

# Note

Plain note.
`), 0o644); err != nil {
		t.Fatal(err)
	}
	image, err := base64.StdEncoding.DecodeString(onePixelPNG)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "photo.png"), image, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func installImageEnricher(t *testing.T, root string) {
	t.Helper()
	program := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(program, []byte(imageEnricherProgram), 0o644); err != nil {
		t.Fatal(err)
	}
	extensionDir := filepath.Join(root, ".kumonosu", "bin")
	if err := os.MkdirAll(extensionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("go", "build", "-o", filepath.Join(extensionDir, "kumonosu-image"), program)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build image fixture: %v\n%s", err, output)
	}
	trustTestExtension(t, root, "image")
}

func TestImageEnricherCoreIntegrationBDD(t *testing.T) {
	root := imageBundle(t)
	installImageEnricher(t, root)
	logPath := filepath.Join(t.TempDir(), "requests.jsonl")
	t.Setenv("KUMONOSU_IMAGE_TEST_LOG", logPath)
	t.Setenv("KUMONOSU_IMAGE_TEST_WARNING", "MISSING_DEPENDENCY: kumonosu-ai not found; install kumonosu-ai >= 0.8.0")
	db := filepath.Join(t.TempDir(), "index.db")

	code, stdout, stderr := Invoke(t, "ingest", root, "--db", db, "--strict",
		"--assets", "--with-enricher", "image", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	var report contractv1.IngestReport
	if err := json.Unmarshal(decodeEnvelope(t, stdout).Result, &report); err != nil {
		t.Fatal(err)
	}
	if report.Documents != 2 || report.Errors != 0 || report.Warnings < 1 {
		t.Fatalf("unexpected ingest report: %+v", report)
	}

	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	seenImage := false
	seenMarkdown := false
	for _, line := range strings.Split(strings.TrimSpace(string(logData)), "\n") {
		var request struct {
			DocID     string `json:"doc_id"`
			DocPath   string `json:"doc_path"`
			MediaType string `json:"media_type"`
		}
		if err := json.Unmarshal([]byte(line), &request); err != nil {
			t.Fatal(err)
		}
		switch request.DocID {
		case "photo.png":
			if request.MediaType != "image/png" || request.DocPath != "photo.png" {
				t.Fatalf("image enrichment request = %+v", request)
			}
			seenImage = true
		case "note":
			if request.MediaType != "text/markdown" {
				t.Fatalf("markdown enrichment request = %+v", request)
			}
			seenMarkdown = true
		}
	}
	if !seenImage || !seenMarkdown {
		t.Fatalf("missing enrichment requests: image=%v markdown=%v\n%s", seenImage, seenMarkdown, logData)
	}

	code, stdout, stderr = Invoke(t, "show", root, "photo.png", "--db", db, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("show exit=%d stderr=%q", code, stderr)
	}
	validateCLIJSON(t, stdout, "show.schema.json")
	var view contractv1.ShowResult
	if err := json.Unmarshal(decodeEnvelope(t, stdout).Result, &view); err != nil {
		t.Fatal(err)
	}
	if view.ContentKind != "blob" || view.MediaType != "image/png" || view.Body != "" {
		t.Fatalf("unexpected image view: %+v", view)
	}
	if view.ContentMetadata["text"] != "pixel" || view.ContentMetadata["text_source"] != "ocr" {
		t.Fatalf("image metadata = %+v", view.ContentMetadata)
	}
	attributes, _ := view.ContentMetadata["attributes"].(map[string]any)
	if attributes["width"] != float64(1) || attributes["height"] != float64(1) {
		t.Fatalf("image dimensions = %+v", attributes)
	}
	foundKeyword := false
	for _, keyword := range view.Keywords {
		if keyword == "image-fixture" {
			foundKeyword = true
		}
	}
	if !foundKeyword {
		t.Fatalf("enricher keywords missing: %v", view.Keywords)
	}

	code, stdout, stderr = Invoke(t, "search", root, "pixel", "--db", db, "--mode", "bm25", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("search exit=%d stderr=%q", code, stderr)
	}
	var search contractv1.SearchResponse
	if err := json.Unmarshal(decodeEnvelope(t, stdout).Result, &search); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, hit := range search.Lexical {
		if hit.ID == "photo.png" {
			found = true
		}
	}
	if !found {
		t.Fatalf("OCR text is not searchable: %+v", search)
	}

	out := filepath.Join(t.TempDir(), "photo.png")
	code, _, stderr = Invoke(t, "show", root, "photo.png", "--db", db, "--out", out, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("show --out exit=%d stderr=%q", code, stderr)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := base64.StdEncoding.DecodeString(onePixelPNG)
	if !bytes.Equal(got, want) {
		t.Fatal("image bytes did not round-trip")
	}
}

func TestImageEnricherUsesManifestAssetTypesOnRebuildAndSync(t *testing.T) {
	root := imageBundle(t)
	installImageEnricher(t, root)
	db := filepath.Join(t.TempDir(), "index.db")
	if code, stdout, stderr := Invoke(t, "ingest", root, "--db", db, "--strict",
		"--assets", "--asset-types", "image/png", "--with-enricher", "image", "--json"); code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	code, stdout, stderr := Invoke(t, "rebuild", root, "--db", db,
		"--with-enricher", "image", "--json")
	if code != 0 {
		t.Fatalf("rebuild exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	var report contractv1.IngestReport
	if err := json.Unmarshal(decodeEnvelope(t, stdout).Result, &report); err != nil {
		t.Fatal(err)
	}
	if report.Documents != 2 {
		t.Fatalf("manifest asset types were not used on rebuild: %+v", report)
	}
	code, stdout, stderr = Invoke(t, "sync", root, "--db", db,
		"--with-enricher", "image", "--json")
	if code != 0 {
		t.Fatalf("sync exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	var synced contractv1.SyncReport
	if err := json.Unmarshal(decodeEnvelope(t, stdout).Result, &synced); err != nil {
		t.Fatal(err)
	}
	if synced.Documents != 2 {
		t.Fatalf("manifest asset types were not used on sync: %+v", synced)
	}
}
