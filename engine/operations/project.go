package operations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine"
	"github.com/prulloac/kumonosu/engine/assets"
	"github.com/prulloac/kumonosu/engine/extensions"
)

const projectAnalysisTimeout = 120 * time.Second

func (e *Executor) projectExtension(ctx context.Context, request contractv1.OperationRequest) (extensions.Extension, extensions.Manifest, bool, error) {
	if request.Enricher == "" {
		return extensions.Extension{}, extensions.Manifest{}, false, nil
	}
	extension, err := e.requireExtension(ctx, request.Path, request.Enricher, extensionTimeout(request))
	if err != nil {
		return extensions.Extension{}, extensions.Manifest{}, false, err
	}
	manifest, err := extensions.DescribeWithTimeout(ctx, extension, extensionTimeout(request))
	if err != nil {
		// A missing or malformed manifest degrades to per-document enrichment.
		return extension, extensions.Manifest{}, false, nil
	}
	if manifest.SupportsProjectAnalysis() {
		warning, err := extensions.CheckDescriptorVersion(extension.Name, manifest.Version)
		if warning != "" {
			e.warn("%s", warning)
		}
		if err != nil {
			return extensions.Extension{}, extensions.Manifest{}, false, err
		}
	}
	return extension, manifest, manifest.SupportsProjectAnalysis(), nil
}

func projectAssetTypes(manifest extensions.Manifest) []string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(manifest.AssetTypes)+len(manifest.SourceExtensions))
	add := func(mediaType string) {
		if mediaType == "" || seen[mediaType] {
			return
		}
		seen[mediaType] = true
		result = append(result, mediaType)
	}
	for _, mediaType := range manifest.AssetTypes {
		add(mediaType)
	}
	for _, extension := range manifest.SourceExtensions {
		add(assets.MediaTypeForExtension(extension))
	}
	return result
}

func (e *Executor) applyProjectAnalysis(
	ctx context.Context,
	request contractv1.OperationRequest,
	extension extensions.Extension,
	manifest extensions.Manifest,
	eng *engine.Engine,
	scanned []contractv1.OkfConcept,
) ([]extensions.SyntheticArtifact, error) {
	response, err := e.runProjectAnalysis(ctx, request, extension, manifest, scanned)
	if err != nil {
		return nil, err
	}
	if err := applyProjectResponse(eng.Bundle(), response, scanned); err != nil {
		return nil, err
	}
	return response.Artifacts, nil
}

func (e *Executor) runProjectAnalysis(
	ctx context.Context,
	request contractv1.OperationRequest,
	extension extensions.Extension,
	manifest extensions.Manifest,
	scanned []contractv1.OkfConcept,
) (extensions.ProjectAnalysisResponse, error) {
	files := make([]extensions.ProjectFile, 0, len(scanned))
	for _, concept := range scanned {
		files = append(files, extensions.ProjectFile{
			ID:          concept.ID,
			Path:        concept.Path,
			MediaType:   concept.MediaType,
			ContentHash: hashBytes(concept.BodyBytes),
		})
	}
	runner := extensions.Runner{Timeout: projectTimeout(request)}
	response, err := runner.ProjectAnalysis(ctx, extension, extensions.ProjectAnalysisRequest{
		BundleRoot: absoluteRoot(request.Path),
		Files:      files,
		Options: extensions.ProjectOptions{
			Relations: []string{"imports", "declares", "references", "calls", "inherits", "implements"},
		},
	})
	if err != nil {
		return extensions.ProjectAnalysisResponse{}, err
	}
	if err := validateProjectResponse(manifest, response); err != nil {
		return extensions.ProjectAnalysisResponse{}, err
	}
	for _, warning := range response.Warnings {
		e.warn("project %s: %s", extension.Name, warning)
	}
	return response, nil
}

func validateProjectResponse(manifest extensions.Manifest, response extensions.ProjectAnalysisResponse) error {
	if err := extensions.ValidateArtifacts(manifest.ArtifactNamespaces, response.Artifacts); err != nil {
		return err
	}
	for _, relation := range response.Relations {
		kind := strings.TrimSpace(relation.Kind)
		if kind == "" {
			return fmt.Errorf("%w: project relation kind is required", extensions.ErrProtocol)
		}
		if !extensions.RelationKindAllowed(kind, manifest) {
			return fmt.Errorf("%w: project relation kind %q is not registered", extensions.ErrProtocol, kind)
		}
	}
	return nil
}

// sourceContextManifest reconstructs the declaring manifest carried by an
// in-process source context so active-extension collisions can be checked.
func sourceContextManifest(source *contractv1.SourceContext) extensions.Manifest {
	if source == nil || source.Provider == "" || source.Provider == "path" {
		return extensions.Manifest{}
	}
	defaults := make(map[string]bool, len(source.DefaultRelations))
	for _, kind := range source.DefaultRelations {
		defaults[kind] = true
	}
	declarations := make([]extensions.RelationKindDeclaration, 0, len(source.RelationKinds))
	for _, kind := range source.RelationKinds {
		declarations = append(declarations, extensions.RelationKindDeclaration{
			Name: kind, Default: defaults[kind],
		})
	}
	return extensions.Manifest{
		Name:               "__source__",
		DocumentNamespaces: append([]string(nil), source.DocumentNamespaces...),
		ArtifactNamespaces: append([]string(nil), source.ArtifactNamespaces...),
		RelationKinds:      declarations,
	}
}

