//go:build !windows

package backup

import (
	"os"
	"path/filepath"
)

func publish(staging, target string) error {
	if err := os.Rename(staging, target); err != nil {
		return err
	}
	return syncDir(filepath.Dir(target))
}

func syncDir(name string) error {
	directory, err := os.Open(name)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
