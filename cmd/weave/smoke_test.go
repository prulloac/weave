package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type smokeResult struct {
	code   int
	stdout string
	stderr string
}

func TestSmoke(t *testing.T) {
	binary := smokeBinary(t)
	root := t.TempDir()
	env := smokeEnvironment(t, root)

	version := smokeJSONSchema(t, binary, env, "cli.schema.json", "version", "--json")
	expectedVersion := os.Getenv("WEAVE_SMOKE_VERSION")
	if expectedVersion == "" {
		expectedVersion = "smoke"
	}
	if version["binary_version"] != expectedVersion {
		t.Fatalf("binary_version = %v, want %s", version["binary_version"], expectedVersion)
	}
	smokeJSONSchema(t, binary, env, "cli.schema.json", "contract", "--json")
	if help := smokeText(t, binary, env, "help"); !strings.Contains(help, "search") {
		t.Fatalf("help does not mention search:\n%s", help)
	}
	if help := smokeText(t, binary, env, "help", "search"); !strings.Contains(help, "weave search") {
		t.Fatalf("help search missing usage:\n%s", help)
	}
	if completion := smokeText(t, binary, env, "completion", "bash"); !strings.Contains(completion, "weave") {
		t.Fatalf("completion does not mention weave:\n%s", completion)
	}

	smokeJSONSchema(t, binary, env, "config.schema.json", "config", "init", "--json")
	smokeJSONSchema(t, binary, env, "config.schema.json", "config", "show", "--json")
	smokeJSONSchema(t, binary, env, "config.schema.json", "config", "get", "top_k", "--json")
	smokeJSONSchema(t, binary, env, "config.schema.json", "config", "paths", "--json")

	bundle := filepath.Join(root, "bundle")
	smokeCopy(t, filepath.Join("testdata", "storage", "bundle-a"), bundle)
	db := filepath.Join(root, "index.db")

	ingest := smokeJSONSchema(t, binary, env, "ingest.schema.json", "ingest", bundle, "--strict", "--db", db, "--json")
	if ingest["documents"].(float64) != 3 {
		t.Fatalf("ingest documents = %v, want 3", ingest["documents"])
	}
	permissive := filepath.Join(root, "permissive")
	smokeCopy(t, filepath.Join("testdata", "permissive", "bundle"), permissive)
	permissiveDB := filepath.Join(root, "permissive.db")
	permissiveReport := smokeJSONSchema(t, binary, env, "ingest.schema.json",
		"ingest", permissive, "--permissive", "--db", permissiveDB, "--json")
	if permissiveReport["mode"] != "permissive" || permissiveReport["documents"].(float64) != 6 ||
		permissiveReport["synthetic"].(float64) != 5 {
		t.Fatalf("unexpected permissive report: %+v", permissiveReport)
	}
	strictResult := smokeRun(t, binary, env, "ingest", permissive, "--strict",
		"--db", filepath.Join(root, "permissive-strict.db"), "--json")
	if strictResult.code == 0 {
		t.Fatalf("strict ingest of invalid documents unexpectedly succeeded: %s", strictResult.stdout)
	}
	validateCLIJSON(t, strictResult.stdout, "ingest.schema.json")
	strictEnvelope := smokeEnvelope(t, []string{"ingest", "--strict"}, strictResult.stdout)
	strictReport, _ := strictEnvelope["result"].(map[string]any)
	if strictReport == nil || strictReport["errors"].(float64) == 0 {
		t.Fatalf("strict ingest did not report errors: %+v", strictEnvelope)
	}

	for _, testCase := range []struct {
		mode string
		key  string
	}{
		{mode: "keyword", key: "keyword"},
		{mode: "fuzzy", key: "fuzzy"},
		{mode: "hybrid", key: "hybrid"},
		{mode: "bm25", key: "lexical"},
	} {
		result := smokeJSONSchema(t, binary, env, "search.schema.json",
			"search", bundle, "alpha", "--mode", testCase.mode, "--top-k", "2", "--db", db, "--json")
		hits := smokeArray(t, result, testCase.key)
		if len(hits) == 0 || len(hits) > 2 {
			t.Fatalf("%s search returned %d hits: %+v", testCase.mode, len(hits), result)
		}
	}

	for _, mode := range []string{"keyword", "bm25", "hybrid"} {
		explained := smokeJSONSchema(t, binary, env, "explain.schema.json",
			"explain", bundle, "alpha", "--mode", mode, "--db", db, "--json")
		if explained["found"] != true {
			t.Fatalf("explain %s did not find a result: %+v", mode, explained)
		}
	}
	smokeJSONSchema(t, binary, env, "list-results.schema.json", "list", bundle, "--db", db, "--json")
	smokeJSONSchema(t, binary, env, "show.schema.json", "show", bundle, "a", "--db", db, "--json")
	smokeJSONSchema(t, binary, env, "backlinks.schema.json", "backlinks", bundle, "b", "--db", db, "--json")
	smokeJSONSchema(t, binary, env, "path.schema.json", "path", bundle, "a", "c", "--db", db, "--json")
	smokeJSONSchema(t, binary, env, "relate.schema.json", "relate", bundle, "a", "--db", db, "--json")
	smokeJSONSchema(t, binary, env, "audit.schema.json", "audit", bundle, "--db", db, "--fail-on", "none", "--json")

	noop := smokeJSONSchema(t, binary, env, "sync.schema.json", "sync", bundle, "--db", db, "--json")
	if noop["updated"].(float64) != 0 || noop["added"].(float64) != 0 || noop["removed"].(float64) != 0 {
		t.Fatalf("no-op sync changed documents: %+v", noop)
	}

	smokeWrite(t, filepath.Join(bundle, "b.md"), `---
type: Concept
title: "B Updated"
keywords:
  - "beta"
---

# B Updated

See [A](a.md).
`)
	smokeWrite(t, filepath.Join(bundle, "d.md"), `---
type: Concept
title: "D"
keywords:
  - "delta"
---

# D

See [A](a.md).
`)
	if err := os.Remove(filepath.Join(bundle, "c.md")); err != nil {
		t.Fatal(err)
	}
	syncReport := smokeJSONSchema(t, binary, env, "sync.schema.json", "sync", bundle, "--db", db, "--json")
	if syncReport["added"].(float64) != 1 || syncReport["updated"].(float64) != 1 || syncReport["removed"].(float64) != 1 {
		t.Fatalf("unexpected sync report: %+v", syncReport)
	}
	delta := smokeJSONSchema(t, binary, env, "search.schema.json", "search", bundle, "delta", "--mode", "keyword", "--db", db, "--json")
	if len(smokeArray(t, delta, "keyword")) == 0 {
		t.Fatalf("sync did not index the new document: %+v", delta)
	}
	if err := os.Rename(filepath.Join(bundle, "a.md"), filepath.Join(bundle, "a-renamed.md")); err != nil {
		t.Fatal(err)
	}
	renameReport := smokeJSONSchema(t, binary, env, "sync.schema.json", "sync", bundle, "--db", db, "--json")
	if renameReport["added"].(float64) != 1 || renameReport["removed"].(float64) != 1 {
		t.Fatalf("unexpected rename sync report: %+v", renameReport)
	}
	smokeJSONSchema(t, binary, env, "show.schema.json", "show", bundle, "a-renamed", "--db", db, "--json")
	smokeFailureCode(t, binary, env, "CONCEPT_NOT_FOUND", "show", bundle, "a", "--db", db, "--json")

	removed := smokeRun(t, binary, env, "search", bundle, "beta", "--mode", "keyword", "--no-db", "--json")
	if removed.code != 2 || !strings.Contains(removed.stderr, "--no-db was removed") || !strings.Contains(removed.stderr, "SQLite") {
		t.Fatalf("--no-db should fail with migration guidance: code=%d stderr=%q stdout=%s", removed.code, removed.stderr, removed.stdout)
	}
	validateCLIJSON(t, removed.stdout, "")
	removedEnvelope := smokeEnvelope(t, []string{"search", "--no-db"}, removed.stdout)
	removedError, _ := removedEnvelope["error"].(map[string]any)
	if removedError == nil || removedError["code"] != "INVALID_REQUEST" {
		t.Fatalf("--no-db error = %+v, want INVALID_REQUEST", removedError)
	}

	exportDir := filepath.Join(root, "export")
	smokeJSONSchema(t, binary, env, "export.schema.json", "export", bundle, "--out", exportDir, "--format", "raw", "--yes", "--db", db, "--json")
	if _, err := os.Stat(filepath.Join(exportDir, "index.md")); err != nil {
		t.Fatalf("raw export missing index.md: %v", err)
	}
	smokeFailureCode(t, binary, env, "CONFIRMATION_REQUIRED",
		"export", bundle, "--out", filepath.Join(root, "no-confirm"), "--format", "raw", "--db", db, "--json")

	secondary := filepath.Join(root, "secondary")
	smokeCopy(t, filepath.Join("testdata", "storage", "bundle-b"), secondary)
	multiDB := filepath.Join(root, "multi.db")
	multiIngest := smokeJSONSchema(t, binary, env, "ingest.schema.json", "ingest", bundle, "--source", "b="+secondary, "--strict", "--db", multiDB, "--json")
	if len(smokeArray(t, multiIngest, "sources")) != 2 {
		t.Fatalf("unexpected multi-source ingest report: %+v", multiIngest)
	}
	multi := smokeJSONSchema(t, binary, env, "search.schema.json", "search", bundle, "quartz", "--source", "b="+secondary, "--mode", "keyword", "--db", multiDB, "--json")
	if len(smokeArray(t, multi, "keyword")) == 0 {
		t.Fatalf("multi-source search returned no hits: %+v", multi)
	}
	qualified := smokeJSONSchema(t, binary, env, "show.schema.json", "show", bundle, "b:q", "--source", "b="+secondary, "--db", multiDB, "--json")
	if qualified["source"] != "b" || qualified["id"] != "q" {
		t.Fatalf("qualified multi-source show = %+v", qualified)
	}

	privacy := filepath.Join(root, "privacy")
	smokeCopy(t, filepath.Join("testdata", "privacy", "bundle-a"), privacy)
	privacyEnv := append(append([]string{}, env...),
		"WEAVE_KEY_OPS_PROD_KEY="+strings.Repeat("ab", 32),
		"WEAVE_KEY_TENANT_SALT="+strings.Repeat("cd", 32),
		"WEAVE_KEY_AUDIT_DIGEST="+strings.Repeat("ef", 32),
		"WEAVE_KEY_EXPORT_KEY="+strings.Repeat("12", 32),
	)
	privacyDB := filepath.Join(root, "privacy.db")
	smokeJSONSchema(t, binary, privacyEnv, "ingest.schema.json", "ingest", privacy, "--strict", "--db", privacyDB, "--json")
	decrypted := smokeJSONSchema(t, binary, privacyEnv, "show.schema.json", "show", privacy, "secret", "--decrypt", "--db", privacyDB, "--json")
	if !strings.Contains(fmt.Sprint(decrypted["body"]), "zanzibar-secret") {
		t.Fatalf("decrypted body missing plaintext: %+v", decrypted)
	}
	tokenized := smokeJSONSchema(t, binary, privacyEnv, "show.schema.json", "show", privacy, "mixed", "--db", privacyDB, "--json")
	if strings.Contains(fmt.Sprint(tokenized["body"]), "internal-client-alpha") {
		t.Fatalf("tokenized body leaked plaintext: %+v", tokenized)
	}
	hashed := smokeJSONSchema(t, binary, privacyEnv, "show.schema.json", "show", privacy, "digest", "--db", privacyDB, "--json")
	if strings.Contains(fmt.Sprint(hashed["body"]), "CR-2026-0042") {
		t.Fatalf("hashed body leaked plaintext: %+v", hashed)
	}
	smokeJSONSchema(t, binary, privacyEnv, "audit.schema.json", "audit", privacy, "--verify-keys", "--fail-on", "none", "--db", privacyDB, "--json")

	encryptedOut := filepath.Join(root, "encrypted-export")
	smokeJSONSchema(t, binary, privacyEnv, "export.schema.json",
		"export", privacy, "--out", encryptedOut, "--format", "encrypted", "--key-id", "export-key", "--db", privacyDB, "--json")
	reingestDB := filepath.Join(root, "reingest.db")
	smokeJSONSchema(t, binary, privacyEnv, "ingest.schema.json",
		"ingest", encryptedOut, "--strict", "--db", reingestDB, "--json")
	roundTrip := smokeJSONSchema(t, binary, privacyEnv, "show.schema.json",
		"show", encryptedOut, "plain", "--decrypt", "--db", reingestDB, "--json")
	if !strings.Contains(fmt.Sprint(roundTrip["body"]), "Nothing protected here") {
		t.Fatalf("encrypted export re-ingest missing body: %+v", roundTrip)
	}

	smokeExtensions(t, binary, env, root)
	smokeMCP(t, binary, env, bundle, db)
	smokeMCPMissingDB(t, binary, env, bundle)
	smokeMCPRedacted(t, binary, privacyEnv, privacy, privacyDB)

	smokeFailure(t, binary, env, "unknown")
	smokeFailure(t, binary, env, "version", "--unknown-flag")
	smokeFailureCode(t, binary, env, "INVALID_REQUEST", "search", bundle, "alpha", "--mode", "nope", "--db", db, "--json")
	smokeFailureCode(t, binary, env, "CONCEPT_NOT_FOUND", "show", bundle, "missing", "--db", db, "--json")
	smokeFailureCode(t, binary, env, "BUNDLE_NOT_INDEXED", "show", filepath.Join(root, "missing-bundle"), "a", "--db", db, "--json")
	smokeFailureCode(t, binary, env, "INVALID_REQUEST", "search", bundle, "beta", "--db", filepath.Join(root, "missing.db"), "--json")
	smokeFailureCode(t, binary, env, "BUNDLE_NOT_INDEXED", "show", secondary, "p", "--db", db, "--json")
	missingKeyEnv := env
	smokeFailureCode(t, binary, missingKeyEnv, "PRIVACY_KEY_UNAVAILABLE",
		"show", privacy, "secret", "--decrypt", "--db", privacyDB, "--json")
	keyAudit := smokeJSONSchema(t, binary, missingKeyEnv, "audit.schema.json",
		"audit", privacy, "--verify-keys", "--fail-on", "none", "--db", privacyDB, "--json")
	keyFinding := false
	for _, raw := range smokeArray(t, keyAudit, "findings") {
		if finding, ok := raw.(map[string]any); ok && finding["code"] == "KEY_UNAVAILABLE" {
			keyFinding = true
		}
	}
	if !keyFinding {
		t.Fatalf("audit --verify-keys did not report missing keys: %+v", keyAudit)
	}
	smokeFailure(t, binary, env, "search", bundle)
}

