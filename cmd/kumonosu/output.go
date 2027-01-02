package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/audit"
	"github.com/prulloac/kumonosu/engine/operations"
)

func usageError(stdout io.Writer, stderr io.Writer, jsonMode bool, message string) int {
	if jsonMode {
		envelope := contractv1.FailureEnvelope{
			Contract: operations.ContractVersion,
			CLI:      operations.CLIVersion,
			OK:       false,
			Error: contractv1.OperationError{
				Code:    contractv1.ErrInvalidRequest,
				Message: message,
			},
		}
		_ = writeJSON(stdout, envelope)
	}
	printOperationError(stderr, contractv1.ErrInvalidRequest, message)
	return 2
}

func writerIsTerminal(writer io.Writer) bool {
	file, ok := writer.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func progressOperation(op contractv1.OperationName) bool {
	switch op {
	case contractv1.OpIngest, contractv1.OpRebuild, contractv1.OpSync, contractv1.OpExport:
		return true
	default:
		return false
	}
}

func startProgress(writer io.Writer, op contractv1.OperationName, enabled bool) func() {
	return startProgressEvery(writer, op, enabled, 500*time.Millisecond)
}

func startProgressEvery(writer io.Writer, op contractv1.OperationName, enabled bool, interval time.Duration) func() {
	if !enabled || !progressOperation(op) {
		return func() {}
	}
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	started := time.Now()
	go func() {
		defer close(finished)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				fmt.Fprintf(writer, "\rkumonosu: %s %s", op, time.Since(started).Round(100*time.Millisecond))
			}
		}
	}()
	return func() {
		close(done)
		<-finished
		fmt.Fprintf(writer, "\r%-56s\r", "")
	}
}

func successEnvelope(result any) contractv1.SuccessEnvelope {
	return contractv1.SuccessEnvelope{
		Contract: operations.ContractVersion,
		CLI:      operations.CLIVersion,
		OK:       true,
		Result:   result,
	}
}

func writeJSON(writer io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(writer, "%s\n", data)
	return err
}

type commandPolicy struct {
	successExit func(any) int
	empty       func(any) bool
}

var commandPolicies = map[contractv1.OperationName]commandPolicy{
	contractv1.OpAudit:   {successExit: auditSuccessExit},
	contractv1.OpIngest:  {successExit: ingestSuccessExit},
	contractv1.OpRebuild: {successExit: ingestSuccessExit},
	contractv1.OpSync:    {successExit: syncSuccessExit},
	contractv1.OpSearch:  {empty: searchEmpty},
}

func successExitCode(op contractv1.OperationName, result any) int {
	if policy, ok := commandPolicies[op]; ok && policy.successExit != nil {
		return policy.successExit(result)
	}
	return 0
}

func isEmptyResult(op contractv1.OperationName, result any) bool {
	if policy, ok := commandPolicies[op]; ok && policy.empty != nil {
		return policy.empty(result)
	}
	return false
}

func auditSuccessExit(result any) int {
	report, ok := result.(contractv1.AuditReport)
	if ok && audit.Failed(report) {
		return 1
	}
	return 0
}

func ingestSuccessExit(result any) int {
	report, ok := result.(contractv1.IngestReport)
	if ok && report.Errors > 0 {
		return 1
	}
	return 0
}

func syncSuccessExit(result any) int {
	report, ok := result.(contractv1.SyncReport)
	if ok && report.Errors > 0 {
		return 1
	}
	return 0
}

func searchEmpty(result any) bool {
	response, ok := result.(contractv1.SearchResponse)
	if !ok {
		return false
	}
	if response.Mode == contractv1.SearchBM25 {
		return len(response.Lexical) == 0
	}
	if response.Mode == contractv1.SearchSemantic {
		return len(response.Semantic) == 0
	}
	switch response.Mode {
	case contractv1.SearchKeyword:
		return len(response.Keyword) == 0
	case contractv1.SearchFuzzy:
		return len(response.Fuzzy) == 0
	default:
		return len(response.Hybrid) == 0
	}
}

