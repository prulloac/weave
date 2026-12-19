//go:build windows

package extensions

import (
	"os"
	"strings"
)

func resolveExecutable(path string) (string, bool) {
	candidates := []string{path}
	if !strings.HasSuffix(strings.ToLower(path), ".exe") {
		candidates = append(candidates, path+".exe")
	}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() && info.Mode().IsRegular() {
			return candidate, true
		}
	}
	return "", false
}

func trimExecutableName(name string) string {
	if strings.HasSuffix(strings.ToLower(name), ".exe") {
		return name[:len(name)-4]
	}
	return name
}
