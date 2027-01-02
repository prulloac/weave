// Command smoke extension is a deterministic cross-platform smoke fixture.
package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type candidate struct {
	ID string `json:"id"`
}

type request struct {
	Candidates []candidate `json:"candidates"`
}

func main() {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	name = strings.TrimPrefix(name, "kumonosu-")
	if len(os.Args) > 1 && os.Args[1] == "--describe" {
		roles := []string{"enrichment"}
		if name == "rank" {
			roles = []string{"rerank"}
		}
		manifest := map[string]any{
			"v":            "kumonosu.extension/v1",
			"name":         name,
			"version":      "0.13.0",
			"protocols":    []string{"kumonosu.cli/v1"},
			"roles":        roles,
			"capabilities": []string{},
		}
		_ = json.NewEncoder(os.Stdout).Encode(manifest)
		return
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		os.Exit(1)
	}
	switch name {
	case "slow":
		time.Sleep(2 * time.Second)
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"v":                 "kumonosu.cli/v1",
			"inferred_keywords": []string{"slow"},
		})
	case "rank":
		var value request
		_ = json.Unmarshal(input, &value)
		ranked := make([]map[string]any, 0, len(value.Candidates))
		for index, entry := range value.Candidates {
			score := 1.0 - float64(index)*0.1
			if score < 0.1 {
				score = 0.1
			}
			ranked = append(ranked, map[string]any{"id": entry.ID, "rerank_score": score})
		}
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"v":                 "kumonosu.cli/v1",
			"ranked_candidates": ranked,
		})
	default:
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"v":                 "kumonosu.cli/v1",
			"inferred_keywords": []string{"smoke-enriched"},
			"custom_metadata":   map[string]any{"fixture": "smoke"},
		})
	}
}
