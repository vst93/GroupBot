package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	runtime "runtime"
	"sync"
	"testing"

	runtimepkg "groupbot/internal/runtime"
)

func taskSpec(root, path, lane, variant string) TaskSpec {
	return TaskSpec{Title: "Implement exact change", WorkType: "code-change", Target: "component/auth", TargetVersion: "git:abc123", Lane: lane, Variant: variant, WorkspaceRootID: root, ResourcePath: path}
}
func TestExactTaskFingerprintConcurrentClaimAndIndependentReview(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	dir := t.TempDir()
	root, err := s.CreateWorkspaceRoot(ctx, "owner", g.ID, "work", dir)
	if err != nil {
		t.Fatal(err)
	}
	execute, err := s.CreateTask(ctx, "owner", g.ID, "", taskSpec(root.ID, "result.txt", "execute", ""))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateTask(ctx, "owner", g.ID, "", taskSpec(root.ID, "result.txt", "execute", "")); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate exact work admitted: %v", err)
	}
	review, err := s.CreateTask(ctx, "owner", g.ID, "", taskSpec(root.ID, "result.txt", "review", ""))
	if err != nil || review.Fingerprint == execute.Fingerprint {
		t.Fatalf("independent review deduplicated: %+v %v", review, err)
	}
	if _, err = s.CreateTask(ctx, "owner", g.ID, "", taskSpec(root.ID, "result.txt", "experiment", "")); !errors.Is(err, ErrConflict) {
		t.Fatal("experiment without explicit variant admitted")
	}
	experiment, err := s.CreateTask(ctx, "owner", g.ID, "", taskSpec(root.ID, "result.txt", "experiment", "repeat-a"))
	if err != nil {
		t.Fatal(err)
	}
	experiment2, err := s.CreateTask(ctx, "owner", g.ID, "", taskSpec(root.ID, "result.txt", "experiment", "repeat-b"))
	if err != nil || experiment.Fingerprint == experiment2.Fingerprint {
		t.Fatal("explicit repeated experiment deduplicated")
	}
	runs := groupSend(t, s, g.MainConversationID, "claimants", "Claim", agents[0].ID, agents[1].ID)
	first := claimed(t, s)
	second := claimed(t, s)
	var wg sync.WaitGroup
	results := make(chan struct {
		agent  string
		result runtimepkg.ToolResult
	}, 2)
	for _, pair := range []struct {
		run  Run
		call string
	}{{first, "claim-a"}, {second, "claim-b"}} {
		wg.Go(func() {
			results <- struct {
				agent  string
				result runtimepkg.ToolResult
			}{pair.run.AgentID, callTool(s, pair.run, pair.call, "claim_task", map[string]any{"task_id": execute.ID})}
		})
	}
	wg.Wait()
	close(results)
	winner := ""
	for item := range results {
		if item.result.Error == "" {
			winner = item.agent
		} else if item.result.Error != "task_unavailable" {
			t.Fatalf("unexpected loser: %+v", item.result)
		}
	}
	if winner == "" {
		t.Fatal("no claim winner")
	}
	task, err := s.Task(ctx, "owner", execute.ID)
	if err != nil || task.Status != "claimed" || task.ClaimedBy != winner {
		t.Fatalf("claim not durable: %+v %v", task, err)
	}
	var count int
	if err = s.db.QueryRow("SELECT count(*) FROM resource_locks WHERE task_id=?", execute.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("lock missing %d %v", count, err)
	}
	if err = s.SetMember(ctx, "owner", g.ID, winner, false); !errors.Is(err, ErrConflict) {
		t.Fatal("claimed worker removed")
	}
	if err = s.ArchiveAgent(ctx, "owner", winner); !errors.Is(err, ErrConflict) {
		t.Fatal("claimed worker archived")
	}
	if _, err = s.Cancel(ctx, "owner", task.ClaimRunID); err != nil {
		t.Fatal(err)
	}
	task, err = s.Task(ctx, "owner", execute.ID)
	if err != nil || task.Status != "needs_review" {
		t.Fatalf("cancelled claim was not held for review: %+v %v", task, err)
	}
	if _, err = s.ResolveTask(ctx, "owner", task.ID, "reset"); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow("SELECT count(*) FROM resource_locks WHERE task_id=?", execute.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("resolved lock retained %d %v", count, err)
	}
	_ = runs
}
func TestTaskUpdatesRejectStaleRunAfterReclaim(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	root, err := s.CreateWorkspaceRoot(ctx, "owner", g.ID, "reclaimed workspace", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(ctx, "owner", g.ID, "", taskSpec(root.ID, "result.txt", "execute", ""))
	if err != nil {
		t.Fatal(err)
	}
	groupSend(t, s, g.MainConversationID, "stale-task-first", "Claim the task", agents[0].ID)
	first := claimed(t, s)
	object(t, callTool(s, first, "claim-first", "claim_task", map[string]any{"task_id": task.ID}))
	object(t, callTool(s, first, "release-first", "update_task", map[string]any{"task_id": task.ID, "action": "release"}))

	// Keep both Runs active for the same Agent in distinct Sessions so that
	// neither the outer Run-state gate nor the Agent check can mask this test.
	thread, err := s.CreateThread(ctx, "owner", g.ID, "Reassigned work")
	if err != nil {
		t.Fatal(err)
	}
	groupSend(t, s, thread.ID, "stale-task-second", "Reclaim the task", agents[0].ID)
	second := claimed(t, s)
	if first.AgentID != second.AgentID || first.SessionID == second.SessionID || first.ID == second.ID {
		t.Fatal("expected the same Agent in two different Runs and Sessions")
	}
	object(t, callTool(s, second, "claim-second", "claim_task", map[string]any{"task_id": task.ID}))
	before, err := s.Task(ctx, "owner", task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"complete", "release"} {
		if result := callTool(s, first, "stale-"+action, "update_task", map[string]any{"task_id": task.ID, "action": action, "note": "Stale attempt"}); result.Error != "task_denied" {
			t.Fatalf("stale Run %s accepted: %+v", action, result)
		}
		after, err := s.Task(ctx, "owner", task.ID)
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("stale %s changed Task: %+v %v", action, after, err)
		}
		var lockRun string
		if err = s.db.QueryRowContext(ctx, "SELECT claim_run_id FROM resource_locks WHERE task_id=?", task.ID).Scan(&lockRun); err != nil || lockRun != second.ID {
			t.Fatalf("stale %s changed current resource lock: %q %v", action, lockRun, err)
		}
	}
	object(t, callTool(s, second, "complete-second", "update_task", map[string]any{"task_id": task.ID, "action": "complete", "note": "Current attempt completed"}))
	completed, err := s.Task(ctx, "owner", task.ID)
	if err != nil || completed.Status != "completed" || completed.CompletionRunID != second.ID {
		t.Fatalf("current Run completion: %+v %v", completed, err)
	}
}

