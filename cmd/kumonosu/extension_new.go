package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	extensionipc "github.com/prulloac/kumonosu/contract/v1/golden/extension-ipc"
	"github.com/prulloac/kumonosu/engine/extensions"
)

type scaffoldRoleSpec struct {
	role     string
	protocol string
	version  string
	request  string
	response string
}

var scaffoldRoleSpecs = map[string]scaffoldRoleSpec{
	"enrichment": {role: "enrichment", protocol: "kumonosu.cli/v1", version: "0.1.0", request: "enrichment-request.json", response: "enrichment-response.json"},
	"project":    {role: "project", protocol: "kumonosu.cli/v1", version: "0.11.0", request: "project-analysis-request.json", response: "project-analysis-response.json"},
	"source":     {role: "source", protocol: "kumonosu.source/v1", version: "0.11.0", request: "source-request.json", response: "source-response.json"},
	"rerank":     {role: "rerank", protocol: "kumonosu.cli/v1", version: "0.1.0", request: "rerank-request.json", response: "rerank-response.json"},
	"scorer":     {role: "scorer", protocol: "kumonosu.cli/v1", version: "0.1.0", request: "scorer-request.json", response: "scorer-response.json"},
	"embedder":   {role: "embedder", protocol: "kumonosu.cli/v1", version: "0.1.0", request: "embedding-request.json", response: "embedding-response.json"},
	"tokenizer":  {role: "tokenizer", protocol: "kumonosu.cli/v1", version: "0.1.0", request: "tokenizer-request.json", response: "tokenizer-response.json"},
}

var scaffoldRoleNames = []string{"enrichment", "project", "source", "rerank", "scorer", "embedder", "tokenizer"}

type scaffoldFile struct {
	rel  string
	data []byte
	mode os.FileMode
}

type extensionNewResult struct {
	Name      string   `json:"name"`
	Role      string   `json:"role"`
	Directory string   `json:"directory"`
	Files     []string `json:"files"`
}

type scaffoldManifest struct {
	V         string   `json:"v"`
	Name      string   `json:"name"`
	Version   string   `json:"version"`
	Protocols []string `json:"protocols"`
	Roles     []string `json:"roles"`
}

type scaffoldError struct {
	code    contractv1.ErrorCode
	message string
}

func (e *scaffoldError) Error() string { return e.message }

type scaffoldFS struct {
	lstat     func(string) (os.FileInfo, error)
	stat      func(string) (os.FileInfo, error)
	mkdir     func(string, os.FileMode) error
	chmod     func(string, os.FileMode) error
	writeFile func(string, []byte, os.FileMode) error
	removeAll func(string) error
}

var defaultScaffoldFS = scaffoldFS{
	lstat: os.Lstat,
	stat:  os.Stat,
	mkdir: os.Mkdir,
	chmod: os.Chmod,
	writeFile: func(target string, data []byte, mode os.FileMode) error {
		file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		if _, err := file.Write(data); err != nil {
			_ = file.Close()
			return err
		}
		return file.Close()
	},
	removeAll: os.RemoveAll,
}

