//go:build windows

package store

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

const lockfileExclusiveLock = 0x00000002

var (
	kernel32Store    = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = kernel32Store.NewProc("LockFileEx")
	procUnlockFileEx = kernel32Store.NewProc("UnlockFileEx")
)

// withHistoryFileLock serializes cross-process access to a history file using
// Windows LockFileEx on a sibling .lock file.
func withHistoryFileLock(historyPath string, fn func() error) error {
	lockPath := historyPath + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	var ol syscall.Overlapped
	r1, _, callErr := procLockFileEx.Call(
		f.Fd(),
		lockfileExclusiveLock,
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ol)),
	)
	if r1 == 0 {
		return callErr
	}
	defer func() {
		_, _, _ = procUnlockFileEx.Call(
			f.Fd(),
			0,
			1,
			0,
			uintptr(unsafe.Pointer(&ol)),
		)
	}()
	return fn()
}
