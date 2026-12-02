package storage

import (
	"errors"
	"testing"
	"time"
)

func TestDriveSelectionGates(t *testing.T) {
	s, group, member, goal := goalLoopFixture(t)
	ctx := t.Context()
	task, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "Inspect", WorkType: "review", Lane: "review", Target: "plan", TargetVersion: "1", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	drive, err := s.UpdateDrive(ctx, "owner", member.ID, DrivePatch{Enabled: true, InitiativeLevel: 2})
	if err != nil {
		t.Fatal(err)
	}
	check := func(reason string) {
		t.Helper()
		got, err := s.SelectDriveTask(ctx, "owner", goal.ID, member.ID)
		if err != nil || got.Reason != reason {
			t.Fatalf("want %q, got %+v, %v", reason, got, err)
		}
		if reason == "ready" {
			if got.Candidate == nil || got.Candidate.TaskID != task.ID {
				t.Fatalf("expected only task %s, got %+v", task.ID, got.Candidate)
			}
		} else if got.Candidate != nil {
			t.Fatalf("gate %s returned a candidate: %+v", reason, got.Candidate)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	check("ready")
	for _, patch := range []DrivePatch{{Enabled: false, InitiativeLevel: 3}, {Enabled: true, InitiativeLevel: 1}, {Enabled: true, InitiativeLevel: 3}} {
		patch.ExpectedRevision = drive.Revision
		drive, err = s.UpdateDrive(ctx, "owner", member.ID, patch)
		if err != nil {
			t.Fatal(err)
		}
		if !patch.Enabled || patch.InitiativeLevel < 2 {
			check("drive_inactive")
		}
	}
	for _, ownerAndMember := range [][2]string{{"other", member.ID}, {"owner", "nonmember"}} {
		if _, err := s.SelectDriveTask(ctx, ownerAndMember[0], goal.ID, ownerAndMember[1]); !errors.Is(err, ErrNotFound) {
			t.Fatalf("preview outside scope: %v", err)
		}
	}
	// Recheck persisted scope and policy on every read.
	exec("UPDATE groups SET execution_state='paused' WHERE id=?", group.ID)
	check("scope_inactive")
	exec("UPDATE groups SET execution_state='running' WHERE id=?", group.ID)
	exec("UPDATE goals SET status='paused' WHERE id=?", goal.ID)
	check("scope_inactive")
	mission, err := s.CreateMission(ctx, "owner", group.ID, MissionSpec{Title: "Optional direction"})
	if err != nil {
		t.Fatal(err)
	}
	exec("UPDATE goals SET mission_id=?,status='active' WHERE id=?", mission.ID, goal.ID)
	exec("UPDATE missions SET status='paused' WHERE id=?", mission.ID)
	check("scope_inactive")
	exec("UPDATE missions SET status='active' WHERE id=?", mission.ID)
	if _, err := s.SetGoalLoop(ctx, "owner", goal.ID, GoalLoopPatch{FailureLimit: 3, BaseBackoffSeconds: 10, MaxBackoffSeconds: 60}); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE goal_loop_controls SET next_dispatch_at=? WHERE goal_id=?", time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano), goal.ID)
	check("backoff")
	exec("UPDATE goal_loop_controls SET next_dispatch_at=NULL WHERE goal_id=?", goal.ID)
	check("ready")

	job, err := s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, AgentID: member.ID, GoalID: goal.ID, EventKey: "prior-work"})
	if err != nil {
		t.Fatal(err)
	}
	_, runs, _, err := s.SendMessage(ctx, "owner", group.MainConversationID, "prior-run", "prior work", []string{member.ID})
	if err != nil || len(runs) != 1 {
		t.Fatalf("seed prior run: %+v, %v", runs, err)
	}
	exec("UPDATE scheduler_jobs SET run_id=?,status='waiting' WHERE id=?", runs[0].ID, job.ID)
	costLimit := 1.0
	budget, err := s.SetGoalBudget(ctx, "owner", goal.ID, 0, nil, &costLimit)
	if err != nil || !budget.CostUsageUnknown {
		t.Fatalf("expected unknown cost: %+v, %v", budget, err)
	}
	check("budget")
	if _, err := s.SetGoalBudget(ctx, "owner", goal.ID, budget.Revision, nil, nil); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE scheduler_jobs SET status='interrupted' WHERE id=?", job.ID)
	check("reconciliation_required")
	exec("UPDATE scheduler_jobs SET status='failed',task_id=? WHERE id=?", task.ID, job.ID)
	check("idle") // A prior job for this task is never suggested again, even after known failure.
	exec("UPDATE runs SET status='interrupted' WHERE id=?", runs[0].ID)
	check("reconciliation_required")
}
