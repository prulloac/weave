package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/prulloac/kumonosu/engine/extensions"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

// Shared CLI test harness. Feature suites should use these helpers instead of
// inventing new invokers or database openers.

func Invoke(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	if os.Getenv("KUMONOSU_CACHE_DIR") == "" && (len(args) == 0 || args[0] != "config") {
		t.Setenv("KUMONOSU_CACHE_DIR", t.TempDir())
	}
	if os.Getenv("KUMONOSU_TRUST_FILE") == "" {
		t.Setenv("KUMONOSU_TRUST_FILE", filepath.Join(t.TempDir(), "trust.yaml"))
	}
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// trustTestExtension trusts one bundle-local fixture in the test's isolated trust file.
func trustTestExtension(t *testing.T, root, name string) {
	t.Helper()
	if os.Getenv("KUMONOSU_TRUST_FILE") == "" {
		t.Setenv("KUMONOSU_TRUST_FILE", filepath.Join(t.TempDir(), "trust.yaml"))
	}
	if _, err := extensions.TrustExtension(root, name); err != nil {
		t.Fatalf("trust %s: %v", name, err)
	}
}

func InvokePersistent(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	return Invoke(t, args...)
}

// InvokeRead runs a knowledge read command against a temporary SQLite fixture.
// The fixture ingests the command's bundle root (and any --source bundles) so
// read commands are exercised through the same persisted path as production.
func InvokeRead(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	provisioned, ok := provisionReadDB(t, args)
	if !ok {
		return Invoke(t, args...)
	}
	args = append(append([]string(nil), args...), "--db", provisioned)
	return Invoke(t, args...)
}

func provisionReadDB(t *testing.T, args []string) (string, bool) {
	t.Helper()
	if len(args) == 0 {
		return "", false
	}
	switch args[0] {
	case "parse", "graph", "search", "list", "show", "backlinks", "path", "relate", "explain", "audit":
	default:
		return "", false
	}
	if contains(args, "--db") || hasFlagPrefix(args, "--db=") {
		return "", false
	}
	flags, err := parseFlags(args[1:], args[0])
	if err != nil || flags.help || flags.workspace != "" || len(flags.positionals) == 0 {
		return "", false
	}
	root := flags.positionals[0]
	db := filepath.Join(t.TempDir(), "read.db")
	ingestArgs := []string{"ingest", root, "--db", db, "--json"}
	if flags.permissive {
		ingestArgs = append(ingestArgs, "--permissive")
	} else {
		ingestArgs = append(ingestArgs, "--strict")
	}
	if flags.noCache {
		ingestArgs = append(ingestArgs, "--no-cache")
	}
	if flags.configPath != "" {
		ingestArgs = append(ingestArgs, "--config", flags.configPath)
	}
	if flags.noConfig {
		ingestArgs = append(ingestArgs, "--no-config")
	}
	if flags.strictConfig {
		ingestArgs = append(ingestArgs, "--strict-config")
	}
	for _, source := range flags.sources {
		ingestArgs = append(ingestArgs, "--source", source)
	}
	if os.Getenv("KUMONOSU_CACHE_DIR") == "" {
		t.Setenv("KUMONOSU_CACHE_DIR", t.TempDir())
	}
	if os.Getenv("KUMONOSU_TRUST_FILE") == "" {
		t.Setenv("KUMONOSU_TRUST_FILE", filepath.Join(t.TempDir(), "trust.yaml"))
	}
	var stdout, stderr bytes.Buffer
	_ = run(ingestArgs, &stdout, &stderr)
	return db, true
}

func hasFlagPrefix(args []string, prefix string) bool {
	for _, arg := range args {
		if strings.HasPrefix(arg, prefix) {
			return true
		}
	}
	return false
}

func InvokeBinary(t *testing.T, binary string, args ...string) (int, string, string) {
	t.Helper()
	command := exec.Command(binary, args...)
	command.Env = append(os.Environ(), "KUMONOSU_CACHE_DIR="+t.TempDir())
	var stdout, stderr strings.Builder
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatalf("run %s: %v", binary, err)
	}
	return code, stdout.String(), stderr.String()
}

func OpenDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	return raw
}

func Decode[T any](t *testing.T, data []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("decode JSON: %v\n%s", err, data)
	}
	return value
}

// mustIngest ingests a fixture bundle into a fresh temporary SQLite database.
func mustIngest(t *testing.T, root string, extra ...string) string {
	t.Helper()
	db := filepath.Join(t.TempDir(), "index.db")
	args := append([]string{"ingest", root, "--db", db, "--json"}, extra...)
	code, stdout, stderr := Invoke(t, args...)
	if code != 0 {
		t.Fatalf("ingest %s exit=%d stderr=%q stdout=%s", root, code, stderr, stdout)
	}
	return db
}

var (
	testSchemaOnce     sync.Once
	testSchemaCompiler *jsonschema.Compiler
	testSchemaErr      error
)

func testSchemas(t *testing.T) *jsonschema.Compiler {
	t.Helper()
	testSchemaOnce.Do(func() {
		_, file, _, ok := runtime.Caller(0)
		if !ok {
			testSchemaErr = fmt.Errorf("runtime.Caller failed")
			return
		}
		dir := filepath.Join(filepath.Dir(file), "..", "..", "contract", "v1", "schema")
		entries, err := os.ReadDir(dir)
		if err != nil {
			testSchemaErr = err
			return
		}
		compiler := jsonschema.NewCompiler()
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			file, err := os.Open(filepath.Join(dir, entry.Name()))
			if err != nil {
				testSchemaErr = err
				return
			}
			doc, err := jsonschema.UnmarshalJSON(file)
			_ = file.Close()
			if err != nil {
				testSchemaErr = err
				return
			}
			object, ok := doc.(map[string]any)
			id, _ := object["$id"].(string)
			if !ok || id == "" {
				testSchemaErr = fmt.Errorf("%s: missing $id", entry.Name())
				return
			}
			if err := compiler.AddResource(id, doc); err != nil {
				testSchemaErr = err
				return
			}
		}
		testSchemaCompiler = compiler
	})
	if testSchemaErr != nil {
		t.Fatal(testSchemaErr)
	}
	return testSchemaCompiler
}

func validateTestSchema(t *testing.T, name string, doc any) {
	t.Helper()
	schema, err := testSchemas(t).Compile("https://kumonosu.dev/contract/v1/" + name)
	if err != nil {
		t.Fatalf("compile %s: %v", name, err)
	}
	if err := schema.Validate(doc); err != nil {
		t.Fatalf("%s validation failed: %v", name, err)
	}
}

// validateCLIJSON asserts that stdout is exactly one kumonosu.cli/v1 envelope,
// validates the envelope schema and, for success envelopes, validates the
// result against the named schema.
func validateCLIJSON(t *testing.T, stdout, resultSchema string) testEnvelope {
	t.Helper()
	var doc any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON value: %v\n%s", err, stdout)
	}
	envelope := decodeEnvelope(t, stdout)
	validateTestSchema(t, "envelope.schema.json", doc)
	if envelope.OK && resultSchema != "" {
		var result any
		if err := json.Unmarshal(envelope.Result, &result); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		validateTestSchema(t, resultSchema, result)
	}
	return envelope
}
