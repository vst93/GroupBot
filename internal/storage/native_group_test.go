package storage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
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
	// The later explicit mention's accepted Run settles both the earlier
	// unselected user instruction and this event for the reviewer, but must not
	// acknowledge unrelated member-session rows.
	var oldState, currentState, ownExclusion, leaderExclusion string
	var leaderState, leaderRun sql.NullString
	queryDelivery := `SELECT d.state FROM native_message_deliveries d JOIN messages m ON m.id=d.message_id JOIN sessions s ON s.id=d.session_id WHERE m.conversation_id=? AND m.content=? AND s.agent_id=?`
	if err = s.db.QueryRow(queryDelivery, g.MainConversationID, "Please inspect this", other.ID).Scan(&oldState); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(queryDelivery, g.MainConversationID, "Do review", other.ID).Scan(&currentState); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT d.state,d.exclusion,d.run_id FROM native_message_deliveries d JOIN messages m ON m.id=d.message_id JOIN sessions s ON s.id=d.session_id WHERE m.conversation_id=? AND m.content=? AND s.agent_id=?`, g.MainConversationID, "Do review", leader.ID).Scan(&leaderState, &leaderExclusion, &leaderRun); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT d.exclusion FROM native_message_deliveries d JOIN messages m ON m.id=d.message_id JOIN sessions s ON s.id=d.session_id WHERE m.conversation_id=? AND m.author_agent_id=? AND s.agent_id=? ORDER BY m.seq DESC LIMIT 1`, g.MainConversationID, other.ID, other.ID).Scan(&ownExclusion); err != nil {
		t.Fatal(err)
	}
	if oldState != "settled" || currentState != "settled" || !leaderState.Valid || leaderState.String != "pending" || leaderExclusion != "" || leaderRun.Valid || ownExclusion != "native_self_origin" {
		t.Fatalf("per-event/session ACK boundary: earlier=%q current=%q unselected=%+v/%q/run:%+v self-exclusion=%q", oldState, currentState, leaderState, leaderExclusion, leaderRun, ownExclusion)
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

func TestNativeGroupRestartPreservesUnknownAndPendingEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "group-recovery.db")
	s, err := OpenNativeDevelopment(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	profile, err := s.SaveNativeProfile(ctx, "owner", "", 0, NativeProfile{Name: "Pi", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 30})
	if err != nil {
		t.Fatal(err)
	}
	leader, err := s.CreateNativeAgent(ctx, "owner", "Leader", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	reviewer, err := s.CreateNativeAgent(ctx, "owner", "Reviewer", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateNativeGroup(ctx, "owner", "Restart boundary", []string{leader.ID, reviewer.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, activeRun, _, err := s.Send(ctx, "owner", group.MainConversationID, "first", "possibly submitted instruction")
	if err != nil {
		t.Fatal(err)
	}
	_, queuedRuns, _, err := s.SendMessage(ctx, "owner", group.MainConversationID, "next", "important reviewer instruction", []string{reviewer.ID})
	if err != nil || len(queuedRuns) != 1 || queuedRuns[0].SessionID == activeRun.SessionID {
		t.Fatalf("queue independent reviewer run: %+v %v", queuedRuns, err)
	}
	claimed := claimNative(t, s)
	if claimed.ID != activeRun.ID {
		t.Fatalf("claimed run=%s want %s", claimed.ID, activeRun.ID)
	}
	if _, err = s.NativeInput(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	if err = s.NativeDeliverySubmitted(ctx, claimed, "leader-native-id"); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = OpenNativeDevelopment(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var activeState, otherMemberState, queuedState sql.NullString
	if err = s.db.QueryRow(`SELECT d.state FROM native_message_deliveries d JOIN messages m ON m.id=d.message_id WHERE m.conversation_id=? AND m.content=? AND d.session_id=?`, group.MainConversationID, "possibly submitted instruction", activeRun.SessionID).Scan(&activeState); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT d.state FROM native_message_deliveries d JOIN messages m ON m.id=d.message_id JOIN sessions n ON n.id=d.session_id WHERE m.conversation_id=? AND m.content=? AND n.agent_id=?`, group.MainConversationID, "possibly submitted instruction", reviewer.ID).Scan(&otherMemberState); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT d.state FROM native_message_deliveries d JOIN messages m ON m.id=d.message_id WHERE m.conversation_id=? AND m.content=? AND d.session_id=?`, group.MainConversationID, "important reviewer instruction", queuedRuns[0].SessionID).Scan(&queuedState); err != nil {
		t.Fatal(err)
	}
	if !activeState.Valid || activeState.String != "unknown" || !otherMemberState.Valid || otherMemberState.String != "pending" || !queuedState.Valid || queuedState.String != "pending" {
		t.Fatalf("restart delivery states: submitted=%+v non-target=%+v queued-important=%+v", activeState, otherMemberState, queuedState)
	}
	active, err := s.Run(ctx, "owner", activeRun.ID)
	if err != nil || active.Status != "interrupted" {
		t.Fatalf("active run recovery: %+v %v", active, err)
	}
	queued, err := s.Run(ctx, "owner", queuedRuns[0].ID)
	if err != nil || queued.Status != "queued" {
		t.Fatalf("important queued instruction recovery: %+v %v", queued, err)
	}
	if _, err = s.ClaimAvailable(ctx, ClaimLimits{Native: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown group delivery replayed after restart: %v", err)
	}
}

func TestNativeGroupCancellationQuarantinesOnlySubmittedRun(t *testing.T) {
	s, profile, leader, _ := nativeFixture(t)
	ctx := context.Background()
	reviewer, err := s.CreateNativeAgent(ctx, "owner", "Reviewer", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.CreateNativeGroup(ctx, "owner", "Cancel boundary", []string{leader.ID, reviewer.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, run, _, err := s.Send(ctx, "owner", g.MainConversationID, "first", "submitted leader event")
	if err != nil {
		t.Fatal(err)
	}
	claimed := claimNative(t, s)
	if claimed.ID != run.ID {
		t.Fatalf("claimed run=%s want %s", claimed.ID, run.ID)
	}
	if _, err = s.NativeInput(ctx, claimed); err != nil {
		t.Fatal(err)
	}
	if err = s.NativeDeliverySubmitted(ctx, claimed, "leader-native-id"); err != nil {
		t.Fatal(err)
	}
	_, otherRuns, _, err := s.SendMessage(ctx, "owner", g.MainConversationID, "reviewer-turn", "separate member event", []string{reviewer.ID})
	if err != nil || len(otherRuns) != 1 || otherRuns[0].SessionID == claimed.SessionID {
		t.Fatalf("independent member Run: %+v %v", otherRuns, err)
	}
	if _, err = s.Cancel(ctx, "owner", claimed.ID); err != nil {
		t.Fatal(err)
	}
	var leaderState, reviewerState, queuedReviewerState sql.NullString
	if err = s.db.QueryRow(`SELECT d.state FROM native_message_deliveries d JOIN messages m ON m.id=d.message_id WHERE m.conversation_id=? AND m.content=? AND d.session_id=?`, g.MainConversationID, "submitted leader event", claimed.SessionID).Scan(&leaderState); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT d.state FROM native_message_deliveries d JOIN messages m ON m.id=d.message_id JOIN sessions n ON n.id=d.session_id WHERE m.conversation_id=? AND m.content=? AND n.agent_id=?`, g.MainConversationID, "submitted leader event", reviewer.ID).Scan(&reviewerState); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRow(`SELECT d.state FROM native_message_deliveries d JOIN messages m ON m.id=d.message_id WHERE m.conversation_id=? AND m.content=? AND d.session_id=?`, g.MainConversationID, "separate member event", otherRuns[0].SessionID).Scan(&queuedReviewerState); err != nil {
		t.Fatal(err)
	}
	if !leaderState.Valid || leaderState.String != "unknown" || !reviewerState.Valid || reviewerState.String != "pending" || !queuedReviewerState.Valid || queuedReviewerState.String != "pending" {
		t.Fatalf("cancel crossed event/session boundary: submitted=%+v other-member-backlog=%+v separate-turn=%+v", leaderState, reviewerState, queuedReviewerState)
	}
	if _, err = s.ClaimAvailable(ctx, ClaimLimits{Native: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown cancellation allowed automatic claim: %v", err)
	}
	if err = s.NativeDeliveryAccepted(ctx, claimed); !errors.Is(err, ErrInactive) {
		t.Fatalf("late ACK accepted after cancellation: %v", err)
	}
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
