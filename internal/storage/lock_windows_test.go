//go:build windows

package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsFileIdentityUsesStableHandleIdentity(t *testing.T) {
	root := t.TempDir()
	device, inode, ok := fileIdentityPath(root)
	if !ok || device == "" || inode == "" {
		t.Fatalf("directory identity unavailable: device=%q inode=%q", device, inode)
	}
	aliasDevice, aliasInode, ok := fileIdentityPath(filepath.Join(root, "."))
	if !ok || aliasDevice != device || aliasInode != inode {
		t.Fatalf("directory alias changed identity: %q:%q vs %q:%q", device, inode, aliasDevice, aliasInode)
	}
	filePath := filepath.Join(root, "file.txt")
	if err := os.WriteFile(filePath, []byte("identity"), 0600); err != nil {
		t.Fatal(err)
	}
	fileDevice, fileInode, ok := fileIdentityPath(filePath)
	if !ok || fileDevice == "" || fileInode == "" {
		t.Fatalf("file identity unavailable: device=%q inode=%q", fileDevice, fileInode)
	}
	if fileDevice == device && fileInode == inode {
		t.Fatalf("file and parent directory share identity: %q:%q", fileDevice, fileInode)
	}
	if _, _, ok = fileIdentityPath(filepath.Join(root, "missing")); ok {
		t.Fatal("missing path received an identity")
	}
}