func printHuman(stdout io.Writer, stderr io.Writer, op contractv1.OperationName, result any, ascii bool, short bool) int {
	switch op {
	case contractv1.OpContract:
		info := result.(contractv1.ContractInfo)
		fmt.Fprintf(stdout, "contract: %s\ncli: %s\nbinary: %s\n", info.Contract, info.CLI, info.BinaryVersion)
		fmt.Fprintln(stdout, "operations:")
		for _, operation := range info.Operations {
			fmt.Fprintf(stdout, "  %s (%s)\n", operation.Op, operation.Result)
		}
		return 0
	case contractv1.OpVersion:
		info := result.(contractv1.VersionInfo)
		fmt.Fprintf(stdout, "kumonosu %s (contract 1)\n", info.BinaryVersion)
		fmt.Fprintln(stdout, "local-first: no telemetry, no network by default")
		return 0
	case contractv1.OpExtensions:
		list := result.(contractv1.ExtensionList)
		if len(list.Extensions) == 0 {
			fmt.Fprintln(stderr, "kumonosu: no extensions found")
			fmt.Fprintln(stderr, "hint: install kumonosu-<name> in .kumonosu/bin or PATH")
			if len(list.SearchPaths) > 0 {
				fmt.Fprintf(stderr, "searched: %s\n", strings.Join(list.SearchPaths, ", "))
			}
			return 0
		}
		if short {
			for _, extension := range list.Extensions {
				fmt.Fprintln(stdout, extension.Name)
			}
			return 0
		}
		for _, extension := range list.Extensions {
			fmt.Fprintf(stdout, "%-24s %-8s %s\n", extension.Name, extension.Source, extension.Path)
		}
		if len(list.SearchPaths) > 0 {
			fmt.Fprintf(stdout, "searched: %s\n", strings.Join(list.SearchPaths, ", "))
		}
		return 0
	case contractv1.OpExport:
		report := result.(contractv1.ExportReport)
		if report.DryRun {
			fmt.Fprintln(stdout, "dry run: no files written")
		}
		fmt.Fprintf(stdout, "exported %d documents to %s (%s)\n", report.Documents, report.Out, report.Format)
		fmt.Fprintf(stdout, "encrypted=%d tokenized=%d hashed=%d\n", report.Encrypted, report.Tokenized, report.Hashed)
		return 0
	case contractv1.OpParse:
		switch value := result.(type) {
		case *contractv1.Bundle:
			version := "unknown"
			if value.OkfVersion != nil {
				version = string(*value.OkfVersion)
			}
			fmt.Fprintf(stdout, "%d concepts, okf_version %s, valid=%t\n", len(value.Concepts), version, value.Validation.Valid)
		case contractv1.SourceBundles:
			for _, source := range value.Sources {
				fmt.Fprintf(stdout, "%s: %d concepts, valid=%t\n", source.Source, len(source.Bundle.Concepts), source.Bundle.Validation.Valid)
			}
		}
		return 0
	case contractv1.OpGraph:
		switch value := result.(type) {
		case contractv1.Graph:
			fmt.Fprintf(stdout, "%d nodes, %d edges\n", len(value.Nodes), len(value.Edges))
		case contractv1.SourceGraphs:
			for _, source := range value.Sources {
				fmt.Fprintf(stdout, "%s: %d nodes, %d edges\n", source.Source, len(source.Graph.Nodes), len(source.Graph.Edges))
			}
		}
		return 0
	case contractv1.OpSearch:
		response := result.(contractv1.SearchResponse)
		if response.Mode == contractv1.SearchBM25 {
			if len(response.Lexical) == 0 {
				fmt.Fprintln(stderr, "kumonosu: no matches")
				return 1
			}
			for _, item := range response.Lexical {
				fmt.Fprintf(stdout, "%s %s [%s]\n", strconv.FormatFloat(item.Score, 'f', -1, 64), item.Title, item.Path)
			}
			return 0
		}
		if response.Mode == contractv1.SearchSemantic {
			if len(response.Semantic) == 0 {
				fmt.Fprintln(stderr, "kumonosu: no matches")
				return 1
			}
			for _, item := range response.Semantic {
				fmt.Fprintf(stdout, "%s %s [%s]\n", strconv.FormatFloat(item.SemanticScore, 'f', -1, 64), item.Title, item.Path)
			}
			return 0
		}
		switch response.Mode {
		case contractv1.SearchKeyword:
			if len(response.Keyword) == 0 {
				fmt.Fprintln(stderr, "kumonosu: no matches")
				return 1
			}
			for _, item := range response.Keyword {
				fmt.Fprintf(stdout, "%s %s [%s]\n", strconv.FormatFloat(item.Score, 'f', -1, 64), item.Title, strings.Join(item.MatchedKeywords, ", "))
			}
		case contractv1.SearchFuzzy:
			if len(response.Fuzzy) == 0 {
				fmt.Fprintln(stderr, "kumonosu: no matches")
				return 1
			}
			for _, item := range response.Fuzzy {
				fmt.Fprintf(stdout, "%s %s [%s]\n", strconv.FormatFloat(item.Score, 'f', -1, 64), item.Title, fieldsText(item.MatchedFields))
			}
		default:
			if len(response.Hybrid) == 0 {
				fmt.Fprintln(stderr, "kumonosu: no matches")
				return 1
			}
			for _, item := range response.Hybrid {
				fmt.Fprintf(stdout, "%s %s [%s]\n", strconv.FormatFloat(item.TotalScore, 'f', -1, 64), item.Title, item.Path)
			}
		}
		return 0
	case contractv1.OpList:
		results := result.([]contractv1.ListResult)
		if len(results) == 0 {
			fmt.Fprintln(stderr, "kumonosu: no concepts match the given filters")
			fmt.Fprintln(stderr, "hint: adjust --type/--tag/--status, or run `kumonosu ingest <path>` to index a new bundle")
			return 0
		}
		for _, item := range results {
			if item.Source != "" {
				fmt.Fprintf(stdout, "%s: %s [%s]\n", item.Source, item.Title, item.Path)
				continue
			}
			fmt.Fprintf(stdout, "%s [%s]\n", item.Title, item.Path)
		}
		return 0
	case contractv1.OpShow:
		show := result.(*contractv1.ShowResult)
		fmt.Fprintf(stdout, "# %s\nType: %s\n", titleOrID(show.Title, show.ID), show.Type)
		if show.Source != "" {
			fmt.Fprintf(stdout, "Source: %s\n", show.Source)
		}
		if show.Status != nil {
			fmt.Fprintf(stdout, "Status: %s\n", *show.Status)
		}
		if len(show.Tags) > 0 {
			fmt.Fprintf(stdout, "Tags: %s\n", strings.Join(show.Tags, ", "))
		}
		if show.Description != nil {
			fmt.Fprintf(stdout, "Description: %s\n", *show.Description)
		}
		fmt.Fprintf(stdout, "Backlinks: %d\nLinks:\n", len(show.Backlinks))
		if len(show.Links) == 0 {
			fmt.Fprintln(stdout, "- none")
		} else {
			for _, link := range show.Links {
				fmt.Fprintf(stdout, "- %s -> %s\n", link.Raw, link.Target)
			}
		}
		if len(show.ExtensionData) > 0 {
			fmt.Fprintln(stdout, "Extension data:")
			for _, item := range show.ExtensionData {
				fmt.Fprintf(stdout, "- %s %s (%d bytes)\n", item.Extension, item.Key, item.Size)
			}
		}
		fmt.Fprintf(stdout, "\n%s", show.Body)
		return 0
	case contractv1.OpBacklinks:
		backlinks := result.(*contractv1.BacklinksResult)
		if len(backlinks.Backlinks) == 0 {
			fmt.Fprintf(stdout, "kumonosu: no backlinks for %s\n", backlinks.ID)
			return 0
		}
		for _, entry := range backlinks.Backlinks {
			fmt.Fprintf(stdout, "- %s: %s\n", entry.From, entry.Title)
		}
		return 0
	case contractv1.OpPath:
		route := result.(*contractv1.PathResult)
		fmt.Fprintln(stdout, strings.Join(route.Path, " "+arrow(ascii)+" "))
		return 0
	case contractv1.OpAudit:
		report := result.(contractv1.AuditReport)
		printAuditHuman(stdout, report, ascii)
		if audit.Failed(report) {
			return 1
		}
		return 0
	case contractv1.OpRelate:
		printRelateHuman(stdout, result.(contractv1.RelateResult), ascii)
		return 0
	case contractv1.OpExplain:
		printExplainHuman(stdout, result.(contractv1.ExplainResult), ascii)
		return 0
	case contractv1.OpIngest, contractv1.OpRebuild:
		report := result.(contractv1.IngestReport)
		if report.DryRun {
			fmt.Fprintln(stdout, "dry run: no changes written")
		}
		fmt.Fprintf(stdout, "%s: %d documents, %d edges (%s)\n",
			report.Bundle, report.Documents, report.Edges, report.Mode)
		fmt.Fprintf(stdout, "db: %s\n", report.DB)
		return 0
	case contractv1.OpSync:
		report := result.(contractv1.SyncReport)
		if report.DryRun {
			fmt.Fprintln(stdout, "dry run: no changes written")
		}
		fmt.Fprintf(stdout, "%s: %d documents (%d added, %d updated, %d removed, %d skipped)\n",
			report.Bundle, report.Documents, report.Added, report.Updated, report.Removed, report.Skipped)
		fmt.Fprintf(stdout, "db: %s (%s)\n", report.DB, report.Mode)
		return 0
	case contractv1.OpStore:
		stored := result.(contractv1.StoreResult)
		state := "updated"
		if stored.Created {
			state = "created"
		}
		fmt.Fprintf(stdout, "stored %s (%s)\n", stored.ID, state)
		return 0
	case contractv1.OpMv:
		moved := result.(contractv1.MoveResult)
		if moved.DryRun {
			fmt.Fprintln(stdout, "dry run: no changes written")
		}
		fmt.Fprintf(stdout, "%s %s %s\n", moved.From, arrow(ascii), moved.To)
		for _, rewrite := range moved.Rewritten {
			fmt.Fprintf(stdout, "%s: %d references\n", rewrite.Path, rewrite.References)
		}
		return 0
	default:
		fmt.Fprintln(stderr, "kumonosu: unsupported operation")
		return 1
	}
}
