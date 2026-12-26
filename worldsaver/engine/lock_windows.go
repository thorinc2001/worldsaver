package engine

import (
	"os"

	"golang.org/x/sys/windows"
)

// Minecraft locks this file while a world is open. Try to take the same lock for a moment.
func fileLocked(path string) bool {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err.(*os.PathError).Err == windows.ERROR_SHARING_VIOLATION
	}
	defer f.Close()
	h := windows.Handle(f.Fd())
	var ov windows.Overlapped
	err = windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 0xffffffff, 0xffffffff, &ov)
	if err != nil {
		return err == windows.ERROR_LOCK_VIOLATION || err == windows.ERROR_IO_PENDING
	}
	windows.UnlockFileEx(h, 0, 0xffffffff, 0xffffffff, &ov)
	return false
}
