package storage

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestGoalArtifactAndApprovalEvidenceClosure(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	goal, err := s.CreateGoal(ctx, "owner", g.ID, GoalSpec{Title: "Release", Objective: "Deliver reviewed change", AcceptanceCriteria: []string{"artifact is reviewed"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(ctx, "owner", g.ID, "", TaskSpec{Title: "Implement and test", WorkType: "implementation", Target: "release", TargetVersion: "v1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, runs, _, err := s.SendMessage(ctx, "owner", g.MainConversationID, "artifact-work", "Implement the goal task", []string{agents[0].ID})
	if err != nil || len(runs) != 1 {
		t.Fatalf("enqueue task run: %d %v", len(runs), err)
	}
	run, err := s.Claim(ctx)
	if err != nil || run.ID != runs[0].ID {
		t.Fatalf("claim run: %+v %v", run, err)
	}
	object(t, callTool(s, run, "claim-task", "claim_task", map[string]any{"task_id": task.ID}))
	if got := callTool(s, run, "complete-without-artifact", "update_task", map[string]any{"task_id": task.ID, "action": "complete", "note": "Done"}); got.Error != "task_artifact_required" {
		t.Fatalf("goal task completed without artifact: %+v", got)
	}
	artifact := object(t, callTool(s, run, "register-artifact", "register_artifact", map[string]any{"task_id": task.ID, "kind": "test-report", "title": "Unit test report", "summary": "Executed targeted tests; report is a reference for owner review.", "uri": "evidence://run/test-report", "version": "git:abc123", "content_hash": "sha256:example"}))
	artifactID, _ := artifact["id"].(string)
	if artifactID == "" {
		t.Fatalf("artifact missing ID: %v", artifact)
	}
	approval := object(t, callTool(s, run, "request-approval", "request_approval", map[string]any{"action": "publish-release", "rationale": "Request owner authorization before publishing", "arguments": map[string]any{"channel": "stable", "version": "1.0"}}))
	approvalID, _ := approval["id"].(string)
	if approvalID == "" || approval["status"] != "pending" {
		t.Fatalf("approval not pending: %v", approval)
	}
	if got := callTool(s, run, "approval-conflict", "request_approval", map[string]any{"action": "publish-release", "rationale": "Same exact proposal", "arguments": map[string]any{"version": "1.0", "channel": "stable"}}); got.Error != "approval_storage_error" {
		t.Fatalf("duplicate approval not idempotency conflict: %+v", got)
	}
	object(t, callTool(s, run, "complete-with-artifact", "update_task", map[string]any{"task_id": task.ID, "action": "complete", "note": "Implementation complete; artifact awaits independent owner review."}))
	if _, err = s.TransitionGoal(ctx, "owner", goal.ID, "complete", goal.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("goal completed before artifact approval: %v", err)
	}
	artifacts, err := s.Artifacts(ctx, "owner", g.ID)
	if err != nil || len(artifacts) != 1 {
		t.Fatalf("artifact listing: %d %v", len(artifacts), err)
	}
	if _, err = s.ReviewArtifact(ctx, "owner", artifactID, "approve", "Evidence inspected by owner", 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("artifact review accepted stale revision: %v", err)
	}
	approvedArtifact, err := s.ReviewArtifact(ctx, "owner", artifactID, "approve", "Evidence inspected by owner", 1)
	if err != nil || approvedArtifact.Status != "approved" {
		t.Fatalf("approve artifact: %+v %v", approvedArtifact, err)
	}
	requests, err := s.Approvals(ctx, "owner", g.ID)
	if err != nil || len(requests) != 1 {
		t.Fatalf("approval listing: %d %v", len(requests), err)
	}
	if string(requests[0].Arguments) != `{"channel":"stable","version":"1.0"}` {
		t.Fatalf("arguments not canonicalized: %s", requests[0].Arguments)
	}
	approvedRequest, err := s.ReviewApproval(ctx, "owner", approvalID, "approve", "Authorized; action still requires separate execution", 1)
	if err != nil || approvedRequest.Status != "approved" {
		t.Fatalf("review approval request: %+v %v", approvedRequest, err)
	}
	if _, err = s.ReviewApproval(ctx, "owner", approvalID, "reject", "second decision", 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("approval decision was mutable: %v", err)
	}
	if err = s.Fail(ctx, run, "test_finished"); err != nil {
		t.Fatal(err)
	}
	completed, err := s.TransitionGoal(ctx, "owner", goal.ID, "complete", goal.Revision)
	if err != nil || completed.Status != "completed" {
		t.Fatalf("complete evidence-backed goal: %+v %v", completed, err)
	}
	// Approval is a decision record, not a capability grant or an action executor.
	var count int
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM approval_requests WHERE status='approved'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("approval record missing: %d %v", count, err)
	}
	encoded, err := json.Marshal(approvedRequest)
	if err != nil || len(encoded) == 0 {
		t.Fatalf("serialize approval: %v", err)
	}
}

func TestRejectedGoalArtifactAllowsOwnerToResetCompletedTask(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	goal, err := s.CreateGoal(ctx, "owner", g.ID, GoalSpec{Title: "goal", Objective: "rework rejected evidence", AcceptanceCriteria: []string{"approved artifact"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(ctx, "owner", g.ID, "", TaskSpec{Title: "produce evidence", WorkType: "test", Target: "goal", TargetVersion: "v1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, runs, _, err := s.SendMessage(ctx, "owner", g.MainConversationID, "rejected-artifact", "Execute task", []string{agents[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := callTool(s, run, "claim", "claim_task", map[string]any{"task_id": task.ID}); got.Error != "" {
		t.Fatal(got.Error)
	}
	artifact := object(t, callTool(s, run, "artifact", "register_artifact", map[string]any{"task_id": task.ID, "kind": "test", "title": "Failed evidence", "summary": "Owner needs stronger evidence."}))
	if got := callTool(s, run, "complete", "update_task", map[string]any{"task_id": task.ID, "action": "complete", "note": "Submitted evidence."}); got.Error != "" {
		t.Fatal(got.Error)
	}
	if err = s.Fail(ctx, run, "done"); err != nil {
		t.Fatal(err)
	}
	artifactID := artifact["id"].(string)
	if _, err = s.ReviewArtifact(ctx, "owner", artifactID, "reject", "Evidence lacks required coverage", 1); err != nil {
		t.Fatal(err)
	}
	reset, err := s.ResolveTask(ctx, "owner", task.ID, "reset")
	if err != nil || reset.Status != "pending" || reset.ResultNote != "" {
		t.Fatalf("reset rejected task: %+v %v", reset, err)
	}
	if len(runs) != 1 {
		t.Fatalf("expected one run: %d", len(runs))
	}
}

func TestGoalCompletionRequiresArtifactApprovedForLatestTaskAttempt(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	goal, err := s.CreateGoal(ctx, "owner", g.ID, GoalSpec{Title: "goal", Objective: "bind approval to attempt", AcceptanceCriteria: []string{"latest artifact approved"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(ctx, "owner", g.ID, "", TaskSpec{Title: "work", WorkType: "test", Target: "attempt", TargetVersion: "v1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}

	_, runs, _, err := s.SendMessage(ctx, "owner", g.MainConversationID, "attempt-one", "first attempt", []string{agents[0].ID})
	if err != nil || len(runs) != 1 {
		t.Fatalf("first run: %d %v", len(runs), err)
	}
	first, err := s.Claim(ctx)
	if err != nil || first.ID != runs[0].ID {
		t.Fatalf("claim first run: %+v %v", first, err)
	}
	if got := callTool(s, first, "claim-one", "claim_task", map[string]any{"task_id": task.ID}); got.Error != "" {
		t.Fatal(got.Error)
	}
	approved := object(t, callTool(s, first, "old-approved", "register_artifact", map[string]any{"task_id": task.ID, "kind": "test", "title": "Old approved", "summary": "Evidence from first attempt."}))
	rejected := object(t, callTool(s, first, "old-rejected", "register_artifact", map[string]any{"task_id": task.ID, "kind": "test", "title": "Old rejected", "summary": "Insufficient coverage."}))
	if got := callTool(s, first, "complete-one", "update_task", map[string]any{"task_id": task.ID, "action": "complete", "note": "First attempt submitted."}); got.Error != "" {
		t.Fatal(got.Error)
	}
	if err = s.Fail(ctx, first, "attempt_recorded"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReviewArtifact(ctx, "owner", approved["id"].(string), "approve", "Approved initial evidence", 1); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReviewArtifact(ctx, "owner", rejected["id"].(string), "reject", "More coverage required", 1); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ResolveTask(ctx, "owner", task.ID, "reset"); err != nil {
		t.Fatal(err)
	}

	_, runs, _, err = s.SendMessage(ctx, "owner", g.MainConversationID, "attempt-two", "second attempt", []string{agents[0].ID})
	if err != nil || len(runs) != 1 {
		t.Fatalf("second run: %d %v", len(runs), err)
	}
	second, err := s.Claim(ctx)
	if err != nil || second.ID != runs[0].ID {
		t.Fatalf("claim second run: %+v %v", second, err)
	}
	if got := callTool(s, second, "claim-two", "claim_task", map[string]any{"task_id": task.ID}); got.Error != "" {
		t.Fatal(got.Error)
	}
	latest := object(t, callTool(s, second, "new-artifact", "register_artifact", map[string]any{"task_id": task.ID, "kind": "test", "title": "Current attempt", "summary": "Evidence from the reset attempt."}))
	if got := callTool(s, second, "complete-two", "update_task", map[string]any{"task_id": task.ID, "action": "complete", "note": "Second attempt submitted."}); got.Error != "" {
		t.Fatal(got.Error)
	}
	if err = s.Fail(ctx, second, "attempt_recorded"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.TransitionGoal(ctx, "owner", goal.ID, "complete", goal.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("old approved artifact incorrectly satisfied latest attempt: %v", err)
	}
	if _, err = s.ReviewArtifact(ctx, "owner", latest["id"].(string), "approve", "Current evidence reviewed", 1); err != nil {
		t.Fatal(err)
	}
	if completed, err := s.TransitionGoal(ctx, "owner", goal.ID, "complete", goal.Revision); err != nil || completed.Status != "completed" {
		t.Fatalf("complete with current approved evidence: %+v %v", completed, err)
	}
}
