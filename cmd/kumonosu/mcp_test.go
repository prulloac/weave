package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParseMCPOptions(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		options, err := parseMCPOptions([]string{"--bundle", "/notes"})
		if err != nil {
			t.Fatal(err)
		}
		if options.listen != "127.0.0.1:7331" || options.topKDefault != 10 || options.stdio {
			t.Fatalf("unexpected defaults: %+v", options)
		}
	})

	t.Run("stdio", func(t *testing.T) {
		options, err := parseMCPOptions([]string{"--bundle", "/notes", "--stdio", "--token", "secret"})
		if err != nil {
			t.Fatal(err)
		}
		if !options.stdio || options.token != "secret" {
			t.Fatalf("unexpected stdio options: %+v", options)
		}
	})

	t.Run("custom listen", func(t *testing.T) {
		options, err := parseMCPOptions([]string{
			"--bundle", "/notes", "--listen", "127.0.0.1:9000", "--top-k-default", "20",
		})
		if err != nil {
			t.Fatal(err)
		}
		if options.listen != "127.0.0.1:9000" || options.topKDefault != 20 {
			t.Fatalf("unexpected listen options: %+v", options)
		}
	})

	t.Run("stdio and listen are exclusive", func(t *testing.T) {
		_, err := parseMCPOptions([]string{
			"--bundle", "/notes", "--stdio", "--listen", "127.0.0.1:9000",
		})
		if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
			t.Fatalf("expected mutual exclusion error, got %v", err)
		}
	})

	t.Run("bundle is required", func(t *testing.T) {
		_, err := parseMCPOptions([]string{"--stdio"})
		if err == nil || !strings.Contains(err.Error(), "--bundle") {
			t.Fatalf("expected bundle error, got %v", err)
		}
	})

	t.Run("non-loopback requires token", func(t *testing.T) {
		_, err := parseMCPOptions([]string{"--bundle", "/notes", "--listen", "0.0.0.0:7331"})
		if err == nil || !strings.Contains(err.Error(), "--token") {
			t.Fatalf("expected token error, got %v", err)
		}
		options, err := parseMCPOptions([]string{
			"--bundle", "/notes", "--listen", "0.0.0.0:7331", "--token", "secret",
		})
		if err != nil || options.token != "secret" {
			t.Fatalf("expected non-loopback token config, got %+v %v", options, err)
		}
	})

	t.Run("top-k range", func(t *testing.T) {
		_, err := parseMCPOptions([]string{"--bundle", "/notes", "--top-k-default", "101"})
		if err == nil || !strings.Contains(err.Error(), "top-k-default") {
			t.Fatalf("expected top-k error, got %v", err)
		}
	})

	t.Run("watch requires db", func(t *testing.T) {
		_, err := parseMCPOptions([]string{"--bundle", "/notes", "--watch"})
		if err == nil || !strings.Contains(err.Error(), "--watch requires --db") {
			t.Fatalf("expected watch error, got %v", err)
		}
		options, err := parseMCPOptions([]string{"--bundle", "/notes", "--db", "/tmp/index.db", "--watch"})
		if err != nil || !options.watch {
			t.Fatalf("expected watch config, got %+v %v", options, err)
		}
	})

	t.Run("sources are repeatable", func(t *testing.T) {
		options, err := parseMCPOptions([]string{
			"--bundle", "/notes", "--source", "work=/work/notes", "--source", "/archive/notes",
		})
		if err != nil {
			t.Fatalf("sources: %v", err)
		}
		if len(options.sources) != 2 {
			t.Fatalf("expected two sources, got %+v", options.sources)
		}
	})
}

func TestParseMCPOptionsWriteModes(t *testing.T) {
	t.Run("bundle writes enabled by default", func(t *testing.T) {
		options, err := parseMCPOptions([]string{"--bundle", "/notes", "--db", "/tmp/index.db"})
		if err != nil {
			t.Fatal(err)
		}
		if options.readOnly {
			t.Fatalf("default bundle options must not be read-only: %+v", options)
		}
	})

	t.Run("read-only opt-out", func(t *testing.T) {
		options, err := parseMCPOptions([]string{"--bundle", "/notes", "--db", "/tmp/index.db", "--read-only"})
		if err != nil {
			t.Fatal(err)
		}
		if !options.readOnly {
			t.Fatalf("expected read-only options: %+v", options)
		}
	})

	t.Run("deprecated allow-write is accepted as a no-op", func(t *testing.T) {
		options, err := parseMCPOptions([]string{"--bundle", "/notes", "--db", "/tmp/index.db", "--allow-write"})
		if err != nil {
			t.Fatal(err)
		}
		if options.readOnly {
			t.Fatalf("--allow-write must not enable read-only mode: %+v", options)
		}
		for _, args := range [][]string{
			{"--bundle", "/notes", "--allow-write"},
			{"--workspace", "/workspace", "--allow-write"},
			{"--bundle", "/notes", "--source", "other=/other", "--allow-write"},
		} {
			if _, err := parseMCPOptions(args); err != nil {
				t.Fatalf("deprecated --allow-write must not reject %v: %v", args, err)
			}
		}
	})

	t.Run("read-only wins over deprecated allow-write", func(t *testing.T) {
		options, err := parseMCPOptions([]string{
			"--bundle", "/notes", "--db", "/tmp/index.db", "--allow-write", "--read-only",
		})
		if err != nil {
			t.Fatal(err)
		}
		if !options.readOnly {
			t.Fatalf("expected read-only options: %+v", options)
		}
	})
}

