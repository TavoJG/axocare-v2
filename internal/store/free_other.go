//go:build !linux && !darwin

package store

import "errors"

func freeBytes(string) (int64, error) {
	return 0, errors.New("filesystem budget checks require Linux or macOS")
}
