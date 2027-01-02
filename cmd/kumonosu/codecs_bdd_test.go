package main

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

const upperCodecSource = `package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	name := strings.TrimPrefix(filepath.Base(os.Args[0]), "kumonosu-codec-")
	if len(os.Args) > 1 && os.Args[1] == "--describe" {
		json.NewEncoder(os.Stdout).Encode(map[string]any{
			"v": "kumonosu.extension/v1", "name": name, "kind": "codec",
			"version": "1.0.0", "directions": []string{"compress", "decompress"},
		})
		return
	}
	if os.Getenv("CODEC_FAULT") == "fail" {
		os.Exit(1)
	}
	if os.Getenv("CODEC_FAULT") == "oversize" {
		os.Stdout.Write(make([]byte, 64<<20+1))
		return
	}
	data, _ := io.ReadAll(os.Stdin)
	if os.Args[1] == "compress" {
		os.Stdout.Write(append([]byte{'X'}, data...))
	} else if len(data) > 0 && data[0] == 'X' {
		os.Stdout.Write(data[1:])
	} else {
		os.Exit(1)
	}
}
`

func buildUpperCodec(t *testing.T, root string) {
	t.Helper()
	source := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(source, []byte(upperCodecSource), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".kumonosu", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("go", "build", "-o", filepath.Join(dir, "kumonosu-codec-upper"), source)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build codec: %v\n%s", err, output)
	}
	trustTestExtension(t, root, "codec-upper")
}

const slowCodecSource = `package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	name := strings.TrimPrefix(filepath.Base(os.Args[0]), "kumonosu-codec-")
	if len(os.Args) > 1 && os.Args[1] == "--describe" {
		json.NewEncoder(os.Stdout).Encode(map[string]any{
			"v": "kumonosu.extension/v1", "name": name, "kind": "codec",
			"version": "1.0.0", "directions": []string{"compress", "decompress"},
		})
		return
	}
	time.Sleep(250 * time.Millisecond)
	data, _ := io.ReadAll(os.Stdin)
	os.Stdout.Write(data)
}
`

func buildSlowCodec(t *testing.T, root string) {
	t.Helper()
	source := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(source, []byte(slowCodecSource), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".kumonosu", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("go", "build", "-o", filepath.Join(dir, "kumonosu-codec-slow"), source)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build slow codec: %v\n%s", err, output)
	}
	trustTestExtension(t, root, "codec-slow")
}

func TestCodecsListBuiltins(t *testing.T) {
	root := t.TempDir()
	buildUpperCodec(t, root)
	code, stdout, stderr := Invoke(t, "codecs", "list", root, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("codecs list exit=%d stderr=%q", code, stderr)
	}
	var list contractv1.CodecList
	if err := json.Unmarshal(decodeEnvelope(t, stdout).Result, &list); err != nil {
		t.Fatal(err)
	}
	found := map[string]contractv1.CodecInfo{}
	for _, info := range list.Codecs {
		found[info.Name] = info
	}
	if !found["none"].CanDecompress || found["none"].CanCompress {
		t.Fatalf("none = %+v", found["none"])
	}
	if !found["zstd"].CanCompress || !found["zstd"].CanDecompress {
		t.Fatalf("zstd = %+v", found["zstd"])
	}
	if !found["upper"].CanCompress || found["upper"].Source != "bundle" {
		t.Fatalf("upper = %+v", found["upper"])
	}
}