func TestResolveMCPDatabasePolicy(t *testing.T) {
	defaults := defaultAppConfig()

	t.Run("bundle ignores built-in default", func(t *testing.T) {
		options := mcpCLIOptions{bundle: "/notes"}
		err := resolveMCPDatabase(&options, defaults)
		if err == nil || !strings.Contains(err.Error(), "--db") || !strings.Contains(err.Error(), "KUMONOSU_DB") {
			t.Fatalf("expected actionable bundle database error, got %v", err)
		}
		if options.db != "" {
			t.Fatalf("built-in default leaked into mcp options: %q", options.db)
		}
	})

	t.Run("bundle accepts explicit flag", func(t *testing.T) {
		options := mcpCLIOptions{bundle: "/notes", db: "/tmp/explicit.db"}
		if err := resolveMCPDatabase(&options, defaults); err != nil {
			t.Fatal(err)
		}
		if options.db != "/tmp/explicit.db" {
			t.Fatalf("db = %q", options.db)
		}
	})

	t.Run("bundle accepts configured db", func(t *testing.T) {
		options := mcpCLIOptions{bundle: "/notes"}
		cfg := defaults
		cfg.DB = "/tmp/config.db"
		cfg.Sources["db"] = "file"
		if err := resolveMCPDatabase(&options, cfg); err != nil {
			t.Fatal(err)
		}
		if options.db != "/tmp/config.db" {
			t.Fatalf("db = %q, want configured db", options.db)
		}
	})

	t.Run("bundle accepts KUMONOSU_DB fallback", func(t *testing.T) {
		options := mcpCLIOptions{bundle: "/notes"}
		cfg := defaults
		cfg.DB = "/tmp/env.db"
		cfg.Sources["db"] = "env"
		if err := resolveMCPDatabase(&options, cfg); err != nil {
			t.Fatal(err)
		}
		if options.db != "/tmp/env.db" {
			t.Fatalf("db = %q, want env db", options.db)
		}
	})

	t.Run("workspace keeps manifest index", func(t *testing.T) {
		options := mcpCLIOptions{workspace: "/workspace"}
		cfg := defaults
		cfg.DB = "/tmp/config.db"
		cfg.Sources["db"] = "file"
		if err := resolveMCPDatabase(&options, cfg); err != nil {
			t.Fatal(err)
		}
		if options.db != "" {
			t.Fatalf("workspace must keep manifest index, got %q", options.db)
		}
	})
}

func TestMCPBundleStartupRequiresDatabase(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	code, _, stderr := Invoke(t, "mcp", "--bundle", root, "--stdio")
	if code != 2 {
		t.Fatalf("mcp without database exit=%d, want 2; stderr=%q", code, stderr)
	}
	for _, want := range []string{"INVALID_REQUEST", "--db", "KUMONOSU_DB", "kumonosu ingest"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("stderr missing %q: %q", want, stderr)
		}
	}
}

func TestMCPConfiguredDBLoadsConfigAndRejectsNoDB(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	db := filepath.Join(t.TempDir(), "config.db")
	config := writeConfig(t, "db: "+db+"\n")
	// A configured db must not make startup fail on the bundle database check;
	// runMCP proceeds to serve, so exercise the resolution directly with the
	// loaded config.
	cfg, _, err := loadAppConfig(config, false, false)
	if err != nil {
		t.Fatal(err)
	}
	options, err := parseMCPOptions([]string{"--bundle", root, "--stdio"})
	if err != nil {
		t.Fatal(err)
	}
	if err := resolveMCPDatabase(&options, cfg); err != nil {
		t.Fatalf("configured db should resolve: %v", err)
	}
	if options.db != db {
		t.Fatalf("db = %q, want %q", options.db, db)
	}

	removed := writeConfig(t, "db: "+db+"\nno_db: false\n")
	code, _, stderr := Invoke(t, "mcp", "--bundle", root, "--config", removed, "--stdio")
	if code != 2 || !strings.Contains(stderr, "CONFIG_INVALID") || !strings.Contains(stderr, "no_db") {
		t.Fatalf("mcp with no_db config exit=%d stderr=%q", code, stderr)
	}
}
