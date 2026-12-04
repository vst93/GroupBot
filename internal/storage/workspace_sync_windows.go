//go:build windows

package storage

import "os"

// Windows does not support FlushFileBuffers on directory handles. The file
// contents are flushed before publication and os.Root.Rename uses the Windows
// rename implementation, so there is no directory handle sync to perform.
func syncWorkspaceDirectory(*os.Root, string) error { return nil }
