package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const cliExtensionDataProgram = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type request struct {
	Workspace string ` + "`json:\"workspace\"`" + `
	DocID     string ` + "`json:\"doc_id\"`" + `
}

func main() {
	var value request
	if err := json.NewDecoder(os.Stdin).Decode(&value); err != nil {
		os.Exit(1)
	}
	files := filepath.Join(value.Workspace, "files")
	if err := os.MkdirAll(files, 0o755); err != nil {
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(files, "sample.bin"), []byte("asset-bytes"), 0o644); err != nil {
		os.Exit(1)
	}
	key := "assets/" + value.DocID + "/sample.bin"
	manifest := fmt.Sprintf(` + "`" + `{"v":"kumonosu.extension-data/v1","items":[{"key":%q,"path":"files/sample.bin","media_type":"application/octet-stream","metadata":{"source":"test"}}]}` + "`" + `, key)
	if err := os.WriteFile(filepath.Join(value.Workspace, "manifest.json"), []byte(manifest), 0o644); err != nil {
		os.Exit(1)
	}
	os.Stdout.WriteString(` + "`" + `{"v":"kumonosu.cli/v1","inferred_keywords":["asset"]}` + "`" + `)
}
`

type extensionDataListEnvelope struct {
	OK     bool `json:"ok"`
	Result struct {
		Data []struct {
			Extension string `json:"extension"`
			DocID     string `json:"doc_id"`
			Key       string `json:"key"`
			MediaType string `json:"media_type"`
			Size      int64  `json:"size"`
			SHA256    string `json:"sha256"`
			Metadata  any    `json:"metadata"`
		} `json:"data"`
	} `json:"result"`
}

type extensionDataGCEnvelope struct {
	OK     bool `json:"ok"`
	Result struct {
		Removed int  `json:"removed"`
		DryRun  bool `json:"dry_run"`
	} `json:"result"`
}

func extensionDataCLIFixture(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "bundle")
	if err := os.CopyFS(root, os.DirFS(filepath.Join("testdata", "audit", "clean"))); err != nil {
		t.Fatal(err)
	}
	extensionDir := filepath.Join(root, ".kumonosu", "bin")
	if err := os.MkdirAll(extensionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(program, []byte(cliExtensionDataProgram), 0o644); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("go", "build", "-o", filepath.Join(extensionDir, "kumonosu-data"), program)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build fixture extension: %v\n%s", err, output)
	}
	trustTestExtension(t, root, "data")
	return root
}

func TestExtensionDataCLIListAndGet(t *testing.T) {
	root := extensionDataCLIFixture(t)
	db := filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--with-enricher", "data", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}

	code, stdout, stderr := Invoke(t, "extensions", "data", "list", root, "--db", db, "--json")
	if code != 0 {
		t.Fatalf("list exit=%d stderr=%q", code, stderr)
	}
	validateCLIJSON(t, stdout, "extension-data-list.schema.json")
	var list extensionDataListEnvelope
	if err := json.Unmarshal([]byte(stdout), &list); err != nil {
		t.Fatal(err)
	}
	if !list.OK || len(list.Result.Data) != 2 {
		t.Fatalf("unexpected list: %s", stdout)
	}
	item := list.Result.Data[0]
	if item.Extension != "data" || !strings.HasPrefix(item.Key, "assets/") || item.MediaType != "application/octet-stream" || item.Size != 11 {
		t.Fatalf("unexpected item: %+v", item)
	}

	code, stdout, stderr = Invoke(t, "extensions", "data", "get", root, "data", "assets/missing.bin",
		"--out", filepath.Join(t.TempDir(), "missing.bin"), "--db", db, "--json")
	if code != 1 {
		t.Fatalf("missing data exit=%d stderr=%q", code, stderr)
	}
	var failure struct {
		OK    bool `json:"ok"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &failure); err != nil {
		t.Fatal(err)
	}
	if failure.OK || failure.Error.Code != "EXTENSION_DATA_NOT_FOUND" {
		t.Fatalf("unexpected missing-data envelope: %s", stdout)
	}

	output := filepath.Join(t.TempDir(), "sample.bin")
	code, stdout, stderr = Invoke(t, "extensions", "data", "get", root, "data", item.Key, "--out", output, "--db", db, "--json")
	if code != 0 {
		t.Fatalf("get exit=%d stderr=%q", code, stderr)
	}
	validateCLIJSON(t, stdout, "extension-data-get.schema.json")
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "asset-bytes" {
		t.Fatalf("unexpected data: %q", data)
	}

	if code, _, _ := Invoke(t, "extensions", "data", "get", root, "data", item.Key, "--out", output, "--db", db, "--json"); code != 2 {
		t.Fatalf("expected OUTPUT_EXISTS exit 2, got %d", code)
	}
	if code, _, stderr := Invoke(t, "extensions", "data", "get", root, "data", item.Key, "--out", output, "--force", "--db", db, "--json"); code != 0 {
		t.Fatalf("force get exit=%d stderr=%q", code, stderr)
	}

	code, stdout, stderr = Invoke(t, "show", root, "concepts/alpha", "--db", db, "--json")
	if code != 0 {
		t.Fatalf("show exit=%d stderr=%q", code, stderr)
	}
	validateCLIJSON(t, stdout, "show.schema.json")
	var shown struct {
		OK     bool `json:"ok"`
		Result struct {
			ExtensionData []struct {
				Extension string `json:"extension"`
				Key       string `json:"key"`
			} `json:"extension_data"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(stdout), &shown); err != nil {
		t.Fatal(err)
	}
	if !shown.OK || len(shown.Result.ExtensionData) != 1 {
		t.Fatalf("unexpected show extension data: %s", stdout)
	}
}

