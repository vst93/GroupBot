package storage

import (
	"context"
	"errors"
	"testing"

	"groupbot/internal/runtime"
)

func TestNativeCallbacksRejectMismatchedRunIdentity(t *testing.T) {
	ctx := context.Background()
	mutations := []struct {
		name   string
		change func(*Run)
	}{
		{"session", func(r *Run) { r.SessionID = "another-session" }},
		{"agent", func(r *Run) { r.AgentID = "another-agent" }},
		{"conversation", func(r *Run) { r.ConversationID = "another-conversation" }},
		{"message", func(r *Run) { r.MessageID = "another-message" }},
		{"runtime", func(r *Run) { r.Runtime = "mock" }},
		{"group", func(r *Run) { r.GroupID = "another-group" }},
		{"missing-fence", func(r *Run) { r.NativeFence = 0 }},
		{"future-fence", func(r *Run) { r.NativeFence++ }},
	}
	callbacks := []struct {
		name  string
		apply func(*Store, Run) error
	}{
		{"input", func(s *Store, r Run) error { _, err := s.NativeInput(ctx, r); return err }},
		{"submitted", func(s *Store, r Run) error { return s.NativeDeliverySubmitted(ctx, r, "native-id") }},
		{"accepted", func(s *Store, r Run) error { return s.NativeDeliveryAccepted(ctx, r) }},
		{"progress", func(s *Store, r Run) error { return s.NativeProgress(ctx, r, "compaction_start", "") }},
		{"delta", func(s *Store, r Run) error { return s.Delta(ctx, r, "wrong writer") }},
		{"complete", func(s *Store, r Run) error {
			return s.CompleteNative(ctx, r, NativeOutcome{Text: "wrong reply", Settled: true, Stopped: true, Persisted: true})
		}},
	}
	for _, cb := range callbacks {
		for _, mutation := range mutations {
			t.Run(cb.name+"/"+mutation.name, func(t *testing.T) {
				s, p, _, c := nativeFixture(t)
				send(t, s, c, "one", "current input")
				otherAgent, err := s.CreateNativeAgent(ctx, "owner", "Other", "", p.ID, 1)
				if err != nil {
					t.Fatal(err)
				}
				otherConversation, err := s.CreateConversation(ctx, "owner", otherAgent.ID, "Other")
				if err != nil {
					t.Fatal(err)
				}
				other := send(t, s, otherConversation, "two", "other context input")
				group, err := s.CreateGroup(ctx, "owner", "Other group", nil)
				if err != nil {
					t.Fatal(err)
				}
				r := claimNative(t, s)
				if cb.name != "submitted" && cb.name != "input" {
					if err := s.NativeDeliverySubmitted(ctx, r, "native-id"); err != nil {
						t.Fatal(err)
					}
				}
				if cb.name == "complete" {
					if err := s.NativeDeliveryAccepted(ctx, r); err != nil {
						t.Fatal(err)
					}
				}
				original := r
				before, err := s.Events(ctx, "owner", c.ID, 0, 200)
				if err != nil {
					t.Fatal(err)
				}
				beforeSession := nativeSession(t, s, c)
				mutation.change(&r)
				// Existing foreign references must be denied by identity checks,
				// not accidentally by a missing-reference foreign-key failure.
				switch mutation.name {
				case "session":
					r.SessionID = other.SessionID
				case "agent":
					r.AgentID = otherAgent.ID
				case "conversation":
					r.ConversationID = other.ConversationID
				case "message":
					r.MessageID = other.MessageID
				case "group":
					r.GroupID = group.ID
				}
				if err := cb.apply(s, r); !errors.Is(err, ErrInactive) && !errors.Is(err, ErrConflict) {
					t.Fatalf("mismatched callback did not fail at identity gate: %v", err)
				}
				after, err := s.Events(ctx, "owner", c.ID, 0, 200)
				if err != nil || len(after) != len(before) || nativeSession(t, s, c) != beforeSession {
					t.Fatal("denied callback changed display or session")
				}
				if err := cb.apply(s, original); err != nil {
					t.Fatalf("denial poisoned valid callback: %v", err)
				}
			})
		}
	}
}

