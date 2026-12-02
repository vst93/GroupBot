// Package piextension ships the native chat extension with the desktop server.
package piextension

import (
	_ "embed"
	"os"
	"path/filepath"
)

//go:embed groupbot.ts
var source []byte

// Install in a private temporary directory for the lifetime of this server.
func Materialize() (string, func(), error) {
	dir, err := os.MkdirTemp("", "groupbot-extension-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	path := filepath.Join(dir, "groupbot.ts")
	if err = os.WriteFile(path, source, 0600); err != nil {
		cleanup()
		return "", nil, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		cleanup()
		return "", nil, err
	}
	return path, cleanup, nil
}
