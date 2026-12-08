//go:build unix

package tools

import (
	"io/fs"
	"syscall"
)

const (
	accessRead  = 4 // R_OK
	accessWrite = 2 // W_OK
)

// access is Node's fs.access: an error unless the file exists and the
// process may read or write it as mode asks.
func access(path string, mode uint32) error {
	if err := syscall.Access(path, mode); err != nil {
		return &fs.PathError{Op: "access", Path: path, Err: err}
	}
	return nil
}