func smokeBinary(t *testing.T) string {
	t.Helper()
	if path := os.Getenv("WEAVE_SMOKE_BINARY"); path != "" {
		absolute, err := filepath.Abs(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(absolute); err != nil {
			t.Fatalf("WEAVE_SMOKE_BINARY: %v", err)
		}
		return absolute
	}
	binary := filepath.Join(t.TempDir(), "weave")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	command := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -X main.version=smoke", "-o", binary, ".")
	command.Dir = "."
	command.Env = append(os.Environ(), "CGO_ENABLED=0")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("build smoke binary: %v\n%s", err, output)
	}
	return binary
}

func smokeEnvironment(t *testing.T, root string) []string {
	t.Helper()
	home := filepath.Join(root, "home")
	config := filepath.Join(home, ".config")
	cache := filepath.Join(home, ".cache")
	for _, path := range []string{home, config, cache, filepath.Join(cache, "weave")} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	overrides := []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"XDG_CONFIG_HOME=" + config,
		"XDG_CACHE_HOME=" + cache,
		"WEAVE_CACHE_DIR=" + filepath.Join(cache, "weave"),
		"AppData=" + filepath.Join(home, "appdata"),
		"NO_COLOR=1",
	}
	return append(cleanSmokeEnv(), overrides...)
}

