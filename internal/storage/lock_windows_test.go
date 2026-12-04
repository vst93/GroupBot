//go:build windows

package storage

import (
	"errors"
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

func TestWindowsWorkspaceRootReplacementRefusesWrite(t *testing.T) {
	s, group, agents := groupFixture(t)
	ctx := t.Context()
	rootPath := t.TempDir()
	root, err := s.CreateWorkspaceRoot(ctx, "owner", group.ID, "replace guard", rootPath)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(ctx, "owner", group.ID, "", taskSpec(root.ID, "result.txt", "execute", ""))
	if err != nil {
		t.Fatal(err)
	}
	groupSend(t, s, group.MainConversationID, "replace-root", "write", agents[0].ID)
	run := claimed(t, s)
	object(t, callTool(s, run, "claim", "claim_task", map[string]any{"task_id": task.ID}))
	moved := rootPath + "-moved"
	t.Cleanup(func() {
		_ = os.RemoveAll(rootPath)
		_ = os.RemoveAll(moved)
	})
	if err = os.Rename(rootPath, moved); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(rootPath, 0700); err != nil {
		t.Fatal(err)
	}
	if got := callTool(s, run, "replace-write", "write_resource", map[string]any{"task_id": task.ID, "content": "escape"}); got.Error != "resource_root_changed" {
		t.Fatalf("replaced workspace root accepted write: %+v", got)
	}
	if _, err = os.Stat(filepath.Join(rootPath, "result.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replacement root received output: %v", err)
	}
}
