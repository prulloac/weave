package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// End-to-end MCP watch reload test against the built binary. See docs/bdd/mcp-transport.md.

func TestMCPWatchReloadE2E(t *testing.T) {
	binary := smokeBinary(t)
	root := copyStorageBundle(t, storageFixture("bundle-a"))
	db := filepath.Join(t.TempDir(), "index.db")
	if code, stdout, stderr := Invoke(t, "ingest", root, "--db", db, "--strict", "--json"); code != 0 {
		t.Fatalf("ingest exit=%d stderr=%q stdout=%s", code, stderr, stdout)
	}
	env := smokeEnvironment(t, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	command := exec.CommandContext(ctx, binary, "mcp", "--bundle", root, "--db", db, "--watch", "--stdio")
	command.Env = env
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	t.Cleanup(func() {
		_ = stdin.Close()
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = command.Process.Kill()
			<-done
		}
	})

	lines := make(chan string, 32)
	scanErr := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		scanErr <- scanner.Err()
	}()

	nextID := 1
	call := func(method string, params any) map[string]any {
		t.Helper()
		id := nextID
		nextID++
		payload, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": id, "method": method, "params": params,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintf(stdin, "%s\n", payload); err != nil {
			t.Fatalf("write MCP request: %v stderr=%s", err, stderr.String())
		}
		deadline := time.After(8 * time.Second)
		for {
			select {
			case line := <-lines:
				var response map[string]any
				if json.Unmarshal([]byte(line), &response) != nil {
					continue
				}
				if responseID, ok := response["id"].(float64); ok && int(responseID) == id {
					return response
				}
			case err := <-scanErr:
				t.Fatalf("MCP stdout closed before response %d: %v stderr=%s", id, err, stderr.String())
			case <-deadline:
				t.Fatalf("timed out waiting for MCP response %d; stderr=%s", id, stderr.String())
			}
		}
	}

	initialize := call("initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "watch-test", "version": "1"},
	})
	if initialize["result"] == nil {
		t.Fatalf("initialize failed: %+v stderr=%s", initialize, stderr.String())
	}
	if _, err := fmt.Fprintln(stdin, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); err != nil {
		t.Fatal(err)
	}
	search := func(query string) []any {
		t.Helper()
		response := call("tools/call", map[string]any{
			"name": "kumonosu_search", "arguments": map[string]any{"query": query, "mode": "keyword"},
		})
		result := response["result"].(map[string]any)
		if result["isError"] == true {
			t.Fatalf("search %q failed: %+v", query, result)
		}
		structured := result["structuredContent"].(map[string]any)
		hits, _ := structured["keyword"].([]any)
		return hits
	}
	if hits := search("alpha"); len(hits) == 0 {
		t.Fatal("initial persistent MCP search returned no hits")
	}

	updated := "---\ntype: Concept\ntitle: \"B Watched\"\nkeywords:\n  - \"watchedword\"\n---\n\n# B Watched\n\nwatched body\n"
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if hits := search("watchedword"); len(hits) > 0 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("mcp --watch did not reload edited bundle; stderr=%s", stderr.String())
}