func runExtensionNew(args []string, stdout, stderr io.Writer) int {
	flags, err := parseFlags(args)
	if err != nil {
		return usageError(stdout, stderr, contains(args, "--json"), err.Error())
	}
	if flags.help {
		printExtensionNewHelp(stdout)
		return 0
	}
	if flags.short {
		return usageError(stdout, stderr, flags.json, "--short is only valid for extensions list")
	}
	if flags.force {
		return usageError(stdout, stderr, flags.json, "--force is not valid for extensions new; overwrite is always refused")
	}
	if len(flags.positionals) != 2 {
		return usageError(stdout, stderr, flags.json, "usage: kumonosu extensions new --role <role> <name> [--out <dir>] [--json]")
	}
	role := flags.role
	if role == "" {
		return usageError(stdout, stderr, flags.json, "--role is required; choose "+strings.Join(scaffoldRoleNames, ", "))
	}
	spec, ok := scaffoldRoleSpecs[role]
	if !ok {
		return usageError(stdout, stderr, flags.json, fmt.Sprintf("unknown extension role %q; choose %s", role, strings.Join(scaffoldRoleNames, ", ")))
	}
	name := flags.positionals[1]
	if !extensions.ValidName(name) {
		return usageError(stdout, stderr, flags.json, fmt.Sprintf("invalid extension name %q: must match [a-z0-9][a-z0-9-]*", name))
	}
	if flags.explicit["--out"] && strings.TrimSpace(flags.out) == "" {
		return usageError(stdout, stderr, flags.json, "--out requires a directory")
	}
	target := flags.out
	if target == "" {
		target = name
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return extensionNewFailure(stdout, stderr, flags.json, contractv1.ErrPermissionDenied, err.Error())
	}
	targetAbs = filepath.Clean(targetAbs)

	files, err := scaffoldFiles(name, spec)
	if err != nil {
		return extensionNewFailure(stdout, stderr, flags.json, contractv1.ErrInternal, err.Error())
	}
	if err := createScaffold(defaultScaffoldFS, targetAbs, files); err != nil {
		code := contractv1.ErrPermissionDenied
		var failure *scaffoldError
		if errors.As(err, &failure) {
			code = failure.code
		}
		return extensionNewFailure(stdout, stderr, flags.json, code, err.Error())
	}

	relative := make([]string, 0, len(files))
	for _, file := range files {
		relative = append(relative, file.rel)
	}
	result := extensionNewResult{
		Name:      name,
		Role:      role,
		Directory: targetAbs,
		Files:     relative,
	}
	if flags.json {
		if err := writeJSON(stdout, successEnvelope(result)); err != nil {
			fmt.Fprintf(stderr, "kumonosu: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "scaffolded %s (%s) in %s\n", name, role, filepath.Clean(target))
	for _, file := range files {
		fmt.Fprintf(stdout, "created %s\n", file.rel)
	}
	fmt.Fprintf(stdout, "next: kumonosu extensions check %s <path>\n", name)
	return 0
}

func scaffoldFiles(name string, spec scaffoldRoleSpec) ([]scaffoldFile, error) {
	request, err := extensionipc.Fixture(spec.request)
	if err != nil {
		return nil, err
	}
	response, err := extensionipc.Fixture(spec.response)
	if err != nil {
		return nil, err
	}
	manifest, err := json.Marshal(scaffoldManifest{
		V:         "kumonosu.extension/v1",
		Name:      name,
		Version:   spec.version,
		Protocols: []string{spec.protocol},
		Roles:     []string{spec.role},
	})
	if err != nil {
		return nil, err
	}
	script := scaffoldScript(manifest, response)
	files := []scaffoldFile{
		{rel: "fixtures/" + spec.request, data: request, mode: 0o644},
		{rel: "fixtures/" + spec.response, data: response, mode: 0o644},
		{rel: "kumonosu-" + name, data: script, mode: 0o755},
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	return files, nil
}

func scaffoldScript(manifest, response []byte) []byte {
	var builder strings.Builder
	builder.WriteString("#!/bin/sh\n")
	builder.WriteString("if [ \"$1\" = \"--describe\" ]; then\n")
	builder.WriteString("  printf '%s' ")
	builder.WriteString(shellSingleQuote(string(manifest)))
	builder.WriteString("\n  exit 0\nfi\n")
	builder.WriteString("cat >/dev/null\n")
	builder.WriteString("printf '%s' ")
	builder.WriteString(shellSingleQuote(string(response)))
	builder.WriteString("\n")
	return []byte(builder.String())
}

func shellSingleQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func createScaffold(fs scaffoldFS, target string, files []scaffoldFile) error {
	if _, err := fs.lstat(target); err == nil {
		return &scaffoldError{
			code:    contractv1.ErrInvalidRequest,
			message: fmt.Sprintf("OUTPUT_EXISTS: %s already exists", target),
		}
	} else if errors.Is(err, os.ErrPermission) {
		return &scaffoldError{
			code:    contractv1.ErrPermissionDenied,
			message: fmt.Sprintf("cannot inspect scaffold target %s: %v", target, err),
		}
	}
	parent := filepath.Dir(target)
	parentInfo, err := fs.stat(parent)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return &scaffoldError{
				code:    contractv1.ErrPermissionDenied,
				message: fmt.Sprintf("cannot inspect scaffold parent %s: %v", parent, err),
			}
		}
		return &scaffoldError{
			code:    contractv1.ErrInvalidRequest,
			message: fmt.Sprintf("parent directory does not exist: %s", parent),
		}
	}
	if !parentInfo.IsDir() {
		return &scaffoldError{
			code:    contractv1.ErrInvalidRequest,
			message: fmt.Sprintf("parent path is not a directory: %s", parent),
		}
	}

	if err := fs.mkdir(target, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return &scaffoldError{
				code:    contractv1.ErrInvalidRequest,
				message: fmt.Sprintf("OUTPUT_EXISTS: %s already exists", target),
			}
		}
		return &scaffoldError{
			code:    contractv1.ErrPermissionDenied,
			message: fmt.Sprintf("cannot create scaffold directory %s: %v", target, err),
		}
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = fs.removeAll(target)
		}
	}()
	if err := fs.chmod(target, 0o755); err != nil {
		return &scaffoldError{
			code:    contractv1.ErrPermissionDenied,
			message: fmt.Sprintf("cannot set scaffold directory mode %s: %v", target, err),
		}
	}

	dirs := make([]string, 0)
	seenDirs := map[string]bool{}
	for _, file := range files {
		dir := path.Dir(file.rel)
		if dir == "." || seenDirs[dir] {
			continue
		}
		seenDirs[dir] = true
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		full := filepath.Join(target, filepath.FromSlash(dir))
		if err := fs.mkdir(full, 0o755); err != nil {
			return &scaffoldError{
				code:    contractv1.ErrPermissionDenied,
				message: fmt.Sprintf("cannot create scaffold directory %s: %v", full, err),
			}
		}
		if err := fs.chmod(full, 0o755); err != nil {
			return &scaffoldError{
				code:    contractv1.ErrPermissionDenied,
				message: fmt.Sprintf("cannot set scaffold directory mode %s: %v", full, err),
			}
		}
	}
	for _, file := range files {
		full := filepath.Join(target, filepath.FromSlash(file.rel))
		if err := fs.writeFile(full, file.data, file.mode); err != nil {
			return &scaffoldError{
				code:    contractv1.ErrPermissionDenied,
				message: fmt.Sprintf("cannot write scaffold file %s: %v", full, err),
			}
		}
		if err := fs.chmod(full, file.mode); err != nil {
			return &scaffoldError{
				code:    contractv1.ErrPermissionDenied,
				message: fmt.Sprintf("cannot set scaffold file mode %s: %v", full, err),
			}
		}
	}
	cleanup = false
	return nil
}

func extensionNewFailure(stdout, stderr io.Writer, jsonMode bool, code contractv1.ErrorCode, message string) int {
	if jsonMode {
		_ = writeJSON(stdout, contractv1.FailureEnvelope{
			Contract: "kumonosu.contract/v1",
			CLI:      "kumonosu.cli/v1",
			OK:       false,
			Error:    contractv1.OperationError{Code: code, Message: message},
		})
	}
	printOperationError(stderr, code, message)
	return exitCodeFor(code)
}

func printExtensionNewHelp(writer io.Writer) {
	fmt.Fprintln(writer, `kumonosu extensions new — scaffold a working kumonosu-<name> extension

usage:
  kumonosu extensions new --role <role> <name> [--out <dir>] [--json]

roles:
  enrichment, project, source, rerank, scorer, embedder, tokenizer

The command writes only kumonosu-<name> and the two canonical role fixtures under
the target directory (default ./<name>). Existing targets are refused; --force
is not supported. Codec extensions are not scaffolded.`)
}
