package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestSchedulerWaitingJobReconcilesRunTerminalState(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(filepath.Join(t.TempDir(), "scheduler-reconcile.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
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
	svc, err := Start(store, runtime.Mock{}, 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	svc.Changed()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		current, readErr := store.Job(ctx, "owner", job.ID)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if current.Status == "completed" && current.RunID != "" {
			run, runErr := store.Run(ctx, "owner", current.RunID)
			if runErr != nil {
				t.Fatal(runErr)
			}
			if run.Status != "completed" {
				t.Fatalf("job completed before run: %+v", run)
			}
			return
		}
		if current.Status == "failed" || current.Status == "interrupted" {
			t.Fatalf("scheduler job failed: %+v", current)
		}
		time.Sleep(10 * time.Millisecond)
	}
	current, _ := store.Job(ctx, "owner", job.ID)
	t.Fatalf("waiting scheduler job did not reconcile to terminal Run: %+v", current)
}
