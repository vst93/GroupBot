package storage

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func fixture(t *testing.T) (*Store, Conversation) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a, err := s.CreateAgent(context.Background(), "owner", "Agent", "Be concise", "mock")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateConversation(context.Background(), "owner", a.ID, "Private")
	if err != nil {
		t.Fatal(err)
	}
	return s, c
}
func send(t *testing.T, s *Store, c Conversation, key, content string) Run {
	t.Helper()
	_, r, _, err := s.Send(context.Background(), "owner", c.ID, key, content)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestConcurrentIdempotencyAndOwnership(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	ids := make(chan string, 16)
	errs := make(chan error, 16)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			_, r, _, err := s.Send(ctx, "owner", c.ID, "one-key", "hello")
			if err != nil {
				errs <- err
			} else {
				ids <- r.ID
			}
		})
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	first := ""
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Fatal("duplicate run created")
		}
	}
	messages, err := s.Messages(ctx, "owner", c.ID, 0, 100)
	if err != nil || len(messages) != 1 {
		t.Fatalf("messages=%v err=%v", messages, err)
	}
	events, err := s.Events(ctx, "owner", c.ID, 0, 100)
	if err != nil || len(events) != 2 {
		t.Fatalf("events=%v err=%v", events, err)
	}
	if _, _, _, err := s.Send(ctx, "owner", c.ID, "one-key", "changed"); !errors.Is(err, ErrConflict) {
		t.Fatalf("idempotency conflict: %v", err)
	}
	if _, _, _, err := s.Send(ctx, "other", c.ID, "other-key", "injected"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign owner send: %v", err)
	}
	if _, err := s.Events(ctx, "other", c.ID, 0, 100); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign owner events: %v", err)
	}
	if _, err := s.Run(ctx, "other", first); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign owner run: %v", err)
	}
}

func TestQueuedContextIncludesPriorReplyButNotFutureUser(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	r1 := send(t, s, c, "one", "first")
	r2 := send(t, s, c, "two", "second")
	send(t, s, c, "three", "future-user")
	claimed, err := s.Claim(ctx)
	if err != nil || claimed.ID != r1.ID {
		t.Fatalf("claim: %+v %v", claimed, err)
	}
	if _, err := s.Claim(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session double active: %v", err)
	}
	input, err := s.Input(ctx, claimed)
	if err != nil || len(input.History) != 0 {
		t.Fatalf("future input leaked: %+v %v", input, err)
	}
	if err := s.PrepareContext(ctx, claimed, 100, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, claimed, "first-reply", 100); err != nil {
		t.Fatal(err)
	}
	claimed, err = s.Claim(ctx)
	if err != nil || claimed.ID != r2.ID {
		t.Fatalf("second claim: %+v %v", claimed, err)
	}
	input, err = s.Input(ctx, claimed)
	if err != nil {
		t.Fatal(err)
	}
	if len(input.History) != 2 || input.History[0].Content != "first-reply" || input.Current.Content != "second" {
		t.Fatalf("wrong queued context: %+v", input)
	}
	for _, m := range input.History {
		if m.Content == "future-user" {
			t.Fatal("future user leaked")
		}
	}
	if _, err := s.Cancel(ctx, "owner", r2.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, claimed, "late reply", 100); !errors.Is(err, ErrInactive) {
		t.Fatalf("late completion accepted: %v", err)
	}
	messages, err := s.Messages(ctx, "owner", c.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 4 {
		t.Fatalf("late message persisted: %+v", messages)
	}
	u, err := s.Usage(ctx, "owner", r1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if u.Source != "mock" || u.InputTokens != nil || u.CostUSD != nil {
		t.Fatalf("mock usage misrepresented: %+v", u)
	}
}

func TestRestartReconcilesUnknownRunAndRetainsQueuedMessages(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "data.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAgent(ctx, "owner", "Agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateConversation(ctx, "owner", a.ID, "Chat")
	if err != nil {
		t.Fatal(err)
	}
	first := send(t, s, c, "one", "unknown outcome")
	second := send(t, s, c, "two", "queued")
	if _, err := s.Claim(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("second server acquired live data directory")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := s.Run(ctx, "owner", first.ID)
	if err != nil || r.Status != "interrupted" || r.ErrorCode == nil || *r.ErrorCode != "recovery_required" {
		t.Fatalf("recovery: %+v %v", r, err)
	}
	if _, err := s.Claim(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown outcome did not block its session")
	}
	if _, err := s.Cancel(ctx, "owner", first.ID); err != nil {
		t.Fatal(err)
	}
	r, err = s.Claim(ctx)
	if err != nil || r.ID != second.ID {
		t.Fatalf("durable queued run lost: %+v %v", r, err)
	}
	messages, err := s.Messages(ctx, "owner", c.ID, 0, 100)
	if err != nil || len(messages) != 2 {
		t.Fatalf("messages lost: %v %v", messages, err)
	}
	events, err := s.Events(ctx, "owner", c.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range events {
		if e.Type == "run.interrupted" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("recovery repeated its event: %d", count)
	}
}

func TestMigrationChecksumDetectsUnexpectedSchemaEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE schema_migrations SET checksum='wrong'"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = Open(path); err == nil {
		s.Close()
		t.Fatal("changed migration silently accepted")
	}
}

func TestSessionQueueUsesMessageOrderEvenWhenWallClockMovesBack(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	first := send(t, s, c, "first", "first")
	second := send(t, s, c, "second", "second")
	if _, err := s.db.Exec("UPDATE runs SET created_at='2000-01-01T00:00:00Z' WHERE id=?", second.ID); err != nil {
		t.Fatal(err)
	}
	claimed, err := s.Claim(ctx)
	if err != nil || claimed.ID != first.ID {
		t.Fatalf("clock skew reordered the session: %+v %v", claimed, err)
	}
}
