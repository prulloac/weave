package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prulloac/kumonosu/engine/extensions"
)

func writeGenericProvider(t *testing.T, root string) {
	t.Helper()
	provider := `#!/bin/sh
if [ "$1" = "--describe" ]; then
  printf '%s' '{"v":"kumonosu.extension/v1","name":"git","source_providers":["git"],"document_namespaces":["_repo","_project/"],"artifact_namespaces":["_fixture/"],"relation_kinds":[{"name":"custom_edge","default":true}]}'
  exit 0
fi
if [ -n "${TEST_REQUEST:-}" ]; then
  cat > "$TEST_REQUEST"
else
  cat >/dev/null
fi
printf '{"v":"kumonosu.source/v1","type":"source_response","snapshot":{"path":"%s","source_id":"%s","revision":"rev-42","ref":"HEAD","read_only":true},"source_metadata":{"provider":"git","uri":"%s","ref":"HEAD","revision":"rev-42","host_kind":"generic"},"documents":[{"id":"_repo","type":"Repository","content_kind":"blob","title":"Generated","scope":"","consumes":["README.md"]},{"id":"_project/core","type":"Project","content_kind":"symbol","title":"Core","scope":""}],"relations":[{"from":"_repo","to":"_project/core","kind":"contains"},{"from":"_project/core","to_path":"notes.md","kind":"custom_edge"}],"artifacts":[{"path":"_fixture/hello.json","media_type":"application/json","content":{"hello":"world"}}]}' "$TEST_SNAPSHOT" "$TEST_SOURCE_ID" "$TEST_SNAPSHOT"
`
	if err := os.WriteFile(filepath.Join(root, ".kumonosu", "bin", "kumonosu-git"), []byte(provider), 0o755); err != nil {
		t.Fatal(err)
	}
	trustTestExtension(t, root, "git")
}

