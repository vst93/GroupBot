//go:build !windows

package storage

import "os"

func syncWorkspaceDirectory(root *os.Root, dir string) error {
	directory, err := root.Open(dir)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
