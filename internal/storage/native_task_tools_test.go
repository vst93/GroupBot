package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestNativeTaskWritesFencePauseGrantAndAtomicReplay(t *testing.T) {
	s, p, a, _ := nativeFixture(t)
	ctx := t.Context()
	g, err := s.CreateNativeGroup(ctx, "owner", "Native tasks", []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	spec := TaskSpec{Title: "Metadata task", WorkType: "document", Target: "manifest", TargetVersion: "1", Lane: "execute", NativeAgentID: a.ID}
	foreign, err := s.CreateNativeAgent(ctx, "owner", "Not a member", "", p.ID, p.Generation)
	if err != nil {
		t.Fatal(err)
	}
	bad := spec
	bad.NativeAgentID = foreign.ID
	if _, err = s.CreateTask(ctx, "owner", g.ID, "", bad); !errors.Is(err, ErrConflict) {
		t.Fatalf("foreign assignee %v", err)
	}
	root, err := s.CreateWorkspaceRoot(ctx, "owner", g.ID, "Write scope", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bad = spec
	bad.WorkspaceRootID = root.ID
	bad.ResourcePath = "result.txt"
	if _, err = s.CreateTask(ctx, "owner", g.ID, "", bad); !errors.Is(err, ErrConflict) {
		t.Fatalf("workspace grant %v", err)
	}
	task, err := s.CreateTask(ctx, "owner", g.ID, "", spec)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = s.SendMessage(ctx, "owner", g.MainConversationID, "attempt", "work", []string{a.ID}); err != nil {
		t.Fatal(err)
	}
	run := claimNative(t, s)
	if _, err = s.NativeInput(ctx, run); err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(fmt.Sprintf(`{"task_id":%q}`, task.ID))
	call := func(id, operation string, args json.RawMessage) (json.RawMessage, error) {
		return s.NativeCollaboration(ctx, run.ID, run.SessionID, run.AgentID, run.GroupID, run.NativeFence, operation, id, args)
	}
	if _, err = s.db.Exec("UPDATE native_sessions SET execution_fence=execution_fence+1 WHERE session_id=?", run.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err = call("old-fence", "claim_task", raw); !errors.Is(err, ErrInactive) {
		t.Fatalf("outdated fence %v", err)
	}
	if _, err = s.db.Exec("UPDATE native_sessions SET execution_fence=execution_fence-1 WHERE session_id=?", run.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("UPDATE groups SET execution_state='paused' WHERE id=?", g.ID); err != nil {
		t.Fatal(err)
	}
	if result, e := call("paused", "claim_task", raw); e != nil || !strings.Contains(string(result), "task_scope_inactive") {
		t.Fatalf("pause %s %v", result, e)
	}
	if _, err = s.db.Exec("UPDATE groups SET execution_state='running' WHERE id=?", g.ID); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			result, e := call("claim-once", "claim_task", raw)
			if e != nil || !strings.Contains(string(result), `"status":"claimed"`) {
				t.Errorf("claim %s %v", result, e)
			}
		})
	}
	wg.Wait()
	var count int
	if err = s.db.QueryRow("SELECT count(*) FROM events WHERE conversation_id=? AND type='task.claimed'", g.MainConversationID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("claim events %d %v", count, err)
	}
	// Failed late validation must roll back any work performed by the reused helper.
	if result, e := call("bad-release", "update_task", json.RawMessage(fmt.Sprintf(`{"task_id":%q,"action":"release","extra":true}`, task.ID))); e != nil || !strings.Contains(string(result), "invalid_tool_arguments") {
		t.Fatalf("invalid update %s %v", result, e)
	}
	if err = s.NativeDeliverySubmitted(ctx, run, "fixture-native"); err != nil {
		t.Fatal(err)
	}
	if err = s.NativeDeliveryAccepted(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err = s.CompleteNative(ctx, run, NativeOutcome{Text: "Needs review", Stopped: true, Settled: true, Persisted: true}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Task(ctx, "owner", task.ID)
	if err != nil || got.Status != "needs_review" {
		t.Fatalf("unfinished claim %+v %v", got, err)
	}
	inbox, err := s.HumanInbox(ctx, "owner")
	if err != nil || len(inbox) != 1 || inbox[0].ID != task.ID {
		t.Fatalf("human inbox %+v %v", inbox, err)
	}
	if _, err = s.ResolveTask(ctx, "owner", task.ID, "reset"); err != nil {
		t.Fatalf("settled reset %v", err)
	}
	if _, err = call("claim-once", "claim_task", raw); !errors.Is(err, ErrInactive) {
		t.Fatalf("closed replay %v", err)
	}
	legacy, err := Open(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	if _, err = legacy.CreateTask(ctx, "owner", g.ID, "", spec); !errors.Is(err, ErrConflict) {
		t.Fatalf("legacy grant %v", err)
	}
}
