package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"groupbot/internal/runtime"
)

func TestDurableJobIdempotencyLeaseFencingAndWatchdog(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	goal, err := s.CreateGoal(ctx, "owner", g.ID, GoalSpec{Title: "goal", Objective: "run work safely", AcceptanceCriteria: []string{"one valid result"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	spec := JobSpec{GroupID: g.ID, GoalID: goal.ID, AgentID: agents[0].ID, EventKey: "goal/" + goal.ID + "/event-1", Payload: json.RawMessage(`{"source":"user"}`)}
	job, err := s.CreateJob(ctx, "owner", spec)
	if err != nil || job.Status != "queued" {
		t.Fatalf("create job: %+v %v", job, err)
	}
	if _, err = s.CreateJob(ctx, "owner", spec); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate event key accepted: %v", err)
	}
	claimed, err := s.ClaimJob(ctx, "scheduler-1", time.Minute)
	if err != nil {
		t.Fatalf("claim job error: %v", err)
	}
	if claimed.ID != job.ID {
		t.Fatalf("claim selected wrong id: got=%s want=%s", claimed.ID, job.ID)
	}
	if claimed.Fence != 1 {
		t.Fatalf("claim fence got=%d", claimed.Fence)
	}
	if claimed.Attempt != 1 {
		t.Fatalf("claim attempt got=%d", claimed.Attempt)
	}
	if _, err = s.HeartbeatJob(ctx, job.ID, "scheduler-2", claimed.Fence, time.Minute); !errors.Is(err, ErrInactive) {
		t.Fatalf("wrong lease owner heartbeat accepted: %v", err)
	}
	heartbeat, err := s.HeartbeatJob(ctx, job.ID, "scheduler-1", claimed.Fence, time.Minute)
	if err != nil || heartbeat.LeaseUntil == "" {
		t.Fatalf("heartbeat: %+v %v", heartbeat, err)
	}
	finished, err := s.FinishJob(ctx, job.ID, "scheduler-1", claimed.Fence, "completed", "evidence ref", " ")
	if err != nil || finished.Status != "completed" {
		t.Fatalf("finish: %+v %v", finished, err)
	}
	if _, err = s.FinishJob(ctx, job.ID, "scheduler-1", claimed.Fence, "completed", "duplicate", ""); !errors.Is(err, ErrInactive) {
		t.Fatalf("stale finish accepted: %v", err)
	}
	other, err := s.CreateJob(ctx, "owner", JobSpec{GroupID: g.ID, GoalID: goal.ID, AgentID: agents[0].ID, EventKey: "expired-lease", Payload: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	leased, err := s.ClaimJob(ctx, "scheduler-1", time.Second)
	if err != nil || leased.ID != other.ID {
		t.Fatalf("claim expiring job: %+v %v", leased, err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE scheduler_jobs SET lease_until=? WHERE id=?", time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano), other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.FinishJob(ctx, other.ID, "scheduler-1", leased.Fence, "completed", "late completion", ""); !errors.Is(err, ErrInactive) {
		t.Fatalf("expired lease finished before watchdog reaping: %v", err)
	}
	count, err := s.ReapExpiredJobs(ctx)
	if err != nil || count != 1 {
		t.Fatalf("watchdog reclaim count %d: %v", count, err)
	}
	interrupted, err := s.Job(ctx, "owner", other.ID)
	if err != nil || interrupted.Status != "interrupted" || interrupted.ErrorCode != "lease_expired" {
		t.Fatalf("expired job incorrectly replayed: %+v %v", interrupted, err)
	}
	if _, err = s.HeartbeatJob(ctx, other.ID, "scheduler-1", leased.Fence, time.Minute); !errors.Is(err, ErrInactive) {
		t.Fatalf("expired lease heartbeat accepted: %v", err)
	}
	resolved, err := s.ResolveExpiredJob(ctx, "owner", other.ID, leased.Fence)
	if err != nil || resolved.Status != "queued" {
		t.Fatalf("explicit reconcile request: %+v %v", resolved, err)
	}
	if _, err = s.ResolveExpiredJob(ctx, "owner", other.ID, leased.Fence); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate or stale reconcile accepted: %v", err)
	}
	reclaimed, err := s.ClaimJob(ctx, "scheduler-1", time.Minute)
	if err != nil || reclaimed.ID != other.ID || reclaimed.Fence != leased.Fence+1 || reclaimed.Attempt != leased.Attempt+1 {
		t.Fatalf("fenced reconcile claim: %+v %v", reclaimed, err)
	}
	if _, err = s.FinishJob(ctx, other.ID, "scheduler-1", leased.Fence, "completed", "stale", ""); !errors.Is(err, ErrInactive) {
		t.Fatalf("stale worker finished reconciled job: %v", err)
	}
	if _, err = s.FinishJob(ctx, other.ID, "scheduler-1", reclaimed.Fence, "failed", "", "test resolved"); err != nil {
		t.Fatal(err)
	}
}

func TestGroupPauseIsRevisionedAndCancelsUnstartedJobs(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	goal, err := s.CreateGoal(ctx, "owner", g.ID, GoalSpec{Title: "goal", Objective: "pause safely", AcceptanceCriteria: []string{"no queued runs"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.CreateJob(ctx, "owner", JobSpec{GroupID: g.ID, GoalID: goal.ID, AgentID: agents[0].ID, EventKey: "pause-me", Payload: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	control, err := s.GroupControl(ctx, "owner", g.ID)
	if err != nil || control.ExecutionState != "running" {
		t.Fatalf("initial control: %+v %v", control, err)
	}
	paused, err := s.SetGroupControl(ctx, "owner", g.ID, "paused", "user requested pause", control.Revision)
	if err != nil || paused.ExecutionState != "paused" {
		t.Fatalf("pause: %+v %v", paused, err)
	}
	cancelled, err := s.Job(ctx, "owner", job.ID)
	if err != nil {
		t.Fatalf("read cancelled job: %v", err)
	}
	if cancelled.Status != "cancelled" {
		t.Fatalf("queued job not cancelled: status=%s", cancelled.Status)
	}
	if _, err = s.CreateJob(ctx, "owner", JobSpec{GroupID: g.ID, GoalID: goal.ID, AgentID: agents[0].ID, EventKey: "after-pause", Payload: json.RawMessage(`{}`)}); !errors.Is(err, ErrConflict) {
		t.Fatalf("paused group accepted job: %v", err)
	}
	if _, err = s.SetGroupControl(ctx, "owner", g.ID, "stopped", "emergency", control.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale control revision accepted: %v", err)
	}
	stopped, err := s.SetGroupControl(ctx, "owner", g.ID, "stopped", "emergency stop", paused.Revision)
	if err != nil || stopped.ExecutionState != "stopped" {
		t.Fatalf("stop: %+v %v", stopped, err)
	}
	if _, err = s.SetGroupControl(ctx, "owner", g.ID, "running", "", stopped.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("emergency stop reversible without explicit reset: %v", err)
	}
	if _, err = s.SetGroupControl(ctx, "owner", g.ID, "paused", "", stopped.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("emergency stop can be downgraded to a resumable pause: %v", err)
	}
}

func TestGroupPauseRollsBackRunCancellationWhenControlEventFails(t *testing.T) {
	s, group, agents := groupFixture(t)
	ctx := t.Context()
	run := groupSend(t, s, group.MainConversationID, "pause-rollback", "queued before pause", agents[0].ID)[0]
	before, err := s.GroupControl(ctx, "owner", group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, `CREATE TRIGGER fail_group_control_event BEFORE INSERT ON events WHEN NEW.type='group.control' BEGIN SELECT RAISE(ABORT,'injected group control event failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetGroupControl(ctx, "owner", group.ID, "paused", "test rollback", before.Revision); err == nil || !strings.Contains(err.Error(), "injected group control event failure") {
		t.Fatalf("expected event persistence failure, got %v", err)
	}
	if after, err := s.GroupControl(ctx, "owner", group.ID); err != nil || after != before {
		t.Fatalf("partial control transition: %+v %v", after, err)
	}
	if after, err := s.Run(ctx, "owner", run.ID); err != nil || after.Status != "queued" {
		t.Fatalf("partial run cancellation: %+v %v", after, err)
	}
}

func TestGoalPauseSuspendsQueuedJobsAndResumeReleasesThem(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	goal, err := s.CreateGoal(ctx, "owner", g.ID, GoalSpec{Title: "goal", Objective: "wait safely", AcceptanceCriteria: []string{"resume dispatches once"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.CreateJob(ctx, "owner", JobSpec{GroupID: g.ID, GoalID: goal.ID, AgentID: agents[0].ID, EventKey: "hold-while-paused", Payload: []byte(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "pause", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimJob(ctx, "scheduler", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("paused goal job was claimed: %v", err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "resume", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.ClaimJob(ctx, "scheduler", time.Minute)
	if err != nil || claimed.ID != job.ID {
		t.Fatalf("resume did not release queued job: %+v %v", claimed, err)
	}
	if _, err = s.FinishJob(ctx, job.ID, "scheduler", claimed.Fence, "failed", "", "test complete"); err != nil {
		t.Fatal(err)
	}
}

func TestTaskOnlySchedulerJobInheritsGoalPauseScope(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	goal, err := s.CreateGoal(ctx, "owner", g.ID, GoalSpec{Title: "task goal", Objective: "keep task jobs inside their goal state", AcceptanceCriteria: []string{"paused goal blocks task dispatch"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(ctx, "owner", g.ID, "", TaskSpec{Title: "goal task", WorkType: "implementation", Target: "goal", TargetVersion: "v1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.CreateJob(ctx, "owner", JobSpec{GroupID: g.ID, TaskID: task.ID, AgentID: agents[0].ID, EventKey: "task-only-linked-goal", Payload: json.RawMessage(`{}`)})
	if err != nil || job.GoalID != goal.ID {
		t.Fatalf("task job did not inherit Goal scope: %+v %v", job, err)
	}
	// Simulate a pre-migration row where the owner omitted the task's GoalID.
	if _, err = s.db.ExecContext(ctx, "UPDATE scheduler_jobs SET goal_id=NULL WHERE id=?", job.ID); err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "pause", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimJob(ctx, "scheduler", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("task-only job escaped paused Goal: %v", err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "resume", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := s.ClaimJob(ctx, "scheduler", time.Minute)
	if err != nil || claimed.ID != job.ID {
		t.Fatalf("resume did not restore task job: %+v %v", claimed, err)
	}
}

func TestCreateJobRollsBackWhenQueuedEventInsertFails(t *testing.T) {
	s, g, agents := groupFixture(t)
	ctx := context.Background()
	goal, err := s.CreateGoal(ctx, "owner", g.ID, GoalSpec{Title: "transactional goal", Objective: "ensure scheduler state and wakeup commit atomically", AcceptanceCriteria: []string{"either both records or neither"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.ExecContext(ctx, `CREATE TRIGGER fail_scheduler_event BEFORE INSERT ON events WHEN NEW.type='scheduler.job_queued' BEGIN SELECT RAISE(ABORT,'injected event write failure'); END;`); err != nil {
		t.Fatal(err)
	}
	spec := JobSpec{GroupID: g.ID, GoalID: goal.ID, AgentID: agents[0].ID, EventKey: "transaction-fault", Payload: json.RawMessage(`{"source":"test"}`)}
	if _, err = s.CreateJob(ctx, "owner", spec); err == nil {
		t.Fatal("expected scheduler event insertion failure")
	}
	var jobs, events int
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM scheduler_jobs WHERE group_id=? AND event_key=?", g.ID, spec.EventKey).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM events WHERE conversation_id=? AND type='scheduler.job_queued'", g.MainConversationID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if jobs != 0 || events != 0 {
		t.Fatalf("partial enqueue persisted: jobs=%d events=%d", jobs, events)
	}
	if _, err = s.db.ExecContext(ctx, "DROP TRIGGER fail_scheduler_event"); err != nil {
		t.Fatal(err)
	}
	created, err := s.CreateJob(ctx, "owner", spec)
	if err != nil || created.Status != "queued" {
		t.Fatalf("retry after rolled-back transaction: %+v %v", created, err)
	}
}

func TestTaskDependenciesGateClaimsAndAutoQueueSuccessors(t *testing.T) {
	ctx := context.Background()
	s, err := OpenNativeDevelopment(t.TempDir() + "/dependencies.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	agent, err := s.CreateAgent(ctx, "owner", "dependency agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateGroup(ctx, "owner", "dependency group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "dependency goal", Objective: "advance only after evidence-backed prerequisite", AcceptanceCriteria: []string{"successor queued"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "first", WorkType: "test", Target: "dependency", TargetVersion: "1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "next", WorkType: "test", Target: "dependency", TargetVersion: "2", Lane: "execute", GoalID: goal.ID, DependsOn: []string{first.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: goal.ID, TaskID: next.ID, AgentID: agent.ID, EventKey: "blocked-next"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("blocked task scheduled: %v", err)
	}
	run := groupSend(t, s, group.MainConversationID, "start-first", "Work on first", agent.ID)[0]
	run = claimed(t, s)
	if result := callTool(s, run, "claim-first", "claim_task", map[string]any{"task_id": first.ID}); result.Error != "" {
		t.Fatalf("claim first: %+v", result)
	}
	artifact := object(t, callTool(s, run, "artifact-first", "register_artifact", map[string]any{"task_id": first.ID, "kind": "test", "title": "Test evidence", "summary": "A real test command completed for the first task."}))
	if result := callTool(s, run, "complete-first", "update_task", map[string]any{"task_id": first.ID, "action": "complete", "note": "Tests passed."}); result.Error != "" {
		t.Fatalf("complete first: %+v", result)
	}
	jobs, err := s.Jobs(ctx, "owner", group.ID)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("unreviewed evidence woke successor: %+v %v", jobs, err)
	}
	if _, err = s.ReviewArtifact(ctx, "owner", artifact["id"].(string), "approve", "Owner verified evidence", 1); err != nil {
		t.Fatalf("approve evidence and wake successor: %v", err)
	}
	if _, err = s.ReviewArtifact(ctx, "owner", artifact["id"].(string), "approve", "stale duplicate", 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate approval accepted: %v", err)
	}
	jobs, err = s.Jobs(ctx, "owner", group.ID)
	if err != nil || len(jobs) != 1 || jobs[0].TaskID != next.ID || jobs[0].Status != "queued" {
		t.Fatalf("approved evidence did not queue exactly one successor: %+v %v", jobs, err)
	}
	claimedJob, err := s.ClaimJob(ctx, "scheduler", time.Minute)
	if err != nil || claimedJob.TaskID != next.ID {
		t.Fatalf("ready successor was not claimable: %+v %v", claimedJob, err)
	}
	if _, err = s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "cycle attempt", WorkType: "test", Target: "dependency", TargetVersion: "3", Lane: "execute", GoalID: goal.ID, DependsOn: []string{next.ID, next.ID}}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate dependency accepted: %v", err)
	}
}

func TestRejectedEvidenceDoesNotWakeSuccessor(t *testing.T) {
	ctx := context.Background()
	s, err := OpenNativeDevelopment(t.TempDir() + "/rejected-evidence.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	agent, err := s.CreateAgent(ctx, "owner", "rejected evidence agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateGroup(ctx, "owner", "rejected evidence group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "rejected evidence goal", Objective: "keep rejected evidence blocked", AcceptanceCriteria: []string{"rejected evidence does not wake successor"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	predecessor, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "rejected predecessor", WorkType: "test", Target: "rejected-evidence", TargetVersion: "1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	successor, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "blocked successor", WorkType: "test", Target: "rejected-evidence", TargetVersion: "2", Lane: "execute", GoalID: goal.ID, DependsOn: []string{predecessor.ID}})
	if err != nil {
		t.Fatal(err)
	}
	run := groupSend(t, s, group.MainConversationID, "rejected-evidence-run", "Work on the predecessor", agent.ID)[0]
	run = claimed(t, s)
	if result := callTool(s, run, "claim-rejected-predecessor", "claim_task", map[string]any{"task_id": predecessor.ID}); result.Error != "" {
		t.Fatal(result.Error)
	}
	artifact := object(t, callTool(s, run, "submit-rejected-evidence", "register_artifact", map[string]any{
		"task_id": predecessor.ID,
		"kind":    "test",
		"title":   "Rejected evidence",
		"summary": "Owner must reject this evidence.",
	}))
	if result := callTool(s, run, "complete-rejected-predecessor", "update_task", map[string]any{"task_id": predecessor.ID, "action": "complete", "note": "Evidence submitted for review."}); result.Error != "" {
		t.Fatal(result.Error)
	}
	item, err := s.ReviewArtifact(ctx, "owner", artifact["id"].(string), "reject", "Evidence is insufficient.", 1)
	if err != nil || item.Status != "rejected" {
		t.Fatalf("reject evidence: %+v %v", item, err)
	}
	if err = s.WakeEvidenceWaitingJobs(ctx); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.Jobs(ctx, "owner", group.ID)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("rejected evidence woke successor %s: %+v %v", successor.ID, jobs, err)
	}
	if _, err = s.ClaimJob(ctx, "rejected-evidence-worker", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rejected evidence made successor claimable: %v", err)
	}
}

func TestApprovedEvidenceWakeRechecksClosedBudget(t *testing.T) {
	ctx := context.Background()
	s, err := OpenNativeDevelopment(t.TempDir() + "/evidence-budget.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	agent, err := s.CreateAgent(ctx, "owner", "evidence budget agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateGroup(ctx, "owner", "evidence budget group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "evidence budget goal", Objective: "wait for budget before successor wake", AcceptanceCriteria: []string{"approved evidence"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "evidence predecessor", WorkType: "test", Target: "budget", TargetVersion: "1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "evidence successor", WorkType: "test", Target: "budget", TargetVersion: "2", Lane: "execute", GoalID: goal.ID, DependsOn: []string{first.ID}})
	if err != nil {
		t.Fatal(err)
	}
	run := groupSend(t, s, group.MainConversationID, "evidence-budget-run", "Work on predecessor", agent.ID)[0]
	run = claimed(t, s)
	if result := callTool(s, run, "claim-evidence-budget", "claim_task", map[string]any{"task_id": first.ID}); result.Error != "" {
		t.Fatal(result.Error)
	}
	artifact := object(t, callTool(s, run, "submit-evidence-budget", "register_artifact", map[string]any{"task_id": first.ID, "kind": "test", "title": "Budget evidence", "summary": "Owner review is required."}))
	if result := callTool(s, run, "complete-evidence-budget", "update_task", map[string]any{"task_id": first.ID, "action": "complete", "note": "Evidence submitted."}); result.Error != "" {
		t.Fatal(result.Error)
	}
	limit := 1
	budget, err := s.SetGoalBudget(ctx, "owner", goal.ID, 0, &limit, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ReviewArtifact(ctx, "owner", artifact["id"].(string), "approve", "Owner reviewed evidence", 1); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.Jobs(ctx, "owner", group.ID)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("budget-closed approval woke successor: %+v %v", jobs, err)
	}
	if _, err = s.SetGoalBudget(ctx, "owner", goal.ID, budget.Revision, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err = s.WakeEvidenceWaitingJobs(ctx); err != nil {
		t.Fatal(err)
	}
	jobs, err = s.Jobs(ctx, "owner", group.ID)
	if err != nil || len(jobs) != 1 || jobs[0].TaskID != next.ID {
		t.Fatalf("budget reopen did not wake successor: %+v %v", jobs, err)
	}
}

func TestApprovedEvidenceWakeRespectsPausedAndStoppedGroup(t *testing.T) {
	ctx := context.Background()
	s, err := OpenNativeDevelopment(t.TempDir() + "/evidence-group-control.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	agent, err := s.CreateAgent(ctx, "owner", "evidence group agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateGroup(ctx, "owner", "evidence group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "evidence group goal", Objective: "respect group control", AcceptanceCriteria: []string{"approved evidence"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	predecessor, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "controlled predecessor", WorkType: "test", Target: "group-control", TargetVersion: "1", Lane: "execute", GoalID: goal.ID})
	if err != nil {
		t.Fatal(err)
	}
	successor, err := s.CreateTask(ctx, "owner", group.ID, "", TaskSpec{Title: "controlled successor", WorkType: "test", Target: "group-control", TargetVersion: "2", Lane: "execute", GoalID: goal.ID, DependsOn: []string{predecessor.ID}})
	if err != nil {
		t.Fatal(err)
	}
	run := groupSend(t, s, group.MainConversationID, "evidence-group-control", "Complete the controlled predecessor", agent.ID)[0]
	run = claimed(t, s)
	if result := callTool(s, run, "claim-controlled", "claim_task", map[string]any{"task_id": predecessor.ID}); result.Error != "" {
		t.Fatal(result.Error)
	}
	artifact := object(t, callTool(s, run, "submit-controlled", "register_artifact", map[string]any{
		"task_id": predecessor.ID,
		"kind":    "test",
		"title":   "Controlled evidence",
		"summary": "Owner review is required.",
	}))
	if result := callTool(s, run, "complete-controlled", "update_task", map[string]any{"task_id": predecessor.ID, "action": "complete", "note": "Evidence submitted."}); result.Error != "" {
		t.Fatal(result.Error)
	}
	setGroupState := func(state string) {
		t.Helper()
		if _, err := s.db.ExecContext(ctx, "UPDATE groups SET execution_state=?,control_revision=control_revision+1 WHERE id=?", state, group.ID); err != nil {
			t.Fatal(err)
		}
	}
	setGroupState("paused")
	if _, err = s.ReviewArtifact(ctx, "owner", artifact["id"].(string), "approve", "Owner verified evidence", 1); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.Jobs(ctx, "owner", group.ID)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("paused group approval queued successor: %+v %v", jobs, err)
	}
	setGroupState("stopped")
	if err = s.WakeEvidenceWaitingJobs(ctx); err != nil {
		t.Fatal(err)
	}
	jobs, err = s.Jobs(ctx, "owner", group.ID)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("stopped group reconciliation queued successor: %+v %v", jobs, err)
	}
	setGroupState("running")
	if err = s.WakeEvidenceWaitingJobs(ctx); err != nil {
		t.Fatal(err)
	}
	jobs, err = s.Jobs(ctx, "owner", group.ID)
	if err != nil || len(jobs) != 1 || jobs[0].TaskID != successor.ID {
		t.Fatalf("running group did not release approved successor: %+v %v", jobs, err)
	}
}

func TestNativeManualGroupRejectsBackgroundJobs(t *testing.T) {
	s, _, agent, _ := nativeFixture(t)
	ctx := context.Background()
	group, err := s.CreateNativeGroup(ctx, "owner", "manual native group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, AgentID: agent.ID, EventKey: "native-background"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("native manual group accepted background CreateJob: %v", err)
	}
	goal, err := s.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "manual native goal", Objective: "test claim exclusion", AcceptanceCriteria: []string{"no background claim"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	stamp := now()
	if _, err = s.db.ExecContext(ctx, `INSERT INTO scheduler_jobs(id,owner_id,group_id,goal_id,agent_id,event_key,payload,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?, 'queued',?,?)`, id(), "owner", group.ID, goal.ID, agent.ID, "native-manual-insert", `{}`, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimJob(ctx, "manual-worker", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("native manual group accepted background ClaimJob: %v", err)
	}
}

func TestGoalBudgetBlocksDailyLimitAndUnknownCost(t *testing.T) {
	ctx := context.Background()
	s, err := OpenNativeDevelopment(t.TempDir() + "/budget.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	agent, err := s.CreateAgent(ctx, "owner", "budget agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateGroup(ctx, "owner", "budget group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "budget goal", Objective: "fail closed on unknown cost", AcceptanceCriteria: []string{"no over-budget work"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	costCap := 1.0
	if _, err = s.SetGoalBudget(ctx, "owner", goal.ID, 0, nil, &costCap); err != nil {
		t.Fatal(err)
	}
	first, err := s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: "budget-running-1"})
	if err != nil {
		t.Fatal(err)
	}
	_, runs, _, err := s.SendMessage(ctx, "owner", group.MainConversationID, "budget-run", "first budgeted run", []string{agent.ID})
	if err != nil || len(runs) != 1 {
		t.Fatalf("create run: %+v %v", runs, err)
	}
	if _, err = s.db.ExecContext(ctx, "UPDATE scheduler_jobs SET status='waiting',run_id=? WHERE id=?", runs[0].ID, first.ID); err != nil {
		t.Fatal(err)
	}
	second, err := s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: "budget-running-2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimJob(ctx, "budget-worker", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown cost treated as zero; dispatched %+v, error=%v", second, err)
	}
	freeGoal, err := s.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "unbudgeted", Objective: "verify no starvation", AcceptanceCriteria: []string{"unbudgeted work remains available"}})
	if err != nil {
		t.Fatal(err)
	}
	freeGoal, err = s.TransitionGoal(ctx, "owner", freeGoal.ID, "start", freeGoal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	freeJob, err := s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: freeGoal.ID, AgentID: agent.ID, EventKey: "unbudgeted-work"})
	if err != nil {
		t.Fatal(err)
	}
	eligible, err := s.ClaimJob(ctx, "budget-worker", time.Minute)
	if err != nil || eligible.ID != freeJob.ID {
		t.Fatalf("blocked budget starved independent Goal: %+v %v", eligible, err)
	}
	budget, err := s.GoalBudget(ctx, "owner", goal.ID)
	if err != nil || !budget.CostUsageUnknown || budget.RunsUsedToday != 1 {
		t.Fatalf("budget accounting lost unknown usage: %+v %v", budget, err)
	}
	// A known cost still enforces the hard cap; it is not silently treated as an unknown zero.
	usage := runtime.Usage{Source: "fixture", CostUSD: &costCap}
	if err = s.RecordUsage(ctx, runs[0], runtime.Result{Usage: usage}, len("first budgeted run")); err != nil {
		t.Fatal(err)
	}
	budget, err = s.GoalBudget(ctx, "owner", goal.ID)
	if err != nil || budget.CostUsageUnknown || budget.CostUsedTodayUSD == nil || *budget.CostUsedTodayUSD != costCap {
		t.Fatalf("known cost accounting: %+v %v", budget, err)
	}
	runLimit := 1
	if _, err = s.SetGoalBudget(ctx, "owner", goal.ID, budget.Revision, &runLimit, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimJob(ctx, "budget-worker", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("daily run limit exceeded: %+v %v", second, err)
	}
}

func TestDailyRunBudgetReservesOutstandingLeaseAtomically(t *testing.T) {
	ctx := context.Background()
	s, err := OpenNativeDevelopment(t.TempDir() + "/budget-reservation.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	agent, err := s.CreateAgent(ctx, "owner", "reservation agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateGroup(ctx, "owner", "reservation group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "one dispatch", Objective: "reserve run quota while leased", AcceptanceCriteria: []string{"one outstanding lease consumes daily run capacity"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	limit := 1
	if _, err = s.SetGoalBudget(ctx, "owner", goal.ID, 0, &limit, nil); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: fmt.Sprintf("reserved-%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	leased, err := s.ClaimJob(ctx, "quota-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	budget, err := s.GoalBudget(ctx, "owner", goal.ID)
	if err != nil || budget.RunsReserved != 1 {
		t.Fatalf("lease not reserved in budget view: %+v %v", budget, err)
	}
	if _, err = s.ClaimJob(ctx, "quota-worker-2", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("daily run limit oversubscribed before Run creation: leased=%+v err=%v", leased, err)
	}
}

func TestCostBudgetReservesUnknownPendingDispatch(t *testing.T) {
	ctx := context.Background()
	s, err := OpenNativeDevelopment(t.TempDir() + "/cost-reservation.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	agent, err := s.CreateAgent(ctx, "owner", "cost reservation agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	group, err := s.CreateGroup(ctx, "owner", "cost reservation group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := s.CreateGoal(ctx, "owner", group.ID, GoalSpec{Title: "cost reservation", Objective: "unknown outstanding dispatch blocks additional spend", AcceptanceCriteria: []string{"one outstanding dispatch"}})
	if err != nil {
		t.Fatal(err)
	}
	goal, err = s.TransitionGoal(ctx, "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	cap := 10.0
	if _, err = s.SetGoalBudget(ctx, "owner", goal.ID, 0, nil, &cap); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = s.CreateJob(ctx, "owner", JobSpec{GroupID: group.ID, GoalID: goal.ID, AgentID: agent.ID, EventKey: fmt.Sprintf("cost-reserved-%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.ClaimJob(ctx, "cost-worker", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimJob(ctx, "cost-worker-2", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown cost reservation allowed concurrent dispatch: %v", err)
	}
}
