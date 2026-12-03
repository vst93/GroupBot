package storage

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestReflectionBudgetCountsClaimsAfterTerminalSettlementAndReopen(t *testing.T) {
	for _, status := range []string{"rejected", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "reflection.db")
			s, err := OpenNativeDevelopment(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			agent, err := s.CreateAgent(ctx, "owner", "Reviewer", "", "mock")
			if err != nil {
				t.Fatal(err)
			}
			group, err := s.CreateGroup(ctx, "owner", "Reflection budget", []string{agent.ID})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.SetReflectionControl(ctx, "owner", group.ID, 0, true, 1); err != nil {
				t.Fatal(err)
			}
			first, err := s.EnqueueReflection(ctx, "owner", group.ID, "", "", "owner.requested", "first")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.EnqueueReflection(ctx, "owner", group.ID, "", "", "owner.requested", "second"); err != nil {
				t.Fatal(err)
			}
			leased, err := s.ClaimReflection(ctx, "owner", "worker", time.Minute)
			if err != nil || leased.ID != first.ID {
				t.Fatalf("first claim: %+v %v", leased, err)
			}
			if _, err = s.CompleteReflection(ctx, "owner", first.ID, "worker", status, "", "fixture"); err != nil {
				t.Fatal(err)
			}
			if err = s.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := OpenNativeDevelopment(path)
			if err != nil {
				t.Fatal(err)
			}
			s = reopened
			if _, err = s.ClaimReflection(ctx, "owner", "worker", time.Minute); !errors.Is(err, ErrNotFound) {
				t.Fatalf("%s released the daily reservation after reopen: %v", status, err)
			}
		})
	}
}

func TestReflectionBudgetCountsBacklogOnClaimDay(t *testing.T) {
	s, _, agent, _ := nativeFixture(t)
	ctx := t.Context()
	group, err := s.CreateNativeGroup(ctx, "owner", "Backlog", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetReflectionControl(ctx, "owner", group.ID, 0, true, 1); err != nil {
		t.Fatal(err)
	}
	old, err := s.EnqueueReflection(ctx, "owner", group.ID, "", "", "owner.requested", "old")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE reflection_requests SET created_at='2000-01-01T00:00:00Z' WHERE id=?", old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.EnqueueReflection(ctx, "owner", group.ID, "", "", "owner.requested", "new"); err != nil {
		t.Fatal(err)
	}
	leased, err := s.ClaimReflection(ctx, "owner", "worker", time.Minute)
	if err != nil || leased.ID != old.ID {
		t.Fatalf("claim old backlog: %+v %v", leased, err)
	}
	if _, err = s.ClaimReflection(ctx, "owner", "worker", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("backlog did not consume today's budget: %v", err)
	}
}

