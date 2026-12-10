package home

import "golang.org/x/sys/unix"

// excludeFromBackup keeps Time Machine out of dir, as it stays out of
// ~/Library/Caches.
func excludeFromBackup(dir string) {
	_ = unix.Setxattr(dir, "com.apple.metadata:com_apple_backup_excludeItem", []byte("com.apple.backupd"), 0)
}
