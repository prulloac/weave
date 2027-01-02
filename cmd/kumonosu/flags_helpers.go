package main

import (
	"fmt"
	"os"
	"strings"
)

const noDBRemovedMessage = "--no-db was removed; Kumonosu always uses SQLite. Run `kumonosu ingest <path> --db <file>` (or use the default database) before reading."

func hasNoDBFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--no-db" || strings.HasPrefix(arg, "--no-db=") {
			return true
		}
	}
	return false
}

func timeoutAllowed(result flags, command string) bool {
	if result.enricher != "" || result.rerank != "" || result.scorer != "" ||
		result.withEmbedder != "" || result.embedder != "" || result.tokenizer != "" ||
		result.codec != "" || extensionCheckInvocation(result.positionals) {
		return true
	}
	switch command {
	case "show", "list", "backlinks", "path", "relate", "graph", "search", "explain", "export", "sync", "audit", "codecs", "parse", "mv":
		return true
	}
	return false
}
func providerOptionMap(values []string) map[string]any {
	if len(values) == 0 {
		return nil
	}
	result := make(map[string]any, len(values))
	for _, value := range values {
		key, raw, ok := strings.Cut(value, "=")
		if !ok {
			continue
		}
		result[strings.TrimSpace(key)] = raw
	}
	return result
}
func expandFlagEquals(args []string) []string {
	expanded := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.HasPrefix(arg, "--") && strings.Contains(arg, "=") {
			parts := strings.SplitN(arg, "=", 2)
			if parts[0] != "--" && parts[1] != "" {
				expanded = append(expanded, parts[0], parts[1])
				continue
			}
		}
		expanded = append(expanded, arg)
	}
	return expanded
}
func stdinIsTerminal() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
func flagValue(args []string, index int, name string) (string, int, error) {
	if index+1 >= len(args) {
		return "", index, fmt.Errorf("%s requires a value", name)
	}
	return args[index+1], index + 1, nil
}
