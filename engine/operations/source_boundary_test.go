package operations

import (
	"strings"
	"testing"

	contractv1 "github.com/prulloac/kumonosu/contract/v1"
	"github.com/prulloac/kumonosu/engine/extensions"
	sqlitestore "github.com/prulloac/kumonosu/storage/sqlite"
)

func TestApplySyntheticSourceOutput(t *testing.T) {
	bundle := &contractv1.Bundle{Concepts: []contractv1.OkfConcept{
		{ID: "README.md", Path: "README.md", Type: "Document", ContentKind: "text"},
		{ID: "notes", Path: "notes.md", Type: "Document", ContentKind: "text"},
		{ID: "web/app.ts", Path: "web/app.ts", Type: "Document", ContentKind: "text"},
		{ID: "web/pkg/lib.ts", Path: "web/pkg/lib.ts", Type: "Document", ContentKind: "text"},
	}}
	rootScope := ""
	webScope := "web"
	packageScope := "web/pkg"
	source := &contractv1.SourceContext{
		Provider: "git", URI: "https://example.com/acme/mono.git", Ref: "main",
		Commit:             "8f3c2a1d4b5e6f708192a3b4c5d6e7f8091a2b3c",
		DocumentNamespaces: []string{"_repo", "_project/", "_package/"},
		RelationKinds:      []string{"depends_on"},
		Documents: []contractv1.SyntheticDocument{
			{ID: "_repo", Type: "Repository", ContentKind: "blob", Title: "Mono", Scope: &rootScope, Consumes: []string{"README.md"}},
			{ID: "_project/web", Type: "Project", ContentKind: "symbol", Title: "Web", Scope: &webScope},
			{ID: "_project/web/pkg", Type: "Project", ContentKind: "symbol", Title: "Pkg", Scope: &packageScope},
			{ID: "_package/npm/react", Type: "ExternalPackage", ContentKind: "symbol", Title: "react"},
		},
		Relations: []contractv1.SyntheticRelation{
			{From: "_repo", To: "_project/web", Kind: contractv1.RelationContains},
			{From: "_project/web", To: "_package/npm/react", Kind: contractv1.RelationDependsOn},
		},
	}
	if err := applySourceRepository(bundle, source); err != nil {
		t.Fatal(err)
	}
	byID := map[string]contractv1.OkfConcept{}
	for _, concept := range bundle.Concepts {
		byID[concept.ID] = concept
	}
	if _, ok := byID["README.md"]; ok {
		t.Fatal("consumed README should be removed")
	}
	for _, id := range []string{"_repo", "_project/web", "_project/web/pkg", "_package/npm/react"} {
		if byID[id].ID == "" {
			t.Fatalf("missing %s: %+v", id, bundle.Concepts)
		}
	}
	assertRelation(t, byID["_repo"], "_project/web", contractv1.RelationContains)
	assertRelation(t, byID["_project/web"], "_package/npm/react", contractv1.RelationDependsOn)
	assertRelation(t, byID["_repo"], "notes", contractv1.RelationContains)
	assertRelation(t, byID["_repo"], "web/app.ts", contractv1.RelationContains)
	assertRelation(t, byID["_project/web"], "web/app.ts", contractv1.RelationContains)
	assertRelation(t, byID["_project/web/pkg"], "web/pkg/lib.ts", contractv1.RelationContains)
	if hasRelation(byID["_package/npm/react"], "web/app.ts", contractv1.RelationContains) {
		t.Fatal("package must not contain files")
	}
}

func TestApplySyntheticSourceOutputRejectsUnknownNamespace(t *testing.T) {
	bundle := &contractv1.Bundle{}
	source := &contractv1.SourceContext{
		Provider:           "git",
		DocumentNamespaces: []string{"_project/"},
		Documents:          []contractv1.SyntheticDocument{{ID: "_custom/node", Type: "Node"}},
	}
	err := applySourceRepository(bundle, source)
	if err == nil || !strings.Contains(err.Error(), "outside declared namespaces") {
		t.Fatalf("err = %v", err)
	}
}

