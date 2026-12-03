package storage

import (
	"errors"
	"testing"
	"time"
)

func TestDriveDispatchRechecksOwnerSnapshotAndGates(t *testing.T) {
	s, _, member, _ := nativeFixture(t)
	ctx := t.Context()
	group, err := s.CreateNativeGroup(ctx, "owner", "Drive dispatch", []string{member.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "Dispatch goal", Objective: "test owner dispatch", AcceptanceCriteria: []string{"safe dispatch"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	drive, err := s.UpdateDrive(ctx, "owner", member.ID, DrivePatch{Enabled: true, InitiativeLevel: 2, Focus: "dispatch"})
	if err != nil {
		t.Fatal(err)
	}
	create := func(title string) Task {
		t.Helper()
		item, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: title, WorkType: "review", Lane: "review", Target: title, TargetVersion: "1", GoalID: goal.ID})
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	candidateTask := create("dispatch candidate")
	selection, err := s.SelectDriveTask(ctx, "owner", goal.ID, member.ID)
	if err != nil || selection.Candidate == nil || selection.Candidate.TaskID != candidateTask.ID {
		t.Fatalf("candidate %+v %v", selection, err)
	}
	job, created, err := s.DispatchDriveTask(ctx, "owner", goal.ID, member.ID, *selection.Candidate)
	if err != nil || !created || job.TaskID != candidateTask.ID || job.Status != "queued" {
		t.Fatalf("dispatch %+v created=%v err=%v", job, created, err)
	}
	again, created, err := s.DispatchDriveTask(ctx, "owner", goal.ID, member.ID, *selection.Candidate)
	if err != nil || created || again.ID != job.ID {
		t.Fatalf("idempotent dispatch %+v created=%v err=%v", again, created, err)
	}

	staleTask := create("stale group candidate")
	selection, err = s.SelectDriveTask(ctx, "owner", goal.ID, member.ID)
	if err != nil || selection.Candidate == nil || selection.Candidate.TaskID != staleTask.ID {
		t.Fatalf("stale candidate %+v %v", selection, err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE groups SET execution_state='paused' WHERE id=?", group.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.DispatchDriveTask(ctx, "owner", goal.ID, member.ID, *selection.Candidate); !errors.Is(err, ErrConflict) {
		t.Fatalf("paused group dispatch: %v", err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE groups SET execution_state='running',control_revision=control_revision+1 WHERE id=?", group.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE tasks SET status='cancelled',updated_at=? WHERE id=?", now(), staleTask.ID); err != nil {
		t.Fatal(err)
	}

	budgetTask := create("budget candidate")
	selection, err = s.SelectDriveTask(ctx, "owner", goal.ID, member.ID)
	if err != nil || selection.Candidate == nil || selection.Candidate.TaskID != budgetTask.ID {
		t.Fatalf("budget candidate %+v %v", selection, err)
	}
	_, runs, _, err := s.SendMessage(ctx, "owner", group.MainConversationID, "budget reservation", "reserve a run", []string{member.ID})
	if err != nil || len(runs) != 1 {
		t.Fatalf("budget run: %+v %v", runs, err)
	}
	stamp := now()
	if _, err = s.db.ExecContext(ctx, `INSERT INTO scheduler_jobs(id,owner_id,group_id,goal_id,agent_id,event_key,payload,status,run_id,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,'waiting',?,?,?)`, id(), "owner", group.ID, goal.ID, member.ID, "budget-reservation", `{}`, runs[0].ID, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	runLimit := 1
	budget, err := s.SetGoalBudget(ctx, "owner", goal.ID, 0, &runLimit, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.DispatchDriveTask(ctx, "owner", goal.ID, member.ID, *selection.Candidate); !errors.Is(err, ErrConflict) {
		t.Fatalf("budget-limited dispatch: %v", err)
	}
	if budget.DailyRunLimit == nil || *budget.DailyRunLimit != 1 {
		t.Fatalf("budget not saved: %+v", budget)
	}
	_ = drive
}

func TestDriveSelectionWaitsForApprovedDependencyEvidence(t *testing.T) {
	s, group, member, goal := goalLoopFixture(t)
	ctx := t.Context()
	if _, err := s.UpdateDrive(ctx, "owner", member.ID, DrivePatch{Enabled: true, InitiativeLevel: 2}); err != nil {
		t.Fatal(err)
	}
	predecessor, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "verified predecessor", WorkType: "test", Target: "evidence", TargetVersion: "1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	successor, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "waiting successor", WorkType: "test", Target: "evidence", TargetVersion: "2", Lane: "execute", GoalID: goal.ID, DependsOn: []string{predecessor.ID}})
	if err != nil {
		t.Fatal(err)
	}
	run := groupSend(t, s, group.MainConversationID, "evidence-selection", "Complete the predecessor", member.ID)[0]
	run = claimed(t, s)
	if result := callTool(s, run, "claim-predecessor", "claim_task", map[string]any{"task_id": predecessor.ID}); result.Error != "" {
		t.Fatal(result.Error)
	}
	artifact := object(t, callTool(s, run, "submit-predecessor", "register_artifact", map[string]any{
		"task_id": predecessor.ID,
		"kind":    "test",
		"title":   "Independent evidence",
		"summary": "Awaiting Owner review.",
	}))
	if result := callTool(s, run, "complete-predecessor", "update_task", map[string]any{"task_id": predecessor.ID, "action": "complete", "note": "Evidence submitted."}); result.Error != "" {
		t.Fatal(result.Error)
	}
	selection, err := s.SelectDriveTask(ctx, "owner", goal.ID, member.ID)
	if err != nil || selection.Reason != "idle" || selection.Candidate != nil {
		t.Fatalf("unapproved evidence exposed successor: %+v %v", selection, err)
	}
	limit := 1
	budget, err := s.SetGoalBudget(ctx, "owner", goal.ID, 0, &limit, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReviewArtifact(ctx, "owner", artifact["id"].(string), "approve", "Owner verified evidence", 1); err != nil {
		t.Fatal(err)
	}
	if jobs, err := s.Jobs(ctx, "owner", group.ID); err != nil || len(jobs) != 0 {
		t.Fatalf("budget-closed approval queued successor: %+v %v", jobs, err)
	}
	if _, err = s.SetGoalBudget(ctx, "owner", goal.ID, budget.Revision, nil, nil); err != nil {
		t.Fatal(err)
	}
	selection, err = s.SelectDriveTask(ctx, "owner", goal.ID, member.ID)
	if err != nil || selection.Reason != "ready" || selection.Candidate == nil || selection.Candidate.TaskID != successor.ID {
		t.Fatalf("approved evidence did not expose successor: %+v %v", selection, err)
	}
}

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
