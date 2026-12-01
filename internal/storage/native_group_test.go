package storage

import (
	"context"
	"errors"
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
	var target, excluded string
	if err = s.db.QueryRow("SELECT agent_id FROM runs WHERE group_id=?", g.ID).Scan(&target); err != nil || target != leader.ID {
		t.Fatalf("ordinary message target %q: %v", target, err)
	}
	if err = s.db.QueryRow("SELECT exclusion FROM native_message_deliveries d JOIN sessions s ON s.id=d.session_id WHERE d.message_id=(SELECT id FROM messages WHERE conversation_id=? AND content='Please inspect this') AND s.agent_id=?", g.MainConversationID, other.ID).Scan(&excluded); err != nil || excluded != "not_selected" {
		t.Fatalf("unselected route %q %v", excluded, err)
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
	if in.Text == "" || len(in.Text) < 20 {
		t.Fatalf("missing incremental user event %q", in.Text)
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
