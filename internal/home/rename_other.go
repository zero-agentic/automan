//go:build !windows

package home

import "os"

func rename(oldpath, newpath string) error { return os.Rename(oldpath, newpath) }