func TestGenericProviderDescriptors(t *testing.T) {
	root := kumonosuCodeRepo(t)
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Generated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.md"), []byte("---\ntype: Note\ntitle: Notes\nkeywords:\n  - notes\n---\n\n# Notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeGenericProvider(t, root)
	requestPath := filepath.Join(t.TempDir(), "request.json")
	t.Setenv("TEST_SNAPSHOT", root)
	t.Setenv("TEST_SOURCE_ID", extensions.SingleSourceID(root))
	t.Setenv("TEST_REQUEST", requestPath)
	t.Setenv("KUMONOSU_CACHE_DIR", root)

	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, stderr := Invoke(t, "ingest", root, "--git", "--provider-option", "custom=true", "--db", db, "--strict", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	request, err := os.ReadFile(requestPath)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Options struct {
			ProviderOptions map[string]any `json:"provider_options"`
		} `json:"options"`
	}
	if err := json.Unmarshal(request, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Options.ProviderOptions["custom"] != "true" {
		t.Fatalf("provider options = %+v", payload.Options.ProviderOptions)
	}

	code, stdout, stderr = Invoke(t, "list", root, "--type", "Repository", "--db", db, "--json")
	if code != 0 || !strings.Contains(stdout, `"_repo"`) {
		t.Fatalf("repository list exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	code, stdout, stderr = Invoke(t, "list", root, "--type", "Project", "--db", db, "--json")
	if code != 0 || !strings.Contains(stdout, `"_project/core"`) {
		t.Fatalf("project list exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	code, stdout, stderr = Invoke(t, "graph", root, "--relation", "custom_edge", "--db", db, "--json")
	if code != 0 || !strings.Contains(stdout, `"notes"`) {
		t.Fatalf("graph exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	code, stdout, stderr = Invoke(t, "relate", root, "_project/core", "--db", db, "--json")
	if code != 0 || !strings.Contains(stdout, `"notes"`) {
		t.Fatalf("default relation traversal exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	out := filepath.Join(t.TempDir(), "export")
	code, stdout, stderr = Invoke(t, "export", root, "--out", out, "--format", "raw", "--yes", "--db", db, "--json")
	if code != 0 {
		t.Fatalf("export exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	artifact, err := os.ReadFile(filepath.Join(out, "_fixture", "hello.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(artifact), `"hello":"world"`) {
		t.Fatalf("artifact = %s", artifact)
	}
}

func TestGenericProviderRejectsInvalidManifest(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".kumonosu", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	provider := `#!/bin/sh
if [ "$1" = "--describe" ]; then
  printf '%s' '{"v":"kumonosu.extension/v1","name":"git","source_providers":["git"],"document_namespaces":["repo"]}'
  exit 0
fi
cat >/dev/null
printf '%s' '{"v":"kumonosu.source/v1","type":"source_response","snapshot":{"path":"%s","source_id":"%s","revision":"rev-1"},"documents":[{"id":"_repo","type":"Repository"}]}'
`
	if err := os.WriteFile(filepath.Join(root, ".kumonosu", "bin", "kumonosu-git"), []byte(provider), 0o755); err != nil {
		t.Fatal(err)
	}
	trustTestExtension(t, root, "git")
	code, stdout, stderr := Invoke(t, "ingest", root, "--git", "--db", filepath.Join(t.TempDir(), "index.db"), "--strict", "--json")
	if code != 1 {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != "EXTENSION_PROTOCOL" {
		t.Fatalf("expected EXTENSION_PROTOCOL, got %+v", envelope.Error)
	}
}

func TestGenericProviderRejectsUndeclaredArtifactNamespace(t *testing.T) {
	root := t.TempDir()
	provider := `#!/bin/sh
if [ "$1" = "--describe" ]; then
  printf '%s' '{"v":"kumonosu.extension/v1","name":"git","source_providers":["git"],"document_namespaces":["_repo"]}'
  exit 0
fi
cat >/dev/null
printf '%s' '{"v":"kumonosu.source/v1","type":"source_response","snapshot":{"path":"%s","source_id":"%s","revision":"rev-1"},"documents":[{"id":"_repo","type":"Repository"}],"artifacts":[{"path":"_other/a.json","content":{"ok":true}}]}' "$TEST_SNAPSHOT" "$TEST_SOURCE_ID"
`
	if err := os.MkdirAll(filepath.Join(root, ".kumonosu", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".kumonosu", "bin", "kumonosu-git"), []byte(provider), 0o755); err != nil {
		t.Fatal(err)
	}
	trustTestExtension(t, root, "git")
	t.Setenv("KUMONOSU_CACHE_DIR", root)
	t.Setenv("TEST_SNAPSHOT", root)
	t.Setenv("TEST_SOURCE_ID", extensions.SingleSourceID(root))
	code, stdout, stderr := Invoke(t, "ingest", root, "--git", "--db", filepath.Join(t.TempDir(), "index.db"), "--strict", "--json")
	if code != 1 {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != "EXTENSION_PROTOCOL" {
		t.Fatalf("expected EXTENSION_PROTOCOL, got %+v", envelope.Error)
	}
}

func TestProjectAnalyzerRejectsUndeclaredRelationKind(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	provider := `#!/bin/sh
if [ "$1" = "--describe" ]; then
  printf '%s' '{"v":"kumonosu.extension/v1","name":"code","source_extensions":[".go"],"analysis_modes":["project"],"artifact_namespaces":["_code/"]}'
  exit 0
fi
cat >/dev/null
printf '%s' '{"v":"kumonosu.cli/v1","documents":[],"relations":[{"from":"a.go","to":"a.go","kind":"calls"}],"artifacts":[]}'
`
	if err := os.MkdirAll(filepath.Join(root, ".kumonosu", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".kumonosu", "bin", "kumonosu-code"), []byte(provider), 0o755); err != nil {
		t.Fatal(err)
	}
	trustTestExtension(t, root, "code")
	code, stdout, stderr := Invoke(t, "ingest", root, "--with-enricher", "code",
		"--db", filepath.Join(t.TempDir(), "index.db"), "--strict", "--json")
	if code != 1 {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	envelope := decodeEnvelope(t, stdout)
	if envelope.Error == nil || envelope.Error.Code != "EXTENSION_PROTOCOL" {
		t.Fatalf("expected EXTENSION_PROTOCOL, got %+v", envelope.Error)
	}
}

func TestProviderOptionsFromFlags(t *testing.T) {
	root := kumonosuCodeRepo(t)
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Generated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.md"), []byte("---\ntype: Note\ntitle: Notes\nkeywords:\n  - notes\n---\n\n# Notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeGenericProvider(t, root)
	requestPath := filepath.Join(t.TempDir(), "request.json")
	t.Setenv("TEST_SNAPSHOT", root)
	t.Setenv("TEST_SOURCE_ID", extensions.SingleSourceID(root))
	t.Setenv("TEST_REQUEST", requestPath)
	t.Setenv("KUMONOSU_CACHE_DIR", root)
	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, stderr := Invoke(t, "ingest", root, "--git", "--worktree",
		"--provider-option", "custom=true", "--db", db, "--strict", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	request, err := os.ReadFile(requestPath)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Options map[string]any `json:"options"`
	}
	if err := json.Unmarshal(request, &payload); err != nil {
		t.Fatal(err)
	}
	if _, exists := payload.Options["worktree"]; exists {
		t.Fatalf("typed worktree option leaked onto wire: %+v", payload.Options)
	}
	providerOptions, _ := payload.Options["provider_options"].(map[string]any)
	if providerOptions["worktree"] != true || providerOptions["custom"] != "true" {
		t.Fatalf("provider_options = %+v", providerOptions)
	}
}

func TestProjectAnalyzerArtifact(t *testing.T) {
	root := kumonosuCodeRepo(t)
	provider := `#!/bin/sh
if [ "$1" = "--describe" ]; then
  printf '%s' '{"v":"kumonosu.extension/v1","name":"code","source_extensions":[".go"],"analysis_modes":["project"],"artifact_namespaces":["_code/"]}'
  exit 0
fi
cat >/dev/null
printf '%s' '{"v":"kumonosu.cli/v1","type":"project_analysis_response","documents":[],"artifacts":[{"path":"_code/symbols.json","media_type":"application/json","content":{"v":"custom-project-artifact"}}]}'
`
	if err := os.WriteFile(filepath.Join(root, ".kumonosu", "bin", "kumonosu-code"), []byte(provider), 0o755); err != nil {
		t.Fatal(err)
	}
	trustTestExtension(t, root, "code")
	db := filepath.Join(t.TempDir(), "index.db")
	code, stdout, stderr := Invoke(t, "ingest", root, "--with-enricher", "code", "--db", db, "--strict", "--json")
	if code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	out := filepath.Join(t.TempDir(), "export")
	code, stdout, stderr = Invoke(t, "export", root, "--out", out, "--format", "raw", "--yes", "--db", db, "--json")
	if code != 0 {
		t.Fatalf("export exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	artifact, err := os.ReadFile(filepath.Join(out, "_code", "symbols.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(artifact), "custom-project-artifact") {
		t.Fatalf("artifact = %s", artifact)
	}
}

func TestGenericSourceMetadata(t *testing.T) {
	sourceRoot := kumonosuCodeRepo(t)
	if err := os.WriteFile(filepath.Join(sourceRoot, "README.md"), []byte("# Generated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeGenericProvider(t, sourceRoot)
	workspaceDir := t.TempDir()
	manifest := "version: 1\nsources:\n  core:\n    git: " + sourceRoot + "\n    provider_options:\n      custom: true\n"
	if err := os.WriteFile(filepath.Join(workspaceDir, "kumonosu.workspace.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUMONOSU_CACHE_DIR", sourceRoot)
	t.Setenv("TEST_SNAPSHOT", sourceRoot)
	t.Setenv("TEST_SOURCE_ID", extensions.WorkspaceSourceID(workspaceDir, "core", sourceRoot))

	if code, _, stderr := Invoke(t, "ingest", "--workspace", workspaceDir, "--json"); code != 0 {
		t.Fatalf("workspace ingest exit=%d stderr=%q", code, stderr)
	}
	code, stdout, stderr := Invoke(t, "source", "list", "--workspace", workspaceDir, "--json")
	if code != 0 {
		t.Fatalf("source list exit=%d stderr=%q", code, stderr)
	}
	for _, want := range []string{`"provider":"git"`, `"commit":"rev-42"`, `"host_kind":"generic"`, `"revision":"rev-42"`} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("source list missing %s: %s", want, stdout)
		}
	}
}