func TestResourceLockUsesCanonicalPhysicalPathAndReviewDoesNotLock(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	dir := t.TempDir()
	nested := filepath.Join(dir, "nested")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	outer, err := s.CreateWorkspaceRoot(ctx, "owner", g.ID, "outer", dir)
	if err != nil {
		t.Fatal(err)
	}
	inner, err := s.CreateWorkspaceRoot(ctx, "owner", g.ID, "inner", nested)
	if err != nil {
		t.Fatal(err)
	}
	firstTask, err := s.CreateTask(ctx, "owner", g.ID, "", taskSpec(outer.ID, "nested/shared.txt", "execute", ""))
	if err != nil {
		t.Fatal(err)
	}
	otherSpec := taskSpec(inner.ID, "shared.txt", "execute", "")
	if _, err = s.CreateTask(ctx, "owner", g.ID, "", otherSpec); !errors.Is(err, ErrConflict) {
		t.Fatalf("physical resource alias bypassed exact fingerprint: %v", err)
	}
	otherSpec.WorkType = "format"
	secondTask, err := s.CreateTask(ctx, "owner", g.ID, "", otherSpec)
	if err != nil {
		t.Fatal(err)
	}
	reviewSpec := taskSpec(inner.ID, "shared.txt", "review", "")
	reviewSpec.WorkType = "security-review"
	review, err := s.CreateTask(ctx, "owner", g.ID, "", reviewSpec)
	if err != nil {
		t.Fatal(err)
	}
	groupSend(t, s, g.MainConversationID, "workers", "work", agents[0].ID, agents[1].ID, agents[2].ID)
	a := claimed(t, s)
	b := claimed(t, s)
	c := claimed(t, s)
	object(t, callTool(s, a, "claim-first", "claim_task", map[string]any{"task_id": firstTask.ID}))
	if got := callTool(s, b, "claim-second", "claim_task", map[string]any{"task_id": secondTask.ID}); got.Error != "resource_locked" {
		t.Fatalf("alias bypassed lock: %+v", got)
	}
	object(t, callTool(s, c, "claim-review", "claim_task", map[string]any{"task_id": review.ID}))
	otherGroup, err := s.CreateGroup(ctx, "owner", "Other group", []string{agents[3].ID})
	if err != nil {
		t.Fatal(err)
	}
	otherRoot, err := s.CreateWorkspaceRoot(ctx, "owner", otherGroup.ID, "same physical root", dir)
	if err != nil {
		t.Fatal(err)
	}
	crossSpec := taskSpec(otherRoot.ID, "nested/shared.txt", "execute", "")
	crossSpec.WorkType = "cross-group-change"
	crossTask, err := s.CreateTask(ctx, "owner", otherGroup.ID, "", crossSpec)
	if err != nil {
		t.Fatal(err)
	}
	groupSend(t, s, otherGroup.MainConversationID, "cross-group", "work", agents[3].ID)
	crossRun := claimed(t, s)
	if got := callTool(s, crossRun, "cross-claim", "claim_task", map[string]any{"task_id": crossTask.ID}); got.Error != "resource_locked" {
		t.Fatalf("cross-group alias bypassed lock: %+v", got)
	}
	var locks int
	if err = s.db.QueryRow("SELECT count(*) FROM resource_locks").Scan(&locks); err != nil || locks != 1 {
		t.Fatalf("review acquired write lock %d %v", locks, err)
	}
	if got := callTool(s, c, "review-write", "write_resource", map[string]any{"task_id": review.ID, "content": "bad"}); got.Error != "task_denied" {
		t.Fatalf("review wrote resource: %+v", got)
	}
	object(t, callTool(s, a, "write", "write_resource", map[string]any{"task_id": firstTask.ID, "content": "atomic content"}))
	finalPath := filepath.Join(nested, "shared.txt")
	body, err := os.ReadFile(finalPath)
	if err != nil || string(body) != "atomic content" {
		t.Fatalf("write missing %q %v", body, err)
	}
	info, err := os.Stat(finalPath)
	if err != nil {
		t.Fatal(err)
	}
	// Windows FileMode.Perm reports the DOS read/write bits and does not
	// represent the NTFS ACL. Keep the private-mode assertion where the
	// platform exposes POSIX permission bits.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("unsafe file mode %v", info.Mode())
	}
	replay := callTool(s, a, "write", "write_resource", map[string]any{"task_id": firstTask.ID, "content": "atomic content"})
	if !replay.Replayed {
		t.Fatalf("write not idempotent: %+v", replay)
	}
	object(t, callTool(s, a, "done", "update_task", map[string]any{"task_id": firstTask.ID, "action": "complete", "note": "wrote expected hash"}))
	object(t, callTool(s, b, "claim-second-new", "claim_task", map[string]any{"task_id": secondTask.ID}))
}
func TestWorkspaceTraversalSymlinkAndCrossOwnerBoundaries(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(dir, "escape")); err != nil {
		t.Fatal(err)
	}
	root, err := s.CreateWorkspaceRoot(ctx, "owner", g.ID, "root", dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateWorkspaceRoot(ctx, "owner", g.ID, "private data", s.privateRoot); !errors.Is(err, ErrConflict) {
		t.Fatal("private service data granted as workspace")
	}
	if _, err = s.CreateWorkspaceRoot(ctx, "owner", g.ID, "private parent", filepath.Dir(s.privateRoot)); !errors.Is(err, ErrConflict) {
		t.Fatal("private service data parent granted as workspace")
	}
	for _, path := range []string{"../outside", "/absolute", "."} {
		if _, err = s.CreateTask(ctx, "owner", g.ID, "", taskSpec(root.ID, path, "execute", "")); !errors.Is(err, ErrConflict) {
			t.Fatalf("path admitted %q: %v", path, err)
		}
	}
	task, err := s.CreateTask(ctx, "owner", g.ID, "", taskSpec(root.ID, "escape", "execute", ""))
	if err != nil {
		t.Fatal(err)
	}
	groupSend(t, s, g.MainConversationID, "writer", "write", agents[0].ID)
	run := claimed(t, s)
	object(t, callTool(s, run, "claim", "claim_task", map[string]any{"task_id": task.ID}))
	if got := callTool(s, run, "forged", "write_resource", map[string]any{"task_id": task.ID, "content": "bad", "owner_id": "other"}); got.Error != "invalid_tool_arguments" {
		t.Fatalf("identity override accepted: %+v", got)
	}
	if got := callTool(s, run, "write", "write_resource", map[string]any{"task_id": task.ID, "content": "overwrite"}); got.Error != "resource_symlink_rejected" {
		t.Fatalf("symlink followed: %+v", got)
	}
	audit, err := s.ToolAudit(ctx, "owner", run.ID, 0, 100)
	if err != nil || len(audit) != 3 || audit[1].Outcome != "invalid_tool_arguments" || audit[2].Outcome != "resource_symlink_rejected" {
		t.Fatalf("write denial audit missing: %+v %v", audit, err)
	}
	if _, err = os.Stat(filepath.Join(outside, "secret")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("outside file created")
	}
	replaceRoot := t.TempDir()
	replaceGrant, err := s.CreateWorkspaceRoot(ctx, "owner", g.ID, "replace guard", replaceRoot)
	if err != nil {
		t.Fatal(err)
	}
	replaceSpec := taskSpec(replaceGrant.ID, "result.txt", "execute", "")
	replaceSpec.Target = "root-replacement"
	replaceTask, err := s.CreateTask(ctx, "owner", g.ID, "", replaceSpec)
	if err != nil {
		t.Fatal(err)
	}
	object(t, callTool(s, run, "replace-claim", "claim_task", map[string]any{"task_id": replaceTask.ID}))
	moved := replaceRoot + "-moved"
	t.Cleanup(func() { _ = os.RemoveAll(moved) })
	if err = os.Rename(replaceRoot, moved); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(outside, replaceRoot); err != nil {
		t.Fatal(err)
	}
	if got := callTool(s, run, "replace-write", "write_resource", map[string]any{"task_id": replaceTask.ID, "content": "escape"}); got.Error != "resource_root_changed" {
		t.Fatalf("replaced workspace root followed: %+v", got)
	}
	if _, err = os.Stat(filepath.Join(outside, "result.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("replaced root escaped")
	}
	if _, err = s.WorkspaceRoots(ctx, "other", g.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign root visible")
	}
	if _, err = s.Task(ctx, "other", task.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign task visible")
	}
}
func TestPreparedResourceWriteRecoveryRequiresOwnerResolution(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	dir := t.TempDir()
	root, err := s.CreateWorkspaceRoot(ctx, "owner", g.ID, "root", dir)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(ctx, "owner", g.ID, "", taskSpec(root.ID, "result.txt", "execute", ""))
	if err != nil {
		t.Fatal(err)
	}
	groupSend(t, s, g.MainConversationID, "run", "work", agents[0].ID)
	run := claimed(t, s)
	object(t, callTool(s, run, "claim", "claim_task", map[string]any{"task_id": task.ID}))
	temporary := ".result.txt.groupbot-abandoned.tmp"
	if err = os.WriteFile(filepath.Join(dir, temporary), []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("INSERT INTO resource_writes(id,task_id,run_id,call_hash,resource_key,final_path,temp_path,content_hash,status,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)", id(), task.ID, run.ID, "call", filepath.Join(dir, "result.txt"), "result.txt", temporary, "hash", "prepared", now()); err != nil {
		t.Fatal(err)
	}
	if err = s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	current, err := s.Task(ctx, "owner", task.ID)
	if err != nil || current.Status != "needs_review" {
		t.Fatalf("unknown write not held: %+v %v", current, err)
	}
	if _, err = os.Stat(filepath.Join(dir, temporary)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("abandoned temp not removed")
	}
	if got := callTool(s, run, "retry", "write_resource", map[string]any{"task_id": task.ID, "content": "retry"}); got.Error != "tool_denied" {
		t.Fatalf("interrupted run retained write: %+v", got)
	}
	reset, err := s.ResolveTask(ctx, "owner", task.ID, "reset")
	if err != nil || reset.Status != "pending" {
		t.Fatalf("owner could not resolve: %+v %v", reset, err)
	}
}
