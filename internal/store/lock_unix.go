//go:build !windows

package store

import (
	"os"
	"path/filepath"
	"syscall"
)

// withHistoryFileLock serializes cross-process access to a history file using
// an advisory flock on a sibling .lock file.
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
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()
	return fn()
}
