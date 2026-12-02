//go:build !windows

// Package privatefs protects the server's data directory and owner credential.
package privatefs

import (
	"errors"
	"os"
)

func InitRoot(path string) error  { return os.MkdirAll(path, 0700) }
func CheckRoot(path string) error { return nil }
func CheckToken(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return errors.New("owner.token must be a private regular file (0600)")
	}
	return nil
}
