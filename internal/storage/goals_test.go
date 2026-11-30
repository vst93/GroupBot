package storage

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMissionGoalTaskLinkAndExplicitGoalTransitions(t *testing.T) {
	s, group, agents := groupFixture(t)
	ctx := context.Background()
	mission, err := s.CreateMission(ctx, "owner", group.ID, MissionSpec{Title: "Improve service reliability", Description: "Maintain a stable local service."})
	if err != nil || mission.Revision != 1 || mission.Status != "active" {
		t.Fatalf("create mission: %+v %v", mission, err)
	}
	if _, err = s.CreateMission(ctx, "owner", group.ID, MissionSpec{Title: "duplicate"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("second group mission: %v", err)
	}
	goal, err := s.CreateGoal(ctx, "owner", group.ID, GoalSpec{MissionID: mission.ID, Title: "Document recovery", Objective: "Produce a tested recovery runbook", AcceptanceCriteria: []string{"Run backup and restore from a clean data directory", "Verify restored conversation history"}})
	if err != nil || goal.Status != "draft" || goal.Revision != 1 {
		t.Fatalf("create goal: %+v %v", goal, err)
	}
	if _, err = s.CreateGoal(ctx, "other-owner", group.ID, GoalSpec{Title: "forbidden", Objective: "cross owner", AcceptanceCriteria: []string{"no"}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner goal: %v", err)
	}
	if _, err = s.CreateGoal(ctx, "owner", group.ID, GoalSpec{MissionID: "foreign", Title: "foreign", Objective: "foreign", AcceptanceCriteria: []string{"x"}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign mission linked: %v", err)
	}
	if _, err = s.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "missing criteria", Objective: "not verifiable"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("goal without acceptance criteria: %v", err)
	}

	task, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "Recovery test", WorkType: "validation", Target: "Backup and restore", TargetVersion: "current", Lane: "execute", GoalID: goal.ID})
	if err != nil || task.GoalID != goal.ID {
		t.Fatalf("create linked task: %+v %v", task, err)
	}
	if _, err = s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "wrong target", WorkType: "validation", Target: "Backup", TargetVersion: "current", Lane: "execute", GoalID: "not-a-goal"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign task goal: %v", err)
	}

	updated, err := s.UpdateGoal(ctx, "owner", goal.ID, GoalPatch{ExpectedRevision: goal.Revision, Objective: stringPtr("Create and exercise an offline recovery guide")})
	if err != nil || updated.Revision != 2 {
		t.Fatalf("optimistic goal update: %+v %v", updated, err)
	}
	if _, err = s.UpdateGoal(ctx, "owner", goal.ID, GoalPatch{ExpectedRevision: goal.Revision, Title: stringPtr("stale")}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	goal = updated

	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil || goal.Status != "active" {
		t.Fatalf("start goal: %+v %v", goal, err)
	}
	run := groupSend(t, s, group.MainConversationID, "goal-task", "Please claim the recovery task", agents[0].ID)[0]
	claimedRun, err := s.Claim(ctx)
	if err != nil || claimedRun.ID != run.ID {
		t.Fatalf("claim run: %+v %v", claimedRun, err)
	}
	if got := callTool(s, claimedRun, "goal-task-claim", "claim_task", map[string]any{"task_id": task.ID}); got.Error != "" {
		t.Fatalf("active goal task not claimable: %+v", got)
	}
	if _, err = s.TransitionGoal(ctx, "owner", goal.ID, "pause", goal.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("paused with a claimed Task: %v", err)
	}
	if result := callTool(s, claimedRun, "goal-task-release", "update_task", map[string]any{"task_id": task.ID, "action": "release"}); result.Error != "" {
		t.Fatalf("release task: %+v", result)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "pause", goal.Revision)
	if err != nil || goal.Status != "paused" {
		t.Fatalf("pause goal: %+v %v", goal, err)
	}
	stillPending, err := s.Task(ctx, "owner", task.ID)
	if err != nil || stillPending.Status != "pending" {
		t.Fatalf("pause destroyed pending task: %+v %v", stillPending, err)
	}
	queuedRun := groupSend(t, s, group.MainConversationID, "goal-paused-task", "Try to claim paused goal", agents[1].ID)[0]
	newRun, err := s.Claim(ctx)
	if err != nil || newRun.ID != queuedRun.ID {
		t.Fatalf("claim paused run: %+v %v", newRun, err)
	}
	if got := callTool(s, newRun, "goal-paused-claim", "claim_task", map[string]any{"task_id": task.ID}); got.Error != "task_unavailable" {
		t.Fatalf("paused goal task was claimable: %+v", got)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "resume", goal.Revision)
	if err != nil || goal.Status != "active" {
		t.Fatalf("resume goal: %+v %v", goal, err)
	}
	if _, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("invalid state transition accepted: %v", err)
	}

	items, err := s.Goals(ctx, "owner", group.ID)
	if err != nil || len(items) != 1 || items[0].ID != goal.ID {
		t.Fatalf("goal list: %+v %v", items, err)
	}
	if _, err = s.Goal(ctx, "other-owner", goal.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign owner read goal: %v", err)
	}
}