func cleanSmokeEnv() []string {
	var env []string
	for _, entry := range os.Environ() {
		key := strings.SplitN(entry, "=", 2)[0]
		upper := strings.ToUpper(key)
		switch {
		case upper == "HOME", upper == "USERPROFILE", upper == "APPDATA", upper == "LOCALAPPDATA",
			strings.HasPrefix(upper, "XDG_"), strings.HasPrefix(upper, "WEAVE_"), upper == "NO_COLOR":
			continue
		}
		env = append(env, entry)
	}
	return env
}

func smokeRun(t *testing.T, binary string, env []string, args ...string) smokeResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, args...)
	command.Env = env
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	if ctx.Err() != nil {
		t.Fatalf("command %v timed out\nstdout:\n%s\nstderr:\n%s", args, stdout.String(), stderr.String())
	}
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatalf("run %v: %v\nstderr:\n%s", args, err, stderr.String())
	}
	return smokeResult{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func smokeText(t *testing.T, binary string, env []string, args ...string) string {
	t.Helper()
	result := smokeRun(t, binary, env, args...)
	if result.code != 0 {
		t.Fatalf("command %v exit=%d\nstdout:\n%s\nstderr:\n%s", args, result.code, result.stdout, result.stderr)
	}
	return result.stdout
}

func smokeEnvelope(t *testing.T, args []string, stdout string) map[string]any {
	t.Helper()
	var envelope map[string]any
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("command %v returned invalid JSON: %v\n%s", args, err, stdout)
	}
	return envelope
}

