//go:build windows

package extensions

import "os"

func hasMultipleLinks(os.FileInfo) bool {
	return false
}
