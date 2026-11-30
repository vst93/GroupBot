package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func schedulerFixture(t *testing.T) (*storage.Store, storage.Group, storage.Agent, storage.SchedulerJob) {
	t.Helper()
	ctx := context.Background()
	store, err := storage.Open(filepath.Join(t.TempDir(), "scheduler-reconcile.db"))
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
