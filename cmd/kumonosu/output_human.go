package main

import (
	"fmt"
	"io"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/audit"
)

func printExplainHuman(stdout io.Writer, result contractv1.ExplainResult, ascii bool) {
	fmt.Fprintf(stdout, "query: %s\n", result.Query)
	fmt.Fprintf(stdout, "mode: %s (top %d)\n", result.Mode, result.TopK)
	fmt.Fprintf(stdout, "result: %s  rank %d\n", result.ID, result.Rank)

	fmt.Fprintf(stdout, "\nkeyword  %.3f\n", result.Keyword.Score)
	for _, token := range result.Keyword.Tokens {
		switch token.Match {
		case contractv1.ExplainMatchExact, contractv1.ExplainMatchPrefix:
			fmt.Fprintf(stdout, "  %s  %s  %.3f  %s keyword %q\n",
				token.QueryToken, token.Match, token.Score, arrow(ascii), token.MatchedKeyword)
		default:
			fmt.Fprintf(stdout, "  %s  none  -  (no keyword match)\n", token.QueryToken)
		}
	}

	fmt.Fprintf(stdout, "\nfuzzy    %.3f\n", result.Fuzzy.Score)
	for _, field := range result.Fuzzy.Fields {
		fmt.Fprintf(stdout, "  %-12s %.3f  weight %.2f  contribution %.3f\n",
			field.Field, field.Score, field.Weight, field.Contribution)
	}
	if len(result.Fuzzy.Tokens) > 0 {
		fmt.Fprintln(stdout, "  token matches")
		for _, token := range result.Fuzzy.Tokens {
			fmt.Fprintf(stdout, "    %s %s %s  %s  %.2f\n",
				token.QueryToken, arrow(ascii), token.MatchedToken, token.Field, token.Similarity)
		}
	}

	if result.Lexical != nil {
		fmt.Fprintf(stdout, "\nlexical  raw %.3f  normalized %.3f\n",
			result.Lexical.RawScore, result.Lexical.Score)
		for _, field := range result.Lexical.MatchedFields {
			fmt.Fprintf(stdout, "  %s  matched\n", field)
		}
		for _, token := range result.Lexical.Tokens {
			fmt.Fprintf(stdout, "  %s  contribution %.3f\n", token.QueryToken, token.Contribution)
		}
	}

	fmt.Fprintf(stdout, "\nhybrid   %.3f\n", result.Hybrid.Total)
	if result.Hybrid.LexicalWeight > 0 {
		fmt.Fprintf(stdout, "  %.2f * %.3f (lexical) + %.2f * %.3f (fuzzy)\n",
			result.Hybrid.LexicalWeight, lexicalScore(result),
			result.Hybrid.FuzzyWeight, result.Fuzzy.Score)
	} else {
		fmt.Fprintf(stdout, "  %.2f * %.3f + %.2f * %.3f\n",
			result.Hybrid.KeywordWeight, result.Keyword.Score,
			result.Hybrid.FuzzyWeight, result.Fuzzy.Score)
	}
}
func lexicalScore(result contractv1.ExplainResult) float64 {
	if result.Lexical == nil {
		return 0
	}
	return result.Lexical.Score
}
func printRelateHuman(stdout io.Writer, result contractv1.RelateResult, ascii bool) {
	hopWord := "hops"
	if result.Depth == 1 {
		hopWord = "hop"
	}
	fmt.Fprintf(stdout, "%s  (%d %s, %s)\n", result.Root, result.Depth, hopWord, result.Direction)
	if len(result.Edges) == 0 {
		return
	}

	if result.Depth <= 1 {
		printRelateDepthOne(stdout, result, ascii)
		return
	}
	for hop := 1; hop <= result.Depth; hop++ {
		printed := false
		for _, edge := range result.Edges {
			if edge.Depth != hop {
				continue
			}
			if !printed {
				fmt.Fprintf(stdout, "hop %d\n", hop)
				printed = true
			}
			fmt.Fprintf(stdout, "  %s %s %s (%s)\n", edge.From, arrow(ascii), edge.To, edge.Source)
		}
	}
}
func printRelateDepthOne(stdout io.Writer, result contractv1.RelateResult, ascii bool) {
	outbound := make([]contractv1.RelateEdge, 0)
	inbound := make([]contractv1.RelateEdge, 0)
	for _, edge := range result.Edges {
		switch {
		case edge.From == result.Root:
			outbound = append(outbound, edge)
		case edge.To == result.Root:
			inbound = append(inbound, edge)
		}
	}

	if len(outbound) > 0 {
		fmt.Fprintln(stdout, "  outbound")
		for _, edge := range outbound {
			fmt.Fprintf(stdout, "    %s %s %s\n", edge.Source, arrow(ascii), edge.To)
		}
	}
	if len(inbound) > 0 {
		fmt.Fprintln(stdout, "  inbound")
		for _, edge := range inbound {
			fmt.Fprintf(stdout, "    %s\n", edge.From)
		}
	}
}
func printAuditHuman(stdout io.Writer, report contractv1.AuditReport, ascii bool) {
	fmt.Fprintf(stdout, "kumonosu audit: %s\n", report.Path)
	fmt.Fprintf(stdout, "  %d concepts %s %d edges %s %d orphans\n",
		report.Summary.Concepts, separator(ascii), report.Summary.Edges, separator(ascii), report.Summary.Orphans)
	fmt.Fprintf(stdout, "  %d missing keywords %s %d broken links\n",
		report.Summary.MissingKeywords, separator(ascii), report.Summary.BrokenLinks)

	errors, warnings, _ := countSeverities(report.Findings)
	printAuditSection(stdout, "errors", contractv1.AuditSeverityError, report.Findings)
	printAuditSection(stdout, "warnings", contractv1.AuditSeverityWarning, report.Findings)
	printAuditSection(stdout, "info", contractv1.AuditSeverityInfo, report.Findings)

	if audit.Failed(report) {
		fmt.Fprintf(stdout, "\naudit: failed (%d errors, %d warnings)\n", errors, warnings)
		return
	}
	fmt.Fprintln(stdout, "\naudit: ok")
}
func printAuditSection(
	stdout io.Writer,
	title string,
	severity contractv1.AuditSeverity,
	findings []contractv1.AuditFinding,
) {
	printedHeader := false
	for _, finding := range findings {
		if finding.Severity != severity {
			continue
		}
		if !printedHeader {
			fmt.Fprintf(stdout, "\n%s\n", title)
			printedHeader = true
		}
		key := finding.Concept
		if key == "" {
			key = finding.Source
		}
		if key == "" {
			key = "-"
		}
		detail := finding.Target
		if detail == "" {
			detail = finding.Message
		}
		fmt.Fprintf(stdout, "  %s  %s  %s\n", key, finding.Code, detail)
	}
}
func countSeverities(findings []contractv1.AuditFinding) (int, int, int) {
	errors, warnings, infos := 0, 0, 0
	for _, finding := range findings {
		switch finding.Severity {
		case contractv1.AuditSeverityError:
			errors++
		case contractv1.AuditSeverityWarning:
			warnings++
		case contractv1.AuditSeverityInfo:
			infos++
		}
	}
	return errors, warnings, infos
}
func fieldsText(fields []contractv1.SearchField) string {
	values := make([]string, len(fields))
	for index, field := range fields {
		values[index] = string(field)
	}
	return strings.Join(values, ", ")
}
func titleOrID(title *string, id string) string {
	if title == nil {
		return id
	}
	return *title
}
func arrow(ascii bool) string {
	if ascii {
		return "->"
	}
	return "→"
}
func separator(ascii bool) string {
	if ascii {
		return "|"
	}
	return "·"
}
