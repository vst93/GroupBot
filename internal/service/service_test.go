package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

func TestAgentAndGroupCapsSkipBlockedQueues(t *testing.T) {
	store, a, _ := setup(t)
	ctx := context.Background()
	b, err := store.CreateAgent(ctx, "owner", "B", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	g1, err := store.CreateGroup(ctx, "owner", "One", []string{a.ID, b.ID})
	if err != nil {
		t.Fatal(err)
	}
	g2, err := store.CreateGroup(ctx, "owner", "Two", []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	private, err := store.CreateConversation(ctx, "owner", b.ID, "Parallel")
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	var once sync.Once
	started := make(chan runtime.Request, 8)
	s, err := Start(store, runtimeFunc(func(ctx context.Context, r runtime.Request, emit func(string) error) (runtime.Result, error) {
		started <- r
		if r.Context.Messages[len(r.Context.Messages)-1].Content != "parallel" {
			select {
			case <-release:
			case <-ctx.Done():
				return runtime.Result{}, ctx.Err()
			}
		}
		return runtime.Result{Text: "reply", Usage: runtime.Usage{Source: "mock"}}, nil
	}), 4, 16384, Limits{PerAgent: 1, PerGroup: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { once.Do(func() { close(release) }); s.Close(); store.Close() })
	sendGroup := func(group, agent, key string) storage.Run {
		_, runs, _, err := store.SendMessage(ctx, "owner", group, key, key, []string{agent})
		if err != nil {
			t.Fatal(err)
		}
		s.Changed()
		return runs[0]
	}
	first := sendGroup(g1.MainConversationID, a.ID, "first")
	if next(t, started).RunID != first.ID {
		t.Fatal("wrong first run")
	}
	second := sendGroup(g1.MainConversationID, b.ID, "group-blocked")
	third := sendGroup(g2.MainConversationID, a.ID, "agent-blocked")
	parallel := submit(t, s, private, "parallel", "parallel")
	if next(t, started).RunID != parallel.ID {
		t.Fatal("agent/group limit bypassed or independent conversation starved")
	}
	wait(t, s, parallel.ID, "completed")
	once.Do(func() { close(release) })
	ids := map[string]bool{next(t, started).RunID: true, next(t, started).RunID: true}
	if !ids[second.ID] || !ids[third.ID] {
		t.Fatal("blocked queues did not resume")
	}
	wait(t, s, second.ID, "completed")
	wait(t, s, third.ID, "completed")
}

func TestSameAgentRunsInTwoGroupsAndPrivateWithIsolatedContext(t *testing.T) {
	store, a, private := setup(t)
	ctx := context.Background()
	started := make(chan runtime.Request, 3)
	release := make(chan struct{})
	var once sync.Once
	worker := runtimeFunc(func(ctx context.Context, r runtime.Request, _ func(string) error) (runtime.Result, error) {
		started <- r
		select {
		case <-release:
			return runtime.Result{Text: "done", Usage: runtime.Usage{Source: "mock"}}, nil
		case <-ctx.Done():
			return runtime.Result{}, ctx.Err()
		}
	})
	s, err := Start(store, worker, 4, 16384)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { once.Do(func() { close(release) }); s.Close(); store.Close() })
	runs := []storage.Run{}
	for _, marker := range []string{"GROUP_ONE_ONLY", "GROUP_TWO_ONLY"} {
		g, err := store.CreateGroup(ctx, "owner", marker, []string{a.ID})
		if err != nil {
			t.Fatal(err)
		}
		_, rs, _, err := store.SendMessage(ctx, "owner", g.MainConversationID, marker, marker, nil)
		if err != nil {
			t.Fatal(err)
		}
		runs = append(runs, rs[0])
		s.Changed()
	}
	runs = append(runs, submit(t, s, private, "private", "PRIVATE_ONLY"))
	sessions := map[string]bool{}
	for range 3 {
		r := next(t, started)
		if sessions[r.SessionID] {
			t.Fatal("shared Session")
		}
		sessions[r.SessionID] = true
		current := r.Context.Messages[len(r.Context.Messages)-1].Content
		body := r.Context.System
		for _, m := range r.Context.Messages {
			body += m.Content
		}
		for _, marker := range []string{"GROUP_ONE_ONLY", "GROUP_TWO_ONLY", "PRIVATE_ONLY"} {
			if marker != current && strings.Contains(body, marker) {
				t.Fatal("context crossed scope")
			}
		}
	}
	once.Do(func() { close(release) })
	for _, r := range runs {
		wait(t, s, r.ID, "completed")
	}
}

func TestFiveMemberMessagesInvokeOnlyTheirRoutedRuntime(t *testing.T) {
	store, a, _ := setup(t)
	ctx := context.Background()
	agents := []string{a.ID}
	for i := 1; i < 5; i++ {
		member, err := store.CreateAgent(ctx, "owner", fmt.Sprintf("Member %d", i), "", "mock")
		if err != nil {
			t.Fatal(err)
		}
		agents = append(agents, member.ID)
	}
	group, err := store.CreateGroup(ctx, "owner", "Five members", agents)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	s, err := Start(store, runtimeFunc(func(ctx context.Context, r runtime.Request, emit func(string) error) (runtime.Result, error) {
		calls.Add(1)
		return runtime.Result{Text: "reply", Usage: runtime.Usage{Source: "mock"}}, nil
	}), 4, 16384)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(); store.Close() })
	for i, mentions := range [][]string{nil, {agents[4]}} {
		_, runs, _, err := store.SendMessage(ctx, "owner", group.MainConversationID, fmt.Sprint(i), "Respond once", mentions)
		if err != nil || len(runs) != 1 {
			t.Fatalf("route failed: %+v %v", runs, err)
		}
		s.Changed()
		wait(t, s, runs[0].ID, "completed")
	}
	events, err := store.Events(ctx, "owner", group.MainConversationID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	queued := 0
	for _, event := range events {
		if event.Type == "run.queued" {
			queued++
		}
	}
	if calls.Load() != 2 || queued != 2 {
		t.Fatalf("unnecessary inference: calls=%d queued=%d", calls.Load(), queued)
	}
	t.Log("five-member fixture: ordinary=1 runtime call, explicit mention=1; replies enqueue zero additional runs; model costs unknown")
}

func TestRevocationWaitsForCancelledWorkerExit(t *testing.T) {
	store, a, _ := setup(t)
	ctx := context.Background()
	g, err := store.CreateGroup(ctx, "owner", "Guarded", []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan runtime.Request, 1)
	drained := make(chan struct{})
	var once sync.Once
	s, err := Start(store, runtimeFunc(func(ctx context.Context, r runtime.Request, _ func(string) error) (runtime.Result, error) {
		started <- r
		<-ctx.Done()
		<-drained
		return runtime.Result{}, ctx.Err()
	}), 1, 16384)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { once.Do(func() { close(drained) }); s.Close(); store.Close() })
	_, runs, _, err := store.SendMessage(ctx, "owner", g.MainConversationID, "one", "work", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Changed()
	next(t, started)
	if _, err = s.Cancel(ctx, "owner", runs[0].ID); err != nil {
		t.Fatal(err)
	}
	if err = s.SetMember(ctx, "owner", g.ID, a.ID, false); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("scope revoked while process was live: %v", err)
	}
	if err = s.ArchiveAgent(ctx, "owner", a.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("identity archived while process was live: %v", err)
	}
	once.Do(func() { close(drained) })
	s.Close()
	if err = s.SetMember(ctx, "owner", g.ID, a.ID, false); err != nil {
		t.Fatal(err)
	}
}

