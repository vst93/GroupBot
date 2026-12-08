package storage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func scheduleFixture(t *testing.T) (*Store, Agent, Group) {
	t.Helper()
	s, _, agent, _ := nativeFixture(t)
	ctx := context.Background()
	group, err := s.CreateNativeGroupWithLeader(ctx, "owner", "Scheduled", []string{agent.ID}, agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Native background work needs the autonomy switch plus attribution.
	if _, err = s.SetNativeAutonomyPolicy(ctx, "owner", group.ID, true, 0); err != nil {
		t.Fatal(err)
	}
	return s, agent, group
}

func activeGoal(t *testing.T, s *Store, groupID string) Goal {
	t.Helper()
	goal, err := s.CreateGoal(context.Background(), "owner", groupID, GoalSpec{
		Title:              "Scheduled goal",
		Objective:          "keep the schedule attributable",
		AcceptanceCriteria: []string{"each scheduled run is recorded"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// A scheduler job requires an active Goal, not a draft.
	goal, err = s.TransitionGoal(context.Background(), "owner", goal.ID, "start", goal.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return goal
}

func TestScheduledTaskRejectsUnusableInput(t *testing.T) {
	s, agent, group := scheduleFixture(t)
	ctx := context.Background()
	goal := activeGoal(t, s, group.ID)
	base := ScheduledTaskSpec{Name: "digest", GroupID: group.ID, AgentID: agent.ID, GoalID: goal.ID, Prompt: "summarize", IntervalMinutes: 60, Enabled: true, CreatedBy: "owner"}
	for name, mutate := range map[string]func(*ScheduledTaskSpec){
		"empty name":    func(spec *ScheduledTaskSpec) { spec.Name = " " },
		"empty prompt":  func(spec *ScheduledTaskSpec) { spec.Prompt = "" },
		"too frequent":  func(spec *ScheduledTaskSpec) { spec.IntervalMinutes = 1 },
		"too rare":      func(spec *ScheduledTaskSpec) { spec.IntervalMinutes = 99999 },
		"missing group": func(spec *ScheduledTaskSpec) { spec.GroupID = "" },
		"non-member":    func(spec *ScheduledTaskSpec) { spec.AgentID = "absent" },
	} {
		t.Run(name, func(t *testing.T) {
			spec := base
			mutate(&spec)
			if _, err := s.CreateScheduledTask(ctx, "owner", spec); !errors.Is(err, ErrConflict) && !errors.Is(err, ErrNotFound) {
				t.Fatalf("accepted invalid schedule: %v", err)
			}
		})
	}
	if _, err := s.CreateScheduledTask(ctx, "other", base); err == nil {
		t.Fatal("cross-owner schedule admitted")
	}
}

// A paused group must not accumulate scheduled work.
func TestScheduledTaskRequiresRunningGroup(t *testing.T) {
	s, agent, group := scheduleFixture(t)
	ctx := context.Background()
	goal := activeGoal(t, s, group.ID)
	control, err := s.GroupControl(ctx, "owner", group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetGroupControl(ctx, "owner", group.ID, "paused", "test", control.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateScheduledTask(ctx, "owner", ScheduledTaskSpec{Name: "x", GroupID: group.ID, AgentID: agent.ID, GoalID: goal.ID, Prompt: "p", IntervalMinutes: 60, Enabled: true, CreatedBy: "owner"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("paused group accepted a schedule: %v", err)
	}
}

// Firing is idempotent per instant: two materializations of the same due time
// produce one job, and the next instant advances from the previous one.
func TestMaterializeDueSchedulesFiresOncePerInstant(t *testing.T) {
	s, agent, group := scheduleFixture(t)
	ctx := context.Background()
	goal := activeGoal(t, s, group.ID)
	item, err := s.CreateScheduledTask(ctx, "owner", ScheduledTaskSpec{Name: "digest", GroupID: group.ID, AgentID: agent.ID, GoalID: goal.ID, Prompt: "summarize", IntervalMinutes: 5, Enabled: true, CreatedBy: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	// Force the schedule due now.
	due := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	if _, err = s.db.Exec("UPDATE scheduled_tasks SET next_run_at=? WHERE id=?", due, item.ID); err != nil {
		t.Fatal(err)
	}
	fired, err := s.MaterializeDueSchedules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fired != 1 {
		t.Fatalf("fired=%d want 1", fired)
	}
	// A second pass at the same instant must not create another job.
	again, err := s.MaterializeDueSchedules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if again != 0 {
		t.Fatalf("duplicate materialization: %d", again)
	}
	var jobs int
	if err = s.db.QueryRow("SELECT count(*) FROM scheduler_jobs WHERE event_key LIKE 'scheduled/%'").Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 {
		t.Fatalf("jobs=%d want 1", jobs)
	}
	updated, err := s.ScheduledTask(ctx, "owner", item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.LastRunAt != due || updated.NextRunAt == due {
		t.Fatalf("series did not advance: %+v", updated)
	}
}

// A disabled schedule stays silent and keeps its history.
func TestDisabledScheduleDoesNotFire(t *testing.T) {
	s, agent, group := scheduleFixture(t)
	ctx := context.Background()
	goal := activeGoal(t, s, group.ID)
	off := false
	item, err := s.CreateScheduledTask(ctx, "owner", ScheduledTaskSpec{Name: "off", GroupID: group.ID, AgentID: agent.ID, GoalID: goal.ID, Prompt: "p", IntervalMinutes: 30, Enabled: false, CreatedBy: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	if _, err = s.db.Exec("UPDATE scheduled_tasks SET next_run_at=? WHERE id=?", due, item.ID); err != nil {
		t.Fatal(err)
	}
	if fired, err := s.MaterializeDueSchedules(ctx); err != nil || fired != 0 {
		t.Fatalf("disabled schedule fired: %d %v", fired, err)
	}
	// Re-enabling resumes from now rather than replaying the backlog.
	on := true
	updated, err := s.UpdateScheduledTask(ctx, "owner", item.ID, nil, nil, nil, &on, nil, item.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if updated.NextRunAt <= time.Now().UTC().Format(time.RFC3339) {
		t.Fatalf("re-enable did not reschedule forward: %s", updated.NextRunAt)
	}
	_ = off
}

func TestScheduledTaskRevisionGuard(t *testing.T) {
	s, agent, group := scheduleFixture(t)
	ctx := context.Background()
	goal := activeGoal(t, s, group.ID)
	item, err := s.CreateScheduledTask(ctx, "owner", ScheduledTaskSpec{Name: "rev", GroupID: group.ID, AgentID: agent.ID, GoalID: goal.ID, Prompt: "p", IntervalMinutes: 30, Enabled: true, CreatedBy: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	name := "renamed"
	if _, err = s.UpdateScheduledTask(ctx, "owner", item.ID, &name, nil, nil, nil, nil, item.Revision+5); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	updated, err := s.UpdateScheduledTask(ctx, "owner", item.ID, &name, nil, nil, nil, nil, item.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != name || updated.Revision != item.Revision+1 {
		t.Fatalf("unexpected update: %+v", updated)
	}
}

// An Agent may schedule work only inside its own Group and only while its Run
// still holds the capability. It cannot name another Agent as executor.
func TestAgentScheduleTaskIsBoundToItsRun(t *testing.T) {
	s, agent, group := scheduleFixture(t)
	ctx := context.Background()
	goal := activeGoal(t, s, group.ID)
	if _, _, _, err := s.SendMessage(ctx, "owner", group.MainConversationID, "agent-schedule", "plan", []string{agent.ID}); err != nil {
		t.Fatal(err)
	}
	run, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true})
	if err != nil {
		t.Fatal(err)
	}
	spec := ScheduledTaskSpec{Name: "agent digest", Prompt: "summarize the group", IntervalMinutes: 15, GoalID: goal.ID, Enabled: true}
	created, err := s.CreateScheduledTaskForAgent(ctx, "owner", run.ID, run.SessionID, run.AgentID, group.ID, run.NativeFence, spec)
	if err != nil {
		t.Fatal(err)
	}
	if created.CreatedBy != agent.ID || created.AgentID != agent.ID || created.GroupID != group.ID {
		t.Fatalf("agent schedule not attributed: %+v", created)
	}
	// A settled Run cannot keep creating recurring work.
	if err = s.CompleteNative(ctx, run, NativeOutcome{Code: "native_cancelled", Stopped: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateScheduledTaskForAgent(ctx, "owner", run.ID, run.SessionID, run.AgentID, group.ID, run.NativeFence, spec); err == nil {
		t.Fatal("settled Run created a schedule")
	}
}

// The Agent-facing tool refuses the same things the Owner path does, plus a
// missing autonomy switch or attribution.
func TestScheduleTaskToolGates(t *testing.T) {
	s, agent, group := scheduleFixture(t)
	ctx := context.Background()
	goal := activeGoal(t, s, group.ID)
	if _, _, _, err := s.SendMessage(ctx, "owner", group.MainConversationID, "tool-schedule", "plan", []string{agent.ID}); err != nil {
		t.Fatal(err)
	}
	run, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true})
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"missing-prompt":     `{"name":"x","interval_minutes":15}`,
		"interval-too-small": `{"name":"x","prompt":"p","interval_minutes":1,"goal_id":"` + goal.ID + `"}`,
		"no-attribution":     `{"name":"x","prompt":"p","interval_minutes":15}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := s.NativeCollaboration(ctx, run.ID, run.SessionID, run.AgentID, group.ID, run.NativeFence, "schedule_task", "sched-"+name, json.RawMessage(body))
			if err != nil {
				t.Fatal(err)
			}
			// A refusal is recorded as an audit outcome, not an error.
			var outcome string
			if err = s.db.QueryRow("SELECT outcome FROM native_collaboration_audit WHERE run_id=? AND operation_id=?", run.ID, "sched-"+name).Scan(&outcome); err != nil {
				t.Fatal(err)
			}
			if outcome != "refused" {
				t.Fatalf("outcome=%q want refused", outcome)
			}
		})
	}
	ok, err := s.NativeCollaboration(ctx, run.ID, run.SessionID, run.AgentID, group.ID, run.NativeFence, "schedule_task", "sched-ok", json.RawMessage(`{"name":"digest","prompt":"p","interval_minutes":30,"goal_id":"`+goal.ID+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ok), "scheduled_id") {
		t.Fatalf("schedule not created: %s", ok)
	}
}

// An Agent schedule targets that Agent's private conversation, needs no Group
// and no autonomy switch, and still fires through the normal message path.
func TestAgentScopedScheduleFiresIntoPrivateConversation(t *testing.T) {
	s, _, agent, private := nativeFixture(t)
	ctx := context.Background()
	item, err := s.CreateScheduledTask(ctx, "owner", ScheduledTaskSpec{
		Name:            "private digest",
		Scope:           "agent",
		AgentID:         agent.ID,
		Prompt:          "summarize my inbox",
		IntervalMinutes: 30,
		Enabled:         true,
		CreatedBy:       "owner",
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.Scope != "agent" || item.GroupID != "" || item.AgentID != agent.ID {
		t.Fatalf("unexpected agent schedule: %+v", item)
	}
	due := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	if _, err = s.db.Exec("UPDATE scheduled_tasks SET next_run_at=? WHERE id=?", due, item.ID); err != nil {
		t.Fatal(err)
	}
	fired, err := s.MaterializeDueSchedules(ctx)
	if err != nil || fired != 1 {
		t.Fatalf("fired=%d err=%v", fired, err)
	}
	// The run lands in the Agent's private conversation, not a group thread.
	var conversationID, groupID string
	if err = s.db.QueryRow(`SELECT r.conversation_id,COALESCE(r.group_id,'') FROM runs r JOIN scheduled_task_firings f ON f.job_id=r.id WHERE f.scheduled_task_id=?`, item.ID).Scan(&conversationID, &groupID); err != nil {
		t.Fatal(err)
	}
	if conversationID != private.ID || groupID != "" {
		t.Fatalf("wrong target: conversation=%s group=%q", conversationID, groupID)
	}
	// A second pass at the same instant stays idempotent.
	if again, err := s.MaterializeDueSchedules(ctx); err != nil || again != 0 {
		t.Fatalf("duplicate firing: %d %v", again, err)
	}
}

// An Agent schedule must name exactly one target; mixing them is rejected.
func TestAgentScheduleRejectsGroupOrMissingAgent(t *testing.T) {
	s, _, agent, _ := nativeFixture(t)
	ctx := context.Background()
	group, err := s.CreateNativeGroup(ctx, "owner", "Mixed", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	base := ScheduledTaskSpec{Name: "bad", Scope: "agent", AgentID: agent.ID, Prompt: "p", IntervalMinutes: 30, Enabled: true, CreatedBy: "owner"}
	mixed := base
	mixed.GroupID = group.ID
	if _, err := s.CreateScheduledTask(ctx, "owner", mixed); !errors.Is(err, ErrConflict) {
		t.Fatalf("mixed target accepted: %v", err)
	}
	missing := base
	missing.AgentID = ""
	if _, err := s.CreateScheduledTask(ctx, "owner", missing); !errors.Is(err, ErrConflict) {
		t.Fatalf("agent schedule without agent accepted: %v", err)
	}
	unknown := base
	unknown.AgentID = "absent"
	if _, err := s.CreateScheduledTask(ctx, "owner", unknown); err == nil {
		t.Fatal("unknown agent accepted")
	}
}

// When an Agent has never been chatted with, an Agent-scoped schedule creates the
// private conversation itself. That title used to be the Chinese "定时任务", which
// the sidebar then showed to an English user. The database must not store one
// language, so the title is empty and the client names it.
func TestAgentScheduleCreatesUntitledConversation(t *testing.T) {
	s, profile, _, _ := nativeFixture(t)
	ctx := context.Background()
	// A freshly created Agent has no conversation, so the schedule must create one.
	agent, err := s.CreateNativeAgent(ctx, "owner", "Fresh", "Be concise", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	item, err := s.CreateScheduledTask(ctx, "owner", ScheduledTaskSpec{
		Name:            "first contact",
		Scope:           "agent",
		AgentID:         agent.ID,
		Prompt:          "say hello",
		IntervalMinutes: 30,
		Enabled:         true,
		CreatedBy:       "owner",
	})
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	if _, err = s.db.Exec("UPDATE scheduled_tasks SET next_run_at=? WHERE id=?", due, item.ID); err != nil {
		t.Fatal(err)
	}
	if fired, err := s.MaterializeDueSchedules(ctx); err != nil || fired != 1 {
		t.Fatalf("fired=%d err=%v", fired, err)
	}
	var title string
	if err = s.db.QueryRow(`SELECT c.title FROM conversations c JOIN runs r ON r.conversation_id=c.id
		JOIN scheduled_task_firings f ON f.job_id=r.id WHERE f.scheduled_task_id=?`, item.ID).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "" {
		t.Fatalf("scheduler wrote a title into the database: %q", title)
	}
}
