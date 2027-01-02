package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type bddExportReport struct {
	Source               string `json:"source"`
	Out                  string `json:"out"`
	Format               string `json:"format"`
	Documents            int    `json:"documents"`
	Blobs                int    `json:"blobs"`
	Encrypted            int    `json:"encrypted"`
	Tokenized            int    `json:"tokenized"`
	Hashed               int    `json:"hashed"`
	ExtensionData        int    `json:"extension_data"`
	ExtensionDataSkipped int    `json:"extension_data_skipped"`
}

func exportFixture(t *testing.T) (root, db string) {
	t.Helper()
	t.Setenv("KUMONOSU_KEY_OPS_PROD_KEY", strings.Repeat("ab", 32))
	t.Setenv("KUMONOSU_KEY_TENANT_SALT", strings.Repeat("cd", 32))

	root = t.TempDir()
	write := func(name, frontmatter, body string) {
		content := "---\ntype: Concept\ntitle: \"" + name + "\"\nkeywords:\n  - \"" + name + "\"\n" + frontmatter + "---\n\n# " + name + "\n\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(root, name+".md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("plain", "", "public content")
	write("tenant", "privacy:\n  policy: tokenize\n  provider: hmac-sha256\n  key_id: tenant-salt\n", "Account internal-client-alpha owns it.")
	write("secret", "privacy:\n  policy: encrypt\n  provider: aes-256-gcm\n  key_id: ops-prod-key\n", "The launch code is zanzibar-secret.")

	db = filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}
	return root, db
}

func runExport(t *testing.T, args ...string) (int, testEnvelope, bddExportReport) {
	t.Helper()
	code, stdout, _ := Invoke(t, append([]string{"export"}, args...)...)
	envelope := decodeEnvelope(t, stdout)
	var report bddExportReport
	if envelope.OK {
		if err := json.Unmarshal(envelope.Result, &report); err != nil {
			t.Fatalf("decode export report: %v\n%s", err, envelope.Result)
		}
	}
	return code, envelope, report
}

func readExportFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestExportRawIncludesExtensionData(t *testing.T) {
	root := extensionDataCLIFixture(t)
	db := filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--with-enricher", "data", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}
	out := filepath.Join(t.TempDir(), "export")
	code, envelope, report := runExport(t, root, "--out", out, "--format", "raw", "--yes", "--db", db, "--json")
	if code != 0 || !envelope.OK {
		t.Fatalf("export exit=%d error=%+v", code, envelope.Error)
	}
	if report.ExtensionData != 2 {
		t.Fatalf("expected two extension data items, got %+v", report)
	}
	path := filepath.Join(out, "_extensions", "data", "assets", "concepts", "alpha", "sample.bin")
	if data := readExportFile(t, path); data != "asset-bytes" {
		t.Fatalf("unexpected exported bytes: %q", data)
	}
	manifest := readExportFile(t, filepath.Join(out, "_extensions", "manifest.json"))
	if !strings.Contains(manifest, `"kumonosu.extension-data/v1"`) || !strings.Contains(manifest, `"sha256"`) || !strings.Contains(manifest, `"doc_id"`) {
		t.Fatalf("unexpected extension manifest: %s", manifest)
	}
	if !strings.Contains(readExportFile(t, filepath.Join(out, "kumonosu-export.json")), `"extension_data": 2`) {
		t.Fatal("export manifest missing extension data count")
	}
}

