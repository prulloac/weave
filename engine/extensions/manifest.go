package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
)

// MaxRelationKinds bounds the relation kinds one extension may declare.
const MaxRelationKinds = 32

var coreRelationKinds = map[string]bool{
	string(contractv1.RelationLink):     true,
	string(contractv1.RelationRelated):  true,
	string(contractv1.RelationContains): true,
}

// EnvHint names one environment variable an extension reads without exposing values.
type EnvHint struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Secret      bool   `json:"secret,omitempty"`
}

// UIAction declares one optional slot-based action button for desktop UI hosts.
type UIAction struct {
	ID            string         `json:"id"`
	Label         string         `json:"label"`
	Slot          string         `json:"slot"`
	Icon          string         `json:"icon,omitempty"`
	ResultView    string         `json:"result_view,omitempty"`
	Warning       string         `json:"warning,omitempty"`
	OptionsSchema map[string]any `json:"options_schema,omitempty"`
}

// Manifest is the capability document returned by `kumonosu-<name> --describe --json`.
type Manifest struct {
	V                  string                    `json:"v"`
	Name               string                    `json:"name"`
	DisplayName        string                    `json:"display_name,omitempty"`
	Description        string                    `json:"description,omitempty"`
	Version            string                    `json:"version,omitempty"`
	Protocols          []string                  `json:"protocols,omitempty"`
	Requires           []Requirement             `json:"requires,omitempty"`
	Roles              []string                  `json:"roles,omitempty"`
	CacheKey           string                    `json:"cache_key,omitempty"`
	Capabilities       []string                  `json:"capabilities,omitempty"`
	AssetTypes         []string                  `json:"asset_types,omitempty"`
	SourceExtensions   []string                  `json:"source_extensions,omitempty"`
	AnalysisModes      []string                  `json:"analysis_modes,omitempty"`
	SourceProviders    []string                  `json:"source_providers,omitempty"`
	DocumentNamespaces []string                  `json:"document_namespaces,omitempty"`
	ArtifactNamespaces []string                  `json:"artifact_namespaces,omitempty"`
	RelationKinds      []RelationKindDeclaration `json:"relation_kinds,omitempty"`
	EnvHints           []EnvHint                 `json:"env_hints,omitempty"`
	OptionsSchema      map[string]any            `json:"options_schema,omitempty"`
	Actions            []UIAction                `json:"actions,omitempty"`
}

// Requirement is one version requirement on `kumonosu` or on another extension.
type Requirement struct {
	Name       string `json:"name"`
	MinVersion string `json:"min_version"`
}

// RelationKindDeclaration is one extension-contributed graph relation kind.
type RelationKindDeclaration struct {
	Name    string `json:"name"`
	Default bool   `json:"default,omitempty"`
}

// SupportsProjectAnalysis reports whether the manifest declares project analysis.
func (m Manifest) SupportsProjectAnalysis() bool {
	for _, mode := range m.AnalysisModes {
		if mode == "project" {
			return true
		}
	}
	return false
}

// SupportsSourceProvider reports whether the extension provides the named source provider.
func (m Manifest) SupportsSourceProvider(provider string) bool {
	for _, value := range m.SourceProviders {
		if value == provider {
			return true
		}
	}
	return false
}

// SupportsCapability reports whether the manifest advertises one capability.
func (m Manifest) SupportsCapability(capability string) bool {
	for _, value := range m.Capabilities {
		if value == capability {
			return true
		}
	}
	return false
}

// Describe reads one extension capability manifest with the default timeout.
func Describe(ctx context.Context, extension Extension) (Manifest, error) {
	return DescribeWithTimeout(ctx, extension, 5*time.Second)
}

