package engine

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

func lockForTest(t *testing.T, p string) func() {
	f, err := os.OpenFile(p, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ov windows.Overlapped
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 0xffffffff, 0x7fffffff, &ov); err != nil {
		t.Fatal(err)
	}
	return func() { f.Close() }
}
