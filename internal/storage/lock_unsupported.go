//go:build !linux && !darwin && !freebsd && !windows

package storage

import (
	"errors"
	"os"
)

func fileIdentity(os.FileInfo) (string, string, bool)  { return "", "", false }
func fileIdentityPath(string) (string, string, bool)   { return "", "", false }
func fileIdentityFile(*os.File) (string, string, bool) { return "", "", false }

func acquireLock(string) (*os.File, error) {
	return nil, errors.New("data-directory locking is not supported on this platform")
}