func smokeFailure(t *testing.T, binary string, env []string, args ...string) {
	t.Helper()
	result := smokeRun(t, binary, env, args...)
	if result.code == 0 {
		t.Fatalf("command %v unexpectedly succeeded\nstdout:\n%s", args, result.stdout)
	}
	stdout := strings.TrimSpace(result.stdout)
	if !strings.HasPrefix(stdout, "{") {
		if strings.TrimSpace(result.stderr) == "" {
			t.Fatalf("command %v failed without a diagnostic\nstdout:\n%s", args, result.stdout)
		}
		return
	}
	envelope := smokeEnvelope(t, args, result.stdout)
	if envelope["ok"] != false {
		t.Fatalf("command %v returned success envelope for failure: %+v", args, envelope)
	}
}

func smokeArray(t *testing.T, result map[string]any, key string) []any {
	t.Helper()
	value, ok := result[key].([]any)
	if !ok {
		t.Fatalf("result %q is not an array: %+v", key, result)
	}
	return value
}

func smokeWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func smokeCopy(t *testing.T, source, destination string) {
	t.Helper()
	if err := os.CopyFS(destination, os.DirFS(source)); err != nil {
		t.Fatalf("copy %s: %v", source, err)
	}
}

func smokeMCP(t *testing.T, binary string, env []string, bundle, db string) {
	t.Helper()
	lines := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"weave_search","arguments":{"query":"alpha","mode":"keyword","top_k":5}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"weave_explain","arguments":{"query":"alpha","mode":"keyword"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"weave_audit","arguments":{"fail_on":"none"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"resources/list","params":{}}`,
		`{"jsonrpc":"2.0","id":7,"method":"resources/read","params":{"uri":"weave://bundle/stats"}}`,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, "mcp", "--bundle", bundle, "--db", db, "--stdio")
	command.Env = env
	command.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("mcp stdio: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	responses := make(map[float64]map[string]any)
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var response map[string]any
		if err := json.Unmarshal([]byte(line), &response); err != nil {
			t.Fatalf("decode MCP response %q: %v", line, err)
		}
		if id, ok := response["id"].(float64); ok {
			responses[id] = response
		}
	}
	for _, id := range []float64{1, 2, 3, 4, 5, 6, 7} {
		if responses[id] == nil {
			t.Fatalf("missing MCP response id %v: %s", id, stdout.String())
		}
	}
	if responses[1]["result"].(map[string]any)["protocolVersion"] != "2025-06-18" {
		t.Fatalf("unexpected MCP initialize response: %+v", responses[1])
	}
	tools := responses[2]["result"].(map[string]any)["tools"].([]any)
	if len(tools) == 0 {
		t.Fatalf("MCP tools/list returned no tools: %+v", responses[2])
	}
	for _, id := range []float64{3, 4, 5} {
		call := responses[id]["result"].(map[string]any)
		if call["isError"] != false {
			t.Fatalf("MCP tool call %v failed: %+v", id, call)
		}
		if _, ok := call["content"]; !ok {
			t.Fatalf("MCP tool call %v returned no content: %+v", id, call)
		}
	}
	resources := responses[6]["result"].(map[string]any)["resources"].([]any)
	if len(resources) == 0 {
		t.Fatalf("MCP resources/list returned no resources: %+v", responses[6])
	}
	contents := responses[7]["result"].(map[string]any)["contents"].([]any)
	if len(contents) == 0 {
		t.Fatalf("MCP resources/read returned no content: %+v", responses[7])
	}
}

func smokeJSONSchema(t *testing.T, binary string, env []string, schema string, args ...string) map[string]any {
	t.Helper()
	result := smokeRun(t, binary, env, args...)
	if result.code != 0 {
		t.Fatalf("command %v exit=%d\nstdout:\n%s\nstderr:\n%s", args, result.code, result.stdout, result.stderr)
	}
	validateCLIJSON(t, result.stdout, schema)
	envelope := smokeEnvelope(t, args, result.stdout)
	if envelope["ok"] != true {
		t.Fatalf("command %v returned a failure envelope: %+v", args, envelope)
	}
	value, _ := envelope["result"].(map[string]any)
	if value == nil {
		return map[string]any{}
	}
	return value
}

func smokeFailureCode(t *testing.T, binary string, env []string, wantCode string, args ...string) {
	t.Helper()
	result := smokeRun(t, binary, env, args...)
	if result.code == 0 {
		t.Fatalf("command %v unexpectedly succeeded\nstdout:\n%s", args, result.stdout)
	}
	stdout := strings.TrimSpace(result.stdout)
	if !strings.HasPrefix(stdout, "{") {
		if strings.TrimSpace(result.stderr) == "" {
			t.Fatalf("command %v failed without a diagnostic\nstdout:\n%s", args, result.stdout)
		}
		if wantCode != "" {
			t.Fatalf("command %v returned plain-text failure, want %s: %q", args, wantCode, result.stderr)
		}
		return
	}
	validateCLIJSON(t, result.stdout, "")
	envelope := smokeEnvelope(t, args, result.stdout)
	if envelope["ok"] != false {
		t.Fatalf("command %v returned success envelope for failure: %+v", args, envelope)
	}
	if wantCode == "" {
		return
	}
	failure, _ := envelope["error"].(map[string]any)
	if failure == nil || failure["code"] != wantCode {
		t.Fatalf("command %v error = %+v, want %s", args, failure, wantCode)
	}
}

func smokeHitIDs(result map[string]any, key string) []string {
	values, _ := result[key].([]any)
	ids := make([]string, 0, len(values))
	for _, value := range values {
		if item, ok := value.(map[string]any); ok {
			if id, ok := item["id"].(string); ok {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func smokeExtensions(t *testing.T, binary string, env []string, root string) {
	t.Helper()
	bundle := filepath.Join(root, "extension-bundle")
	smokeCopy(t, filepath.Join("testdata", "storage", "bundle-a"), bundle)
	output := filepath.Join(root, "weave-smoke-extension")
	if runtime.GOOS == "windows" {
		output += ".exe"
	}
	build := exec.Command("go", "build", "-o", output, "./testdata/smoke/extension")
	build.Dir = "."
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if combined, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build smoke extension: %v\n%s", err, combined)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	binDir := filepath.Join(bundle, ".weave", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"echo", "rank", "slow"} {
		path := filepath.Join(binDir, "weave-"+name)
		if runtime.GOOS == "windows" {
			path += ".exe"
		}
		if err := os.WriteFile(path, data, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(path, 0o755)
		smokeText(t, binary, env, "extensions", "trust", name, bundle)
	}
	discovered := smokeJSONSchema(t, binary, env, "extensions.schema.json", "extensions", "list", bundle, "--json")
	if len(smokeArray(t, discovered, "extensions")) < 3 {
		t.Fatalf("smoke extensions not discovered: %+v", discovered)
	}
	db := filepath.Join(root, "extension.db")
	ingest := smokeJSONSchema(t, binary, env, "ingest.schema.json",
		"ingest", bundle, "--strict", "--with-enricher", "echo", "--db", db, "--json")
	if ingest["errors"].(float64) != 0 {
		t.Fatalf("enrichment ingest failed: %+v", ingest)
	}
	view := smokeJSONSchema(t, binary, env, "show.schema.json", "show", bundle, "a", "--db", db, "--json")
	enriched := false
	for _, keyword := range smokeArray(t, view, "keywords") {
		if keyword == "smoke-enriched" {
			enriched = true
		}
	}
	if !enriched {
		t.Fatalf("enricher keyword missing: %+v", view)
	}
	reranked := smokeJSONSchema(t, binary, env, "search.schema.json",
		"search", bundle, "alpha", "--mode", "keyword", "--rerank", "rank", "--db", db, "--json")
	if len(smokeArray(t, reranked, "keyword")) == 0 {
		t.Fatalf("rerank returned no keyword hits: %+v", reranked)
	}
	reply, _ := reranked["keyword"].([]any)[0].(map[string]any)
	if _, ok := reply["rerank_score"]; !ok {
		t.Fatalf("rerank_score missing: %+v", reranked["keyword"])
	}

	slowBundle := filepath.Join(root, "slow-bundle")
	smokeCopy(t, filepath.Join("testdata", "storage", "bundle-a"), slowBundle)
	slowBin := filepath.Join(slowBundle, ".weave", "bin")
	if err := os.MkdirAll(slowBin, 0o755); err != nil {
		t.Fatal(err)
	}
	slowPath := filepath.Join(slowBin, "weave-slow")
	if runtime.GOOS == "windows" {
		slowPath += ".exe"
	}
	if err := os.WriteFile(slowPath, data, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(slowPath, 0o755)
	smokeText(t, binary, env, "extensions", "trust", "slow", slowBundle)
	started := time.Now()
	timeoutResult := smokeRun(t, binary, env, "ingest", slowBundle, "--strict",
		"--with-enricher", "slow", "--timeout", "50ms", "--db", filepath.Join(root, "slow.db"), "--json")
	if timeoutResult.code != 0 {
		t.Fatalf("slow enrichment must degrade with a warning: exit=%d stderr=%s", timeoutResult.code, timeoutResult.stderr)
	}
	if time.Since(started) > 2*time.Second {
		t.Fatalf("enrichment timeout was not enforced: %s", time.Since(started))
	}
	timeoutReport := smokeJSONSchema(t, binary, env, "ingest.schema.json",
		"ingest", slowBundle, "--strict", "--with-enricher", "slow", "--timeout", "50ms", "--db", filepath.Join(root, "slow2.db"), "--json")
	if timeoutReport["warnings"].(float64) < 1 {
		t.Fatalf("enrichment timeout did not count a warning: %+v", timeoutReport)
	}
}

func smokeMCPMissingDB(t *testing.T, binary string, env []string, bundle string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, "mcp", "--bundle", bundle, "--stdio")
	command.Env = env
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	exit, ok := err.(*exec.ExitError)
	if !ok || exit.ExitCode() != 2 {
		t.Fatalf("mcp without db must exit 2: err=%v stdout=%s stderr=%s", err, stdout.String(), stderr.String())
	}
	for _, want := range []string{"--db", "db", "weave ingest"} {
		if !strings.Contains(stderr.String(), want) {
			t.Fatalf("mcp missing-db stderr missing %q: %q", want, stderr.String())
		}
	}
}

func smokeMCPRedacted(t *testing.T, binary string, env []string, bundle, db string) {
	t.Helper()
	lines := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"weave_show","arguments":{"id":"secret"}}}`,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, "mcp", "--bundle", bundle, "--db", db, "--stdio")
	command.Env = env
	command.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("mcp redacted stdio: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "zanzibar-secret") {
		t.Fatalf("MCP leaked encrypted plaintext by default: %s", stdout.String())
	}
}

