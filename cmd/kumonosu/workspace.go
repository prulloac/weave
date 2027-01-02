package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"gopkg.in/yaml.v3"
)

const workspaceManifestName = "kumonosu.workspace.yaml"

type workspaceFile struct {
	Version int                        `yaml:"version"`
	Index   string                     `yaml:"index,omitempty"`
	Sources map[string]workspaceSource `yaml:"sources,omitempty"`
}

// workspaceSource accepts either a local path string or a provider object.
type workspaceSource struct {
	Path            string
	Git             string
	Ref             string
	Worktree        bool
	Submodules      bool
	LFS             bool
	History         bool
	HistoryLim      int
	ProviderOptions map[string]any
}

func (s *workspaceSource) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		s.Path = node.Value
		return nil
	}
	var value struct {
		Path            string         `yaml:"path"`
		Git             string         `yaml:"git"`
		Ref             string         `yaml:"ref"`
		Worktree        bool           `yaml:"worktree"`
		Submodules      bool           `yaml:"submodules"`
		LFS             bool           `yaml:"lfs"`
		History         bool           `yaml:"history"`
		HistoryLim      int            `yaml:"history_limit"`
		ProviderOptions map[string]any `yaml:"provider_options"`
	}
	if err := node.Decode(&value); err != nil {
		return err
	}
	s.Path = value.Path
	s.Git = value.Git
	s.Ref = value.Ref
	s.Worktree = value.Worktree
	s.Submodules = value.Submodules
	s.LFS = value.LFS
	s.History = value.History
	s.HistoryLim = value.HistoryLim
	s.ProviderOptions = value.ProviderOptions
	return nil
}

func (s workspaceSource) MarshalYAML() (any, error) {
	if s.Git == "" {
		return s.Path, nil
	}
	return struct {
		Git             string         `yaml:"git"`
		Ref             string         `yaml:"ref,omitempty"`
		Worktree        bool           `yaml:"worktree,omitempty"`
		Submodules      bool           `yaml:"submodules,omitempty"`
		LFS             bool           `yaml:"lfs,omitempty"`
		History         bool           `yaml:"history,omitempty"`
		HistoryLim      int            `yaml:"history_limit,omitempty"`
		ProviderOptions map[string]any `yaml:"provider_options,omitempty"`
	}{Git: s.Git, Ref: s.Ref, Worktree: s.Worktree, Submodules: s.Submodules, LFS: s.LFS, History: s.History, HistoryLim: s.HistoryLim, ProviderOptions: s.ProviderOptions}, nil
}

// workspace is a resolved manifest with absolute paths.
type workspace struct {
	Dir     string
	Index   string
	Sources []contractv1.SourceSpec
}

func isReservedSourceAlias(alias string) bool {
	return alias == "contract" || alias == "kumonosu" || alias == "workspace"
}

func expandTilde(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if path == "~" {
			return home, nil
		}
		return filepath.Join(home, path[2:]), nil
	}
	return path, nil
}

// findWorkspaceManifest searches start and its ancestors for the manifest.
func findWorkspaceManifest(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, workspaceManifestName)
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("WORKSPACE_NOT_FOUND")
		}
		dir = parent
	}
}

func loadWorkspace(target string) (workspace, error) {
	manifestPath := target
	info, err := os.Stat(target)
	switch {
	case err == nil && info.IsDir():
		manifestPath = filepath.Join(target, workspaceManifestName)
	case err != nil && strings.HasSuffix(target, workspaceManifestName):
		// treat as file even if relative; resolve below
	case err != nil:
		manifestPath, err = findWorkspaceManifest(target)
		if err != nil {
			return workspace{}, err
		}
	}

	manifestPath, err = filepath.Abs(manifestPath)
	if err != nil {
		return workspace{}, err
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return workspace{}, fmt.Errorf("WORKSPACE_NOT_FOUND")
	}

	var file workspaceFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return workspace{}, fmt.Errorf("WORKSPACE_INVALID: %v", err)
	}
	if file.Version != 1 {
		return workspace{}, fmt.Errorf("WORKSPACE_INVALID: unsupported version %d", file.Version)
	}

	dir := filepath.Dir(manifestPath)
	index, err := expandTilde(file.Index)
	if err != nil {
		return workspace{}, err
	}
	if index == "" {
		index = filepath.Join(dir, ".kumonosu", "index.db")
	} else if !filepath.IsAbs(index) {
		index = filepath.Join(dir, index)
	}
	index, _ = filepath.Abs(index)

	sources := make([]contractv1.SourceSpec, 0, len(file.Sources))
	seenPaths := map[string]string{}
	for alias, source := range file.Sources {
		if !validSourceAlias(alias) || isReservedSourceAlias(alias) {
			return workspace{}, fmt.Errorf("WORKSPACE_INVALID: invalid source alias %q", alias)
		}
		spec := contractv1.SourceSpec{Alias: alias}
		var identity string
		if source.Git != "" {
			spec.Path = source.Git
			spec.Provider = "git"
			spec.Ref = source.Ref
			spec.Worktree = source.Worktree
			spec.Submodules = source.Submodules
			spec.LFS = source.LFS
			spec.History = source.History
			spec.HistoryLimit = source.HistoryLim
			spec.ProviderOptions = source.ProviderOptions
			identity = strings.TrimSpace(source.Git)
		} else {
			resolved, err := expandTilde(source.Path)
			if err != nil {
				return workspace{}, err
			}
			if !filepath.IsAbs(resolved) {
				resolved = filepath.Join(dir, resolved)
			}
			resolved, _ = filepath.Abs(resolved)
			spec.Path = resolved
			identity = resolved
		}
		if existing, ok := seenPaths[identity]; ok {
			return workspace{}, fmt.Errorf("WORKSPACE_INVALID: aliases %q and %q share source %q", existing, alias, identity)
		}
		seenPaths[identity] = alias
		sources = append(sources, spec)
	}
	sortSourceSpecs(sources)

	return workspace{Dir: dir, Index: index, Sources: sources}, nil
}

