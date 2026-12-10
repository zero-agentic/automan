package home

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// renameWait is how long rename tries again while another program holds
// the file open.
const renameWait = 2 * time.Second

// rename moves oldpath over newpath. A reader that opened newpath without
// FILE_SHARE_DELETE, as Go and most programs open files, makes the move
// fail until it closes the file, so the move is tried again meanwhile.
func rename(oldpath, newpath string) error {
	deadline := time.Now().Add(renameWait)
	for {
		err := os.Rename(oldpath, newpath)
		if err == nil || time.Now().After(deadline) ||
			!errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}
