//go:build windows

package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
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

func TestWindowsConcurrentWorkspaceReplacementCannotReceiveWrite(t *testing.T) {
	s, group, agents := groupFixture(t)
	ctx := t.Context()
	rootPath := t.TempDir()
	root, err := s.CreateWorkspaceRoot(ctx, "owner", group.ID, "concurrent replace guard", rootPath)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(ctx, "owner", group.ID, "", taskSpec(root.ID, "result.txt", "execute", ""))
	if err != nil {
		t.Fatal(err)
	}
	groupSend(t, s, group.MainConversationID, "concurrent-replace-root", "write", agents[0].ID)
	run := claimed(t, s)
	object(t, callTool(s, run, "claim", "claim_task", map[string]any{"task_id": task.ID}))
	moved := rootPath + "-moved"
	t.Cleanup(func() {
		_ = os.RemoveAll(rootPath)
		_ = os.RemoveAll(moved)
	})
	type replacement struct {
		moved bool
		err   error
	}
	replaced := make(chan replacement, 1)
	go func() {
		if err := os.Rename(rootPath, moved); err != nil {
			replaced <- replacement{err: err}
			return
		}
		if err := os.Mkdir(rootPath, 0700); err != nil {
			replaced <- replacement{moved: true, err: err}
			return
		}
		replaced <- replacement{moved: true}
	}()
	result := callTool(s, run, "concurrent-replace-write", "write_resource", map[string]any{"task_id": task.ID, "content": "race"})
	attempt := <-replaced
	t.Logf("concurrent replacement moved=%t rename_or_mkdir_error=%v write_error=%q", attempt.moved, attempt.err, result.Error)
	if !attempt.moved {
		if !errors.Is(attempt.err, windows.ERROR_SHARING_VIOLATION) {
			t.Fatalf("concurrent replacement failed for an unexpected reason: %v", attempt.err)
		}
		return
	}
	if attempt.err != nil {
		t.Fatal(attempt.err)
	}
	if _, err = os.Stat(filepath.Join(rootPath, "result.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("concurrent replacement root received output: %v", err)
	}
}