func validateActiveSourceAndProject(source *contractv1.SourceContext, project extensions.Manifest) error {
	sourceManifest := sourceContextManifest(source)
	if sourceManifest.Name == "" && project.Name == "" {
		return nil
	}
	return extensions.ValidateActiveManifests(sourceManifest, project)
}

func activeRelationDefaults(source *contractv1.SourceContext, project extensions.Manifest) []string {
	seen := make(map[string]bool)
	result := make([]string, 0)
	add := func(kind string) {
		kind = strings.TrimSpace(kind)
		if kind == "" || seen[kind] {
			return
		}
		seen[kind] = true
		result = append(result, kind)
	}
	for _, kind := range sourceRelationDefaults(source) {
		add(kind)
	}
	for _, kind := range extensions.DefaultRelations(project) {
		add(kind)
	}
	return result
}

func projectTimeout(request contractv1.OperationRequest) time.Duration {
	if request.TimeoutMS > 0 {
		return time.Duration(request.TimeoutMS) * time.Millisecond
	}
	return projectAnalysisTimeout
}

func hashBytes(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func absoluteRoot(root string) string {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return root
	}
	return absolute
}

func applyProjectResponse(bundle *contractv1.Bundle, response extensions.ProjectAnalysisResponse, analyzed []contractv1.OkfConcept) error {
	requested := make(map[string]bool, len(analyzed))
	for _, concept := range analyzed {
		requested[concept.ID] = true
	}
	index := make(map[string]int, len(bundle.Concepts))
	for position := range bundle.Concepts {
		index[bundle.Concepts[position].ID] = position
	}
	kept := make(map[string]bool, len(response.Documents))
	for _, document := range response.Documents {
		kept[document.ID] = true
	}
	filtered := bundle.Concepts[:0]
	for _, concept := range bundle.Concepts {
		if requested[concept.ID] && !kept[concept.ID] {
			// The project analyzer skipped this source file (ignore rules,
			// generated code or a resource limit).
			continue
		}
		filtered = append(filtered, concept)
	}
	bundle.Concepts = filtered
	index = make(map[string]int, len(bundle.Concepts))
	for position := range bundle.Concepts {
		index[bundle.Concepts[position].ID] = position
	}
	upsert := func(document extensions.ProjectDocument) (int, error) {
		if position, ok := index[document.ID]; ok {
			concept := &bundle.Concepts[position]
			applyProjectMetadata(concept, document)
			return position, nil
		}
		docType := strings.TrimSpace(document.Type)
		if docType == "" {
			return 0, fmt.Errorf("project document %q type is required", document.ID)
		}
		kind := strings.TrimSpace(document.ContentKind)
		if kind == "" {
			return 0, fmt.Errorf("project document %q content_kind is required", document.ID)
		}
		title := document.Title
		concept := contractv1.OkfConcept{
			ID:              document.ID,
			Path:            document.ID,
			Type:            docType,
			Title:           &title,
			Description:     stringPointer(document.Description),
			Keywords:        document.Keywords,
			Body:            document.Body,
			BodyText:        true,
			ContentKind:     kind,
			ContentMetadata: document.ContentMetadata,
			Links:           []contractv1.OkfLink{},
		}
		bundle.Concepts = append(bundle.Concepts, concept)
		position := len(bundle.Concepts) - 1
		index[document.ID] = position
		return position, nil
	}
	for _, document := range response.Documents {
		if _, err := upsert(document); err != nil {
			return err
		}
		for _, symbol := range document.SymbolDocuments {
			if _, err := upsert(symbol); err != nil {
				return err
			}
		}
	}
	external := make(map[string]bool, len(response.ExternalDocuments))
	references := make(map[string]int, len(response.Relations))
	for _, relation := range response.Relations {
		references[relation.To]++
	}
	for _, document := range response.ExternalDocuments {
		external[document.ID] = references[document.ID] > 1
	}
	for _, document := range response.ExternalDocuments {
		if !external[document.ID] {
			continue
		}
		if _, err := upsert(document); err != nil {
			return err
		}
	}
	for _, relation := range response.Relations {
		if _, isExternal := external[relation.To]; isExternal && !external[relation.To] {
			continue
		}
		position, ok := index[relation.From]
		if !ok {
			continue
		}
		if _, ok := index[relation.To]; !ok {
			continue
		}
		kind := contractv1.RelationKind(strings.TrimSpace(relation.Kind))
		if !contractv1.ValidRelationKind(kind) {
			continue
		}
		bundle.Concepts[position].Relations = append(bundle.Concepts[position].Relations, contractv1.ConceptRelation{
			To:   relation.To,
			Kind: kind,
		})
	}
	return nil
}

func applyProjectMetadata(concept *contractv1.OkfConcept, document extensions.ProjectDocument) {
	if document.Type != "" {
		concept.Type = document.Type
	}
	if document.ContentKind != "" {
		concept.ContentKind = document.ContentKind
	}
	if document.Title != "" {
		title := document.Title
		concept.Title = &title
	}
	if document.Description != "" {
		description := document.Description
		concept.Description = &description
	}
	if len(document.Keywords) > 0 {
		concept.Keywords = append([]string(nil), document.Keywords...)
	}
	if len(document.ContentMetadata) > 0 {
		concept.ContentMetadata = document.ContentMetadata
	}
}

func stringPointer(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