func TestTaskResolutionWaitsForCancelledWorkerExit(t *testing.T) {
	store, a, _ := setup(t)
	ctx := context.Background()
	group, err := store.CreateGroup(ctx, "owner", "Task guard", []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(ctx, "owner", group.ID, "", storage.TaskSpec{Title: "Guard cancellation", WorkType: "test", Target: "worker", TargetVersion: "v1", Lane: "execute"})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	drained := make(chan struct{})
	var once sync.Once
	s, err := Start(store, runtimeFunc(func(ctx context.Context, request runtime.Request, _ func(string) error) (runtime.Result, error) {
		body, _ := json.Marshal(map[string]any{"task_id": task.ID})
		result := request.HandleTool(ctx, runtime.ToolCall{CallID: "claim", Name: "claim_task", Arguments: body})
		if result.Error != "" {
			t.Errorf("claim failed: %+v", result)
		}
		close(started)
		<-ctx.Done()
		<-drained
		return runtime.Result{}, ctx.Err()
	}), 1, 16384)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { once.Do(func() { close(drained) }); s.Close(); store.Close() })
	_, runs, _, err := store.SendMessage(ctx, "owner", group.MainConversationID, "task", "work", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Changed()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not claim task")
	}
	if _, err = s.Cancel(ctx, "owner", runs[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ResolveTask(ctx, "owner", task.ID, "reset"); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("task lock released while worker was live: %v", err)
	}
	once.Do(func() { close(drained) })
	s.Close()
	resolved, err := s.ResolveTask(ctx, "owner", task.ID, "reset")
	if err != nil || resolved.Status != "pending" {
		t.Fatalf("task not reset after drain: %+v %v", resolved, err)
	}
}

func TestGroupEmergencyStopCancelsRunAndWaitsForWorkerExit(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "group-stop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	agent, err := store.CreateAgent(ctx, "owner", "stop-agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(ctx, "owner", "stop-group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	workerCancelled := make(chan struct{})
	drained := make(chan struct{})
	var drain sync.Once
	worker := runtimeFunc(func(ctx context.Context, _ runtime.Request, _ func(string) error) (runtime.Result, error) {
		started <- struct{}{}
		<-ctx.Done()
		close(workerCancelled)
		<-drained
		return runtime.Result{}, ctx.Err()
	})
	svc, err := Start(store, worker, 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	defer drain.Do(func() { close(drained) })
	_, runs, _, err := store.SendMessage(ctx, "owner", group.MainConversationID, "stop-run", "hold until cancelled", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	svc.Changed()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("runtime did not start")
	}
	control, err := store.GroupControl(ctx, "owner", group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.SetGroupControl(ctx, "owner", group.ID, "stopped", "stale request", control.Revision-1); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("stale stop revision accepted: %v", err)
	}
	if _, err = svc.SetGroupControl(ctx, "owner", group.ID, "not-a-state", "invalid request", control.Revision); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("invalid stop state accepted: %v", err)
	}
	select {
	case <-workerCancelled:
		t.Fatal("stale revision cancelled a live run before rejection")
	default:
	}
	_, queued, _, err := store.SendMessage(ctx, "owner", group.MainConversationID, "pre-stop", "queued before stop", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	type stopResult struct {
		control storage.GroupControl
		err     error
	}
	result := make(chan stopResult, 1)
	go func() {
		stopped, err := svc.SetGroupControl(ctx, "owner", group.ID, "stopped", "operator emergency stop", control.Revision)
		result <- stopResult{stopped, err}
	}()
	select {
	case <-workerCancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("emergency stop did not signal cancellation")
	}
	if _, _, _, err = store.SendMessage(ctx, "owner", group.MainConversationID, "during-stop", "new work during drain", []string{agent.ID}); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("group admitted work while draining: %v", err)
	}
	if item, err := store.Run(ctx, "owner", queued[0].ID); err != nil || item.Status != "cancelled" {
		t.Fatalf("queued run did not cancel before drain: %+v %v", item, err)
	}
	select {
	case got := <-result:
		t.Fatalf("emergency stop returned before drain: %+v", got)
	default:
	}
	drain.Do(func() { close(drained) })
	var stopped storage.GroupControl
	select {
	case got := <-result:
		stopped, err = got.control, got.err
	case <-time.After(3 * time.Second):
		t.Fatal("emergency stop did not finish after drain")
	}
	if err != nil || stopped.ExecutionState != "stopped" {
		t.Fatalf("emergency stop: %+v %v", stopped, err)
	}
	run, err := store.Run(ctx, "owner", runs[0].ID)
	if err != nil || run.Status != "cancelled" {
		t.Fatalf("run not cancelled: %+v %v", run, err)
	}
	if _, err = store.SetGroupControl(ctx, "owner", group.ID, "running", "", stopped.Revision); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("stopped group resumed through ordinary control: %v", err)
	}
	if _, err = store.CreateJob(ctx, "owner", storage.JobSpec{GroupID: group.ID, AgentID: agent.ID, EventKey: "post-stop", Payload: []byte(`{}`)}); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("stopped group accepted a job: %v", err)
	}
}

