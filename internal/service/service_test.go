package service

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

type runtimeFunc func(context.Context, runtime.Request, func(string) error) (runtime.Result, error)

func (f runtimeFunc) Run(ctx context.Context, r runtime.Request, emit func(string) error) (runtime.Result, error) {
	return f(ctx, r, emit)
}
func next(t *testing.T, ch <-chan runtime.Request) runtime.Request {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(3 * time.Second):
		t.Fatal("runtime did not start")
		return runtime.Request{}
	}
}
func wait(t *testing.T, s *Service, id, status string) storage.Run {
	t.Helper()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		signal := s.EventSignal()
		r, err := s.Store.Run(context.Background(), "owner", id)
		if err != nil {
			t.Fatal(err)
		}
		if r.Status == status {
			return r
		}
		select {
		case <-signal:
		case <-timer.C:
			t.Fatalf("run %s remained %s, wanted %s", id, r.Status, status)
		}
	}
}
func setup(t *testing.T) (*storage.Store, storage.Agent, storage.Conversation) {
	t.Helper()
	store, err := storage.Open(filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.CreateAgent(context.Background(), "owner", "Agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	c, err := store.CreateConversation(context.Background(), "owner", a.ID, "Main")
	if err != nil {
		t.Fatal(err)
	}
	return store, a, c
}
func submit(t *testing.T, s *Service, c storage.Conversation, key, content string) storage.Run {
	t.Helper()
	_, r, _, err := s.Store.Send(context.Background(), "owner", c.ID, key, content)
	if err != nil {
		t.Fatal(err)
	}
	s.Changed()
	return r
}

func TestCancellationWaitsForExecutionExitBeforeReusingSession(t *testing.T) {
	store, a, c := setup(t)
	started := make(chan runtime.Request, 4)
	drained := make(chan struct{})
	var once sync.Once
	worker := runtimeFunc(func(ctx context.Context, r runtime.Request, emit func(string) error) (runtime.Result, error) {
		started <- r
		if r.Context.Messages[len(r.Context.Messages)-1].Content == "first" {
			<-ctx.Done()
			<-drained
			return runtime.Result{}, ctx.Err()
		}
		if err := emit("reply"); err != nil {
			return runtime.Result{}, err
		}
		return runtime.Result{Text: "reply", Usage: runtime.Usage{Source: "mock"}}, nil
	})
	s, err := Start(store, worker, 2, 16384)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { once.Do(func() { close(drained) }); s.Close(); store.Close() })
	first := submit(t, s, c, "one", "first")
	if r := next(t, started); r.RunID != first.ID {
		t.Fatal("wrong first run")
	}
	second := submit(t, s, c, "two", "second")
	if _, err := s.Cancel(context.Background(), "owner", first.ID); err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateConversation(context.Background(), "owner", a.ID, "Parallel")
	if err != nil {
		t.Fatal(err)
	}
	parallel := submit(t, s, other, "parallel", "other session")
	if r := next(t, started); r.RunID != parallel.ID {
		t.Fatalf("cancelled runtime was still alive when same session restarted: %+v", r)
	}
	wait(t, s, parallel.ID, "completed")
	once.Do(func() { close(drained) })
	if r := next(t, started); r.RunID != second.ID {
		t.Fatal("queued session did not resume after cancellation drained")
	}
	wait(t, s, second.ID, "completed")
	messages, err := store.Messages(context.Background(), "owner", c.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 3 {
		t.Fatalf("cancelled run persisted an assistant message: %+v", messages)
	}
}

func TestContextBudgetFailureDoesNotCallRuntime(t *testing.T) {
	store, _, c := setup(t)
	calls := make(chan struct{}, 1)
	s, err := Start(store, runtimeFunc(func(context.Context, runtime.Request, func(string) error) (runtime.Result, error) {
		calls <- struct{}{}
		return runtime.Result{Text: "unexpected", Usage: runtime.Usage{Source: "mock"}}, nil
	}), 1, 1024)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(); store.Close() })
	r := submit(t, s, c, "large", strings.Repeat("necessary", 300))
	failed := wait(t, s, r.ID, "failed")
	if failed.ErrorCode == nil || *failed.ErrorCode != "context_budget_exceeded" {
		t.Fatalf("unexpected failure: %+v", failed)
	}
	select {
	case <-calls:
		t.Fatal("runtime called despite required context not fitting")
	default:
	}
}

func TestGracefulShutdownPersistsInterruptedRun(t *testing.T) {
	store, _, c := setup(t)
	started := make(chan runtime.Request, 1)
	s, err := Start(store, runtimeFunc(func(ctx context.Context, r runtime.Request, _ func(string) error) (runtime.Result, error) {
		started <- r
		<-ctx.Done()
		return runtime.Result{}, ctx.Err()
	}), 1, 16384)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(); store.Close() })
	r := submit(t, s, c, "shutdown", "test")
	next(t, started)
	s.Close()
	current, err := store.Run(context.Background(), "owner", r.ID)
	if err != nil || current.Status != "interrupted" {
		t.Fatalf("shutdown lost recovery state: %+v %v", current, err)
	}
}
