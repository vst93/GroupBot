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
	if _, err = s.ReviewApproval(ctx, "owner", first.ID, "reject", "replay stale decision", first.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale/duplicate decision accepted: %v", err)
	}
	stored, err := s.Approvals(ctx, "owner", g.ID)
	if err != nil || len(stored) != 2 || stored[0].Status != "approved" || stored[0].ReviewedBy != "owner" {
		t.Fatalf("approval decision history changed unexpectedly: %+v %v", stored, err)
	}
}
