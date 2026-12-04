package backup

import (
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

func publish(staging, target string) error {
	sourcePath, err := windows.UTF16PtrFromString(extendedMovePath(staging))
	if err != nil {
		return err
	}
	targetPath, err := windows.UTF16PtrFromString(extendedMovePath(target))
	if err != nil {
		return err
	}
	// The caller flushes file contents before publication. Move within the
	// same parent directory and fail if the destination already exists.
	if err := windows.MoveFileEx(sourcePath, targetPath, windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return &os.LinkError{Op: "rename", Old: staging, New: target, Err: err}
	}
	return nil
}

// FlushFileBuffers does not support directory handles on Windows.
func syncDir(string) error { return nil }

// Both paths passed to publish are clean and absolute.
func extendedMovePath(path string) string {
	if len(path) < 248 || strings.HasPrefix(path, "\\\\?\\") || strings.HasPrefix(path, "\\\\.\\") || strings.HasPrefix(path, "\\??\\") {
		return path
	}
	if strings.HasPrefix(path, "\\\\") {
		return "\\\\?\\UNC\\" + path[2:]
	}
	return "\\\\?\\" + path
}