func TestCustomCodecRoundTrip(t *testing.T) {
	root := blobBundle(t)
	buildUpperCodec(t, root)
	db := filepath.Join(t.TempDir(), "index.db")
	blobIngest(t, root, db, "--assets", "--asset-types", "image/png", "--codec", "upper")

	var codec string
	raw := compressionRaw(t, db)
	if err := raw.QueryRow("SELECT body_codec FROM documents WHERE id = 'photo.png'").Scan(&codec); err != nil {
		t.Fatal(err)
	}
	if codec != "upper" {
		t.Fatalf("stored codec = %q", codec)
	}

	out := filepath.Join(t.TempDir(), "photo.png")
	code, _, stderr := Invoke(t, "show", root, "photo.png", "--db", db, "--out", out, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("show exit=%d stderr=%q", code, stderr)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := base64.StdEncoding.DecodeString(onePixelPNG)
	if !bytes.Equal(got, want) {
		t.Fatal("custom codec did not round-trip")
	}
}

func TestCustomCodecDecodeFailureFails(t *testing.T) {
	root := blobBundle(t)
	buildUpperCodec(t, root)
	db := filepath.Join(t.TempDir(), "index.db")
	blobIngest(t, root, db, "--assets", "--asset-types", "image/png", "--codec", "upper")
	raw := compressionRaw(t, db)
	if _, err := raw.Exec(
		"UPDATE documents SET body_compressed = x'00' WHERE bundle_root = ? AND id = 'photo.png'",
		compressionRoot(t, root)); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "photo.png")
	code, stdout, stderr := Invoke(t, "show", root, "photo.png", "--db", db, "--out", out, "--json")
	if code != 1 {
		t.Fatalf("show exit=%d, want 1; stderr=%q", code, stderr)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != contractv1.ErrBodyDecode {
		t.Fatalf("expected BODY_DECODE_FAILED, got %+v", envelope.Error)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("failed custom codec decode wrote output file: %v", err)
	}
}

func TestCustomCodecNonZeroExitAbortsWrite(t *testing.T) {
	root := blobBundle(t)
	buildUpperCodec(t, root)
	t.Setenv("CODEC_FAULT", "fail")
	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, stderr := Invoke(t, "ingest", root, "--db", db,
		"--assets", "--asset-types", "image/png", "--codec", "upper", "--json")
	if code != 1 {
		t.Fatalf("ingest exit=%d, want 1; stderr=%q", code, stderr)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != contractv1.ErrCodecFailed {
		t.Fatalf("expected CODEC_FAILED, got %+v", envelope.Error)
	}
	assertNoDocumentRows(t, db, root, "photo.png")
}

func TestCustomCodecOversizedOutputFails(t *testing.T) {
	root := blobBundle(t)
	buildUpperCodec(t, root)
	t.Setenv("CODEC_FAULT", "oversize")
	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, stderr := Invoke(t, "ingest", root, "--db", db,
		"--assets", "--asset-types", "image/png", "--codec", "upper", "--json")
	if code != 1 {
		t.Fatalf("ingest exit=%d, want 1; stderr=%q", code, stderr)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != contractv1.ErrCodecFailed {
		t.Fatalf("expected CODEC_FAILED, got %+v", envelope.Error)
	}
	assertNoDocumentRows(t, db, root, "photo.png")
}

func assertNoDocumentRows(t *testing.T, db, root, id string) {
	t.Helper()
	raw, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var count int
	if err := raw.QueryRow(
		"SELECT COUNT(*) FROM documents WHERE bundle_root = ? AND id = ?",
		compressionRoot(t, root), id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed codec wrote %d document rows", count)
	}
}

func TestCodecTimeoutAbortsSync(t *testing.T) {
	root := blobBundle(t)
	buildSlowCodec(t, root)
	db := filepath.Join(t.TempDir(), "index.db")
	code, _, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q", code, stderr)
	}
	code, stdout, stderr := Invoke(t, "sync", root, "--db", db,
		"--assets", "--asset-types", "image/png", "--codec", "slow", "--timeout", "50ms", "--json")
	if code != 1 {
		t.Fatalf("sync exit=%d, want 1; stderr=%q", code, stderr)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != contractv1.ErrCodecTimeout {
		t.Fatalf("expected CODEC_TIMEOUT, got %+v", envelope.Error)
	}
	raw := compressionRaw(t, db)
	var count int
	if err := raw.QueryRow(
		"SELECT COUNT(*) FROM documents WHERE bundle_root = ? AND id = 'photo.png'",
		compressionRoot(t, root)).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("timed-out sync wrote %d document rows", count)
	}
}

func TestMoveAcceptsTimeout(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte("# A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := Invoke(t, "mv", root, "a.md", "b.md", "--dry-run", "--timeout", "50ms", "--json")
	if code != 0 {
		t.Fatalf("mv exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
}

func TestMissingCodecFailsBeforeWrite(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	root := blobBundle(t)
	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, _ := Invoke(t, "ingest", root, "--db", db,
		"--assets", "--asset-types", "image/png", "--codec", "snappy", "--json")
	if code != 2 {
		t.Fatalf("exit=%d, want 2", code)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != "CODEC_NOT_FOUND" {
		t.Fatalf("unexpected error: %+v", envelope.Error)
	}
	if _, err := os.Stat(db); err == nil {
		var count int
		if err := compressionRaw(t, db).QueryRow("SELECT COUNT(*) FROM documents").Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("missing codec wrote %d document rows", count)
		}
	} else if !os.IsNotExist(err) {
		t.Fatalf("stat db: %v", err)
	}
}
