package service

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestServiceWatchdogPausesStalledConfiguredGoalWithoutModelCall(t *testing.T) {
	store, err := storage.OpenNativeDevelopment(t.TempDir() + "/watchdog-service.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	agent, err := store.CreateAgent(ctx, "owner", "watchdog agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(ctx, "owner", "watchdog service group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := store.CreateGoal(ctx, "owner", group.ID, storage.GoalSpec{Title: "watchdog service Goal", Objective: "pause stale queued work", AcceptanceCriteria: []string{"persisted watchdog pause"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = store.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(ctx, "owner", group.ID, "", storage.TaskSpec{Title: "waiting work", WorkType: "test", Target: "watchdog", TargetVersion: "v1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.CreateJob(ctx, "owner", storage.JobSpec{GroupID: group.ID, GoalID: goal.ID, TaskID: task.ID, AgentID: agent.ID, EventKey: "watchdog-service-work"}); err != nil {
		t.Fatal(err)
	}
	if _, err = store.SetGoalLoop(ctx, "owner", goal.ID, storage.GoalLoopPatch{FailureLimit: 3, BaseBackoffSeconds: 1, MaxBackoffSeconds: 4, NoProgressSeconds: 1}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	var calls atomic.Int32
	svc, err := Start(store, runtimeFunc(func(context.Context, runtime.Request, func(string) error) (runtime.Result, error) {
		calls.Add(1)
		return runtime.Result{Usage: runtime.Usage{Source: "fixture"}}, nil
	}), 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		current, e := store.Goal(ctx, "owner", goal.ID)
		if e != nil {
			t.Fatal(e)
		}
		if current.Status == "paused" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	current, err := store.Goal(ctx, "owner", goal.ID)
	if err != nil || current.Status != "paused" {
		t.Fatalf("service watchdog failed to pause Goal: %+v %v", current, err)
	}
	if calls.Load() != 0 {
		t.Fatalf("watchdog pause manufactured model execution: %d", calls.Load())
	}
}

func TestEnabledDriveDoesNotManufactureModelWorkWhenIdle(t *testing.T) {
	store, err := storage.OpenNativeDevelopment(t.TempDir() + "/idle-drive.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	agent, err := store.CreateAgent(context.Background(), "owner", "idle Drive agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(context.Background(), "owner", "idle Drive group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.UpdateDrive(context.Background(), "owner", agent.ID, storage.DrivePatch{ExpectedRevision: 0, InitiativeLevel: 3, Focus: "explore", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	svc, err := Start(store, runtimeFunc(func(context.Context, runtime.Request, func(string) error) (runtime.Result, error) {
		calls.Add(1)
		return runtime.Result{Usage: runtime.Usage{Source: "fixture"}}, nil
	}), 1, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	select {
	case <-time.After(1200 * time.Millisecond):
	}
	if calls.Load() != 0 {
		t.Fatalf("idle Drive manufactured model work: group=%s calls=%d", group.ID, calls.Load())
	}
}
