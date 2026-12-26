//go:build !windows

package engine

import (
	"os"
	"syscall"
	"testing"
)

func lockForTest(t *testing.T, p string) func() {
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
	return func() { f.Close() }
}