func TestExportEncryptedSkipsExtensionData(t *testing.T) {
	root := extensionDataCLIFixture(t)
	db := filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--with-enricher", "data", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}
	t.Setenv("KUMONOSU_KEY_EXPORT_KEY", strings.Repeat("ab", 32))
	out := filepath.Join(t.TempDir(), "export")
	code, envelope, report := runExport(t, root, "--out", out, "--format", "encrypted", "--key-id", "export-key", "--db", db, "--json")
	if code != 0 || !envelope.OK {
		t.Fatalf("encrypted export exit=%d error=%+v", code, envelope.Error)
	}
	if report.ExtensionDataSkipped != 2 || report.ExtensionData != 0 {
		t.Fatalf("unexpected extension data report: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(out, "_extensions")); !os.IsNotExist(err) {
		t.Fatalf("encrypted export must not write extension data: %v", err)
	}
}

func TestExportRaw(t *testing.T) {
	root, db := exportFixture(t)
	out := filepath.Join(t.TempDir(), "export")

	code, envelope, report := runExport(t, root, "--out", out, "--format", "raw", "--yes", "--db", db, "--json")
	if code != 0 || !envelope.OK {
		t.Fatalf("export exit=%d error=%+v", code, envelope.Error)
	}
	if report.Documents != 3 || report.Encrypted != 1 || report.Tokenized != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	if !strings.Contains(readExportFile(t, filepath.Join(out, "secret.md")), "zanzibar-secret") {
		t.Fatal("raw export must decrypt encrypted bodies")
	}
	tenant := readExportFile(t, filepath.Join(out, "tenant.md"))
	if strings.Contains(tenant, "internal-client-alpha") || !strings.Contains(tenant, "tok") {
		t.Fatalf("tokenized body must stay aliased: %s", tenant)
	}
	if !strings.Contains(readExportFile(t, filepath.Join(out, "kumonosu-export.json")), `"format": "raw"`) {
		t.Fatal("missing raw manifest")
	}

	db2 := filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", out, "--db", db2, "--strict", "--json")
	if code != 0 {
		t.Fatalf("re-ingest exit=%d stderr=%q", code, stderr)
	}
	code, stdout, stderr := Invoke(t, "show", out, "secret", "--db", db2, "--decrypt", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("show exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(string(stdout), "zanzibar-secret") {
		t.Fatal("round-tripped encrypted document must decrypt")
	}
}

func TestExportRawRequiresConfirmation(t *testing.T) {
	root, db := exportFixture(t)
	out := filepath.Join(t.TempDir(), "export")

	code, envelope, _ := runExport(t, root, "--out", out, "--format", "raw", "--db", db, "--json")
	if code != 2 {
		t.Fatalf("expected exit 2, got %d", code)
	}
	if envelope.Error == nil || envelope.Error.Code != "CONFIRMATION_REQUIRED" {
		t.Fatalf("expected CONFIRMATION_REQUIRED, got %+v", envelope.Error)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("target must not be written: %v", err)
	}
}

func TestExportRawMissingKey(t *testing.T) {
	root, db := exportFixture(t)
	out := filepath.Join(t.TempDir(), "export")
	os.Unsetenv("KUMONOSU_KEY_OPS_PROD_KEY")

	code, envelope, _ := runExport(t, root, "--out", out, "--format", "raw", "--yes", "--db", db, "--json")
	if code != 3 {
		t.Fatalf("expected exit 3, got %d", code)
	}
	if envelope.Error == nil || envelope.Error.Code != "PRIVACY_KEY_UNAVAILABLE" {
		t.Fatalf("expected PRIVACY_KEY_UNAVAILABLE, got %+v", envelope.Error)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("target must not be written: %v", err)
	}
}

func TestExportEncrypted(t *testing.T) {
	root, db := exportFixture(t)
	out := filepath.Join(t.TempDir(), "export")
	t.Setenv("KUMONOSU_KEY_EXPORT_KEY", strings.Repeat("ef", 32))

	code, envelope, report := runExport(t, root, "--out", out, "--format", "encrypted",
		"--key-id", "export-key", "--db", db, "--json")
	if code != 0 || !envelope.OK {
		t.Fatalf("export exit=%d error=%+v", code, envelope.Error)
	}
	if report.Format != "encrypted" || report.Documents != 3 {
		t.Fatalf("unexpected report: %+v", report)
	}

	secret := readExportFile(t, filepath.Join(out, "secret.md"))
	if !strings.Contains(secret, "enc:v1:") || strings.Contains(secret, "zanzibar-secret") {
		t.Fatalf("encrypted export leaked plaintext: %s", secret)
	}
	if !strings.Contains(secret, "encoded: true") {
		t.Fatalf("missing encoded marker: %s", secret)
	}
	plain := readExportFile(t, filepath.Join(out, "plain.md"))
	if !strings.Contains(plain, "enc:v1:") {
		t.Fatal("plain document must be encrypted in encrypted export")
	}

	db2 := filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", out, "--db", db2, "--strict", "--json")
	if code != 0 {
		t.Fatalf("re-ingest exit=%d stderr=%q", code, stderr)
	}
	code, stdout, stderr := Invoke(t, "show", out, "plain", "--db", db2, "--decrypt", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("show exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(string(stdout), "public content") {
		t.Fatal("encrypted export must decrypt with the export key")
	}
}

func TestExportEncryptedMissingKey(t *testing.T) {
	root, db := exportFixture(t)
	out := filepath.Join(t.TempDir(), "export")
	os.Unsetenv("KUMONOSU_KEY_EXPORT_KEY")

	code, envelope, _ := runExport(t, root, "--out", out, "--format", "encrypted",
		"--key-id", "export-key", "--db", db, "--json")
	if code != 3 {
		t.Fatalf("expected exit 3, got %d", code)
	}
	if envelope.Error == nil || envelope.Error.Code != "PRIVACY_KEY_UNAVAILABLE" {
		t.Fatalf("expected PRIVACY_KEY_UNAVAILABLE, got %+v", envelope.Error)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("target must not be written: %v", err)
	}
}

func TestExportRawBlobManifestRecordsMetadata(t *testing.T) {
	root := blobBundle(t)
	db := filepath.Join(t.TempDir(), "index.db")
	blobIngest(t, root, db, "--assets", "--asset-types", "image/png")
	out := filepath.Join(t.TempDir(), "export")
	code, envelope, report := runExport(t, root, "--out", out, "--format", "raw", "--yes", "--db", db, "--json")
	if code != 0 || !envelope.OK {
		t.Fatalf("export exit=%d error=%+v", code, envelope.Error)
	}
	if report.Blobs != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	var manifest struct {
		Blobs         int `json:"blobs"`
		BlobDocuments []struct {
			Path            string         `json:"path"`
			ContentKind     string         `json:"content_kind"`
			MediaType       string         `json:"media_type"`
			BodyForm        string         `json:"body_form"`
			BodyCodec       string         `json:"body_codec"`
			ContentHash     string         `json:"content_hash"`
			Size            int64          `json:"size"`
			StoredSize      int64          `json:"stored_size"`
			ContentMetadata map[string]any `json:"content_metadata"`
		} `json:"blob_documents"`
	}
	if err := json.Unmarshal([]byte(readExportFile(t, filepath.Join(out, "kumonosu-export.json"))), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Blobs != 1 || len(manifest.BlobDocuments) != 1 {
		t.Fatalf("unexpected blob manifest: %+v", manifest)
	}
	blob := manifest.BlobDocuments[0]
	if blob.Path != "photo.png" || blob.ContentKind != "blob" || blob.MediaType != "image/png" ||
		blob.BodyForm != "compressed" || blob.BodyCodec != "zstd" || blob.ContentHash == "" ||
		blob.Size == 0 || blob.StoredSize == 0 || blob.ContentMetadata == nil {
		t.Fatalf("incomplete blob metadata: %+v", blob)
	}
}

func TestExportFailureLeavesNoCompletionMarker(t *testing.T) {
	root := extensionDataCLIFixture(t)
	db := filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--with-enricher", "data", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}
	out := filepath.Join(t.TempDir(), "export")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	oldMarker := `{"source":"/different"}`
	if err := os.WriteFile(filepath.Join(out, "kumonosu-export.json"), []byte(oldMarker), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "_extensions"), []byte("block directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, _ = runExport(t, root, "--out", out, "--format", "raw", "--yes", "--force", "--db", db, "--json")
	if code == 0 {
		t.Fatal("expected export failure")
	}
	if _, err := os.Stat(filepath.Join(out, "kumonosu-export.json")); !os.IsNotExist(err) {
		t.Fatalf("failed export left a completion marker: %v", err)
	}
}

func TestExportStoredCodecFailureFailsBeforeWriting(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	root := blobBundle(t)
	db := filepath.Join(t.TempDir(), "index.db")
	blobIngest(t, root, db, "--assets", "--asset-types", "image/png")
	raw := compressionRaw(t, db)
	if _, err := raw.Exec(
		"UPDATE documents SET body_codec = 'snappy' WHERE bundle_root = ? AND id = 'photo.png'",
		compressionRoot(t, root)); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "export")
	code, envelope, _ := runExport(t, root, "--out", out, "--format", "raw", "--yes", "--db", db, "--json")
	if code != 1 {
		t.Fatalf("export exit=%d, want 1", code)
	}
	if envelope.Error == nil || envelope.Error.Code != "CODEC_UNAVAILABLE" {
		t.Fatalf("expected CODEC_UNAVAILABLE, got %+v", envelope.Error)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("failed export wrote target: %v", err)
	}
}

func TestExportCorruptBlobFailsBeforeWriting(t *testing.T) {
	root := blobBundle(t)
	db := filepath.Join(t.TempDir(), "index.db")
	blobIngest(t, root, db, "--assets", "--asset-types", "image/png")
	raw := compressionRaw(t, db)
	if _, err := raw.Exec(
		"UPDATE documents SET body_compressed = x'00', body_codec = 'zstd' WHERE bundle_root = ? AND id = 'photo.png'",
		compressionRoot(t, root)); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "export")
	code, envelope, _ := runExport(t, root, "--out", out, "--format", "raw", "--yes", "--db", db, "--json")
	if code != 1 {
		t.Fatalf("export exit=%d, want 1", code)
	}
	if envelope.Error == nil || envelope.Error.Code != "BODY_DECODE_FAILED" {
		t.Fatalf("expected BODY_DECODE_FAILED, got %+v", envelope.Error)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("failed export wrote target: %v", err)
	}
}

func TestExportForeignMarkerRequiresForce(t *testing.T) {
	root, db := exportFixture(t)
	out := filepath.Join(t.TempDir(), "export")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "kumonosu-export.json"),
		[]byte(`{"source":"/different"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, envelope, _ := runExport(t, root, "--out", out, "--format", "raw", "--yes", "--db", db, "--json")
	if code != 2 {
		t.Fatalf("foreign marker export exit=%d, want 2", code)
	}
	if envelope.Error == nil || envelope.Error.Code != "INVALID_REQUEST" {
		t.Fatalf("expected INVALID_REQUEST, got %+v", envelope.Error)
	}
	code, envelope, _ = runExport(t, root, "--out", out, "--format", "raw", "--yes", "--force", "--db", db, "--json")
	if code != 0 || !envelope.OK {
		t.Fatalf("forced export failed: exit=%d error=%+v", code, envelope.Error)
	}
	if !strings.Contains(readExportFile(t, filepath.Join(out, "kumonosu-export.json")), root) {
		t.Fatal("forced export did not replace the foreign marker")
	}
}

func TestExportSafety(t *testing.T) {
	root, db := exportFixture(t)
	out := filepath.Join(t.TempDir(), "export")
	os.MkdirAll(out, 0o755)
	if err := os.WriteFile(filepath.Join(out, "existing.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, _, _ := runExport(t, root, "--out", out, "--format", "raw", "--yes", "--db", db, "--json")
	if code != 2 {
		t.Fatalf("non-empty target must need --force, got %d", code)
	}
	code, envelope, _ := runExport(t, root, "--out", out, "--format", "raw", "--yes", "--force", "--db", db, "--json")
	if code != 0 || !envelope.OK {
		t.Fatalf("force export failed: %d %+v", code, envelope.Error)
	}
	if _, err := os.Stat(filepath.Join(out, "existing.txt")); err != nil {
		t.Fatal("force must not delete unrelated files")
	}

	inside := filepath.Join(root, "export")
	code, _, _ = runExport(t, root, "--out", inside, "--format", "raw", "--yes", "--db", db, "--json")
	if code != 2 {
		t.Fatalf("inside-source target must be rejected, got %d", code)
	}

	code, _, _ = runExport(t, root, "--out", out, "--db", db, "--json")
	if code != 2 {
		t.Fatalf("missing format must be rejected, got %d", code)
	}
}
