package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"groupbot/internal/storage"
)

func TestNativeTaskCapabilityOwnerAssignmentEvidenceAndRecovery(t *testing.T) {
	f := setupNativeReferences(t)
	ctx := t.Context()
	p, err := f.store.SaveNativeProfile(ctx, owner, "", 0, storage.NativeProfile{Name: "Tasks", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := f.store.CreateNativeAgent(ctx, owner, "Worker", "", p.ID, p.Generation)
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.store.CreateNativeAgent(ctx, owner, "Other", "", p.ID, p.Generation)
	if err != nil {
		t.Fatal(err)
	}
	g, err := f.store.CreateNativeGroup(ctx, owner, "Task group", []string{agent.ID, other.ID})
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := f.store.CreateNativeGroup(ctx, owner, "Foreign", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	create := func(groupID, assigned, title string, depends []string, check string) storage.Task {
		t.Helper()
		code, data := f.request(t, "POST", "/api/v1/groups/"+groupID+"/tasks", map[string]any{"title": title, "work_type": "document", "target": title, "target_version": "1", "lane": "execute", "native_agent_id": assigned, "required_check": check, "depends_on": depends}, "")
		if code != 201 {
			t.Fatalf("task %d %s", code, data)
		}
		return decodeInto[storage.Task](t, data)
	}
	task := create(g.ID, agent.ID, "manifest", nil, "utf8-json-syntax/v1")
	next := create(g.ID, agent.ID, "successor", []string{task.ID}, "")
	unassigned := create(g.ID, "", "unassigned", nil, "")
	wrong := create(g.ID, other.ID, "other member", nil, "")
	outside := create(foreign.ID, agent.ID, "foreign task", nil, "")
	if _, _, _, err = f.store.SendMessage(ctx, owner, g.MainConversationID, "native-task", "Do assigned work", []string{agent.ID}); err != nil {
		t.Fatal(err)
	}
	run, err := f.store.ClaimAvailable(ctx, storage.ClaimLimits{Native: true})
	if err != nil {
		t.Fatal(err)
	}
	credential, revoke, err := f.service.IssueNativeCapability(run)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	call := func(token, id, op string, args any, want int) json.RawMessage {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"operation_id": id, "operation": op, "arguments": args})
		req, err := http.NewRequestWithContext(ctx, "POST", f.server.URL+"/api/v1/native/collaboration", bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := f.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body json.RawMessage
		if err = json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Fatalf("%s %d %s", op, resp.StatusCode, body)
		}
		return body
	}
	denied := func(id, op string, args any, code string) {
		t.Helper()
		body := call(credential, id, op, args, 200)
		if !strings.Contains(string(body), code) {
			t.Fatalf("denial %s: %s", id, body)
		}
	}
	call(testToken, "owner", "list_tasks", map[string]any{}, 401)
	listed := call(credential, "list", "list_tasks", map[string]any{}, 200)
	if !bytes.Contains(listed, []byte(task.ID)) || bytes.Contains(listed, []byte(outside.ID)) {
		t.Fatalf("task list crossed scope: %s", listed)
	}
	for _, tc := range []struct{ id, taskID, code string }{{"not-granted", unassigned.ID, "task_not_authorized"}, {"other", wrong.ID, "task_not_authorized"}, {"foreign", outside.ID, "task_not_found"}, {"dependency", next.ID, "task_blocked"}} {
		denied(tc.id, "claim_task", map[string]any{"task_id": tc.taskID}, tc.code)
	}
	first := call(credential, "claim", "claim_task", map[string]any{"task_id": task.ID}, 200)
	again := call(credential, "claim", "claim_task", map[string]any{"task_id": task.ID}, 200)
	if !bytes.Equal(first, again) {
		t.Fatal("claim replay changed")
	}
	call(credential, "claim", "claim_task", map[string]any{"task_id": next.ID}, 409)
	denied("self-report", "update_task", map[string]any{"task_id": task.ID, "action": "complete", "note": "done"}, "task_verified_artifact_required")
	denied("forge-identity", "register_artifact", map[string]any{"task_id": task.ID, "agent_id": other.ID}, "invalid_tool_arguments")
	args := map[string]any{"task_id": task.ID, "kind": "document", "title": "manifest", "summary": "claimed valid", "content_hash": fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("{}")))}
	a := decodeInto[storage.Artifact](t, call(credential, "artifact", "register_artifact", args, 200))
	again = call(credential, "artifact", "register_artifact", args, 200)
	if decodeInto[storage.Artifact](t, again).ID != a.ID {
		t.Fatal("artifact duplicated")
	}
	if _, err = f.store.CheckArtifactJSON(ctx, owner, a.ID, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	completed := call(credential, "complete", "update_task", map[string]any{"task_id": task.ID, "action": "complete", "note": "verified"}, 200)
	if got := decodeInto[storage.Task](t, completed); got.Status != "completed" || got.CompletionRunID != run.ID {
		t.Fatalf("completion %+v", got)
	}
	jobs, err := f.store.Jobs(ctx, owner, g.ID)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("unreviewed artifact woke successor %+v %v", jobs, err)
	}
	if _, err = f.store.ReviewArtifact(ctx, owner, a.ID, "approve", "Owner verified JSON evidence", 1); err != nil {
		t.Fatalf("approve artifact: %v", err)
	}
	jobs, err = f.store.Jobs(ctx, owner, g.ID)
	if err != nil || len(jobs) != 1 || jobs[0].TaskID != next.ID {
		t.Fatalf("approved artifact did not queue successor %+v %v", jobs, err)
	}
	if _, err = f.store.ClaimJob(ctx, "fixture", time.Minute); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("unauthorized native dispatch %v", err)
	}
	call(credential, "next", "claim_task", map[string]any{"task_id": next.ID}, 200)
	// A lost execution remains quarantined. Human reset must not clear that uncertainty.
	if err = f.store.CompleteNative(ctx, run, storage.NativeOutcome{Code: "fixture-unknown"}); err != nil {
		t.Fatal(err)
	}
	got, err := f.store.Task(ctx, owner, next.ID)
	if err != nil || got.Status != "needs_review" {
		t.Fatalf("open task not surfaced %+v %v", got, err)
	}
	if _, err = f.store.ResolveTask(ctx, owner, next.ID, "reset"); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("unsafe reset %v", err)
	}
	if _, err = f.store.NativeCollaboration(ctx, run.ID, run.SessionID, run.AgentID, g.ID, run.NativeFence, "list_tasks", "late", json.RawMessage(`{}`)); !errors.Is(err, storage.ErrInactive) {
		t.Fatalf("late capability %v", err)
	}
	revoke()
	call(credential, "revoked", "list_tasks", map[string]any{}, 401)
}
