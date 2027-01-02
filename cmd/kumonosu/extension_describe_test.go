package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prulloac/kumonosu/engine/extensions"
)

func TestExtensionDescribeTrustGate(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, ".kumonosu", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "ran")
	binPath := filepath.Join(binDir, "kumonosu-demo")
	script := "#!/bin/sh\n" +
		"echo executed > " + marker + "\n" +
		"echo '{\"v\":\"kumonosu.extension/v1\",\"name\":\"demo\",\"display_name\":\"Demo\",\"version\":\"0.1.0\",\"env_hints\":[{\"name\":\"DEMO_KEY\",\"secret\":true}]}'\n"
	if err := os.WriteFile(binPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUMONOSU_TRUST_FILE", filepath.Join(t.TempDir(), "trust.yaml"))
	t.Setenv("PATH", t.TempDir())

	// Untrusted bundle-local binary must fail without executing --describe.
	code, stdout, _ := Invoke(t, "extensions", "describe", "demo", root, "--json")
	if code != 1 {
		t.Fatalf("untrusted exit=%d, want 1; stdout=%s", code, stdout)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("untrusted extension --describe was executed")
	}
	if !strings.Contains(stdout, "EXTENSION_UNTRUSTED") {
		t.Fatalf("expected EXTENSION_UNTRUSTED in stdout=%s", stdout)
	}

	// After trusting, describe returns the manifest and metadata.
	if _, err := extensions.TrustExtension(root, "demo"); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := Invoke(t, "extensions", "describe", "demo", root, "--json")
	if code != 0 {
		t.Fatalf("trusted exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	var env struct {
		OK     bool `json:"ok"`
		Result struct {
			Name     string              `json:"name"`
			Trusted  bool                `json:"trusted"`
			Manifest extensions.Manifest `json:"manifest"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatal(err)
	}
	if !env.OK || !env.Result.Trusted || env.Result.Manifest.DisplayName != "Demo" || len(env.Result.Manifest.EnvHints) != 1 {
		t.Fatalf("unexpected result: %+v", env)
	}
}
