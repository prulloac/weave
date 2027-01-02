package release_test

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUnixInstallerSmoke(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is POSIX only")
	}
	tools := t.TempDir()
	releaseDir := t.TempDir()
	archiveName := "kumonosu_1.2.3_linux_amd64.tar.gz"
	archivePath := filepath.Join(releaseDir, archiveName)

	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	gzipWriter := gzip.NewWriter(file)
	tarWriter := tar.NewWriter(gzipWriter)
	binary := []byte("#!/bin/sh\necho 'kumonosu v1.2.3 (contract 1)'\n")
	if err := tarWriter.WriteHeader(&tar.Header{Name: "kumonosu", Mode: 0o755, Size: int64(len(binary)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tarWriter.Write(binary); err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	archiveData, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(archiveData)
	checksums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), archiveName)
	if err := os.WriteFile(filepath.Join(releaseDir, "kumonosu_1.2.3_checksums.txt"), []byte(checksums), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeUname := "#!/bin/sh\nif [ \"$1\" = \"-s\" ]; then echo Linux; else echo x86_64; fi\n"
	if err := os.WriteFile(filepath.Join(tools, "uname"), []byte(fakeUname), 0o755); err != nil {
		t.Fatal(err)
	}
	fakeCurl := `#!/bin/sh
url=""
out=""
args="$*"
for arg in "$@"; do
  case "$arg" in
    https://*) url="$arg" ;;
    *) if [ -n "$url" ] && [ "$arg" != "-o" ]; then out="$arg"; fi ;;
  esac
done
case "$url" in
  *kumonosu_1.2.3_linux_amd64.tar.gz) cp "$FAKE_RELEASE_DIR/kumonosu_1.2.3_linux_amd64.tar.gz" "$out" ;;
  *kumonosu_1.2.3_checksums.txt) cp "$FAKE_RELEASE_DIR/kumonosu_1.2.3_checksums.txt" "$out" ;;
  *) echo "unexpected URL: $url ($args)" >&2; exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(tools, "curl"), []byte(fakeCurl), 0o755); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("..", "scripts", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	binDir := filepath.Join(home, "bin")
	command := exec.Command("bash", script, "--version", "v1.2.3", "--bin-dir", binDir, "--no-modify-path")
	command.Env = append(cleanInstallEnv(),
		"HOME="+home,
		"SHELL=/bin/sh",
		"PATH="+tools+string(os.PathListSeparator)+os.Getenv("PATH"),
		"FAKE_RELEASE_DIR="+releaseDir,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("installer failed: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "Installed kumonosu 1.2.3") || !strings.Contains(string(output), "kumonosu v1.2.3") {
		t.Fatalf("unexpected installer output:\n%s", output)
	}
	installed := filepath.Join(binDir, "kumonosu")
	info, err := os.Stat(installed)
	if err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("installed binary missing or not executable: %v %+v", err, info)
	}
}

func cleanInstallEnv() []string {
	var env []string
	for _, entry := range os.Environ() {
		key := strings.ToUpper(strings.SplitN(entry, "=", 2)[0])
		if key == "HOME" || key == "PATH" || strings.HasPrefix(key, "KUMONOSU_") {
			continue
		}
		env = append(env, entry)
	}
	return env
}
