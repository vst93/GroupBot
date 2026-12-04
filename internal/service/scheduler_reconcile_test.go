package service

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func schedulerFixture(t *testing.T) (*storage.Store, storage.Group, storage.Agent, storage.SchedulerJob) {
	t.Helper()
	return schedulerFixtureAt(t, filepath.Join(t.TempDir(), "scheduler-reconcile.db"))
}

func schedulerFixtureAt(t *testing.T, path string) (*storage.Store, storage.Group, storage.Agent, storage.SchedulerJob) {
	t.Helper()
	ctx := context.Background()
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	agent, err := store.CreateAgent(ctx, "owner", "scheduler member", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(ctx, "owner", "scheduler group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := store.CreateGoal(ctx, "owner", group.ID, storage.GoalSpec{Title: "scheduled goal", Objective: "reconcile durable scheduler state", AcceptanceCriteria: []string{"job matches final run"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = store.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	job, err := store.CreateJob(ctx, "owner", storage.JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: "reconcile-terminal", Payload: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	return store, group, agent, job
}

func waitSchedulerJob(t *testing.T, store *storage.Store, id, status string) storage.SchedulerJob {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		job, err := store.Job(context.Background(), "owner", id)
		if err != nil {
			t.Fatal(err)
		}
		if job.Status == status {
			return job
		}
		if job.Status == "failed" || job.Status == "cancelled" || job.Status == "interrupted" {
			t.Fatalf("scheduler Job reached %s, waiting for %s: %+v", job.Status, status, job)
		}
		time.Sleep(10 * time.Millisecond)
	}
	job, _ := store.Job(context.Background(), "owner", id)
	t.Fatalf("scheduler Job remained %s, wanted %s: %+v", job.Status, status, job)
	return storage.SchedulerJob{}
}

func TestSchedulerWaitingJobReconcilesRunTerminalState(t *testing.T) {
	ctx := context.Background()
	store, _, _, job := schedulerFixture(t)
	mockSvc, err := Start(store, runtime.Mock{}, 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer mockSvc.Close()
	mockSvc.Changed()
	completed := waitSchedulerJob(t, store, job.ID, "completed")
	run, err := store.Run(ctx, "owner", completed.RunID)
	if err != nil || run.Status != "completed" {
		t.Fatalf("associated Run not completed: %+v %v", run, err)
	}
}

func TestSchedulerHandoffFailureRollsBackRun(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "scheduler-handoff.db")
	store, group, agent, job := schedulerFixtureAt(t, path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_first_handoff BEFORE INSERT ON events
		WHEN NEW.type='scheduler.job_handoff'
		AND EXISTS (SELECT 1 FROM scheduler_jobs WHERE id=json_extract(NEW.data,'$.job_id') AND event_key='reconcile-terminal')
		BEGIN SELECT RAISE(ABORT, 'injected Job handoff failure'); END`); err != nil {
		t.Fatal(err)
	}
	control, err := store.CreateJob(ctx, "owner", storage.JobSpec{
		GroupID: group.ID, GoalID: job.GoalID, AgentID: agent.ID, EventKey: "independent-control-job",
	})
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	worker := runtimeFunc(func(ctx context.Context, request runtime.Request, emit func(string) error) (runtime.Result, error) {
		calls.Add(1)
		return (runtime.Mock{}).Run(ctx, request, emit)
	})
	start := func() *Service {
		t.Helper()
		svc, err := Start(store, worker, 1, 4096)
		if err != nil {
			t.Fatal(err)
		}
		return svc
	}
	svc := start()
	defer func() { svc.Close() }()
	waitSchedulerJob(t, store, control.ID, "completed")
	faulted, err := store.Job(ctx, "owner", job.ID)
	if err != nil || faulted.Status != "leased" || faulted.Attempt != 1 || faulted.RunID != "" {
		t.Fatalf("failed handoff changed the lease: %+v %v", faulted, err)
	}
	state, err := store.ConversationRunState(ctx, "owner", group.MainConversationID)
	if err != nil || len(state.Runs) != 1 || calls.Load() != 1 {
		t.Fatalf("failed handoff left an executable Run: runs=%d calls=%d err=%v", len(state.Runs), calls.Load(), err)
	}
	messages, err := store.Messages(ctx, "owner", group.MainConversationID, 0, 20)
	if err != nil || len(messages) != 2 {
		t.Fatalf("failed handoff left a message: count=%d err=%v", len(messages), err)
	}

	svc.Close()
	if _, err = db.ExecContext(ctx, "DROP TRIGGER fail_first_handoff"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE scheduler_jobs SET lease_until='2000-01-01T00:00:00Z' WHERE id=?", job.ID); err != nil {
		t.Fatal(err)
	}
	svc = start()
	expired := waitSchedulerJob(t, store, job.ID, "interrupted")
	if expired.ErrorCode != "lease_expired" || expired.Attempt != 1 || calls.Load() != 1 {
		t.Fatalf("restart did not preserve the held Job: %+v calls=%d", expired, calls.Load())
	}
	if _, err = store.ResolveExpiredJob(ctx, "owner", job.ID, expired.Fence); err != nil {
		t.Fatal(err)
	}
	svc.Changed()
	completed := waitSchedulerJob(t, store, job.ID, "completed")
	if completed.Attempt != 2 || completed.Fence != expired.Fence+1 || completed.RunID == "" || calls.Load() != 2 {
		t.Fatalf("unexpected reconciliation: %+v calls=%d", completed, calls.Load())
	}
}

func TestSchedulerWaitingJobReconcilesFailedRun(t *testing.T) {
	store, _, _, job := schedulerFixture(t)
	failedRuntime := runtimeFunc(func(context.Context, runtime.Request, func(string) error) (runtime.Result, error) {
		return runtime.Result{}, errors.New("fixture runtime failure")
	})
	svc, err := Start(store, failedRuntime, 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	svc.Changed()
	failed := waitSchedulerJob(t, store, job.ID, "failed")
	run, err := store.Run(context.Background(), "owner", failed.RunID)
	if err != nil || run.Status != "failed" {
		t.Fatalf("failed Job does not match Run: %+v %v", run, err)
	}
}

func TestSchedulerWaitingJobReconcilesCancelledRun(t *testing.T) {
	store, _, _, job := schedulerFixture(t)
	entered := make(chan runtime.Request, 1)
	release := make(chan struct{})
	blocking := runtimeFunc(func(ctx context.Context, request runtime.Request, _ func(string) error) (runtime.Result, error) {
		entered <- request
		<-release
		return runtime.Result{}, ctx.Err()
	})
	svc, err := Start(store, blocking, 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	svc.Changed()
	waiting := waitSchedulerJob(t, store, job.ID, "waiting")
	request := next(t, entered)
	if request.RunID != waiting.RunID {
		t.Fatalf("scheduled Run mismatch: %+v %+v", request, waiting)
	}
	if _, err = store.Cancel(context.Background(), "owner", request.RunID); err != nil {
		t.Fatal(err)
	}
	close(release)
	cancelled := waitSchedulerJob(t, store, job.ID, "cancelled")
	run, err := store.Run(context.Background(), "owner", cancelled.RunID)
	if err != nil || run.Status != "cancelled" {
		t.Fatalf("cancelled Job does not match Run: %+v %v", run, err)
	}
}

func TestSchedulerFailureBackoffPreventsImmediateModelRedispatch(t *testing.T) {
	ctx := context.Background()
	store, err := storage.OpenNativeDevelopment(filepath.Join(t.TempDir(), "scheduler-backoff.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	agent, err := store.CreateAgent(ctx, "owner", "backoff agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(ctx, "owner", "backoff group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := store.CreateGoal(ctx, "owner", group.ID, storage.GoalSpec{Title: "backoff Goal", Objective: "do not retry failures immediately", AcceptanceCriteria: []string{"backoff prevents redispatch"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = store.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.SetGoalLoop(ctx, "owner", goal.ID, storage.GoalLoopPatch{FailureLimit: 3, BaseBackoffSeconds: 30, MaxBackoffSeconds: 60}); err != nil {
		t.Fatal(err)
	}
	first, err := store.CreateJob(ctx, "owner", storage.JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: "first-known-failure"})
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	failedRuntime := runtimeFunc(func(context.Context, runtime.Request, func(string) error) (runtime.Result, error) {
		calls.Add(1)
		return runtime.Result{}, errors.New("fixture provider failure")
	})
	svc, err := Start(store, failedRuntime, 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	svc.Changed()
	failed := waitSchedulerJob(t, store, first.ID, "failed")
	state, err := store.GoalLoop(ctx, "owner", goal.ID)
	if err != nil || state.FailureCount != 1 || state.NextDispatchAt == "" {
		t.Fatalf("service did not persist failure backoff: %+v %v", state, err)
	}
	second, err := store.CreateJob(ctx, "owner", storage.JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: "job-during-backoff"})
	if err != nil {
		t.Fatal(err)
	}
	svc.Changed()
	time.Sleep(150 * time.Millisecond)
	current, err := store.Job(ctx, "owner", second.ID)
	if err != nil || current.Status != "queued" {
		t.Fatalf("job dispatched during backoff: %+v %v", current, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("failure backoff did not bound runtime calls: calls=%d first=%+v", calls.Load(), failed)
	}
}

func TestSchedulerWaitingJobReconcilesInterruptedRun(t *testing.T) {
	store, _, _, job := schedulerFixture(t)
	entered := make(chan runtime.Request, 1)
	release := make(chan struct{})
	blocking := runtimeFunc(func(ctx context.Context, request runtime.Request, _ func(string) error) (runtime.Result, error) {
		entered <- request
		<-release
		return runtime.Result{}, ctx.Err()
	})
	svc, err := Start(store, blocking, 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	svc.Changed()
	waiting := waitSchedulerJob(t, store, job.ID, "waiting")
	request := next(t, entered)
	if request.RunID != waiting.RunID {
		t.Fatalf("scheduled Run mismatch: %+v %+v", request, waiting)
	}
	run, err := store.Run(context.Background(), "owner", request.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Interrupt(context.Background(), run, "fixture_interrupt"); err != nil {
		t.Fatal(err)
	}
	close(release)
	interrupted := waitSchedulerJob(t, store, job.ID, "interrupted")
	settled, err := store.Run(context.Background(), "owner", interrupted.RunID)
	if err != nil || settled.Status != "interrupted" {
		t.Fatalf("interrupted Job does not match Run: %+v %v", settled, err)
	}
}
