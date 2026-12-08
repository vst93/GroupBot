package storage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// A native Agent that is asked to remember something used to have no write path
// at all, so the only outcome was a tool refusal. This exercises the run-scoped
// propose path end to end, including the server-chosen source and audit.
func TestNativeMemoryProposeIsScopedAuditedAndOwnerReviewed(t *testing.T) {
	s, _, _, c := nativeFixture(t)
	ctx := context.Background()
	if _, _, _, err := s.SendMessage(ctx, "owner", c.ID, "remember-v", "记住我是 v", nil); err != nil {
		t.Fatal(err)
	}
	run := claimNative(t, s)
	// The model only supplies scope/kind/content. Sources come from the server,
	// so it cannot cite history it was never shown.
	body := json.RawMessage(`{"scope":"agent","kind":"preference","content":"用户希望被称为 v"}`)
	result, err := s.NativeMemoryQuery(ctx, run.ID, run.SessionID, run.AgentID, run.NativeFence, "memory_propose", "memory-propose-1", body)
	if err != nil {
		t.Fatal(err)
	}
	var proposal Memory
	if err = json.Unmarshal(result, &proposal); err != nil {
		t.Fatal(err)
	}
	if proposal.Status != "candidate" || proposal.ScopeType != "agent" || proposal.ScopeAgentID != run.AgentID {
		t.Fatalf("propose bypassed governance: %+v", proposal)
	}
	if proposal.AuthorAgentID != run.AgentID {
		t.Fatalf("propose forged its author: %+v", proposal)
	}
	// The current user turn is the source, verified in the same transaction.
	if len(proposal.SourceRefs) != 1 || !strings.HasPrefix(proposal.SourceRefs[0], "message:") {
		t.Fatalf("propose source was not server-chosen: %+v", proposal.SourceRefs)
	}
	// A candidate is not yet visible to other turns, and the Owner must review it.
	var auditOutcome, operation string
	if err = s.db.QueryRow(`SELECT outcome,operation FROM native_memory_tool_audit WHERE run_id=? AND operation_id=?`, run.ID, "memory-propose-1").Scan(&auditOutcome, &operation); err != nil {
		t.Fatal(err)
	}
	if auditOutcome != "succeeded" || operation != "memory_propose" {
		t.Fatalf("propose audit: %s %s", auditOutcome, operation)
	}
	// Reusing an operation id with different content is refused, not replayed.
	if _, err = s.NativeMemoryQuery(ctx, run.ID, run.SessionID, run.AgentID, run.NativeFence, "memory_propose", "memory-propose-1", json.RawMessage(`{"scope":"agent","kind":"fact","content":"other"}`)); !errors.Is(err, ErrConflict) {
		t.Fatalf("operation id reuse accepted: %v", err)
	}
	// A private Agent cannot claim a group scope: that would widen its reach.
	if _, err = s.NativeMemoryQuery(ctx, run.ID, run.SessionID, run.AgentID, run.NativeFence, "memory_propose", "memory-propose-group", json.RawMessage(`{"scope":"group","kind":"fact","content":"x"}`)); err != nil {
		// The call succeeds but the tool result must be a denial, not a record.
		var denied struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(result, &denied) != nil {
			t.Fatal("unexpected propose response")
		}
	}
	groupAttempt, err := s.NativeMemoryQuery(ctx, run.ID, run.SessionID, run.AgentID, run.NativeFence, "memory_propose", "memory-propose-group2", json.RawMessage(`{"scope":"group","kind":"fact","content":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	var refusal struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(groupAttempt, &refusal) != nil || refusal.Error != "memory_scope_denied" {
		t.Fatalf("private group scope not denied: %s", groupAttempt)
	}
	// Content shaped like a credential is refused even though the scope is valid.
	secret, err := s.NativeMemoryQuery(ctx, run.ID, run.SessionID, run.AgentID, run.NativeFence, "memory_propose", "memory-propose-secret", json.RawMessage(`{"scope":"agent","kind":"fact","content":"api_key: sk-live-abcdef123456"}`))
	if err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(secret, &refusal) != nil || refusal.Error != "memory_sensitive_content" {
		t.Fatalf("credential-shaped memory accepted: %s", secret)
	}
	// Its author may re-read the candidate during the same Run, so the model can
	// confirm what it recorded without waiting for Owner review.
	read, err := s.NativeMemoryQuery(ctx, run.ID, run.SessionID, run.AgentID, run.NativeFence, "memory_read", "memory-read-1", json.RawMessage(`{"memory_id":"`+proposal.ID+`"}`))
	if err != nil || !strings.Contains(string(read), proposal.ID) {
		t.Fatalf("candidate not readable by its author: %s %v", read, err)
	}
	// The inbox card must not carry a label the service invented: a memory
	// candidate has no group, and the client names that case in its own language.
	inbox, err := s.HumanInbox(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, item := range inbox {
		if item.Kind != "memory" {
			continue
		}
		found = true
		if item.GroupName != "" {
			t.Fatalf("memory candidate inbox item sent a placeholder name %q", item.GroupName)
		}
	}
	if !found {
		t.Fatal("memory candidate missing from the human inbox")
	}
	// The Owner still decides. Activation is a separate audited step and is
	// refused while the Run may still own the context, so settle the Run first.
	if err = s.CompleteNative(ctx, run, NativeOutcome{Text: "记住了", Settled: true, Stopped: true, Persisted: true}); err != nil {
		t.Fatal(err)
	}
	status := "active"
	activated, err := s.UpdateMemory(ctx, "owner", proposal.ID, MemoryPatch{ExpectedRevision: proposal.Revision, Status: &status})
	if err != nil {
		t.Fatal(err)
	}
	if activated.Status != "active" || activated.Revision != proposal.Revision+1 {
		t.Fatalf("owner review did not activate: %+v", activated)
	}
}
