//go:build !windows

package extensions

import (
	"os"
	"syscall"
)

func hasMultipleLinks(info os.FileInfo) bool {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return stat.Nlink > 1
	}
	return false
}
