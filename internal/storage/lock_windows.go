package storage

import (
	"fmt"
	"os"
	"strconv"

	"golang.org/x/sys/windows"
)

// Workspace writes require canonical resource identity (including aliases).
// FileInfo.Sys on Windows intentionally omits the handle identity, so callers
// that need a stable identity must use the path or open-file helpers below.
func fileIdentity(os.FileInfo) (string, string, bool) { return "", "", false }

func windowsFileIdentity(file *os.File) (string, string, bool) {
	if file == nil {
		return "", "", false
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil {
		return "", "", false
	}
	index := uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
	if info.VolumeSerialNumber == 0 || index == 0 {
		return "", "", false
	}
	return strconv.FormatUint(uint64(info.VolumeSerialNumber), 16), strconv.FormatUint(index, 16), true
}

func fileIdentityPath(path string) (string, string, bool) {
	file, err := os.Open(path)
	if err != nil {
		return "", "", false
	}
	defer file.Close()
	return windowsFileIdentity(file)
}

func fileIdentityFile(file *os.File) (string, string, bool) {
	return windowsFileIdentity(file)
}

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