func TestReflectionBudgetMigrationPreservesPriorClaims(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "reflection.db")
	s, err := OpenNativeDevelopment(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	agent, err := s.CreateAgent(ctx, "owner", "Reviewer", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateGroup(ctx, "owner", "Existing reflection budget", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetReflectionControl(ctx, "owner", group.ID, 0, true, 2); err != nil {
		t.Fatal(err)
	}
	first, err := s.EnqueueReflection(ctx, "owner", group.ID, "", "", "owner.requested", "first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.EnqueueReflection(ctx, "owner", group.ID, "", "", "owner.requested", "second")
	if err != nil {
		t.Fatal(err)
	}
	// Recreate the pre-migration schema by removing only the additive change.
	if _, err = s.db.ExecContext(ctx, `DROP TABLE reflection_daily_claims;
		DELETE FROM schema_migrations WHERE version='035_reflection_daily_claims.sql';`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE reflection_requests SET status='rejected',attempt=2 WHERE id=?", first.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenNativeDevelopment(path)
	if err != nil {
		t.Fatal(err)
	}
	s = reopened
	if err = s.IntegrityCheck(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimReflection(ctx, "owner", "worker", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("upgrade lost prior claimed attempts: %v", err)
	}
	items, err := s.ReflectionRequests(ctx, "owner", group.ID, 10)
	if err != nil || len(items) != 2 {
		t.Fatalf("upgrade changed request count: %+v %v", items, err)
	}
	for _, item := range items {
		if item.ID == first.ID && item.Status == "rejected" && item.Attempt == 2 ||
			item.ID == second.ID && item.Status == "queued" && item.Attempt == 0 {
			continue
		}
		t.Fatalf("upgrade changed a request: %+v", item)
	}
}

func TestExpiredReflectionDispatchSettlesAfterRecovery(t *testing.T) {
	s, _, agent, _ := nativeFixture(t)
	ctx := t.Context()
	group, err := s.CreateNativeGroup(ctx, "owner", "Reflection recovery", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetReflectionControl(ctx, "owner", group.ID, 0, true, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = s.EnqueueReflection(ctx, "owner", group.ID, "", "", "owner.requested", "recovery"); err != nil {
		t.Fatal(err)
	}
	leased, err := s.ClaimReflection(ctx, "owner", "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	groupSend(t, s, group.MainConversationID, "dispatch", "Reflect", agent.ID)
	run := claimNative(t, s)
	if _, err = s.SetReflectionDispatch(ctx, "owner", leased.ID, "worker", run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE reflection_requests SET lease_until='2000-01-01T00:00:00Z' WHERE id=?", leased.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CompleteReflection(ctx, "owner", leased.ID, "worker", "rejected", "", "fixture"); !errors.Is(err, ErrConflict) {
		t.Fatalf("expired lease settled a running Run: %v", err)
	}
	if err = s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []struct{ worker, status string }{{"other-worker", "rejected"}, {"worker", "completed"}} {
		if _, err = s.CompleteReflection(ctx, "owner", leased.ID, invalid.worker, invalid.status, "", "fixture"); !errors.Is(err, ErrConflict) {
			t.Fatalf("invalid recovery settlement accepted: %v", err)
		}
	}
	settled, err := s.CompleteReflection(ctx, "owner", leased.ID, "worker", "rejected", "", "reflection_run_interrupted")
	if err != nil || settled.Status != "rejected" || settled.DispatchRunID != run.ID || settled.Attempt != 1 {
		t.Fatalf("expired dispatch failed to settle after recovery: %+v %v", settled, err)
	}
}

func TestReflectionBudgetChargesExpiredReclaimsToCurrentDay(t *testing.T) {
	s, _, agent, _ := nativeFixture(t)
	ctx := t.Context()
	group, err := s.CreateNativeGroup(ctx, "owner", "Reclaim", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetReflectionControl(ctx, "owner", group.ID, 0, true, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = s.EnqueueReflection(ctx, "owner", group.ID, "", "", "owner.requested", "reclaim"); err != nil {
		t.Fatal(err)
	}
	first, err := s.ClaimReflection(ctx, "owner", "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	expire := func() {
		t.Helper()
		if _, err := s.db.ExecContext(ctx, "UPDATE reflection_requests SET lease_until='2000-01-01T00:00:00Z' WHERE id=?", first.ID); err != nil {
			t.Fatal(err)
		}
	}
	expire()
	if _, err = s.ClaimReflection(ctx, "owner", "other", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expiry freed quota on claim day: %v", err)
	}
	// Place the first attempt on an earlier UTC day to exercise the next-day gate.
	if _, err = s.db.ExecContext(ctx, "UPDATE reflection_daily_claims SET claim_day='2000-01-01' WHERE group_id=?", group.ID); err != nil {
		t.Fatal(err)
	}
	again, err := s.ClaimReflection(ctx, "owner", "other", time.Minute)
	if err != nil || again.ID != first.ID || again.Attempt != 2 {
		t.Fatalf("earlier day blocked a fresh reservation: %+v %v", again, err)
	}
	expire()
	if _, err = s.ClaimReflection(ctx, "owner", "third", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reclaim did not consume the current day's quota: %v", err)
	}
}
