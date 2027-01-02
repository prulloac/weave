// Package extensionipc exposes the canonical kumonosu extension IPC fixtures at runtime.
package extensionipc

import (
	"embed"
	"fmt"
)

//go:embed *.json
var fixtures embed.FS

// Fixture returns the canonical request or response fixture bytes for name.
func Fixture(name string) ([]byte, error) {
	data, err := fixtures.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("extension IPC fixture %q: %w", name, err)
	}
	return data, nil
}
