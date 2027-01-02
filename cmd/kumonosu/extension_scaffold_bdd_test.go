package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/prulloac/kumonosu/engine/extensions"
)

// Behavior-level tests for `kumonosu extensions new`. See docs/bdd/extension-scaffold.md.

type scaffoldRoleCase struct {
	role     string
	request  string
	response string
	protocol string
	version  string
}

var scaffoldRoleCases = []scaffoldRoleCase{
	{role: "enrichment", request: "enrichment-request.json", response: "enrichment-response.json", protocol: "kumonosu.cli/v1", version: "0.1.0"},
	{role: "project", request: "project-analysis-request.json", response: "project-analysis-response.json", protocol: "kumonosu.cli/v1", version: "0.11.0"},
	{role: "source", request: "source-request.json", response: "source-response.json", protocol: "kumonosu.source/v1", version: "0.11.0"},
	{role: "rerank", request: "rerank-request.json", response: "rerank-response.json", protocol: "kumonosu.cli/v1", version: "0.1.0"},
	{role: "scorer", request: "scorer-request.json", response: "scorer-response.json", protocol: "kumonosu.cli/v1", version: "0.1.0"},
	{role: "embedder", request: "embedding-request.json", response: "embedding-response.json", protocol: "kumonosu.cli/v1", version: "0.1.0"},
	{role: "tokenizer", request: "tokenizer-request.json", response: "tokenizer-response.json", protocol: "kumonosu.cli/v1", version: "0.1.0"},
}

type scaffoldResult struct {
	Name      string   `json:"name"`
	Role      string   `json:"role"`
	Directory string   `json:"directory"`
	Files     []string `json:"files"`
}

func scaffoldGoldenDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "contract", "v1", "golden", "extension-ipc"))
}

func scaffoldGoldenBytes(t *testing.T, goldenDir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(goldenDir, name))
	if err != nil {
		t.Fatalf("read golden fixture %s: %v", name, err)
	}
	return data
}

func scaffoldListPaths(t *testing.T, root string) []string {
	t.Helper()
	var paths []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if info.IsDir() {
			relative += "/"
		}
		paths = append(paths, relative)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	sort.Strings(paths)
	return paths
}

func scaffoldAssertPathList(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("paths mismatch:\n got: %v\nwant: %v", got, want)
	}
}

func scaffoldExpectUsageError(t *testing.T, code int, stdout string) contractv1ErrorShape {
	t.Helper()
	if code != 2 {
		t.Fatalf("expected exit 2, got %d stdout=%s", code, stdout)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != "INVALID_REQUEST" {
		t.Fatalf("expected INVALID_REQUEST, got %+v", envelope.Error)
	}
	return contractv1ErrorShape{Code: string(envelope.Error.Code), Message: envelope.Error.Message}
}

type contractv1ErrorShape struct {
	Code    string
	Message string
}

func scaffoldDecodeResult(t *testing.T, stdout string) scaffoldResult {
	t.Helper()
	envelope := validateCLIJSON(t, stdout, "")
	if !envelope.OK || envelope.Error != nil {
		t.Fatalf("expected success envelope, got %+v", envelope)
	}
	var result scaffoldResult
	if err := json.Unmarshal(envelope.Result, &result); err != nil {
		t.Fatalf("decode scaffold result: %v\n%s", err, envelope.Result)
	}
	return result
}

func scaffoldManifestDoc(t *testing.T, executable string) map[string]any {
	t.Helper()
	command := exec.Command(executable, "--describe", "--json")
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("run %s --describe --json: %v stderr=%s", executable, err, stderr.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		t.Fatalf("decode manifest: %v\n%s", err, stdout.String())
	}
	return doc
}

func scaffoldAssertManifest(t *testing.T, manifest map[string]any, name string, role scaffoldRoleCase) {
	t.Helper()
	if manifest["v"] != "kumonosu.extension/v1" {
		t.Fatalf("manifest v = %v", manifest["v"])
	}
	if manifest["name"] != name {
		t.Fatalf("manifest name = %v, want %s", manifest["name"], name)
	}
	version, _ := manifest["version"].(string)
	if _, ok := extensions.CompareVersions(version, "0.0.1"); !ok {
		t.Fatalf("manifest version %q is not semantic", version)
	}
	if version != role.version {
		t.Fatalf("manifest version = %q, want %s", version, role.version)
	}
	roles, ok := manifest["roles"].([]any)
	if !ok || len(roles) != 1 || roles[0] != role.role {
		t.Fatalf("manifest roles = %v, want [%s]", manifest["roles"], role.role)
	}
	protocols, ok := manifest["protocols"].([]any)
	if !ok || len(protocols) != 1 || protocols[0] != role.protocol {
		t.Fatalf("manifest protocols = %v, want [%s]", manifest["protocols"], role.protocol)
	}
	if len(manifest) != 5 {
		t.Fatalf("manifest must omit optional keys: %v", manifest)
	}
}

func scaffoldRunResponse(t *testing.T, executable string, request []byte) []byte {
	t.Helper()
	command := exec.Command(executable)
	command.Stdin = bytes.NewReader(request)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("run %s: %v stderr=%s", executable, err, stderr.String())
	}
	return stdout.Bytes()
}

func scaffoldReadFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	return data
}

func TestExtensionScaffoldEnrichmentManifestAndFixtures(t *testing.T) {
	golden := scaffoldGoldenDir(t)
	work := t.TempDir()
	t.Chdir(work)

	code, stdout, stderr := Invoke(t, "extensions", "new", "--role", "enrichment", "keywords")
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	dir := filepath.Join(work, "keywords")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("scaffold directory missing: %v", err)
	}
	executable := filepath.Join(dir, "kumonosu-keywords")
	info, err := os.Stat(executable)
	if err != nil {
		t.Fatalf("executable missing: %v", err)
	}
	if info.Mode().Perm() != 0o755 || info.Mode()&0o111 == 0 {
		t.Fatalf("executable mode = %v, want 0755", info.Mode().Perm())
	}
	script := scaffoldReadFixture(t, executable)
	if !strings.HasPrefix(string(script), "#!/bin/sh\n") {
		t.Fatalf("executable must start with #!/bin/sh: %q", script)
	}

	for _, fixture := range []struct {
		path   string
		golden string
	}{
		{"fixtures/enrichment-request.json", "enrichment-request.json"},
		{"fixtures/enrichment-response.json", "enrichment-response.json"},
	} {
		got := scaffoldReadFixture(t, filepath.Join(dir, filepath.FromSlash(fixture.path)))
		want := scaffoldGoldenBytes(t, golden, fixture.golden)
		if !bytes.Equal(got, want) {
			t.Fatalf("%s does not match canonical golden fixture", fixture.path)
		}
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(fixture.path)))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Fatalf("%s mode = %v, want 0644", fixture.path, info.Mode().Perm())
		}
		var doc any
		if err := json.Unmarshal(got, &doc); err != nil {
			t.Fatalf("%s is not valid JSON: %v", fixture.path, err)
		}
		validateTestSchema(t, "extension-ipc.schema.json", doc)
	}

	role := scaffoldRoleCases[0]
	manifest := scaffoldManifestDoc(t, executable)
	scaffoldAssertManifest(t, manifest, "keywords", role)

	request := scaffoldGoldenBytes(t, golden, role.request)
	response := scaffoldGoldenBytes(t, golden, role.response)
	if got := scaffoldRunResponse(t, executable, request); !bytes.Equal(got, response) {
		t.Fatalf("executable response does not match canonical golden response:\n got: %s\nwant: %s", got, response)
	}
}