func TestApplySyntheticSourceOutputRejectsUnknownRelationKind(t *testing.T) {
	bundle := &contractv1.Bundle{Concepts: []contractv1.OkfConcept{
		{ID: "notes", Path: "notes.md", Type: "Document"},
	}}
	source := &contractv1.SourceContext{
		Provider:           "git",
		DocumentNamespaces: []string{"_repo"},
		Documents:          []contractv1.SyntheticDocument{{ID: "_repo", Type: "Repository"}},
		Relations: []contractv1.SyntheticRelation{
			{From: "_repo", To: "notes", Kind: contractv1.RelationKind("custom_edge")},
		},
	}
	err := applySourceRepository(bundle, source)
	if err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateProjectResponseRejectsUndeclaredRelationKind(t *testing.T) {
	manifest := extensions.Manifest{
		Name:               "code",
		RelationKinds:      []extensions.RelationKindDeclaration{{Name: "imports"}},
		ArtifactNamespaces: []string{"_code/"},
	}
	response := extensions.ProjectAnalysisResponse{
		Relations: []extensions.ProjectRelation{{From: "a.go", To: "b.go", Kind: "calls"}},
	}
	if err := validateProjectResponse(manifest, response); err == nil || !strings.Contains(err.Error(), "not registered") {
		t.Fatalf("expected unregistered relation error, got %v", err)
	}
	if err := validateProjectResponse(manifest, extensions.ProjectAnalysisResponse{
		Relations: []extensions.ProjectRelation{
			{From: "a.go", To: "b.go", Kind: "imports"},
			{From: "a.go", To: "b.go", Kind: "contains"},
		},
	}); err != nil {
		t.Fatalf("declared and core relations rejected: %v", err)
	}
}

func TestValidateProjectResponseRejectsArtifactOutsideNamespace(t *testing.T) {
	manifest := extensions.Manifest{Name: "code", ArtifactNamespaces: []string{"_code/"}}
	response := extensions.ProjectAnalysisResponse{
		Artifacts: []extensions.SyntheticArtifact{{Path: "_other/a.json", Content: map[string]any{}}},
	}
	if err := validateProjectResponse(manifest, response); err == nil || !strings.Contains(err.Error(), "outside declared artifact namespaces") {
		t.Fatalf("expected namespace error, got %v", err)
	}
}

func TestValidateActiveSourceAndProjectRejectsNamespaceCollision(t *testing.T) {
	source := &contractv1.SourceContext{
		Provider:           "git",
		DocumentNamespaces: []string{"_shared/"},
		RelationKinds:      []string{"depends_on"},
		DefaultRelations:   []string{"depends_on"},
	}
	project := extensions.Manifest{
		Name:               "code",
		DocumentNamespaces: []string{"_shared/"},
		ArtifactNamespaces: []string{"_code/"},
	}
	if err := validateActiveSourceAndProject(source, project); err == nil || !strings.Contains(err.Error(), "document namespace") {
		t.Fatalf("expected namespace collision, got %v", err)
	}
	project.DocumentNamespaces = []string{"_code/"}
	if err := validateActiveSourceAndProject(source, project); err != nil {
		t.Fatalf("non-colliding declarations rejected: %v", err)
	}
}

func TestActiveRelationDefaultsIncludesProjectDefaults(t *testing.T) {
	source := &contractv1.SourceContext{
		Provider:         "git",
		RelationKinds:    []string{"depends_on"},
		DefaultRelations: []string{"depends_on"},
	}
	project := extensions.Manifest{
		Name: "code",
		RelationKinds: []extensions.RelationKindDeclaration{
			{Name: "imports", Default: true},
			{Name: "calls"},
		},
	}
	got := activeRelationDefaults(source, project)
	want := map[string]bool{"depends_on": true, "imports": true}
	if len(got) != len(want) {
		t.Fatalf("defaults = %v, want %v", got, want)
	}
	for _, kind := range got {
		if !want[kind] {
			t.Fatalf("unexpected default %q in %v", kind, got)
		}
	}
}

func TestMergeArtifactRecordsRejectsDuplicatePaths(t *testing.T) {
	_, err := mergeArtifactRecords(
		[]sqlitestore.ArtifactRecord{{Path: "_sources/a.json", Content: []byte("{}")}},
		[]sqlitestore.ArtifactRecord{{Path: "_sources/a.json", Content: []byte("{}")}},
	)
	if err == nil || !strings.Contains(err.Error(), "duplicate artifact path") {
		t.Fatalf("expected duplicate artifact error, got %v", err)
	}
	if _, err := mergeArtifactRecords(
		[]sqlitestore.ArtifactRecord{{Path: "../escape.json", Content: []byte("{}")}},
	); err == nil {
		t.Fatal("unsafe artifact path accepted")
	}
}

func TestApplySyntheticSourceOutputResolvesPathTargets(t *testing.T) {
	bundle := &contractv1.Bundle{Concepts: []contractv1.OkfConcept{
		{ID: "web/app.ts", Path: "web/app.ts", Type: "Document"},
	}}
	scope := "web"
	source := &contractv1.SourceContext{
		Provider:           "git",
		DocumentNamespaces: []string{"_project/"},
		Documents:          []contractv1.SyntheticDocument{{ID: "_project/web", Type: "Project", Scope: &scope}},
		Relations: []contractv1.SyntheticRelation{
			{From: "_project/web", ToPath: "web/app.ts", Kind: contractv1.RelationContains},
			{From: "_project/web", ToPath: "web/missing.ts", Kind: contractv1.RelationContains},
		},
	}
	if err := applySourceRepository(bundle, source); err != nil {
		t.Fatal(err)
	}
	byID := map[string]contractv1.OkfConcept{}
	for _, concept := range bundle.Concepts {
		byID[concept.ID] = concept
	}
	assertRelation(t, byID["_project/web"], "web/app.ts", contractv1.RelationContains)
	if len(bundle.Validation.Warnings) == 0 || !strings.Contains(strings.Join(bundle.Validation.Warnings, " "), "web/missing.ts") {
		t.Fatalf("warnings = %+v", bundle.Validation.Warnings)
	}
}
