package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

func TestNativeGroupRoutingAndIncrementalSettlement(t *testing.T) {
	s, p, leader, private := nativeFixture(t)
	ctx := context.Background()
	other, err := s.CreateNativeAgent(ctx, "owner", "Reviewer", "Check work", p.ID, p.Generation)
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.CreateNativeGroup(ctx, "owner", "Native team", []string{leader.ID, other.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = s.Send(ctx, "owner", g.MainConversationID, "ordinary", "Please inspect this"); err != nil {
		t.Fatal(err)
	}
	var target, state, exclusion string
	if err = s.db.QueryRow("SELECT agent_id FROM runs WHERE group_id=?", g.ID).Scan(&target); err != nil || target != leader.ID {
		t.Fatalf("ordinary message target %q: %v", target, err)
	}
	var dormantRun sql.NullString
	if err = s.db.QueryRow("SELECT state,exclusion,run_id FROM native_message_deliveries d JOIN sessions s ON s.id=d.session_id WHERE d.message_id=(SELECT id FROM messages WHERE conversation_id=? AND content='Please inspect this') AND s.agent_id=?", g.MainConversationID, other.ID).Scan(&state, &exclusion, &dormantRun); err != nil || state != "pending" || exclusion != "" || dormantRun.Valid {
		t.Fatalf("unselected event must remain pending without waking: state=%q exclusion=%q run=%+v err=%v", state, exclusion, dormantRun, err)
	}
	// Simulate an existing 016 row, then run 017's safe backfill: no old
	// submission was possible while it was excluded and run_id/attempt are empty.
	if _, err = s.db.Exec("UPDATE native_message_deliveries SET state=NULL,exclusion='not_selected' WHERE session_id=(SELECT s.id FROM sessions s WHERE s.conversation_id=? AND s.agent_id=?) AND message_id=(SELECT id FROM messages WHERE conversation_id=? AND content='Please inspect this')", g.MainConversationID, other.ID, g.MainConversationID); err != nil {
		t.Fatal(err)
	}
	migration, err := migrations.ReadFile("migrations/017_native_group_pending_backfill.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(string(migration)); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = s.SendMessage(ctx, "owner", g.MainConversationID, "mention", "Do review", []string{other.ID}); err != nil {
		t.Fatal(err)
	}
	r := claimNative(t, s)
	if r.AgentID != leader.ID {
		t.Fatal("FIFO/leader route changed")
	}
	if err = s.CompleteNative(ctx, r, NativeOutcome{Code: "cancelled", Stopped: true}); err != nil {
		t.Fatal(err)
	}
	r = claimNative(t, s)
	if r.AgentID != other.ID {
		t.Fatal("explicit mention did not route")
	}
	in, err := s.NativeInput(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if in.Text == "" || !strings.Contains(in.Text, "Please inspect this") || !strings.Contains(in.Text, "Do review") {
		t.Fatalf("important group messages not incrementally delivered to later target: %q", in.Text)
	}
	if err = s.NativeDeliverySubmitted(ctx, r, "other-native-id"); err != nil {
		t.Fatal(err)
	}
	if err = s.NativeDeliveryAccepted(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err = s.CompleteNative(ctx, r, NativeOutcome{Text: "Review complete", Settled: true, Stopped: true, Persisted: true}); err != nil {
		t.Fatal(err)
	}
	deliveries, err := s.NativeMessageDeliveries(ctx, "owner", g.MainConversationID, 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range deliveries {
		if d.SourceAgentID == other.ID && d.Exclusion == "native_self_origin" {
			found = true
		}
	}
	if !found {
		t.Fatal("native reply would wake its author")
	}
	thread, err := s.CreateThread(ctx, "owner", g.ID, "isolated topic")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = s.Send(ctx, "owner", thread.ID, "thread-user", "topic-only request"); err != nil {
		t.Fatal(err)
	}
	threadRun, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true})
	if err != nil || threadRun.ConversationID != thread.ID {
		t.Fatalf("subtopic dispatch: %+v %v", threadRun, err)
	}
	if threadRun.SessionID == r.SessionID || threadRun.AgentID != leader.ID {
		t.Fatal("subtopic reused another native session")
	}
	_ = private
}

func TestNativeGroupMembershipRevocationRequiresNewBinding(t *testing.T) {
	s, p, a, _ := nativeFixture(t)
	ctx := context.Background()
	b, err := s.CreateNativeAgent(ctx, "owner", "Second", "", p.ID, p.Generation)
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.CreateNativeGroup(ctx, "owner", "Team", []string{a.ID, b.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetMember(ctx, "owner", g.ID, a.ID, false); err != nil {
		t.Fatal(err)
	}
	if err = s.SetMember(ctx, "owner", g.ID, a.ID, true); !errors.Is(err, ErrConflict) {
		t.Fatalf("rejoined same context after revoke: %v", err)
	}
	bind, err := s.NativeBinding(ctx, "owner", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := s.SaveNativeProfile(ctx, "owner", "", 0, NativeProfile{Name: "New profile", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RebindNativeAgent(ctx, "owner", a.ID, profile.ID, profile.Generation, bind.Generation); err != nil {
		t.Fatal(err)
	}
	if err = s.SetMember(ctx, "owner", g.ID, a.ID, true); err != nil {
		t.Fatalf("explicit new context could not rejoin: %v", err)
	}
	if _, err = s.CreateNativeGroup(ctx, "owner", "duplicate context", []string{a.ID}); err != nil {
		t.Fatal(err)
	}
}

func TestNativeGroupUnknownDeliveryDoesNotReplay(t *testing.T) {
	s, _, a, _ := nativeFixture(t)
	ctx := context.Background()
	g, err := s.CreateNativeGroup(ctx, "owner", "Unknown delivery", []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, run, _, err := s.Send(ctx, "owner", g.MainConversationID, "one", "uncertain group instruction")
	if err != nil {
		t.Fatalf("send: %+v %v", run, err)
	}
	r := claimNative(t, s)
	if _, err = s.NativeInput(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err = s.NativeDeliverySubmitted(ctx, r, "group-native-id"); err != nil {
		t.Fatal(err)
	}
	// No ACK/settlement evidence: closing the callback claim preserves unknown.
	if err = s.CompleteNative(ctx, r, NativeOutcome{Code: "native_unknown", Stopped: true}); err != nil {
		t.Fatal(err)
	}
	var state string
	var attempt int
	if err = s.db.QueryRow("SELECT state,attempt FROM native_message_deliveries WHERE message_id=? AND session_id=?", run.MessageID, run.SessionID).Scan(&state, &attempt); err != nil || state != "unknown" || attempt != 1 {
		t.Fatalf("unknown event delivery=%q attempt=%d err=%v", state, attempt, err)
	}
	if _, err = s.ClaimAvailable(ctx, ClaimLimits{Native: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown group delivery was automatically replayed: %v", err)
	}
}
