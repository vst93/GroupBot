package storage

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// Workspace writes require canonical resource identity (including aliases).
func fileIdentity(os.FileInfo) (string, string, bool) { return "", "", false }

func acquireLock(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{}); err != nil {
		file.Close()
		return nil, fmt.Errorf("cannot acquire data directory lock: %w", err)
	}
	return file, nil
}