// DescribeWithTimeout reads one extension capability manifest.
func DescribeWithTimeout(ctx context.Context, extension Extension, timeout time.Duration) (Manifest, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	runContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(runContext, extension.Path, "--describe", "--json")
	command.WaitDelay = 100 * time.Millisecond
	stdout := &cappedBuffer{limit: maxOutput}
	stderr := &cappedBuffer{limit: maxStderr}
	command.Stdout = stdout
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		if runContext.Err() == context.DeadlineExceeded {
			return Manifest{}, fmt.Errorf("%w: %s describe timed out", ErrTimeout, extension.Name)
		}
		return Manifest{}, fmt.Errorf("%w: %s: %s", ErrFailed, extension.Name, stderrLine(stderr.String()))
	}
	if stdout.exceeded {
		return Manifest{}, fmt.Errorf("%w: %s produced oversized describe output", ErrProtocol, extension.Name)
	}
	var manifest Manifest
	if err := json.Unmarshal(stdout.Bytes(), &manifest); err != nil {
		return Manifest{}, fmt.Errorf("%w: %s returned invalid manifest JSON", ErrProtocol, extension.Name)
	}
	if manifest.V != "kumonosu.extension/v1" || manifest.Name != extension.Name {
		return Manifest{}, fmt.Errorf("%w: %s returned an invalid manifest", ErrProtocol, extension.Name)
	}
	if err := ValidateManifestDeclarations(manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

// ValidateManifestDeclarations checks namespace prefixes and relation kind
// declarations one manifest makes. Manifests without declarations remain valid.
func ValidateManifestDeclarations(manifest Manifest) error {
	if err := validateNamespacePrefixes("document_namespaces", manifest.DocumentNamespaces); err != nil {
		return err
	}
	if err := validateNamespacePrefixes("artifact_namespaces", manifest.ArtifactNamespaces); err != nil {
		return err
	}
	if len(manifest.RelationKinds) > MaxRelationKinds {
		return fmt.Errorf("%w: %s declares %d relation kinds, maximum is %d", ErrProtocol, manifest.Name, len(manifest.RelationKinds), MaxRelationKinds)
	}
	seen := make(map[string]bool, len(manifest.RelationKinds))
	for _, declaration := range manifest.RelationKinds {
		name := declaration.Name
		if !contractv1.ValidRelationKind(contractv1.RelationKind(name)) {
			return fmt.Errorf("%w: %s declares invalid relation kind %q", ErrProtocol, manifest.Name, name)
		}
		if coreRelationKinds[name] {
			return fmt.Errorf("%w: %s cannot redefine core relation kind %q", ErrProtocol, manifest.Name, name)
		}
		if seen[name] {
			return fmt.Errorf("%w: %s declares duplicate relation kind %q", ErrProtocol, manifest.Name, name)
		}
		seen[name] = true
	}
	return nil
}

func validateNamespacePrefixes(field string, values []string) error {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if value == "" || strings.TrimSpace(value) != value || !strings.HasPrefix(value, "_") ||
			strings.ContainsAny(value, "\\\x00") || strings.Contains(value, "..") {
			return fmt.Errorf("%w: invalid %s prefix %q", ErrProtocol, field, value)
		}
		if seen[value] {
			return fmt.Errorf("%w: duplicate %s prefix %q", ErrProtocol, field, value)
		}
		seen[value] = true
	}
	return nil
}

// ValidateActiveManifests rejects namespace and relation-kind collisions
// between extensions active in the same operation. Repeated use of the same
// extension name is treated as one manifest.
func ValidateActiveManifests(manifests ...Manifest) error {
	documentOwners := make(map[string]string)
	artifactOwners := make(map[string]string)
	relationOwners := make(map[string]string)
	seenExtensions := make(map[string]bool)
	for _, manifest := range manifests {
		if manifest.Name != "" && seenExtensions[manifest.Name] {
			continue
		}
		if manifest.Name != "" {
			seenExtensions[manifest.Name] = true
		}
		if err := ValidateManifestDeclarations(manifest); err != nil {
			return err
		}
		owner := manifest.Name
		if owner == "" {
			owner = "extension"
		}
		for _, namespace := range manifest.DocumentNamespaces {
			if previous, exists := documentOwners[namespace]; exists && previous != owner {
				return fmt.Errorf("%w: document namespace %q is declared by both %s and %s", ErrProtocol, namespace, previous, owner)
			}
			documentOwners[namespace] = owner
		}
		for _, namespace := range manifest.ArtifactNamespaces {
			if previous, exists := artifactOwners[namespace]; exists && previous != owner {
				return fmt.Errorf("%w: artifact namespace %q is declared by both %s and %s", ErrProtocol, namespace, previous, owner)
			}
			artifactOwners[namespace] = owner
		}
		for _, declaration := range manifest.RelationKinds {
			if previous, exists := relationOwners[declaration.Name]; exists && previous != owner {
				return fmt.Errorf("%w: relation kind %q is declared by both %s and %s", ErrProtocol, declaration.Name, previous, owner)
			}
			relationOwners[declaration.Name] = owner
		}
	}
	return nil
}

// RelationKindAllowed reports whether an active manifest may emit a relation kind.
func RelationKindAllowed(kind string, manifest Manifest) bool {
	if coreRelationKinds[kind] {
		return true
	}
	for _, declaration := range manifest.RelationKinds {
		if declaration.Name == kind {
			return true
		}
	}
	return false
}

// DefaultRelations returns the relation kinds in a manifest that join default traversal.
func DefaultRelations(manifest Manifest) []string {
	result := make([]string, 0)
	for _, declaration := range manifest.RelationKinds {
		if declaration.Default && strings.TrimSpace(declaration.Name) != "" {
			result = append(result, declaration.Name)
		}
	}
	return result
}

// RelationKindNames returns the declared relation kind names for a manifest.
func RelationKindNames(manifest Manifest) []string {
	result := make([]string, 0, len(manifest.RelationKinds))
	for _, declaration := range manifest.RelationKinds {
		if name := strings.TrimSpace(declaration.Name); name != "" {
			result = append(result, name)
		}
	}
	return result
}