func TestNativeFinalOutcomeCannotBeReinterpreted(t *testing.T) {
	s, _, _, c := nativeFixture(t)
	ctx := context.Background()
	send(t, s, c, "one", "uncertain input")
	r := claimNative(t, s)
	if err := s.NativeDeliverySubmitted(ctx, r, "native-id"); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteNative(ctx, r, NativeOutcome{Code: "native_unknown", Stopped: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteNative(ctx, r, NativeOutcome{Settled: true, Stopped: true, Persisted: true}); err == nil {
		t.Fatal("late outcome reinterpreted a closed unknown delivery as settled")
	}
	if n := nativeSession(t, s, c); n.State != "degraded" {
		t.Fatalf("closed context changed: %+v", n)
	}
}

func TestNativeFenceAdvancesWithoutReplacingContext(t *testing.T) {
	s, _, _, c := nativeFixture(t)
	ctx := context.Background()
	send(t, s, c, "one", "first")
	first := claimNative(t, s)
	if first.NativeFence != 1 {
		t.Fatalf("initial fence=%d", first.NativeFence)
	}
	if err := s.NativeDeliverySubmitted(ctx, first, "native-id"); err != nil {
		t.Fatal(err)
	}
	if err := s.NativeDeliveryAccepted(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteNative(ctx, first, NativeOutcome{Text: "one", Settled: true, Stopped: true, Persisted: true}); err != nil {
		t.Fatal(err)
	}
	before := nativeSession(t, s, c)
	send(t, s, c, "two", "second")
	second := claimNative(t, s)
	if second.NativeFence != 2 || second.SessionID != first.SessionID {
		t.Fatalf("new claim: %+v", second)
	}
	if n := nativeSession(t, s, c); n.NativeID != before.NativeID || n.Reference != before.Reference || n.Generation != before.Generation {
		t.Fatal("execution fence replaced model context")
	}
	if err := s.NativeDeliverySubmitted(ctx, first, "native-id"); !errors.Is(err, ErrInactive) {
		t.Fatalf("stale claim submitted: %v", err)
	}
	if err := s.CompleteNative(ctx, first, NativeOutcome{Code: "native_resource_unknown"}); !errors.Is(err, ErrInactive) {
		t.Fatalf("stale claim changed new resources: %v", err)
	}
	stale := second
	stale.NativeFence = first.NativeFence
	if err := s.Delta(ctx, stale, "wrong generation"); !errors.Is(err, ErrInactive) {
		t.Fatalf("wrong generation wrote: %v", err)
	}
	if err := s.NativeDeliverySubmitted(ctx, second, "native-id"); err != nil {
		t.Fatal(err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteNative(ctx, second, NativeOutcome{Settled: true, Stopped: true, Persisted: true}); !errors.Is(err, ErrInactive) {
		t.Fatalf("pre-restart authority remained live: %v", err)
	}
	if n := nativeSession(t, s, c); n.State != "quarantined" {
		t.Fatalf("restart resource state: %+v", n)
	}
	var claim string
	if err := s.db.QueryRow("SELECT state FROM native_execution_claims WHERE run_id=?", second.ID).Scan(&claim); err != nil || claim != "abandoned" {
		t.Fatalf("recovery claim=%s %v", claim, err)
	}
}

func TestNativeClaimsCannotUseLegacyMutationPaths(t *testing.T) {
	s, _, _, c := nativeFixture(t)
	ctx := context.Background()
	send(t, s, c, "one", "current")
	r := claimNative(t, s)
	r.Runtime = "mock" // Do not trust the caller's discriminator.
	if _, err := s.Input(ctx, r); !errors.Is(err, ErrConflict) {
		t.Fatalf("legacy input: %v", err)
	}
	if err := s.PrepareContext(ctx, r, 0, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("legacy assembler: %v", err)
	}
	if err := s.Finish(ctx, r, runtime.Result{Text: "bypass"}, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("legacy completion: %v", err)
	}
	if err := s.Fail(ctx, r, "bypass"); !errors.Is(err, ErrConflict) {
		t.Fatalf("legacy failure: %v", err)
	}
	if err := s.RecordUsage(ctx, r, runtime.Result{Usage: runtime.Usage{Source: "provider"}}, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("legacy usage: %v", err)
	}
	for _, name := range []string{"memory_propose", "read_message", "write_resource"} {
		if result := s.ExecuteTool(ctx, r.ID, runtime.ToolCall{Name: name, CallID: "bypass", Arguments: []byte(`{}`)}); result.Error != "tool_denied" {
			t.Fatalf("unscoped native tool %s: %+v", name, result)
		}
	}
}

func TestNativeSettlementHasOneTransactionalWinner(t *testing.T) {
	s, _, _, c := nativeFixture(t)
	ctx := context.Background()
	send(t, s, c, "one", "first")
	r := claimNative(t, s)
	if err := s.NativeDeliverySubmitted(ctx, r, "native-id"); err != nil {
		t.Fatal(err)
	}
	if err := s.NativeDeliveryAccepted(ctx, r); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 8)
	for range 8 {
		go func() {
			results <- s.CompleteNative(ctx, r, NativeOutcome{Text: "single reply", Settled: true, Stopped: true, Persisted: true})
		}()
	}
	winners := 0
	for range 8 {
		err := <-results
		if err == nil {
			winners++
		} else if !errors.Is(err, ErrInactive) {
			t.Fatal(err)
		}
	}
	var replies int
	if err := s.db.QueryRow("SELECT count(*) FROM messages WHERE source_run_id=?", r.ID).Scan(&replies); err != nil || winners != 1 || replies != 1 {
		t.Fatalf("settlement winners=%d replies=%d err=%v", winners, replies, err)
	}
}
