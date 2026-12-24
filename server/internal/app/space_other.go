//go:build !linux

package app

import "errors"

// space is for the server, which runs on Linux.
func space(string) (free, size uint64, err error) {
	return 0, 0, errors.New("the free space is known only on Linux")
}
