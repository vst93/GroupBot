package storage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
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

func TestReflectionDispatchLeaseHeartbeatPreventsDuplicateClaim(t *testing.T) {
	s, _, leader, _ := nativeFixture(t)
	ctx := context.Background()
	group, err := s.CreateNativeGroup(ctx, "owner", "Heartbeat group", []string{leader.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetReflectionControl(ctx, "owner", group.ID, 0, true, 2); err != nil {
		t.Fatal(err)
	}
	reflection, err := s.EnqueueReflection(ctx, "owner", group.ID, "", "", "owner.requested", "heartbeat-reflection")
	if err != nil {
		t.Fatal(err)
	}
	leased, err := s.ClaimReflection(ctx, "owner", "heartbeat-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = s.SendMessage(ctx, "owner", group.MainConversationID, "heartbeat-dispatch", "Run reflection", []string{leader.ID}); err != nil {
		t.Fatal(err)
	}
	dispatchRun := claimNative(t, s)
	if _, err = s.SetReflectionDispatch(ctx, "owner", leased.ID, leased.LeaseOwner, dispatchRun.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE reflection_requests SET lease_until=? WHERE id=?", "2000-01-01T00:00:00Z", reflection.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimReflection(ctx, "owner", "other-worker", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dispatched expired reflection was reclaimed: %v", err)
	}
	heartbeat, err := s.RenewReflectionLease(ctx, "owner", reflection.ID, "heartbeat-worker", time.Minute)
	if err != nil || heartbeat.LeaseUntil == "" {
		t.Fatalf("reflection heartbeat: %+v %v", heartbeat, err)
	}
	if _, err = s.RenewReflectionLease(ctx, "owner", reflection.ID, "other-worker", time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatalf("foreign reflection heartbeat accepted: %v", err)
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
	reflection, err := s.NativeCollaboration(ctx, run.ID, run.SessionID, run.AgentID, run.GroupID, run.NativeFence, "request_reflection", "reflection-request", json.RawMessage(`{}`))
	if err != nil || !containsJSON(reflection, "owner.requested") {
		t.Fatalf("reflection request tool result: %s %v", reflection, err)
	}
	var count int
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM native_collaboration_audit WHERE run_id=? AND operation IN ('get_checkpoint','get_blackboard','propose_checkpoint','request_reflection')", run.ID).Scan(&count); err != nil || count != 4 {
		t.Fatalf("governance audit rows=%d err=%v", count, err)
	}
}

func containsJSON(raw []byte, value string) bool {
	return json.Valid(raw) && strings.Contains(string(raw), value)
}

func TestP1ReflectionQueueBudgetAndStrategyReview(t *testing.T) {
	s, _, leader, _ := nativeFixture(t)
	ctx := context.Background()
	group, err := s.CreateNativeGroup(ctx, "owner", "Reflection group", []string{leader.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = s.SendMessage(ctx, "owner", group.MainConversationID, "reflection-source", "Review the completed work", []string{leader.ID}); err != nil {
		t.Fatal(err)
	}
	run := claimNative(t, s)
	queued, err := s.EnqueueReflection(ctx, "owner", group.ID, "", run.ID, "owner.requested", "reflection/one")
	if err != nil || queued.Status != "queued" {
		t.Fatalf("enqueue reflection: %+v %v", queued, err)
	}
	duplicate, err := s.EnqueueReflection(ctx, "owner", group.ID, "", "", "owner.requested", "reflection/one")
	if err != nil || duplicate.ID != queued.ID {
		t.Fatalf("reflection dedupe: %+v %v", duplicate, err)
	}
	if _, err = s.ClaimReflection(ctx, "owner", "reflection-worker", time.Second); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disabled reflection queue claimed: %v", err)
	}
	control, err := s.SetReflectionControl(ctx, "owner", group.ID, 0, true, 1)
	if err != nil || !control.Enabled || control.Revision != 1 {
		t.Fatalf("enable reflection control: %+v %v", control, err)
	}
	leased, err := s.ClaimReflection(ctx, "owner", "reflection-worker", time.Minute)
	if err != nil || leased.ID != queued.ID || leased.Status != "leased" {
		t.Fatalf("claim reflection: %+v %v", leased, err)
	}
	if _, err = s.ClaimReflection(ctx, "owner", "reflection-worker-2", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("daily reflection budget ignored: %v", err)
	}
	completed, err := s.CompleteReflection(ctx, "owner", leased.ID, "reflection-worker", "completed", "candidate experience", "")
	if err != nil || completed.Status != "completed" {
		t.Fatalf("complete reflection: %+v %v", completed, err)
	}
	if _, err = s.CaptureReflectionMemory(ctx, "owner", leased.ID, "api_key=should-not-enter-normal-memory", "normal"); !errors.Is(err, ErrConflict) {
		t.Fatalf("sensitive reflection content accepted: %v", err)
	}
	memory, err := s.CaptureReflectionMemory(ctx, "owner", leased.ID, "Bounded review experience", "normal")
	if err != nil || memory.Status != "candidate" || len(memory.SourceRefs) != 1 {
		t.Fatalf("capture reflection memory: %+v %v", memory, err)
	}
	promoted, err := s.ReviewMemoryBatch(ctx, "owner", []MemoryBatchDecision{{MemoryID: memory.ID, ExpectedRevision: memory.Revision, Decision: "promote"}})
	if err != nil || len(promoted.Items) != 1 || promoted.Items[0].Status != "active" {
		t.Fatalf("promote reflection memory: %+v %v", promoted, err)
	}
	proposal, err := s.CreateStrategyProposal(ctx, "owner", leased.ID, "Use bounded review", "Keep the change behind Owner review and a daily budget.")
	if err != nil || proposal.Status != "candidate" {
		t.Fatalf("strategy proposal: %+v %v", proposal, err)
	}
	approved, err := s.ReviewStrategyProposal(ctx, "owner", proposal.ID, "approve", proposal.Revision)
	if err != nil || approved.Status != "approved" || approved.Revision != 2 {
		t.Fatalf("strategy review: %+v %v", approved, err)
	}
	if _, err = s.ReviewStrategyProposal(ctx, "owner", proposal.ID, "approve", proposal.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("strategy review replay accepted: %v", err)
	}
}