func TestSmokeBrokenFixtureSelfTest(t *testing.T) {
	if os.Getenv("WEAVE_SMOKE_BROKEN_CHILD") == "1" {
		TestSmoke(t)
		return
	}
	sourceDir := t.TempDir()
	source := filepath.Join(sourceDir, "main.go")
	if err := os.WriteFile(source, []byte(`package main

import "os"

func main() {
	os.Stderr.WriteString("broken smoke fixture stderr\n")
	os.Exit(7)
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(t.TempDir(), "weave-broken")
	if runtime.GOOS == "windows" {
		broken += ".exe"
	}
	build := exec.Command("go", "build", "-o", broken, source)
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build broken fixture: %v\n%s", err, output)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestSmokeBrokenFixtureSelfTest$", "-test.v")
	command.Env = append(cleanSmokeEnv(),
		"WEAVE_SMOKE_BROKEN_CHILD=1",
		"WEAVE_SMOKE_BINARY="+broken,
		"WEAVE_SMOKE_VERSION=broken",
	)
	output, err := command.CombinedOutput()
	if err == nil {
		t.Fatalf("smoke suite accepted a broken binary:\n%s", output)
	}
	text := string(output)
	for _, want := range []string{"version --json", "exit=7", "broken smoke fixture stderr"} {
		if !strings.Contains(text, want) {
			t.Fatalf("broken-fixture diagnostic missing %q:\n%s", want, text)
		}
	}
}
