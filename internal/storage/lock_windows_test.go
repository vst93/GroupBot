//go:build windows

package storage

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/windows"

	runtimepkg "groupbot/internal/runtime"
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

func TestWindowsConcurrentAliasClaimsHaveSingleOwnerAndRelease(t *testing.T) {
	s, group, agents := groupFixture(t)
	ctx := t.Context()
	rootPath := t.TempDir()
	nestedPath := filepath.Join(rootPath, "nested")
	if err := os.Mkdir(nestedPath, 0700); err != nil {
		t.Fatal(err)
	}
	outer, err := s.CreateWorkspaceRoot(ctx, "owner", group.ID, "outer alias", rootPath)
	if err != nil {
		t.Fatal(err)
	}
	inner, err := s.CreateWorkspaceRoot(ctx, "owner", group.ID, "inner alias", nestedPath)
	if err != nil {
		t.Fatal(err)
	}
	firstSpec := taskSpec(outer.ID, "nested/shared.txt", "execute", "")
	first, err := s.CreateTask(ctx, "owner", group.ID, "", firstSpec)
	if err != nil {
		t.Fatal(err)
	}
	secondSpec := taskSpec(inner.ID, "shared.txt", "execute", "")
	secondSpec.WorkType = "format"
	second, err := s.CreateTask(ctx, "owner", group.ID, "", secondSpec)
	if err != nil {
		t.Fatal(err)
	}
	groupSend(t, s, group.MainConversationID, "alias-owners", "claim aliased work", agents[0].ID, agents[1].ID)
	firstRun := claimed(t, s)
	secondRun := claimed(t, s)
	type claimResult struct {
		run    Run
		task   Task
		result runtimepkg.ToolResult
	}
	results := make(chan claimResult, 2)
	var wg sync.WaitGroup
	for _, pair := range []struct {
		run  Run
		task Task
		call string
	}{{firstRun, first, "alias-claim-first"}, {secondRun, second, "alias-claim-second"}} {
		pair := pair
		wg.Go(func() {
			results <- claimResult{run: pair.run, task: pair.task, result: callTool(s, pair.run, pair.call, "claim_task", map[string]any{"task_id": pair.task.ID})}
		})
	}
	wg.Wait()
	close(results)
	var winner, loser claimResult
	for item := range results {
		if item.result.Error == "" {
			if winner.run.ID != "" {
				t.Fatal("two concurrent alias claims succeeded")
			}
			winner = item
		} else if item.result.Error == "resource_locked" {
			loser = item
		} else {
			t.Fatalf("unexpected concurrent alias claim result: %+v", item.result)
		}
	}
	if winner.run.ID == "" || loser.run.ID == "" {
		t.Fatalf("expected one alias owner and one blocked claimant: winner=%q loser=%q", winner.run.ID, loser.run.ID)
	}
	var lockCount int
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM resource_locks").Scan(&lockCount); err != nil || lockCount != 1 {
		t.Fatalf("concurrent alias claims left %d locks: %v", lockCount, err)
	}
	object(t, callTool(s, winner.run, "release-alias-owner", "update_task", map[string]any{"task_id": winner.task.ID, "action": "release", "note": "release aliased resource"}))
	object(t, callTool(s, loser.run, "claim-after-release", "claim_task", map[string]any{"task_id": loser.task.ID}))
	object(t, callTool(s, loser.run, "write-after-release", "write_resource", map[string]any{"task_id": loser.task.ID, "content": "released owner"}))
	writtenPath := filepath.Join(rootPath, "nested", "shared.txt")
	if loser.task.WorkspaceRootID == inner.ID {
		writtenPath = filepath.Join(nestedPath, "shared.txt")
	}
	body, err := os.ReadFile(writtenPath)
	if err != nil || string(body) != "released owner" {
		t.Fatalf("released alias owner did not write expected content %q: %v", body, err)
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
