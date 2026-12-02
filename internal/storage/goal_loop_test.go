package storage

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func goalLoopFixture(t *testing.T) (*Store, Group, Agent, Goal) {
	t.Helper()
	ctx := context.Background()
	store, err := OpenNativeDevelopment(filepath.Join(t.TempDir(), "goal-loop.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	agent, err := store.CreateAgent(ctx, "owner", "loop agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(ctx, "owner", "loop group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := store.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "supervised goal", Objective: "test durable loop gates", AcceptanceCriteria: []string{"safe pause"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = store.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return store, group, agent, goal
}

func TestGoalLoopBackoffAndFailureLimitPause(t *testing.T) {
	ctx := context.Background()
	store, group, agent, goal := goalLoopFixture(t)
	control, err := store.SetGoalLoop(ctx, "owner", goal.ID, GoalLoopPatch{FailureLimit: 2, BaseBackoffSeconds: 1, MaxBackoffSeconds: 2})
	if err != nil || control.Revision != 1 {
		t.Fatalf("configure loop: %+v %v", control, err)
	}
	settleFailure := func(key string) {
		t.Helper()
		job, err := store.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: key})
		if err != nil {
			t.Fatal(err)
		}
		_, runs, _, err := store.SendMessage(ctx, "owner", group.MainConversationID, "run/"+key, "scheduled run", []string{agent.ID})
		if err != nil || len(runs) != 1 {
			t.Fatalf("create Run: %+v %v", runs, err)
		}
		if _, err = store.db.ExecContext(ctx, "UPDATE scheduler_jobs SET status='waiting',run_id=? WHERE id=?", runs[0].ID, job.ID); err != nil {
			t.Fatal(err)
		}
		if err = store.SettleWaitingJob(ctx, job.ID, "failed", "fixture_failure"); err != nil {
			t.Fatal(err)
		}
	}
	settleFailure("failure-one")
	state, err := store.GoalLoop(ctx, "owner", goal.ID)
	if err != nil || state.FailureCount != 1 || state.NextDispatchAt == "" {
		t.Fatalf("backoff state: %+v %v", state, err)
	}
	if _, err = store.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: "during-backoff"}); err != nil {
		t.Fatal(err)
	}
	if _, err = store.ClaimJob(ctx, "loop-worker", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("backoff did not block claim: %v", err)
	}
	settleFailure("failure-two")
	paused, err := store.Goal(ctx, "owner", goal.ID)
	if err != nil || paused.Status != "paused" {
		t.Fatalf("failure limit did not pause Goal: %+v %v", paused, err)
	}
	state, err = store.GoalLoop(ctx, "owner", goal.ID)
	if err != nil || state.PauseReason != "consecutive_failures" || state.FailureCount != 2 {
		t.Fatalf("failure pause audit state: %+v %v", state, err)
	}
	resumed, err := store.TransitionGoal(ctx, "owner", goal.ID, "resume", paused.Revision)
	if err != nil || resumed.Status != "active" {
		t.Fatalf("explicit resume: %+v %v", resumed, err)
	}
	state, err = store.GoalLoop(ctx, "owner", goal.ID)
	if err != nil || state.FailureCount != 0 || state.NextDispatchAt != "" || state.PauseReason != "" {
		t.Fatalf("resume failed to reset loop guard: %+v %v", state, err)
	}
}

func TestGoalWatchdogPausesStalledWorkWithoutModelDispatch(t *testing.T) {
	ctx := context.Background()
	store, group, agent, goal := goalLoopFixture(t)
	_, err := store.SetGoalLoop(ctx, "owner", goal.ID, GoalLoopPatch{FailureLimit: 3, BaseBackoffSeconds: 1, MaxBackoffSeconds: 4, NoProgressSeconds: 1})
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "stalled task", WorkType: "test", Target: "watchdog", TargetVersion: "v1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	job, err := store.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: goal.ID, TaskID: task.ID, AgentID: agent.ID, EventKey: "stalled-work"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.db.ExecContext(ctx, "UPDATE goal_loop_controls SET last_progress_at=? WHERE goal_id=?", time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano), goal.ID); err != nil {
		t.Fatal(err)
	}
	paused, err := store.CheckGoalWatchdogs(ctx)
	if err != nil || paused != 1 {
		t.Fatalf("watchdog pause count=%d err=%v", paused, err)
	}
	current, err := store.Goal(ctx, "owner", goal.ID)
	if err != nil || current.Status != "paused" {
		t.Fatalf("stalled Goal not paused: %+v %v", current, err)
	}
	state, err := store.GoalLoop(ctx, "owner", goal.ID)
	if err != nil || state.PauseReason != "no_progress_timeout" {
		t.Fatalf("watchdog reason not persisted: %+v %v", state, err)
	}
	if _, err = store.ClaimJob(ctx, "loop-worker", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("paused stalled work dispatched: job=%+v err=%v", job, err)
	}
}

func TestGoalWatchdogDoesNotOverrideOwnerPausedGroup(t *testing.T) {
	ctx := context.Background()
	store, group, agent, goal := goalLoopFixture(t)
	_, err := store.SetGoalLoop(ctx, "owner", goal.ID, GoalLoopPatch{FailureLimit: 3, BaseBackoffSeconds: 1, MaxBackoffSeconds: 4, NoProgressSeconds: 1})
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "owner-paused task", WorkType: "test", Target: "watchdog", TargetVersion: "v1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: goal.ID, TaskID: task.ID, AgentID: agent.ID, EventKey: "owner-paused-work"}); err != nil {
		t.Fatal(err)
	}
	control, err := store.GroupControl(ctx, "owner", group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.SetGroupControl(ctx, "owner", group.ID, "paused", "owner pause", control.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = store.db.ExecContext(ctx, "UPDATE goal_loop_controls SET last_progress_at=? WHERE goal_id=?", time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano), goal.ID); err != nil {
		t.Fatal(err)
	}
	if paused, err := store.CheckGoalWatchdogs(ctx); err != nil || paused != 0 {
		t.Fatalf("watchdog overrode owner Group pause: %d %v", paused, err)
	}
	current, err := store.Goal(ctx, "owner", goal.ID)
	if err != nil || current.Status != "active" {
		t.Fatalf("Group pause incorrectly mutated Goal: %+v %v", current, err)
	}
}
