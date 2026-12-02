package storage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestP1CheckpointBlackboardAndMemoryGovernance(t *testing.T) {
	s, profile, leader, _ := nativeFixture(t)
	ctx := context.Background()
	member, err := s.CreateNativeAgent(ctx, "owner", "Reviewer", "Review", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateNativeGroup(ctx, "owner", "Governance", []string{leader.ID, member.ID})
	if err != nil {
		t.Fatal(err)
	}

	current, err := s.CreateCheckpoint(ctx, "owner", group.ID, CheckpointSpec{
		Objective:     "Ship the bounded P1 slice",
		Constraints:   []string{"Owner review is required"},
		OpenQuestions: []string{"Which ACP bridge is qualified?"},
	})
	if err != nil || current.Revision != 1 || current.Status != "current" {
		t.Fatalf("create checkpoint: %+v %v", current, err)
	}
	if got, err := s.GroupCheckpoint(ctx, "owner", group.ID); err != nil || got.ID != current.ID {
		t.Fatalf("read current checkpoint: %+v %v", got, err)
	}
	entry, err := s.SetBlackboard(ctx, "owner", group.ID, "next", "owner review", "", "", 0)
	if err != nil || entry.Revision != 1 {
		t.Fatalf("create blackboard entry: %+v %v", entry, err)
	}
	entry, err = s.SetBlackboard(ctx, "owner", group.ID, "next", "ACP qualification", "", "", entry.Revision)
	if err != nil || entry.Revision != 2 || entry.Value != "ACP qualification" {
		t.Fatalf("update blackboard entry: %+v %v", entry, err)
	}
	if _, err = s.SetBlackboard(ctx, "owner", group.ID, "next", "stale overwrite", "", "", 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale blackboard write accepted: %v", err)
	}

	_, _, _, err = s.SendMessage(ctx, "owner", group.MainConversationID, "checkpoint-proposal", "Propose a checkpoint", []string{leader.ID})
	if err != nil {
		t.Fatal(err)
	}
	run := claimNative(t, s)
	proposal, err := s.ProposeCheckpoint(ctx, run.ID, CheckpointSpec{Objective: "Candidate objective", ArtifactRefs: nil})
	if err != nil || proposal.Status != "candidate" || proposal.SourceRunID != run.ID || proposal.AuthorAgentID != run.AgentID {
		t.Fatalf("propose checkpoint: %+v %v", proposal, err)
	}
	approved, err := s.ReviewCheckpoint(ctx, "owner", proposal.ID, "approve", proposal.Revision)
	if err != nil || approved.Status != "current" {
		t.Fatalf("approve checkpoint: %+v %v", approved, err)
	}
	if got, err := s.GroupCheckpoint(ctx, "owner", group.ID); err != nil || got.ID != proposal.ID {
		t.Fatalf("approved checkpoint not projected: %+v %v", got, err)
	}
	if _, err = s.ReviewCheckpoint(ctx, "owner", proposal.ID, "approve", proposal.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("checkpoint review replay accepted: %v", err)
	}

	base := createMemory(t, s, MemorySpec{ScopeType: "group", GroupID: group.ID, Kind: "fact", Content: "source record", Status: "active", Sensitivity: "normal"})
	promote := createMemory(t, s, MemorySpec{ScopeType: "group", GroupID: group.ID, Kind: "experience", Content: "bounded experience", SourceRefs: []string{"memory:" + base.ID}, Status: "candidate", Sensitivity: "normal"})
	archive := createMemory(t, s, MemorySpec{ScopeType: "group", GroupID: group.ID, Kind: "observation", Content: "temporary observation", SourceRefs: []string{"memory:" + base.ID}, Status: "candidate", Sensitivity: "normal"})
	batch, err := s.ReviewMemoryBatch(ctx, "owner", []MemoryBatchDecision{
		{MemoryID: promote.ID, ExpectedRevision: promote.Revision, Decision: "promote"},
		{MemoryID: archive.ID, ExpectedRevision: archive.Revision, Decision: "archive"},
	})
	if err != nil || batch.BatchID == "" || len(batch.Items) != 2 {
		t.Fatalf("review memory batch: %+v %v", batch, err)
	}
	promoted, _ := s.Memory(ctx, "owner", promote.ID)
	archived, _ := s.Memory(ctx, "owner", archive.ID)
	if promoted.Status != "active" || archived.Status != "archived" || promoted.Revision != 2 || archived.Revision != 2 {
		t.Fatalf("batch statuses: %+v %+v", promoted, archived)
	}
	if _, err = s.ReviewMemoryBatch(ctx, "owner", []MemoryBatchDecision{{MemoryID: promote.ID, ExpectedRevision: 1, Decision: "promote"}}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale memory batch accepted: %v", err)
	}
	var auditCount int
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM memory_review_batch_items WHERE batch_id=?", batch.BatchID).Scan(&auditCount); err != nil || auditCount != 2 {
		t.Fatalf("batch audit rows=%d err=%v", auditCount, err)
	}
}

func TestP1NativeCheckpointToolsAreScopedAndAudited(t *testing.T) {
	s, _, leader, _ := nativeFixture(t)
	ctx := context.Background()
	group, err := s.CreateNativeGroup(ctx, "owner", "Tool group", []string{leader.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateCheckpoint(ctx, "owner", group.ID, CheckpointSpec{Objective: "Current objective"}); err != nil {
		t.Fatal(err)
	}
	_, _, _, err = s.SendMessage(ctx, "owner", group.MainConversationID, "checkpoint-tool", "Read organization state", []string{leader.ID})
	if err != nil {
		t.Fatal(err)
	}
	run := claimNative(t, s)
	checkpoint, err := s.NativeCollaborationQuery(ctx, run.ID, run.SessionID, run.AgentID, run.GroupID, run.NativeFence, "get_checkpoint", "checkpoint-read")
	if err != nil || !json.Valid(checkpoint) || !containsJSON(checkpoint, "Current objective") {
		t.Fatalf("checkpoint tool result: %s %v", checkpoint, err)
	}
	blackboard, err := s.NativeCollaboration(ctx, run.ID, run.SessionID, run.AgentID, run.GroupID, run.NativeFence, "get_blackboard", "blackboard-read", json.RawMessage(`{}`))
	if err != nil || !json.Valid(blackboard) {
		t.Fatalf("blackboard tool result: %s %v", blackboard, err)
	}
	proposal, err := s.NativeCollaboration(ctx, run.ID, run.SessionID, run.AgentID, run.GroupID, run.NativeFence, "propose_checkpoint", "checkpoint-propose", json.RawMessage(`{"objective":"tool proposal","constraints":["owner review"]}`))
	if err != nil || !json.Valid(proposal) || !containsJSON(proposal, "tool proposal") {
		t.Fatalf("checkpoint proposal tool result: %s %v", proposal, err)
	}
	if _, err = s.NativeCollaborationQuery(ctx, run.ID, run.SessionID, run.AgentID, run.GroupID, run.NativeFence, "get_checkpoint", "checkpoint-read"); err != nil {
		t.Fatalf("idempotent checkpoint read failed: %v", err)
	}
	var count int
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM native_collaboration_audit WHERE run_id=? AND operation IN ('get_checkpoint','get_blackboard','propose_checkpoint')", run.ID).Scan(&count); err != nil || count != 3 {
		t.Fatalf("governance audit rows=%d err=%v", count, err)
	}
}

func containsJSON(raw []byte, value string) bool {
	return json.Valid(raw) && strings.Contains(string(raw), value)
}
