//go:build linux || darwin

package store

import (
	"path/filepath"
	"syscall"
)

func freeBytes(path string) (int64, error) {
	var s syscall.Statfs_t
	e := syscall.Statfs(filepath.Dir(path), &s)
	return int64(s.Bavail) * int64(s.Bsize), e
}
