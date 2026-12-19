package main

import (
	"fmt"
	"os"
	"path/filepath"

	contractv1 "github.com/prulloac/weave/contract/v1"
	"github.com/prulloac/weave/engine/okf"
	sqlitestore "github.com/prulloac/weave/storage/sqlite"
)

func configPathsResult(cfg appConfig) contractv1.ConfigPaths {
	database := cfg.DB
	if cfg.NoDB {
		database = ""
	} else if database == "" {
		if path, err := sqlitestore.DefaultPath(); err == nil {
			database = path
		}
	}
	if database != "" {
		if path, err := sqlitestore.ExpandPath(database); err == nil {
			database = path
		}
	}
	cache := cfg.CacheDir
	if cache == "" {
		cache = okf.DefaultCacheDir()
	} else if path, err := sqlitestore.ExpandPath(cache); err == nil {
		cache = path
	}
	extensions := []string{"<bundle>/.weave/bin"}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir != "" {
			extensions = append(extensions, dir)
		}
	}
	return contractv1.ConfigPaths{
		Config:     cfg.Path,
		Database:   database,
		Cache:      cache,
		Keys:       []string{"<bundle>/.weave/security.yaml", "WEAVE_KEY_*"},
		Extensions: extensions,
	}
}
func configShowResult(cfg appConfig) contractv1.ConfigShow {
	entries := make([]contractv1.ConfigEntry, 0, len(configKeys))
	for _, key := range configKeys {
		entries = append(entries, contractv1.ConfigEntry{
			Key:    key,
			Value:  configValue(cfg, key),
			Source: cfg.Sources[key],
			Origin: cfg.Origins[key],
		})
	}
	return contractv1.ConfigShow{ConfigPath: cfg.Path, Exists: cfg.Exists, Entries: entries}
}
func scanConfigArgs(args []string) (string, bool, bool, error) {
	path := ""
	noConfig := false
	strict := false
	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "--config":
			if index+1 >= len(args) {
				return "", false, false, fmt.Errorf("--config requires a value")
			}
			path = args[index+1]
			index++
		case "--no-config":
			noConfig = true
		case "--strict-config":
			strict = true
		}
	}
	if path != "" && noConfig {
		return "", false, false, fmt.Errorf("--config and --no-config are mutually exclusive")
	}
	return path, noConfig, strict, nil
}
func stripConfigArgs(args []string) []string {
	filtered := make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		switch args[index] {
		case "--config":
			index++
		case "--no-config", "--strict-config":
		default:
			filtered = append(filtered, args[index])
		}
	}
	return filtered
}
func configValue(cfg appConfig, key string) any {
	switch key {
	case "db":
		return cfg.DB
	case "no_db":
		return cfg.NoDB
	case "cache":
		return cfg.Cache
	case "cache_dir":
		return cfg.CacheDir
	case "codec":
		return cfg.Codec
	case "search_mode":
		return cfg.SearchMode
	case "top_k":
		return cfg.TopK
	case "ingest_mode":
		return cfg.IngestMode
	case "timeout":
		return cfg.Timeout.String()
	case "enricher":
		return cfg.Enricher
	case "rerank":
		return cfg.Rerank
	}
	return nil
}