func TestAgentDriveOwnerRevisionAndBounds(t *testing.T) {
	s, _, agents := groupFixture(t)
	ctx := context.Background()
	defaults, err := s.Drive(ctx, "owner", agents[0].ID)
	if err != nil || defaults.InitiativeLevel != 0 || !defaults.Enabled || defaults.Revision != 0 {
		t.Fatalf("drive default: %+v %v", defaults, err)
	}
	drive, err := s.UpdateDrive(ctx, "owner", agents[0].ID, DrivePatch{ExpectedRevision: 0, InitiativeLevel: 2, Focus: "Review existing recovery coverage", Enabled: true})
	if err != nil || drive.Revision != 1 || drive.InitiativeLevel != 2 {
		t.Fatalf("drive update: %+v %v", drive, err)
	}
	if _, err = s.UpdateDrive(ctx, "owner", agents[0].ID, DrivePatch{ExpectedRevision: 0, InitiativeLevel: 3, Enabled: true}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale drive accepted: %v", err)
	}
	if _, err = s.UpdateDrive(ctx, "owner", agents[0].ID, DrivePatch{ExpectedRevision: drive.Revision, InitiativeLevel: 4, Enabled: true}); !errors.Is(err, ErrConflict) {
		t.Fatalf("invalid initiative accepted: %v", err)
	}
	if _, err = s.Drive(ctx, "other-owner", agents[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign drive read: %v", err)
	}
}

func stringPtr(value string) *string { return &value }

func TestMissionPauseBlocksGoalDispatchUntilExplicitResume(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	mission, err := s.CreateMission(ctx, "owner", g.ID, MissionSpec{Title: "long horizon"})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.CreateGoal(ctx, "owner", g.ID, GoalSpec{MissionID: mission.ID, Title: "goal", Objective: "respect mission pause", AcceptanceCriteria: []string{"no lease while paused"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.CreateJob(ctx, "owner", JobSpec{GroupID: g.ID, GoalID: goal.ID, AgentID: agents[0].ID, EventKey: "mission-hold", Payload: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	paused, err := s.UpdateMission(ctx, "owner", g.ID, MissionPatch{ExpectedRevision: mission.Revision, Status: stringPtr("paused")})
	if err != nil || paused.Status != "paused" {
		t.Fatalf("pause Mission: %+v %v", paused, err)
	}
	if _, err = s.ClaimJob(ctx, "scheduler", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("paused Mission dispatched Job: %v", err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "pause", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	active, err := s.UpdateMission(ctx, "owner", g.ID, MissionPatch{ExpectedRevision: paused.Revision, Status: stringPtr("active")})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "resume", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.ClaimJob(ctx, "scheduler", time.Minute)
	if err != nil || claimed.ID != job.ID {
		t.Fatalf("resumed Mission failed to restore queued work: %+v %v", claimed, err)
	}
	if _, err = s.TransitionGoal(ctx, "owner", goal.ID, "pause", goal.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("Goal paused while job lease active: %v", err)
	}
	if _, err = s.FinishJob(ctx, job.ID, "scheduler", claimed.Fence, "failed", "", "stop test"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateMission(ctx, "owner", g.ID, MissionPatch{ExpectedRevision: active.Revision, Status: stringPtr("archived")}); !errors.Is(err, ErrConflict) {
		t.Fatalf("archived Mission with open Goal: %v", err)
	}
}