func TestExtensionScaffoldEveryRole(t *testing.T) {
	golden := scaffoldGoldenDir(t)
	for _, role := range scaffoldRoleCases {
		t.Run(role.role, func(t *testing.T) {
			work := t.TempDir()
			t.Chdir(work)
			name := "demo"

			code, stdout, stderr := Invoke(t, "extensions", "new", "--role", role.role, name, "--json")
			if code != 0 || stderr != "" {
				t.Fatalf("exit=%d stderr=%q stdout=%s", code, stderr, stdout)
			}
			result := scaffoldDecodeResult(t, stdout)
			abs := filepath.Join(work, name)
			if result.Name != name || result.Role != role.role {
				t.Fatalf("unexpected result identity: %+v", result)
			}
			if result.Directory != filepath.Clean(abs) {
				t.Fatalf("result directory = %q, want %q", result.Directory, filepath.Clean(abs))
			}
			wantFiles := []string{
				"fixtures/" + role.request,
				"fixtures/" + role.response,
				"kumonosu-" + name,
			}
			if strings.Join(result.Files, ",") != strings.Join(wantFiles, ",") {
				t.Fatalf("result files = %v, want %v", result.Files, wantFiles)
			}
			for _, relative := range result.Files {
				if _, err := os.Stat(filepath.Join(result.Directory, filepath.FromSlash(relative))); err != nil {
					t.Fatalf("reported file %s missing: %v", relative, err)
				}
			}

			scaffoldAssertPathList(t, scaffoldListPaths(t, abs), []string{
				"fixtures/",
				"fixtures/" + role.request,
				"fixtures/" + role.response,
				"kumonosu-" + name,
			})
			for _, dir := range []string{abs, filepath.Join(abs, "fixtures")} {
				info, err := os.Stat(dir)
				if err != nil || info.Mode().Perm() != 0o755 {
					t.Fatalf("directory %s mode = %v err=%v, want 0755", dir, info.Mode().Perm(), err)
				}
			}
			for _, fixture := range []struct {
				relative string
				golden   string
			}{
				{"fixtures/" + role.request, role.request},
				{"fixtures/" + role.response, role.response},
			} {
				got := scaffoldReadFixture(t, filepath.Join(abs, filepath.FromSlash(fixture.relative)))
				want := scaffoldGoldenBytes(t, golden, fixture.golden)
				if !bytes.Equal(got, want) {
					t.Fatalf("%s does not match canonical golden fixture %s", fixture.relative, fixture.golden)
				}
			}
			executable := filepath.Join(abs, "kumonosu-"+name)
			manifest := scaffoldManifestDoc(t, executable)
			scaffoldAssertManifest(t, manifest, name, role)
			request := scaffoldGoldenBytes(t, golden, role.request)
			response := scaffoldGoldenBytes(t, golden, role.response)
			if got := scaffoldRunResponse(t, executable, request); !bytes.Equal(got, response) {
				t.Fatalf("executable response mismatch for role %s:\n got: %s\nwant: %s", role.role, got, response)
			}
		})
	}
}

func TestExtensionScaffoldInvalidRole(t *testing.T) {
	for _, role := range []string{"telepathy", "codec", "Enrichment", ""} {
		t.Run(fmt.Sprintf("%q", role), func(t *testing.T) {
			work := t.TempDir()
			t.Chdir(work)
			code, stdout, _ := Invoke(t, "extensions", "new", "--role", role, "keywords", "--json")
			scaffoldExpectUsageError(t, code, stdout)
			if paths := scaffoldListPaths(t, work); len(paths) != 0 {
				t.Fatalf("nothing may be written on invalid role: %v", paths)
			}
		})
	}
}

