package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/extensions"
	"github.com/prulloac/kumonosu/engine/operations"
)

type extensionDescribeResult struct {
	Name     string              `json:"name"`
	Source   string              `json:"source"`
	Path     string              `json:"path"`
	Trusted  bool                `json:"trusted"`
	Manifest extensions.Manifest `json:"manifest"`
}

func runExtensionDescribe(args []string, stdout, stderr io.Writer) int {
	flags, err := parseFlags(args)
	if err != nil {
		return usageError(stdout, stderr, contains(args, "--json"), err.Error())
	}
	if flags.help || len(flags.positionals) == 0 {
		printExtensionDescribeHelp(stdout)
		return 0
	}
	if len(flags.positionals) < 2 || len(flags.positionals) > 3 {
		return usageError(stdout, stderr, flags.json, "usage: kumonosu extensions describe <name> [<path>] [--timeout 5s] [--json]")
	}
	name := flags.positionals[1]
	root := ""
	if len(flags.positionals) == 3 {
		root = flags.positionals[2]
	}
	timeout := extensions.DefaultTimeout
	if flags.timeoutSet {
		timeout = flags.timeout
	}

	extension, err := extensions.Resolve(root, name)
	if err != nil {
		code := contractv1.ErrInternal
		if errors.Is(err, extensions.ErrNotFound) {
			code = contractv1.ErrExtensionMissing
		}
		return writeDescribeError(stdout, stderr, flags.json, code, err.Error())
	}
	// Trust-before-describe (ADR 0015 / ADR 0026): never execute --describe on an untrusted
	// bundle-local executable.
	if err := extensions.CheckTrusted(root, extension); err != nil {
		return writeDescribeError(stdout, stderr, flags.json, contractv1.ErrExtensionUntrusted, err.Error())
	}
	manifest, err := extensions.DescribeWithTimeout(context.Background(), extension, timeout)
	if err != nil {
		return writeDescribeError(stdout, stderr, flags.json, contractv1.ErrExtensionProto, err.Error())
	}

	result := extensionDescribeResult{
		Name:     extension.Name,
		Source:   extension.Source,
		Path:     extension.Path,
		Trusted:  true,
		Manifest: manifest,
	}
	if flags.json {
		_ = writeJSON(stdout, successEnvelope(result))
		return 0
	}
	printExtensionDescribe(stdout, result)
	return 0
}

func writeDescribeError(stdout, stderr io.Writer, jsonMode bool, code contractv1.ErrorCode, message string) int {
	if jsonMode {
		_ = writeJSON(stdout, contractv1.FailureEnvelope{
			Contract: operations.ContractVersion,
			CLI:      operations.CLIVersion,
			OK:       false,
			Error:    contractv1.OperationError{Code: code, Message: message},
		})
	}
	printOperationError(stderr, code, message)
	if code == contractv1.ErrExtensionMissing {
		return 2
	}
	return 1
}

func printExtensionDescribe(writer io.Writer, result extensionDescribeResult) {
	fmt.Fprintf(writer, "name: %s\nsource: %s\npath: %s\ntrusted: %t\n", result.Name, result.Source, result.Path, result.Trusted)
	if result.Manifest.DisplayName != "" {
		fmt.Fprintf(writer, "display_name: %s\n", result.Manifest.DisplayName)
	}
	if result.Manifest.Description != "" {
		fmt.Fprintf(writer, "description: %s\n", result.Manifest.Description)
	}
	if result.Manifest.Version != "" {
		fmt.Fprintf(writer, "version: %s\n", result.Manifest.Version)
	}
	if len(result.Manifest.Protocols) > 0 {
		fmt.Fprintf(writer, "protocols: %s\n", strings.Join(result.Manifest.Protocols, ", "))
	}
	if len(result.Manifest.Capabilities) > 0 {
		fmt.Fprintf(writer, "capabilities: %s\n", strings.Join(result.Manifest.Capabilities, ", "))
	}
}

func printExtensionDescribeHelp(writer io.Writer) {
	fmt.Fprintln(writer, `kumonosu extensions describe — inspect a trusted extension manifest

Usage:
  kumonosu extensions describe <name> [<path>] [--timeout 5s] [--json]`)
}
