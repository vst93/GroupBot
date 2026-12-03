package storage

import (
	"context"
	"errors"
	"testing"
)

func TestConversationRunStateSnapshotAndBoundedPreview(t *testing.T) {
	s, _, _, c := nativeFixture(t)
	ctx := context.Background()
	send(t, s, c, "one", "current instruction")
	r := claimNative(t, s)
	if err := s.Delta(ctx, r, "older preview"); err != nil {
		t.Fatal(err)
	}
	for range 256 {
		if err := s.Delta(ctx, r, "x"); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := s.ConversationRunState(ctx, "owner", c.ID)
	if err != nil || len(snapshot.Runs) != 1 || snapshot.Runs[0].ID != r.ID || len(snapshot.Previews[r.ID]) != 256 || !snapshot.PreviewTruncated[r.ID] {
		t.Fatalf("snapshot: %+v %v", snapshot, err)
	}
	if err = s.Delta(ctx, r, "after snapshot"); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, "owner", c.ID, snapshot.Cursor, 10)
	if err != nil || len(events) != 1 || events[0].Type != "run.delta" {
		t.Fatalf("snapshot boundary missed delta: %+v %v", events, err)
	}
	if _, err = s.ConversationRunState(ctx, "other", c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign run state: %v", err)
	}
	if _, err = s.ConversationRunState(ctx, "owner", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing conversation: %v", err)
	}
	if _, err = s.Cancel(ctx, "owner", r.ID); err != nil {
		t.Fatal(err)
	}
	snapshot, err = s.ConversationRunState(ctx, "owner", c.ID)
	if err != nil || len(snapshot.Runs) != 1 || snapshot.Runs[0].Status != "cancelled" || len(snapshot.Previews) != 0 {
		t.Fatalf("terminal snapshot not authoritative: %+v %v", snapshot, err)
	}
}

func TestNativeGlobalQuarantineIsVisibleToStatus(t *testing.T) {
	s, _, _, c := nativeFixture(t)
	ctx := context.Background()
	if blocked, err := s.NativeExecutionBlocked(ctx, ""); err != nil || blocked {
		t.Fatalf("initial gate: %v %v", blocked, err)
	}
	send(t, s, c, "one", "test")
	r := claimNative(t, s)
	if blocked, err := s.NativeExecutionBlocked(ctx, r.SessionID); err != nil || blocked {
		t.Fatalf("live FIFO worker was reported blocked: %v %v", blocked, err)
	}
	if blocked, err := s.NativeExecutionBlocked(ctx, ""); err != nil || !blocked {
		t.Fatalf("unowned busy Session was not reported blocked: %v %v", blocked, err)
	}
	if _, err := s.Cancel(ctx, "owner", r.ID); err != nil {
		t.Fatal(err)
	}
	if blocked, err := s.NativeExecutionBlocked(ctx, r.SessionID); err != nil || !blocked {
		t.Fatalf("unknown resources hidden: %v %v", blocked, err)
	}
}