func TestExtensionScaffoldMissingRole(t *testing.T) {
	cases := [][]string{
		{"extensions", "new", "keywords", "--json"},
		{"extensions", "new", "--json"},
		{"extensions", "new", "--role", "enrichment", "--json"},
		{"extensions", "new", "--role", "enrichment", "a", "b", "--json"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			work := t.TempDir()
			t.Chdir(work)
			code, stdout, _ := Invoke(t, args...)
			scaffoldExpectUsageError(t, code, stdout)
			if paths := scaffoldListPaths(t, work); len(paths) != 0 {
				t.Fatalf("nothing may be written on usage error: %v", paths)
			}
		})
	}
}

func TestExtensionScaffoldInvalidName(t *testing.T) {
	for _, name := range []string{"Keywords", "bad_name", "../escape", "foo.bar", ""} {
		t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
			base := t.TempDir()
			work := filepath.Join(base, "work")
			if err := os.MkdirAll(work, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Chdir(work)
			code, stdout, _ := Invoke(t, "extensions", "new", "--role", "enrichment", name, "--json")
			scaffoldExpectUsageError(t, code, stdout)
			scaffoldAssertPathList(t, scaffoldListPaths(t, base), []string{"work/"})
		})
	}
}

func TestExtensionScaffoldExistingDestinationRefused(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)
	target := filepath.Join(work, "keywords")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(target, "sentinel.md")
	if err := os.WriteFile(sentinel, []byte("known contents\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := scaffoldListPaths(t, work)
	beforeData := scaffoldReadFixture(t, sentinel)

	code, stdout, _ := Invoke(t, "extensions", "new", "--role", "enrichment", "keywords", "--json")
	failure := scaffoldExpectUsageError(t, code, stdout)
	if !strings.Contains(failure.Message, "OUTPUT_EXISTS") {
		t.Fatalf("message must contain OUTPUT_EXISTS: %q", failure.Message)
	}
	if got := scaffoldReadFixture(t, sentinel); !bytes.Equal(got, beforeData) {
		t.Fatalf("sentinel was modified: %q", got)
	}
	scaffoldAssertPathList(t, scaffoldListPaths(t, work), before)
}

func TestExtensionScaffoldExistingFileAndSymlinkRefused(t *testing.T) {
	t.Run("file", func(t *testing.T) {
		work := t.TempDir()
		t.Chdir(work)
		target := filepath.Join(work, "keywords")
		if err := os.WriteFile(target, []byte("file contents\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		code, stdout, _ := Invoke(t, "extensions", "new", "--role", "enrichment", "keywords", "--json")
		failure := scaffoldExpectUsageError(t, code, stdout)
		if !strings.Contains(failure.Message, "OUTPUT_EXISTS") {
			t.Fatalf("message must contain OUTPUT_EXISTS: %q", failure.Message)
		}
		if got := scaffoldReadFixture(t, target); string(got) != "file contents\n" {
			t.Fatalf("existing file was modified: %q", got)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires extra privileges on Windows")
		}
		work := t.TempDir()
		t.Chdir(work)
		outside := filepath.Join(work, "outside")
		if err := os.MkdirAll(outside, 0o755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(work, "keywords")
		if err := os.Symlink(outside, target); err != nil {
			t.Fatal(err)
		}
		code, stdout, _ := Invoke(t, "extensions", "new", "--role", "enrichment", "keywords", "--json")
		failure := scaffoldExpectUsageError(t, code, stdout)
		if !strings.Contains(failure.Message, "OUTPUT_EXISTS") {
			t.Fatalf("message must contain OUTPUT_EXISTS: %q", failure.Message)
		}
		info, err := os.Lstat(target)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("target symlink was replaced: info=%v err=%v", info, err)
		}
		scaffoldAssertPathList(t, scaffoldListPaths(t, outside), nil)
	})
}

func TestExtensionScaffoldMissingParentRefused(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)

	code, stdout, _ := Invoke(t, "extensions", "new", "--role", "enrichment", "keywords", "--out", "./missing/keywords", "--json")
	scaffoldExpectUsageError(t, code, stdout)
	if paths := scaffoldListPaths(t, work); len(paths) != 0 {
		t.Fatalf("missing parent must not be created: %v", paths)
	}
}

func TestExtensionScaffoldOutFlag(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)

	code, stdout, stderr := Invoke(t, "extensions", "new", "--role", "enrichment", "keywords", "--out", "./custom", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	result := scaffoldDecodeResult(t, stdout)
	wantDir := filepath.Join(work, "custom")
	if result.Directory != filepath.Clean(wantDir) {
		t.Fatalf("directory = %q, want %q", result.Directory, filepath.Clean(wantDir))
	}
	wantFiles := []string{
		"fixtures/enrichment-request.json",
		"fixtures/enrichment-response.json",
		"kumonosu-keywords",
	}
	if strings.Join(result.Files, ",") != strings.Join(wantFiles, ",") {
		t.Fatalf("files = %v, want %v", result.Files, wantFiles)
	}
	for _, relative := range result.Files {
		if _, err := os.Stat(filepath.Join(result.Directory, filepath.FromSlash(relative))); err != nil {
			t.Fatalf("file %s missing: %v", relative, err)
		}
	}
	if _, err := os.Stat(filepath.Join(work, "keywords")); !os.IsNotExist(err) {
		t.Fatalf("default target must not be created when --out is set: %v", err)
	}
}

func TestExtensionScaffoldHumanOutput(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)

	code, stdout, stderr := Invoke(t, "extensions", "new", "--role", "enrichment", "keywords")
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	want := "scaffolded keywords (enrichment) in keywords\n" +
		"created fixtures/enrichment-request.json\n" +
		"created fixtures/enrichment-response.json\n" +
		"created kumonosu-keywords\n" +
		"next: kumonosu extensions check keywords <path>\n"
	if stdout != want {
		t.Fatalf("unexpected human output:\n got: %q\nwant: %q", stdout, want)
	}
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		if path, ok := strings.CutPrefix(line, "created "); ok {
			if _, err := os.Stat(filepath.Join(work, "keywords", filepath.FromSlash(path))); err != nil {
				t.Fatalf("reported path %q does not exist: %v", path, err)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(work, "keywords")); err != nil {
		t.Fatalf("reported scaffold directory does not exist: %v", err)
	}
}

func TestExtensionScaffoldJSONOutput(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)

	code, stdout, stderr := Invoke(t, "extensions", "new", "--role", "enrichment", "keywords", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	if strings.Count(stdout, "\n") != 1 {
		t.Fatalf("stdout must be exactly one envelope line: %q", stdout)
	}
	result := scaffoldDecodeResult(t, stdout)
	if result.Directory != filepath.Clean(filepath.Join(work, "keywords")) {
		t.Fatalf("directory = %q", result.Directory)
	}
	wantFiles := []string{
		"fixtures/enrichment-request.json",
		"fixtures/enrichment-response.json",
		"kumonosu-keywords",
	}
	if strings.Join(result.Files, ",") != strings.Join(wantFiles, ",") {
		t.Fatalf("files = %v, want %v", result.Files, wantFiles)
	}
	for _, relative := range result.Files {
		if _, err := os.Stat(filepath.Join(result.Directory, filepath.FromSlash(relative))); err != nil {
			t.Fatalf("reported path %s missing: %v", relative, err)
		}
	}
}

func TestExtensionScaffoldWritesOnlyTarget(t *testing.T) {
	base := t.TempDir()
	work := filepath.Join(base, "work")
	home := filepath.Join(base, "home")
	xdg := filepath.Join(base, "xdg")
	cache := filepath.Join(base, "cache")
	for _, dir := range []string{work, home, xdg, cache} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	configPath := filepath.Join(base, "config.yaml")
	trustPath := filepath.Join(base, "trust.yaml")
	dbPath := filepath.Join(base, "index.db")
	for path, contents := range map[string]string{
		configPath: "broken: [\n",
		trustPath:  "trusted: sentinel\n",
		dbPath:     "db sentinel\n",
	} {
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(xdg, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(xdg, "data"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(xdg, "cache"))
	t.Setenv("KUMONOSU_HOME", filepath.Join(base, "kumonosu-home"))
	t.Setenv("KUMONOSU_CONFIG", configPath)
	t.Setenv("KUMONOSU_TRUST_FILE", trustPath)
	t.Setenv("KUMONOSU_CACHE_DIR", cache)
	t.Setenv("KUMONOSU_DB", dbPath)
	t.Chdir(work)

	before := scaffoldListPaths(t, base)
	beforeFiles := map[string][]byte{}
	for _, relative := range before {
		if strings.HasSuffix(relative, "/") {
			continue
		}
		beforeFiles[relative] = scaffoldReadFixture(t, filepath.Join(base, filepath.FromSlash(relative)))
	}

	code, stdout, stderr := Invoke(t, "extensions", "new", "--role", "enrichment", "keywords", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}

	after := scaffoldListPaths(t, base)
	want := append([]string{}, before...)
	want = append(want,
		"work/keywords/",
		"work/keywords/fixtures/",
		"work/keywords/fixtures/enrichment-request.json",
		"work/keywords/fixtures/enrichment-response.json",
		"work/keywords/kumonosu-keywords",
	)
	sort.Strings(want)
	scaffoldAssertPathList(t, after, want)
	for relative, data := range beforeFiles {
		if got := scaffoldReadFixture(t, filepath.Join(base, filepath.FromSlash(relative))); !bytes.Equal(got, data) {
			t.Fatalf("existing file %s was modified", relative)
		}
	}
	if paths := scaffoldListPaths(t, work); strings.Join(paths, ",") != "keywords/,keywords/fixtures/,keywords/fixtures/enrichment-request.json,keywords/fixtures/enrichment-response.json,keywords/kumonosu-keywords" {
		t.Fatalf("unexpected working directory contents: %v", paths)
	}
}

func TestExtensionScaffoldIsDeterministic(t *testing.T) {
	var outputs []string
	for run := 0; run < 2; run++ {
		work := t.TempDir()
		t.Chdir(work)
		code, stdout, stderr := Invoke(t, "extensions", "new", "--role", "rerank", "demo", "--json")
		if code != 0 || stderr != "" {
			t.Fatalf("run %d exit=%d stderr=%q stdout=%s", run, code, stderr, stdout)
		}
		result := scaffoldDecodeResult(t, stdout)
		outputs = append(outputs, result.Directory)
		var snapshot strings.Builder
		for _, relative := range result.Files {
			data := scaffoldReadFixture(t, filepath.Join(result.Directory, filepath.FromSlash(relative)))
			fmt.Fprintf(&snapshot, "%s\n%d\n%s\n", relative, len(data), data)
		}
		if run == 0 {
			outputs = append(outputs, snapshot.String())
		} else if outputs[1] != snapshot.String() {
			t.Fatal("repeated scaffold runs produced different file contents")
		}
	}
	if outputs[0] == outputs[1] {
		t.Fatalf("separate runs must report their own directories: %v", outputs)
	}
}

func TestExtensionScaffoldConformanceCheck(t *testing.T) {
	withCoreVersion(t, "0.11.0")
	for _, role := range scaffoldRoleCases {
		t.Run(role.role, func(t *testing.T) {
			base := t.TempDir()
			work := filepath.Join(base, "work")
			bundle := filepath.Join(base, "bundle")
			if err := os.MkdirAll(work, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(bundle, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Chdir(work)
			name := "demo"

			code, stdout, stderr := Invoke(t, "extensions", "new", "--role", role.role, name, "--json")
			if code != 0 || stderr != "" {
				t.Fatalf("new exit=%d stderr=%q stdout=%s", code, stderr, stdout)
			}
			executable := filepath.Join(work, name, "kumonosu-"+name)
			data := scaffoldReadFixture(t, executable)
			binDir := filepath.Join(bundle, ".kumonosu", "bin")
			if err := os.MkdirAll(binDir, 0o755); err != nil {
				t.Fatal(err)
			}
			destination := filepath.Join(binDir, "kumonosu-"+name)
			if err := os.WriteFile(destination, data, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(destination, 0o755); err != nil {
				t.Fatal(err)
			}
			trustTestExtension(t, bundle, name)

			code, stdout, stderr = Invoke(t, "extensions", "check", name, bundle, "--json")
			if code != 0 || stderr != "" {
				t.Fatalf("check exit=%d stderr=%q stdout=%s", code, stderr, stdout)
			}
			report := decodeCheckReport(t, stdout)
			if !report.OK {
				t.Fatalf("check report not ok: %+v", report.Checks)
			}
			if got := checkBy(t, report, "manifest").Status; got != "pass" {
				t.Fatalf("manifest status = %s", got)
			}
			if got := checkBy(t, report, "protocols").Status; got != "pass" {
				t.Fatalf("protocols status = %s", got)
			}
			if got := checkBy(t, report, role.role).Status; got != "pass" {
				t.Fatalf("%s status = %s", role.role, got)
			}
			if role.role == "project" || role.role == "source" {
				if got := checkBy(t, report, "requirements").Status; got != "pass" {
					t.Fatalf("requirements status = %s", got)
				}
			}
			for _, check := range report.Checks {
				if check.Status != "pass" {
					t.Fatalf("unexpected failing check: %+v", check)
				}
			}
		})
	}
}

func TestExtensionScaffoldConformanceCheckRerank(t *testing.T) {
	withCoreVersion(t, "0.11.0")
	work := t.TempDir()
	t.Chdir(work)

	code, stdout, stderr := Invoke(t, "extensions", "new", "--role", "rerank", "demo", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("new exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	scaffoldDir := filepath.Join(work, "demo")
	t.Setenv("PATH", scaffoldDir)

	code, stdout, stderr = Invoke(t, "extensions", "check", "demo", scaffoldDir, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("check exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	report := decodeCheckReport(t, stdout)
	if !report.OK {
		t.Fatalf("expected passing report: %+v", report.Checks)
	}
	if got := checkBy(t, report, "manifest").Status; got != "pass" {
		t.Fatalf("manifest status = %s", got)
	}
	if got := checkBy(t, report, "rerank").Status; got != "pass" {
		t.Fatalf("rerank status = %s", got)
	}
}

func TestExtensionScaffoldNoForceFlag(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work)

	code, stdout, _ := Invoke(t, "extensions", "new", "--role", "enrichment", "keywords", "--force", "--json")
	scaffoldExpectUsageError(t, code, stdout)
	if paths := scaffoldListPaths(t, work); len(paths) != 0 {
		t.Fatalf("--force must not write: %v", paths)
	}
}

func TestExtensionScaffoldRoleFlagOnlyForNew(t *testing.T) {
	cases := [][]string{
		{"extensions", "list", "--role", "enrichment", "--json"},
		{"extensions", "check", "demo", "--role", "enrichment", "--json"},
		{"extensions", "trust", "demo", "--role", "enrichment", "--json"},
		{"parse", ".", "--role", "enrichment", "--json"},
		{"version", "--role=enrichment", "--json"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			work := t.TempDir()
			t.Chdir(work)
			code, stdout, _ := Invoke(t, args...)
			scaffoldExpectUsageError(t, code, stdout)
			if paths := scaffoldListPaths(t, work); len(paths) != 0 {
				t.Fatalf("rejected --role must not write: %v", paths)
			}
		})
	}
}

func TestExtensionScaffoldPermissionFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX directory permissions are not enforced on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("cannot test permission failure as root")
	}
	base := t.TempDir()
	work := filepath.Join(base, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(work, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(work, 0o755) })
	t.Chdir(work)

	code, stdout, _ := Invoke(t, "extensions", "new", "--role", "enrichment", "keywords", "--json")
	if code != 3 {
		t.Fatalf("expected exit 3, got %d stdout=%s", code, stdout)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != "PERMISSION_DENIED" {
		t.Fatalf("expected PERMISSION_DENIED, got %+v", envelope.Error)
	}
	if err := os.Chmod(work, 0o755); err != nil {
		t.Fatal(err)
	}
	if paths := scaffoldListPaths(t, work); len(paths) != 0 {
		t.Fatalf("permission failure must not leave a partial scaffold: %v", paths)
	}
}

func TestExtensionScaffoldHelp(t *testing.T) {
	code, stdout, stderr := Invoke(t, "extensions", "new", "--help")
	if code != 0 || stderr != "" {
		t.Fatalf("new --help exit=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{"kumonosu extensions new", "--role", "--out"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("new help missing %q:\n%s", want, stdout)
		}
	}
	code, stdout, stderr = Invoke(t, "help", "extensions")
	if code != 0 || stderr != "" {
		t.Fatalf("help extensions exit=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{"extensions new", "--role"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("extensions help missing %q:\n%s", want, stdout)
		}
	}
}

func TestExtensionScaffoldBuiltBinaryFromAnyWorkingDir(t *testing.T) {
	_, testFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	packageDir := filepath.Dir(testFile)
	binary := filepath.Join(t.TempDir(), "kumonosu")
	build := exec.Command("go", "build", "-o", binary, ".")
	build.Dir = packageDir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, output)
	}
	golden := scaffoldGoldenDir(t)
	work := t.TempDir()
	home := t.TempDir()

	command := exec.Command(binary, "extensions", "new", "--role", "enrichment", "keywords", "--json")
	command.Dir = work
	command.Env = append(os.Environ(),
		"HOME="+home,
		"KUMONOSU_HOME="+filepath.Join(home, "kumonosu"),
		"KUMONOSU_CACHE_DIR="+filepath.Join(home, "cache"),
		"KUMONOSU_TRUST_FILE="+filepath.Join(home, "trust.yaml"),
	)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("built binary new: %v stderr=%s stdout=%s", err, stderr.String(), stdout.String())
	}
	result := scaffoldDecodeResult(t, stdout.String())
	resolvedWork, err := filepath.EvalSymlinks(work)
	if err != nil {
		t.Fatalf("resolve work dir: %v", err)
	}
	if result.Directory != filepath.Clean(filepath.Join(resolvedWork, "keywords")) {
		t.Fatalf("directory = %q, want %q", result.Directory, filepath.Clean(filepath.Join(resolvedWork, "keywords")))
	}
	got := scaffoldReadFixture(t, filepath.Join(result.Directory, "fixtures", "enrichment-response.json"))
	want := scaffoldGoldenBytes(t, golden, "enrichment-response.json")
	if !bytes.Equal(got, want) {
		t.Fatal("built binary fixture does not match canonical golden fixture")
	}
}

func TestExtensionScaffoldPartialWriteCleanedUp(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "keywords")
	files := []scaffoldFile{
		{rel: "fixtures/a.json", data: []byte("{}\n"), mode: 0o644},
		{rel: "fixtures/b.json", data: []byte("{}\n"), mode: 0o644},
		{rel: "kumonosu-keywords", data: []byte("#!/bin/sh\n"), mode: 0o755},
	}
	fs := defaultScaffoldFS
	writes := 0
	fs.writeFile = func(path string, data []byte, mode os.FileMode) error {
		writes++
		if writes == 2 {
			return os.ErrPermission
		}
		return defaultScaffoldFS.writeFile(path, data, mode)
	}
	err := createScaffold(fs, target, files)
	if err == nil {
		t.Fatal("expected injected write failure")
	}
	scaffoldAssertPathList(t, scaffoldListPaths(t, work), nil)
}
