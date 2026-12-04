//go:build linux || darwin || freebsd

package storage

import (
	"fmt"
	"os"
	"strconv"
	"syscall"
)

func fileIdentity(info os.FileInfo) (string, string, bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", "", false
	}
	return strconv.FormatUint(uint64(stat.Dev), 10), strconv.FormatUint(uint64(stat.Ino), 10), true
}

func fileIdentityPath(path string) (string, string, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return "", "", false
	}
	return fileIdentity(info)
}

func fileIdentityFile(file *os.File) (string, string, bool) {
	info, err := file.Stat()
	if err != nil {
		return "", "", false
	}
	return fileIdentity(info)
}

func acquireLock(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		return nil, fmt.Errorf("data directory is already in use: %w", err)
	}
	return file, nil
}
