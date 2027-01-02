package extensions_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/prulloac/kumonosu/engine/extensions"
)

func TestValidateArtifacts(t *testing.T) {
	valid := []extensions.SyntheticArtifact{{
		Path: "_code/symbols.json", MediaType: "application/json",
		Content: map[string]any{"symbols": []any{}},
	}}
	if err := extensions.ValidateArtifacts([]string{"_code/"}, valid); err != nil {
		t.Fatalf("valid artifacts rejected: %v", err)
	}
	cases := map[string]struct {
		namespaces []string
		artifacts  []extensions.SyntheticArtifact
	}{
		"no namespaces": {
			artifacts: []extensions.SyntheticArtifact{{Path: "_code/a.json", Content: map[string]any{}}},
		},
		"outside namespace": {
			namespaces: []string{"_code/"},
			artifacts:  []extensions.SyntheticArtifact{{Path: "_sources/a.json", Content: map[string]any{}}},
		},
		"unsafe path": {
			namespaces: []string{"_code/"},
			artifacts:  []extensions.SyntheticArtifact{{Path: "_code/../a.json", Content: map[string]any{}}},
		},
		"path too long": {
			namespaces: []string{"_code/"},
			artifacts: []extensions.SyntheticArtifact{{
				Path: "_code/" + strings.Repeat("a", extensions.MaxArtifactPathBytes), Content: map[string]any{},
			}},
		},
		"duplicate path": {
			namespaces: []string{"_code/"},
			artifacts: []extensions.SyntheticArtifact{
				{Path: "_code/a.json", Content: map[string]any{}},
				{Path: "_code/a.json", Content: map[string]any{}},
			},
		},
		"too many artifacts": {
			namespaces: []string{"_code/"},
			artifacts: func() []extensions.SyntheticArtifact {
				items := make([]extensions.SyntheticArtifact, extensions.MaxArtifacts+1)
				for index := range items {
					items[index] = extensions.SyntheticArtifact{
						Path: "_code/a" + strings.Repeat("x", index) + ".json", Content: map[string]any{},
					}
				}
				return items
			}(),
		},
		"artifact too large": {
			namespaces: []string{"_code/"},
			artifacts: []extensions.SyntheticArtifact{{
				Path: "_code/big.json", Content: strings.Repeat("x", extensions.MaxArtifactBytes+1),
			}},
		},
		"total too large": {
			namespaces: []string{"_code/"},
			artifacts: []extensions.SyntheticArtifact{
				{Path: "_code/a.json", Content: strings.Repeat("a", 3<<20)},
				{Path: "_code/b.json", Content: strings.Repeat("b", 3<<20)},
				{Path: "_code/c.json", Content: strings.Repeat("c", 3<<20)},
			},
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			if err := extensions.ValidateArtifacts(testCase.namespaces, testCase.artifacts); !errors.Is(err, extensions.ErrProtocol) {
				t.Fatalf("expected ErrProtocol, got %v", err)
			}
		})
	}
}