func sortSourceSpecs(specs []contractv1.SourceSpec) {
	for i := 1; i < len(specs); i++ {
		for j := i; j > 0 && specs[j].Alias < specs[j-1].Alias; j-- {
			specs[j], specs[j-1] = specs[j-1], specs[j]
		}
	}
}

func writeWorkspaceFile(dir string, file workspaceFile) error {
	if file.Sources == nil {
		file.Sources = map[string]workspaceSource{}
	}
	data, err := yaml.Marshal(file)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, workspaceManifestName), data, 0o644)
}

func loadWorkspaceFile(dir string) (workspaceFile, string, error) {
	path := filepath.Join(dir, workspaceManifestName)
	data, err := os.ReadFile(path)
	if err != nil {
		return workspaceFile{}, path, err
	}
	var file workspaceFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		return workspaceFile{}, path, err
	}
	if file.Sources == nil {
		file.Sources = map[string]workspaceSource{}
	}
	return file, path, nil
}

func runWorkspaceCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		printCommandHelp(stdout, "workspace")
		return 0
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, "workspace requires a subcommand: init, show or path")
		return 2
	}
	subcommand := args[0]
	rest := args[1:]

	workspaceArg := ""
	jsonOut := false
	positionals := make([]string, 0)
	for index := 0; index < len(rest); index++ {
		arg := rest[index]
		switch arg {
		case "--json":
			jsonOut = true
		case "--workspace":
			if index+1 >= len(rest) {
				fmt.Fprintln(stderr, "--workspace requires a value")
				return 2
			}
			workspaceArg = rest[index+1]
			index++
		default:
			if strings.HasPrefix(arg, "-") {
				fmt.Fprintf(stderr, "unknown option: %s\n", arg)
				return 2
			}
			positionals = append(positionals, arg)
		}
	}

	switch subcommand {
	case "init":
		dir := "."
		if len(positionals) > 0 {
			dir = positionals[0]
		}
		if len(positionals) > 1 {
			fmt.Fprintln(stderr, "workspace init accepts at most one directory")
			return 2
		}
		dir, err := filepath.Abs(dir)
		if err != nil {
			fmt.Fprintf(stderr, "kumonosu: %v\n", err)
			return 2
		}
		path := filepath.Join(dir, workspaceManifestName)
		if _, err := os.Stat(path); err == nil {
			fmt.Fprintf(stderr, "kumonosu: workspace already exists: %s\n", path)
			return 1
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintf(stderr, "kumonosu: %v\n", err)
			return 1
		}
		if err := writeWorkspaceFile(dir, workspaceFile{Version: 1}); err != nil {
			fmt.Fprintf(stderr, "kumonosu: %v\n", err)
			return 1
		}
		if jsonOut {
			fmt.Fprintf(stdout, `{"path":%q,"created":true}`+"\n", path)
		} else {
			fmt.Fprintf(stdout, "wrote %s\n", path)
		}
		return 0
	case "path":
		ws, err := loadWorkspace(firstNonEmpty(workspaceArg, "."))
		if err != nil {
			fmt.Fprintf(stderr, "kumonosu: %v\n", err)
			return 2
		}
		if jsonOut {
			fmt.Fprintf(stdout, `{"path":%q}`+"\n", filepath.Join(ws.Dir, workspaceManifestName))
		} else {
			fmt.Fprintln(stdout, filepath.Join(ws.Dir, workspaceManifestName))
		}
		return 0
	case "show":
		ws, err := loadWorkspace(firstNonEmpty(workspaceArg, "."))
		if err != nil {
			fmt.Fprintf(stderr, "kumonosu: %v\n", err)
			return 2
		}
		if jsonOut {
			sources := append([]contractv1.SourceSpec(nil), ws.Sources...)
			if err := writeJSON(stdout, contractv1.SuccessEnvelope{
				Contract: "kumonosu.contract/v1", CLI: "kumonosu.cli/v1", OK: true,
				Result: map[string]any{"dir": ws.Dir, "index": ws.Index, "sources": sources},
			}); err != nil {
				fmt.Fprintf(stderr, "kumonosu: %v\n", err)
				return 1
			}
			return 0
		}
		fmt.Fprintf(stdout, "workspace: %s\n", ws.Dir)
		fmt.Fprintf(stdout, "index: %s\n", ws.Index)
		for _, source := range ws.Sources {
			fmt.Fprintf(stdout, "source %s: %s\n", source.Alias, source.Path)
		}
		return 0
	default:
		fmt.Fprintf(stderr, "unknown workspace subcommand: %s\n", subcommand)
		return 2
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