func TestExtensionDataCLIGC(t *testing.T) {
	root := extensionDataCLIFixture(t)
	db := filepath.Join(t.TempDir(), "index.db")
	if code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--with-enricher", "data", "--json"); code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}

	code, stdout, stderr := Invoke(t, "extensions", "data", "gc", root, "--db", db, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("gc exit=%d stderr=%q", code, stderr)
	}
	var result extensionDataGCEnvelope
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || !result.Result.DryRun || result.Result.Removed != 0 {
		t.Fatalf("unexpected gc result: %s", stdout)
	}
}

func TestExtensionDataCLIRequiresOut(t *testing.T) {
	root := extensionDataCLIFixture(t)
	code, stdout, stderr := Invoke(t, "extensions", "data", "get", root, "data", "assets/sample.bin", "--json")
	if code != 2 {
		t.Fatalf("expected exit 2, got %d", code)
	}
	if !strings.Contains(stdout+stderr, "OUTPUT_REQUIRED") {
		t.Fatalf("missing OUTPUT_REQUIRED: stdout=%s stderr=%s", stdout, stderr)
	}
}

func countExtensionSidecarBlobs(t *testing.T, db string) int {
	t.Helper()
	root := filepath.Join(filepath.Dir(db), "kumonosu-extension-data")
	count := 0
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !entry.IsDir() {
			count++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func TestExtensionDataAutomaticGarbageCollection(t *testing.T) {
	root := extensionDataCLIFixture(t)
	db := filepath.Join(t.TempDir(), "index.db")
	if code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--with-enricher", "data", "--json"); code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}
	if blobs := countExtensionSidecarBlobs(t, db); blobs != 1 {
		t.Fatalf("expected one deduplicated blob, got %d", blobs)
	}
	code, stdout, stderr := Invoke(t, "rebuild", root, "--db", db, "--json")
	if code != 0 {
		t.Fatalf("rebuild exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	if blobs := countExtensionSidecarBlobs(t, db); blobs != 0 {
		t.Fatalf("rebuild without enricher left %d blobs", blobs)
	}
	code, stdout, stderr = Invoke(t, "extensions", "data", "gc", root, "--db", db, "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("gc exit=%d stderr=%q", code, stderr)
	}
	var result extensionDataGCEnvelope
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatal(err)
	}
	if result.Result.Removed != 0 {
		t.Fatalf("automatic GC left orphans: %+v", result)
	}
	if code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--with-enricher", "data", "--json"); code != 0 {
		t.Fatalf("re-ingest exit=%d stderr=%q", code, stderr)
	}
	if blobs := countExtensionSidecarBlobs(t, db); blobs != 1 {
		t.Fatalf("expected one blob after re-ingest, got %d", blobs)
	}
	for _, name := range []string{"alpha.md", "beta.md"} {
		if err := os.Remove(filepath.Join(root, "concepts", name)); err != nil {
			t.Fatal(err)
		}
	}
	code, stdout, stderr = Invoke(t, "sync", root, "--db", db, "--json")
	if code != 0 {
		t.Fatalf("sync delete exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	if blobs := countExtensionSidecarBlobs(t, db); blobs != 0 {
		t.Fatalf("document deletion left %d blobs", blobs)
	}
}
