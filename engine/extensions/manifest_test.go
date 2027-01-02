package extensions_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/prulloac/kumonosu/engine/extensions"
)

func TestValidateManifestDeclarations(t *testing.T) {
	valid := extensions.Manifest{
		Name:               "git",
		DocumentNamespaces: []string{"_repo", "_project/"},
		ArtifactNamespaces: []string{"_sources/"},
		RelationKinds: []extensions.RelationKindDeclaration{
			{Name: "depends_on", Default: true},
			{Name: "parent_of"},
		},
	}
	if err := extensions.ValidateManifestDeclarations(valid); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	cases := map[string]extensions.Manifest{
		"document prefix":        {Name: "x", DocumentNamespaces: []string{"repo"}},
		"artifact prefix":        {Name: "x", ArtifactNamespaces: []string{"sources/"}},
		"duplicate namespace":    {Name: "x", DocumentNamespaces: []string{"_repo", "_repo"}},
		"invalid relation name":  {Name: "x", RelationKinds: []extensions.RelationKindDeclaration{{Name: "Bad-Kind"}}},
		"core relation link":     {Name: "x", RelationKinds: []extensions.RelationKindDeclaration{{Name: "link"}}},
		"core relation related":  {Name: "x", RelationKinds: []extensions.RelationKindDeclaration{{Name: "related"}}},
		"core relation contains": {Name: "x", RelationKinds: []extensions.RelationKindDeclaration{{Name: "contains"}}},
		"duplicate relation":     {Name: "x", RelationKinds: []extensions.RelationKindDeclaration{{Name: "calls"}, {Name: "calls"}}},
		"too many relations": func() extensions.Manifest {
			declarations := make([]extensions.RelationKindDeclaration, extensions.MaxRelationKinds+1)
			for index := range declarations {
				declarations[index] = extensions.RelationKindDeclaration{Name: "kind_" + strings.Repeat("a", index)}
			}
			return extensions.Manifest{Name: "x", RelationKinds: declarations}
		}(),
	}
	for name, manifest := range cases {
		t.Run(name, func(t *testing.T) {
			if err := extensions.ValidateManifestDeclarations(manifest); !errors.Is(err, extensions.ErrProtocol) {
				t.Fatalf("expected ErrProtocol, got %v", err)
			}
		})
	}
}

func TestValidateActiveManifests(t *testing.T) {
	first := extensions.Manifest{
		Name:               "git",
		DocumentNamespaces: []string{"_repo"},
		ArtifactNamespaces: []string{"_sources/"},
		RelationKinds:      []extensions.RelationKindDeclaration{{Name: "depends_on", Default: true}},
	}
	second := extensions.Manifest{
		Name:               "code",
		DocumentNamespaces: []string{"_code/"},
		ArtifactNamespaces: []string{"_code/"},
		RelationKinds:      []extensions.RelationKindDeclaration{{Name: "calls"}},
	}
	if err := extensions.ValidateActiveManifests(first, second, first); err != nil {
		t.Fatalf("non-colliding manifests rejected: %v", err)
	}
	collisions := map[string]extensions.Manifest{
		"document namespace": {Name: "other", DocumentNamespaces: []string{"_repo"}},
		"artifact namespace": {Name: "other", ArtifactNamespaces: []string{"_sources/"}},
		"relation kind":      {Name: "other", RelationKinds: []extensions.RelationKindDeclaration{{Name: "depends_on"}}},
	}
	for name, other := range collisions {
		t.Run(name, func(t *testing.T) {
			if err := extensions.ValidateActiveManifests(first, other); !errors.Is(err, extensions.ErrProtocol) {
				t.Fatalf("expected collision error, got %v", err)
			}
		})
	}
}

func TestDescribeRejectsInvalidDeclarations(t *testing.T) {
	path := t.TempDir() + "/kumonosu-bad"
	writeScript(t, path, `if [ "$1" = "--describe" ]; then
printf '%s' '{"v":"kumonosu.extension/v1","name":"bad","document_namespaces":["repo"]}'
exit 0
fi`)
	_, err := extensions.DescribeWithTimeout(context.Background(), extensions.Extension{Name: "bad", Path: path}, 0)
	if !errors.Is(err, extensions.ErrProtocol) {
		t.Fatalf("expected ErrProtocol, got %v", err)
	}
}