func TestGroupPauseStaysInEffectWhenCallerStopsWaiting(t *testing.T) {
	store, agent, _ := setup(t)
	defer store.Close()
	ctx := t.Context()
	group, err := store.CreateGroup(ctx, "owner", "Pause group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	cancelled := make(chan struct{})
	drain := make(chan struct{})
	worker := runtimeFunc(func(ctx context.Context, _ runtime.Request, _ func(string) error) (runtime.Result, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		<-drain
		return runtime.Result{}, ctx.Err()
	})
	svc, err := Start(store, worker, 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	defer close(drain)
	_, runs, _, err := store.SendMessage(ctx, "owner", group.MainConversationID, "before-pause", "active before pause", nil)
	if err != nil || len(runs) != 1 {
		t.Fatalf("submit run: %+v %v", runs, err)
	}
	svc.Changed()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("runtime did not start")
	}
	control, err := store.GroupControl(ctx, "owner", group.ID)
	if err != nil {
		t.Fatal(err)
	}
	request, disconnect := context.WithCancel(ctx)
	defer disconnect()
	paused := make(chan error, 1)
	go func() {
		_, err := svc.SetGroupControl(request, "owner", group.ID, "paused", "pause during active run", control.Revision)
		paused <- err
	}()
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("pause did not signal cancellation")
	}
	disconnect()
	select {
	case err := <-paused:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("pause wait did not observe disconnect: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("pause kept waiting after disconnect")
	}
	current, err := store.GroupControl(ctx, "owner", group.ID)
	if err != nil || current.ExecutionState != "paused" || current.Revision != control.Revision+1 {
		t.Fatalf("pause was not durable: %+v %v", current, err)
	}
	if _, err := svc.SetGroupControl(ctx, "owner", group.ID, "running", "too early", current.Revision); !errors.Is(err, storage.ErrConflict) {
		t.Fatalf("group resumed while draining: %v", err)
	}
}

func TestPeriodicWatchdogReapsExpiredSchedulerLeaseWithoutNewEvents(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "watchdog.db")
	store, err := storage.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	agent, err := store.CreateAgent(ctx, "owner", "watchdog-agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(ctx, "owner", "watchdog-group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := store.CreateGoal(ctx, "owner", group.ID, storage.GoalSpec{Title: "watchdog goal", Objective: "expire a dead lease", AcceptanceCriteria: []string{"periodic reap"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = store.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	job, err := store.CreateJob(ctx, "owner", storage.JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: "watchdog-expiry", Payload: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.TransitionGoal(ctx, "owner", goal.ID, "pause", goal.Revision); err != nil {
		t.Fatal(err)
	}
	svc, err := Start(store, runtime.Mock{}, 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	time.Sleep(100 * time.Millisecond)
	deadlineValue := time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rawDB.Close()
	if _, err = rawDB.ExecContext(ctx, "UPDATE scheduler_jobs SET status='leased',lease_owner='dead-worker',lease_until=? WHERE id=?", deadlineValue, job.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		current, readErr := store.Job(ctx, "owner", job.ID)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if current.Status == "interrupted" {
			if current.ErrorCode != "lease_expired" {
				t.Fatalf("watchdog reason: %+v", current)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	current, _ := store.Job(ctx, "owner", job.ID)
	t.Fatalf("periodic watchdog did not reap an expired lease without a new wake event: %+v", current)
}

func TestCodexRuntimeRoutesAsIndependentGroupMemberWithLocalAppServer(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "codex-group.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	binary := filepath.Join(t.TempDir(), "codex-fake.mjs")
	script := `#!/usr/bin/env node
import { createInterface } from "node:readline";
const rl = createInterface({ input: process.stdin });
const send = (frame) => process.stdout.write(JSON.stringify(frame) + "\n");
const threadId = "thread-independent-member";
rl.on("line", (line) => {
  const req = JSON.parse(line);
  if (req.method === "initialize") send({ id: req.id, result: { userAgent: "fake-codex" } });
  if (req.method === "thread/start") send({ id: req.id, result: {
    thread: { id: threadId }, activePermissionProfile: { id: ":read-only" },
    sandbox: { type: "readOnly", networkAccess: false },
    runtimeWorkspaceRoots: [req.params.cwd]
  }});
  if (req.method === "turn/start") {
    send({ id: req.id, result: { turn: { id: "turn-independent-member", status: "inProgress" } } });
    send({ method: "item/agentMessage/delta", params: {
      threadId, turnId: "turn-independent-member", itemId: "answer", delta: "Codex member reply"
    }});
    send({ method: "turn/completed", params: {
      threadId, turn: { id: "turn-independent-member", status: "completed", items: [] }
    }});
  }
});
`
	if err = os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	agent, err := store.CreateAgent(ctx, "owner", "Codex reviewer", "Review independently.", "codex", "codex-model")
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(ctx, "owner", "Runtime isolated group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	model := runtime.Model{Runtime: "codex", ID: "codex-model", Name: "Local fake", Provider: "codex-cli", Model: "model-under-test", TimeoutMS: 5000}
	router := &runtime.Router{Models: []runtime.Model{model}, Codex: &runtime.Codex{BinaryPath: binary, DataDir: filepath.Join(t.TempDir(), "codex-data")}}
	svc, err := Start(store, router, 2, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	_, runs, _, err := store.SendMessage(ctx, "owner", group.MainConversationID, "codex-member-request", "Please review this result", []string{agent.ID})
	if err != nil || len(runs) != 1 || runs[0].AgentID != agent.ID || runs[0].Runtime != "codex" || runs[0].ModelID != model.ID {
		t.Fatalf("Codex member identity not bound: %+v %v", runs, err)
	}
	svc.Changed()
	completed := wait(t, svc, runs[0].ID, "completed")
	if completed.Runtime != "codex" || completed.AgentID != agent.ID {
		t.Fatalf("Run identity changed: %+v", completed)
	}
	messages, err := store.Messages(ctx, "owner", group.MainConversationID, 0, 20)
	if err != nil || len(messages) != 2 || messages[1].Content != "Codex member reply" || messages[1].AuthorAgentID != agent.ID {
		t.Fatalf("Codex member reply not isolated and persisted: %+v %v", messages, err)
	}
}
