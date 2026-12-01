package storage

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestNativeCollaborationQueriesAreScopedAuditedAndIdempotent(t *testing.T) {
	s, profile, leader, _ := nativeFixture(t)
	ctx := context.Background()
	member, err := s.CreateNativeAgent(ctx, "owner", "Reviewer", "Review work", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateNativeGroup(ctx, "owner", "Review team", []string{leader.ID, member.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = s.SendMessage(ctx, "owner", group.MainConversationID, "collab-query", "Inspect membership", nil); err != nil {
		t.Fatal(err)
	}
	run := claimNative(t, s)
	if run.GroupID != group.ID {
		t.Fatalf("claimed wrong group: %+v", run)
	}
	first, err := s.NativeCollaborationQuery(ctx, run.ID, run.SessionID, run.AgentID, run.GroupID, run.NativeFence, "list_members", "tool-call-1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.NativeCollaborationQuery(ctx, run.ID, run.SessionID, run.AgentID, run.GroupID, run.NativeFence, "list_members", "tool-call-1")
	if err != nil || string(first) != string(second) {
		t.Fatalf("idempotent retry changed result: %s %s %v", first, second, err)
	}
	var result struct {
		Items []Member `json:"items"`
	}
	if err = json.Unmarshal(first, &result); err != nil || len(result.Items) != 2 {
		t.Fatalf("member query: %s %v", first, err)
	}
	if _, err = s.NativeCollaborationQuery(ctx, run.ID, run.SessionID, run.AgentID, run.GroupID, run.NativeFence, "get_group_state", "tool-call-1"); !errors.Is(err, ErrConflict) {
		t.Fatalf("operation ID payload conflict accepted: %v", err)
	}
	refused, err := s.NativeCollaborationQuery(ctx, run.ID, run.SessionID, run.AgentID, run.GroupID, run.NativeFence, "send_message", "tool-call-2")
	if err != nil || !json.Valid(refused) {
		t.Fatalf("unsupported op was not safely refused: %s %v", refused, err)
	}
	var count int
	if err = s.db.QueryRow(`SELECT count(*) FROM native_collaboration_audit WHERE run_id=?`, run.ID).Scan(&count); err != nil || count != 2 {
		t.Fatalf("audit rows=%d err=%v", count, err)
	}
	if _, err = s.NativeCollaborationQuery(ctx, run.ID, run.SessionID, run.AgentID, run.GroupID, run.NativeFence+1, "list_members", "stale-fence"); !errors.Is(err, ErrInactive) {
		t.Fatalf("stale execution fence accepted: %v", err)
	}
	if _, err = s.NativeCollaborationQuery(ctx, run.ID, run.SessionID, run.AgentID, "other-group", run.NativeFence, "list_members", "wrong-group"); !errors.Is(err, ErrInactive) {
		t.Fatalf("cross-group capability accepted: %v", err)
	}
}
