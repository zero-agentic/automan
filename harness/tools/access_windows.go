package tools

import (
	"io/fs"
	"os"
	"syscall"
)

const (
	accessRead  = 4 // R_OK
	accessWrite = 2 // W_OK
)

// access is Node's fs.access on Windows: the file must exist, and a write
// needs it not read-only.
func access(path string, mode uint32) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if mode&accessWrite != 0 && info.Mode().Perm()&0o200 == 0 {
		return &fs.PathError{Op: "access", Path: path, Err: syscall.EACCES}
	}
	return nil
}
