package main

import (
	"fmt"
	"io"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func printVerbose(writer io.Writer, request contractv1.OperationRequest, cache bool) {
	if request.Path != "" {
		fmt.Fprintf(writer, "kumonosu: bundle: %s\n", request.Path)
	}
	for _, source := range request.Sources {
		fmt.Fprintf(writer, "kumonosu: source %s: %s\n", source.Alias, source.Path)
	}
	if storageOperation(request.Op) {
		db := request.DB
		if db == "" {
			if path, err := sqlitestore.DefaultPath(); err == nil {
				db = path
			}
		}
		if db != "" {
			fmt.Fprintf(writer, "kumonosu: db: %s\n", db)
		}
		fmt.Fprintf(writer, "kumonosu: cache: %t\n", cache)
	}
}
func storageOperation(op contractv1.OperationName) bool {
	switch op {
	case contractv1.OpParse, contractv1.OpGraph, contractv1.OpSearch, contractv1.OpList,
		contractv1.OpShow, contractv1.OpBacklinks, contractv1.OpPath, contractv1.OpAudit,
		contractv1.OpRelate, contractv1.OpExplain, contractv1.OpIngest, contractv1.OpRebuild,
		contractv1.OpSync, contractv1.OpExport, contractv1.OpStore:
		return true
	default:
		return false
	}
}
func validateStoreFlags(flags flags) error {
	allowed := map[string]bool{
		"--json": true, "--quiet": true, "--verbose": true, "--ascii": true,
		"--no-cache": true, "--config": true, "--no-config": true, "--strict-config": true,
		"--db": true, "--type": true, "--keyword": true, "--content": true,
		"--id": true, "--title": true, "--description": true, "--tag": true,
		"--status": true, "--frontmatter": true,
	}
	for name := range flags.explicit {
		if name == "--" || allowed[name] {
			continue
		}
		switch name {
		case "--workspace", "--source":
			return fmt.Errorf("%s is not supported for store", name)
		default:
			return fmt.Errorf("%s is not valid for store", name)
		}
	}
	return nil
}
func hasRoleFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--role" || strings.HasPrefix(arg, "--role=") {
			return true
		}
	}
	return false
}
