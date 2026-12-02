package storage

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestApprovalRequestsBindActionAndRejectSecretLikeArguments(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	groupSend(t, s, g.MainConversationID, "approval-request", "Please approve the proposal", agents[0].ID)
	run, err := s.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	args := json.RawMessage(`{"channel":"stable","version":"1.0"}`)
	first, err := s.RequestApproval(ctx, "owner", g.ID, run.ID, "publish", "Publish release", args)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.RequestApproval(ctx, "owner", g.ID, run.ID, "delete", "Delete release", args)
	if err != nil {
		t.Fatalf("distinct action collided: %v", err)
	}
	if first.ArgumentsHash == second.ArgumentsHash {
		t.Fatal("action was not bound into approval hash")
	}
	if _, err = s.RequestApproval(ctx, "owner", g.ID, run.ID, "publish", "Equivalent JSON", json.RawMessage(`{"version":"1.0","channel":"stable"}`)); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate canonical proposal accepted: %v", err)
	}
	if _, err = s.RequestApproval(ctx, "owner", g.ID, run.ID, "publish", "Do not persist credentials", json.RawMessage(`{"api_key":"secret-value"}`)); !errors.Is(err, ErrConflict) {
		t.Fatalf("secret-like approval argument accepted: %v", err)
	}
	if _, err = s.ReviewApproval(ctx, "other-owner", first.ID, "approve", "cross-owner", first.Revision); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign owner reviewed approval: %v", err)
	}
	approved, err := s.ReviewApproval(ctx, "owner", first.ID, "approve", "bounded decision only", first.Revision)
	if err != nil || approved.Status != "approved" || approved.Revision != first.Revision+1 {
		t.Fatalf("owner decision was not revision-bound: %+v %v", approved, err)
	}
	if _, err = s.BindApprovalExecution(ctx, "owner", first.ID, run.ID, agents[0].ID, "delete", first.ArgumentsHash); !errors.Is(err, ErrConflict) {
		t.Fatalf("approval action changed during execution: %v", err)
	}
	if _, err = s.BindApprovalExecution(ctx, "owner", first.ID, run.ID, agents[1].ID, "publish", first.ArgumentsHash); !errors.Is(err, ErrConflict) {
		t.Fatalf("approval agent scope changed during execution: %v", err)
	}
	binding, err := s.BindApprovalExecution(ctx, "owner", first.ID, run.ID, agents[0].ID, "publish", first.ArgumentsHash)
	if err != nil || binding.ApprovalID != first.ID || binding.RunID != run.ID || binding.AgentID != agents[0].ID || binding.ExpiresAt == "" {
		t.Fatalf("approved action was not execution-bound: %+v %v", binding, err)
	}
	if _, err = s.BindApprovalExecution(ctx, "owner", first.ID, run.ID, agents[0].ID, "publish", first.ArgumentsHash); !errors.Is(err, ErrConflict) {
		t.Fatalf("approved action was reusable: %v", err)
	}
	if _, err = s.RevokeApproval(ctx, "owner", first.ID, "cannot revoke consumed authorization", first.Revision+1); !errors.Is(err, ErrConflict) {
		t.Fatalf("consumed approval was revoked: %v", err)
	}
	second, err = s.ReviewApproval(ctx, "owner", second.ID, "approve", "second bounded decision", second.Revision)
	if err != nil {
		t.Fatalf("second approval: %v", err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE approval_execution_bindings SET expires_at=? WHERE approval_id=?", "2000-01-01T00:00:00Z", second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.BindApprovalExecution(ctx, "owner", second.ID, run.ID, agents[0].ID, "delete", second.ArgumentsHash); !errors.Is(err, ErrConflict) {
		t.Fatalf("expired approval was executable: %v", err)
	}
	storedApprovals, err := s.Approvals(ctx, "owner", g.ID)
	var storedSecond ApprovalRequest
	for _, item := range storedApprovals {
		if item.ID == second.ID {
			storedSecond = item
		}
	}
	if err != nil || storedSecond.Status != "expired" {
		t.Fatalf("expired approval was not recorded: %+v %v", storedSecond, err)
	}
	third, err := s.RequestApproval(ctx, "owner", g.ID, run.ID, "publish", "Revocable proposal", json.RawMessage(`{"channel":"canary"}`))
	if err != nil {
		t.Fatal(err)
	}
	third, err = s.ReviewApproval(ctx, "owner", third.ID, "approve", "approve then revoke", third.Revision)
	if err != nil {
		t.Fatal(err)
	}
	third, err = s.RevokeApproval(ctx, "owner", third.ID, "scope changed", third.Revision)
	if err != nil || third.Status != "rejected" {
		t.Fatalf("approved action was not revocable: %+v %v", third, err)
	}
	if _, err = s.BindApprovalExecution(ctx, "owner", third.ID, run.ID, agents[0].ID, "publish", third.ArgumentsHash); !errors.Is(err, ErrConflict) {
		t.Fatalf("revoked approval was executable: %v", err)
	}
	if _, err = s.ReviewApproval(ctx, "owner", first.ID, "reject", "replay stale decision", first.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale/duplicate decision accepted: %v", err)
	}
	stored, err := s.Approvals(ctx, "owner", g.ID)
	if err != nil || len(stored) != 3 || stored[0].Status != "approved" || stored[0].ReviewedBy != "owner" || stored[2].Status != "rejected" {
		t.Fatalf("approval decision history changed unexpectedly: %+v %v", stored, err)
	}
}
