package api

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestOwnerReviewsArtifactsAndApprovalBeforeGoalCompletion(t *testing.T) {
	f := setup(t, runtime.Mock{})
	agent, _ := f.conversation(t)
	status, body := f.request(t, "POST", "/api/v1/groups", map[string]any{"name": "Evidence group", "member_ids": []string{agent.ID}}, "")
	if status != 201 {
		t.Fatalf("create group: %d %s", status, body)
	}
	group := decodeInto[struct {
		ID   string `json:"id"`
		Main string `json:"main_conversation_id"`
	}](t, body)
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/goals", map[string]any{"title": "Evidence goal", "objective": "Ship reviewed work", "acceptance_criteria": []string{"owner approves test report"}}, "")
	if status != 201 {
		t.Fatalf("create goal: %d %s", status, body)
	}
	goal := decodeInto[struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	}](t, body)
	status, body = f.request(t, "POST", "/api/v1/goals/"+goal.ID+"/transition", map[string]any{"action": "start", "expected_revision": goal.Revision}, "")
	if status != 200 {
		t.Fatalf("start goal: %d %s", status, body)
	}
	goal.Revision++
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/tasks", map[string]any{"title": "Test and report", "work_type": "validation", "target": "release", "target_version": "v1", "lane": "execute", "goal_id": goal.ID}, "")
	if status != 201 {
		t.Fatalf("create goal task: %d %s", status, body)
	}
	task := decodeInto[struct {
		ID string `json:"id"`
	}](t, body)
	f.service.Close()
	_, runs, _, err := f.store.SendMessage(context.Background(), "owner", group.Main, "artifact-run", "Perform the requested task", []string{agent.ID})
	if err != nil || len(runs) != 1 {
		t.Fatalf("create run: %d %v", len(runs), err)
	}
	run, err := f.store.Claim(context.Background())
	if err != nil || run.ID != runs[0].ID {
		t.Fatalf("claim run: %+v %v", run, err)
	}
	tool := func(call, name string, args any) runtime.ToolResult {
		raw, _ := json.Marshal(args)
		return f.store.ExecuteTool(context.Background(), run.ID, runtime.ToolCall{CallID: call, Name: name, Arguments: raw})
	}
	if got := tool("claim", "claim_task", map[string]any{"task_id": task.ID}); got.Error != "" {
		t.Fatalf("claim task: %+v", got)
	}
	artifactResult := tool("artifact", "register_artifact", map[string]any{"task_id": task.ID, "kind": "test-report", "title": "Acceptance tests", "summary": "The integration test command completed; inspect the referenced output.", "uri": "evidence://test"})
	if artifactResult.Error != "" {
		t.Fatalf("register artifact: %+v", artifactResult)
	}
	var artifact struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Revision int64  `json:"revision"`
	}
	if err = json.Unmarshal(artifactResult.Output, &artifact); err != nil {
		t.Fatal(err)
	}
	approvalResult := tool("approval", "request_approval", map[string]any{"action": "publish", "rationale": "Publishing requires owner authorization", "arguments": map[string]any{"channel": "stable"}})
	if approvalResult.Error != "" {
		t.Fatalf("request approval: %+v", approvalResult)
	}
	var approval struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Revision int64  `json:"revision"`
	}
	if err = json.Unmarshal(approvalResult.Output, &approval); err != nil {
		t.Fatal(err)
	}
	if got := tool("complete", "update_task", map[string]any{"task_id": task.ID, "action": "complete", "note": "The result is ready for owner review."}); got.Error != "" {
		t.Fatalf("complete task with evidence: %+v", got)
	}
	if err = f.store.Fail(context.Background(), run, "test_finished"); err != nil {
		t.Fatal(err)
	}
	status, body = f.request(t, "GET", "/api/v1/groups/"+group.ID+"/artifacts", nil, "")
	if status != 200 {
		t.Fatalf("list artifacts: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/artifacts/"+artifact.ID+"/review", map[string]any{"decision": "approve", "note": "Reviewed referenced test evidence", "expected_revision": artifact.Revision}, "")
	if status != 200 {
		t.Fatalf("approve artifact: %d %s", status, body)
	}
	status, body = f.request(t, "GET", "/api/v1/groups/"+group.ID+"/approvals", nil, "")
	if status != 200 {
		t.Fatalf("list approvals: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/approvals/"+approval.ID+"/review", map[string]any{"decision": "approve", "note": "Approved proposal; this does not execute it", "expected_revision": approval.Revision}, "")
	if status != 200 {
		t.Fatalf("review approval: %d %s", status, body)
	}
	approved := decodeInto[storage.ApprovalRequest](t, body)
	status, body = f.request(t, "POST", "/api/v1/approvals/"+approval.ID+"/revoke", map[string]any{"note": "Owner revoked before any external execution", "expected_revision": approved.Revision}, "")
	if status != 200 || !bytes.Contains(body, []byte(`"status":"rejected"`)) {
		t.Fatalf("revoke approval: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/goals/"+goal.ID+"/transition", map[string]any{"action": "complete", "expected_revision": goal.Revision}, "")
	if status != 200 {
		t.Fatalf("complete reviewed goal: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/goals/"+goal.ID+"/transition", map[string]any{"action": "pause", "expected_revision": goal.Revision + 1}, "")
	if status != 409 {
		t.Fatalf("completed goal accepted a later transition: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/goals", map[string]any{"title": "Recover a delivery", "objective": "Make expiry resolution visible", "acceptance_criteria": []string{"fenced reconciliation"}}, "")
	if status != 201 {
		t.Fatalf("create reconcile goal: %d %s", status, body)
	}
	reconcileGoal := decodeInto[struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	}](t, body)
	status, body = f.request(t, "POST", "/api/v1/goals/"+reconcileGoal.ID+"/transition", map[string]any{"action": "start", "expected_revision": reconcileGoal.Revision}, "")
	if status != 200 {
		t.Fatalf("start reconcile goal: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/jobs", map[string]any{"goal_id": reconcileGoal.ID, "agent_id": agent.ID, "event_key": "reconcile-api", "payload": map[string]string{}}, "")
	if status != 201 {
		t.Fatalf("create reconcile job: %d %s", status, body)
	}
	reconcileJob := decodeInto[struct {
		ID string `json:"id"`
	}](t, body)
	leased, err := f.store.ClaimJob(context.Background(), "api-reconcile-test", time.Second)
	if err != nil || leased.ID != reconcileJob.ID {
		t.Fatalf("claim reconcile job: %+v %v", leased, err)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err = f.store.ReapExpiredJobs(context.Background()); err != nil {
		t.Fatal(err)
	}
	status, body = f.request(t, "POST", "/api/v1/jobs/"+reconcileJob.ID+"/resolve", map[string]any{"action": "reconcile", "expected_fence": leased.Fence}, "")
	if status != 200 {
		t.Fatalf("owner reconcile expired dispatch: %d %s", status, body)
	}
	resolved := decodeInto[struct {
		Status string `json:"status"`
	}](t, body)
	if resolved.Status != "queued" {
		t.Fatalf("reconcile did not queue same job: %+v", resolved)
	}
	status, body = f.request(t, "POST", "/api/v1/jobs/"+reconcileJob.ID+"/resolve", map[string]any{"action": "reconcile", "expected_fence": leased.Fence}, "")
	if status != 409 {
		t.Fatalf("stale owner reconcile accepted: %d %s", status, body)
	}
}
