package storage

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func claimNative(t *testing.T, s *Store) Run {
	t.Helper()
	r, err := s.ClaimAvailable(context.Background(), ClaimLimits{Native: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestNativeCurrentInputAndDurableDeliveryBarrier(t *testing.T) {
	s, _, _, c := nativeFixture(t)
	ctx := context.Background()
	for _, command := range []string{"/compact", " \n/groupbot-native-status"} {
		if _, _, _, err := s.Send(ctx, "owner", c.ID, command, command); !errors.Is(err, ErrConflict) {
			t.Fatalf("command accepted on first turn: %v", err)
		}
	}
	first := send(t, s, c, "first", "only the current instruction")
	second := send(t, s, c, "second", "queued instruction must not be injected early")
	r := claimNative(t, s)
	if r.ID != first.ID {
		t.Fatal("queue reordered")
	}
	in, err := s.NativeInput(ctx, r)
	if err != nil || !strings.Contains(in.Text, "only the current instruction") || strings.Contains(in.Text, "queued instruction") || !strings.Contains(in.Text, "GroupBot private conversation identity") {
		t.Fatalf("current input boundary: %+v %v", in, err)
	}
	if err = s.NativeDeliveryAccepted(ctx, r); !errors.Is(err, ErrInactive) {
		t.Fatal("accepted before submission")
	}
	if err = s.NativeDeliverySubmitted(ctx, r, "native-context-id"); err != nil {
		t.Fatal(err)
	}
	if err = s.NativeDeliverySubmitted(ctx, r, "another-native-id"); !errors.Is(err, ErrInactive) {
		t.Fatal("second write attempt accepted")
	}
	if err = s.NativeDeliveryAccepted(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err = s.Delta(ctx, r, "candidate text"); err != nil {
		t.Fatal(err)
	}
	if err = s.CompleteNative(ctx, r, NativeOutcome{Text: "settled reply", Settled: true, Stopped: true, Persisted: true}); err != nil {
		t.Fatal(err)
	}
	if err = s.CompleteNative(ctx, r, NativeOutcome{Text: "duplicate", Settled: true, Stopped: true, Persisted: true}); !errors.Is(err, ErrInactive) {
		t.Fatal("duplicate completion accepted")
	}
	var state string
	var attempt, acknowledged, assembled int
	if err = s.db.QueryRow("SELECT state,attempt FROM native_deliveries WHERE run_id=?", r.ID).Scan(&state, &attempt); err != nil || state != "settled" || attempt != 1 {
		t.Fatalf("delivery: %s %d %v", state, attempt, err)
	}
	if err = s.db.QueryRow("SELECT acknowledged FROM inbox WHERE run_id=?", r.ID).Scan(&acknowledged); err != nil || acknowledged != 1 {
		t.Fatal("inbox not settled")
	}
	if err = s.db.QueryRow("SELECT count(*) FROM context_batches WHERE run_id=?", r.ID).Scan(&assembled); err != nil || assembled != 0 {
		t.Fatal("native run entered Assembler")
	}
	usage, err := s.Usage(ctx, "owner", r.ID)
	if err != nil || usage.Source != "unknown" || usage.CostUSD != nil || usage.InputTokens != nil || usage.OutputTokens != nil || usage.NetworkAttempts != nil {
		t.Fatalf("usage fabricated: %+v %v", usage, err)
	}
	r = claimNative(t, s)
	if r.ID != second.ID {
		t.Fatal("queued instruction lost")
	}
	in, err = s.NativeInput(ctx, r)
	if err != nil || in.Text != "queued instruction must not be injected early" {
		t.Fatalf("history/bootstrap replayed: %q %v", in.Text, err)
	}
	if err = s.NativeDeliverySubmitted(ctx, r, "wrong-id"); !errors.Is(err, ErrConflict) {
		t.Fatal("changed native identity accepted")
	}
	if err = s.db.QueryRow("SELECT state,attempt FROM native_deliveries WHERE run_id=?", r.ID).Scan(&state, &attempt); err != nil || state != "pending" || attempt != 0 {
		t.Fatal("identity failure did not roll back delivery")
	}
}

func TestNativeCompletionRequiresAllIndependentEvidence(t *testing.T) {
	for _, scenario := range []struct {
		name, stage, session, run, delivery string
		out                                 NativeOutcome
	}{
		{"no-submit", "pending", "degraded", "failed", "pending", NativeOutcome{Code: "native_open_failed", Stopped: true}},
		{"write-unknown", "submitted", "degraded", "interrupted", "unknown", NativeOutcome{Code: "native_unknown", Stopped: true}},
		{"ack-not-settled", "accepted", "degraded", "interrupted", "unknown", NativeOutcome{Stopped: true, Persisted: true}},
		{"settled-not-persisted", "accepted", "degraded", "failed", "settled", NativeOutcome{Stopped: true, Settled: true}},
		{"resource-unknown", "accepted", "quarantined", "interrupted", "settled", NativeOutcome{Settled: true, Persisted: true}},
		{"model-failed", "accepted", "ready", "failed", "settled", NativeOutcome{Code: "native_model_failed", Stopped: true, Settled: true, Persisted: true}},
		{"settlement-without-ack", "pending", "degraded", "failed", "pending", NativeOutcome{Stopped: true, Settled: true, Persisted: true}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s, _, a, c := nativeFixture(t)
			ctx := context.Background()
			send(t, s, c, "one", "instruction")
			r := claimNative(t, s)
			if scenario.stage != "pending" {
				if err := s.NativeDeliverySubmitted(ctx, r, "native-id"); err != nil {
					t.Fatal(err)
				}
			}
			if scenario.stage == "accepted" {
				if err := s.NativeDeliveryAccepted(ctx, r); err != nil {
					t.Fatal(err)
				}
			}
			scenario.out.Text = "must not publish this partial output"
			if err := s.CompleteNative(ctx, r, scenario.out); err != nil {
				t.Fatal(err)
			}
			got, err := s.Run(ctx, "owner", r.ID)
			if err != nil || got.Status != scenario.run || got.ErrorCode == nil {
				t.Fatalf("run: %+v %v", got, err)
			}
			if session := nativeSession(t, s, c); session.State != scenario.session {
				t.Fatalf("session: %+v", session)
			}
			var messages, ack int
			var delivery string
			if err = s.db.QueryRow("SELECT count(*) FROM messages WHERE role='assistant'").Scan(&messages); err != nil || messages != 0 {
				t.Fatal("partial output published as success")
			}
			if err = s.db.QueryRow("SELECT state FROM native_deliveries WHERE run_id=?", r.ID).Scan(&delivery); err != nil || delivery != scenario.delivery {
				t.Fatalf("delivery: %s %v", delivery, err)
			}
			if err = s.db.QueryRow("SELECT acknowledged FROM inbox WHERE run_id=?", r.ID).Scan(&ack); err != nil || (ack == 1) != (delivery == "settled") {
				t.Fatal("unknown instruction acknowledged")
			}
			if scenario.session == "quarantined" {
				other, err := s.CreateConversation(ctx, "owner", a.ID, "other private context")
				if err != nil {
					t.Fatal(err)
				}
				send(t, s, other, "other", "conflicting trusted account resources")
				if _, err = s.ClaimAvailable(ctx, ClaimLimits{Native: true}); !errors.Is(err, ErrNotFound) {
					t.Fatalf("unknown resources reused: %v", err)
				}
			}
		})
	}
}

func TestNativeSettlementRollbackRetainsGlobalClaimBarrier(t *testing.T) {
	s, _, agent, first := nativeFixture(t)
	ctx := t.Context()
	second, err := s.CreateConversation(ctx, "owner", agent.ID, "Second native conversation")
	if err != nil {
		t.Fatal(err)
	}
	send(t, s, first, "one", "first instruction")
	queued := send(t, s, second, "two", "second instruction")
	r := claimNative(t, s)
	if err := s.NativeDeliverySubmitted(ctx, r, "fixture-native-id"); err != nil {
		t.Fatal(err)
	}
	if err := s.NativeDeliveryAccepted(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `CREATE TRIGGER fail_native_settlement BEFORE INSERT ON events
		WHEN NEW.type='run.completed' BEGIN SELECT RAISE(ABORT,'injected settlement failure'); END;`); err != nil {
		t.Fatal(err)
	}
	outcome := NativeOutcome{Text: "fixture reply", Settled: true, Stopped: true, Persisted: true}
	if err := s.CompleteNative(ctx, r, outcome); err == nil || !strings.Contains(err.Error(), "injected settlement failure") {
		t.Fatalf("settlement fault did not fire: %v", err)
	}
	if session := nativeSession(t, s, first); session.State != "busy" {
		t.Fatalf("failed settlement changed the Session: %+v", session)
	}
	messages, err := s.Messages(ctx, "owner", first.ID, 0, 20)
	if err != nil || len(messages) != 1 || messages[0].Role != "user" {
		t.Fatalf("failed settlement published a reply: %+v %v", messages, err)
	}
	if next, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("new native Run crossed an unsettled claim: %+v %v", next, err)
	}
	if next, err := s.Run(ctx, "owner", queued.ID); err != nil || next.Status != "queued" || next.NativeFence != 0 {
		t.Fatalf("pending Run unexpectedly changed: %+v %v", next, err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if run, err := s.Run(ctx, "owner", r.ID); err != nil || run.Status != "interrupted" {
		t.Fatalf("recovery did not preserve the unknown outcome: %+v %v", run, err)
	}
	if err := s.CompleteNative(ctx, r, outcome); !errors.Is(err, ErrInactive) {
		t.Fatalf("late settlement after recovery: %v", err)
	}
	if _, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("pending native Run crossed recovery quarantine: %v", err)
	}
}

func TestNativeCancelWinsAgainstLateSettledOutput(t *testing.T) {
	s, _, _, c := nativeFixture(t)
	ctx := context.Background()
	send(t, s, c, "one", "instruction")
	r := claimNative(t, s)
	if err := s.NativeDeliverySubmitted(ctx, r, "native-id"); err != nil {
		t.Fatal(err)
	}
	if err := s.NativeDeliveryAccepted(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cancel(ctx, "owner", r.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delta(ctx, r, "late delta"); !errors.Is(err, ErrInactive) {
		t.Fatal("late output after cancellation")
	}
	if err := s.CompleteNative(ctx, r, NativeOutcome{Text: "late reply", Settled: true, Stopped: true, Persisted: true}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Run(ctx, "owner", r.ID)
	if err != nil || got.Status != "cancelled" {
		t.Fatalf("cancel overwritten: %+v %v", got, err)
	}
	var messages int
	if err = s.db.QueryRow("SELECT count(*) FROM messages WHERE role='assistant'").Scan(&messages); err != nil || messages != 0 {
		t.Fatal("cancelled output committed")
	}
	if session := nativeSession(t, s, c); session.State != "ready" {
		t.Fatalf("confirmed settled resources not released: %+v", session)
	}
}
