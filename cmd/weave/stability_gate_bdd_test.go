package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Behavior tests for scripts/stability-gate.sh. See docs/bdd/stability-gate.md.

func stabilityGateScript(t *testing.T) (script, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stability-gate.sh is a POSIX shell script")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	script = filepath.Join(root, "scripts", "stability-gate.sh")
	bin := t.TempDir()
	fakeGH := filepath.Join(bin, "gh")
	if err := os.WriteFile(fakeGH, []byte("#!/bin/sh\nprintf '%s\\n' \"${FAKE_OPEN_DEFECTS:-0}\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return script, bin
}

func runStabilityGate(t *testing.T, scriptPath, bin string, env []string, args ...string) (int, string, string) {
	t.Helper()
	command := exec.Command("bash", append([]string{scriptPath}, args...)...)
	command.Env = append(cleanSmokeEnv(), append([]string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}, env...)...)
	var stdout, stderr strings.Builder
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatalf("run stability gate: %v", err)
	}
	return code, stdout.String(), stderr.String()
}

func TestStabilityGateWindow(t *testing.T) {
	script, bin := stabilityGateScript(t)

	t.Run("default window starts at 2026-11-25", func(t *testing.T) {
		code, stdout, stderr := runStabilityGate(t, script, bin, []string{"STABILITY_TODAY=2026-12-24"})
		if code != 1 || !strings.Contains(stdout, "window start: 2026-11-25") ||
			!strings.Contains(stdout, "status: not eligible") || !strings.Contains(stdout, "1 day(s) remaining") {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("thirty elapsed days are eligible", func(t *testing.T) {
		code, stdout, stderr := runStabilityGate(t, script, bin, []string{"STABILITY_TODAY=2026-12-25"})
		if code != 0 || !strings.Contains(stdout, "days elapsed: 30") ||
			!strings.Contains(stdout, "status: eligible") {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("open confirmed defect blocks the window", func(t *testing.T) {
		code, stdout, stderr := runStabilityGate(t, script, bin,
			[]string{"STABILITY_TODAY=2026-12-30", "FAKE_OPEN_DEFECTS=2"})
		if code != 1 || !strings.Contains(stdout, "open confirmed defects: 2") ||
			!strings.Contains(stdout, "status: blocked") {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("explicit window start argument wins", func(t *testing.T) {
		code, stdout, stderr := runStabilityGate(t, script, bin, []string{"STABILITY_TODAY=2026-12-05"}, "2026-11-01")
		if code != 0 || !strings.Contains(stdout, "window start: 2026-11-01") ||
			!strings.Contains(stdout, "days elapsed: 34") {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})

	t.Run("invalid dates fail as usage errors", func(t *testing.T) {
		code, _, stderr := runStabilityGate(t, script, bin, []string{"STABILITY_TODAY=2026-12-05"}, "not-a-date")
		if code != 2 || !strings.Contains(stderr, "invalid date") {
			t.Fatalf("exit=%d stderr=%q", code, stderr)
		}
	})
}
