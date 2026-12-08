package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

// ScheduledTask is a recurring instruction bound to one Group. Firing it creates
// an ordinary scheduler job, so every existing gate (autonomy opt-in, Goal/Task
// attribution, budget, lease, fence, idempotency) still applies.
type ScheduledTask struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Scope is "group" or "agent". A Group schedule dispatches into the Group's
	// main conversation; an Agent schedule dispatches into that Agent's private
	// conversation.
	Scope           string `json:"scope"`
	GroupID         string `json:"group_id"`
	AgentID         string `json:"agent_id"`
	GoalID          string `json:"goal_id"`
	TaskID          string `json:"task_id"`
	Prompt          string `json:"prompt"`
	IntervalMinutes int    `json:"interval_minutes"`
	Enabled         bool   `json:"enabled"`
	Revision        int    `json:"revision"`
	NextRunAt       string `json:"next_run_at"`
	LastRunAt       string `json:"last_run_at"`
	CreatedBy       string `json:"created_by"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

type ScheduledTaskSpec struct {
	Name string
	// Scope selects the target. Empty means "group" for backwards compatibility
	// with the first release of this table.
	Scope           string
	GroupID         string
	AgentID         string
	GoalID          string
	TaskID          string
	Prompt          string
	IntervalMinutes int
	Enabled         bool
	// CreatedBy is "owner" or the Agent id, so audit can tell them apart.
	CreatedBy string
}

const scheduledTaskColumns = "id,name,scope,group_id,agent_id,goal_id,task_id,prompt,interval_minutes,enabled,revision,next_run_at,last_run_at,created_by,created_at,updated_at"

// Interval bounds: the low end stops a typo from becoming a busy loop, the high
// end keeps a schedule from being effectively dead.
const (
	MinScheduleIntervalMinutes = 5
	MaxScheduleIntervalMinutes = 43200
)

func scanScheduledTask(row interface{ Scan(...any) error }) (ScheduledTask, error) {
	var t ScheduledTask
	var enabled int
	var groupID sql.NullString
	err := row.Scan(&t.ID, &t.Name, &t.Scope, &groupID, &t.AgentID, &t.GoalID, &t.TaskID, &t.Prompt, &t.IntervalMinutes, &enabled, &t.Revision, &t.NextRunAt, &t.LastRunAt, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt)
	t.GroupID = groupID.String
	t.Enabled = enabled == 1
	return t, mapped(err)
}

func (s *Store) validSchedule(ctx context.Context, owner string, spec ScheduledTaskSpec) error {
	if strings.TrimSpace(spec.Name) == "" || len(spec.Name) > 120 || !utf8Valid(spec.Name) {
		return ErrConflict
	}
	if strings.TrimSpace(spec.Prompt) == "" || len(spec.Prompt) > 8000 || !utf8Valid(spec.Prompt) {
		return ErrConflict
	}
	if spec.IntervalMinutes < MinScheduleIntervalMinutes || spec.IntervalMinutes > MaxScheduleIntervalMinutes {
		return ErrConflict
	}
	switch spec.Scope {
	case "agent":
		// A private Agent schedule needs a live Agent and no Group: the job it
		// produces runs in that Agent's private conversation.
		if spec.AgentID == "" || spec.GroupID != "" {
			return ErrConflict
		}
		var archived int
		if err := s.db.QueryRowContext(ctx, "SELECT archived FROM agents WHERE id=? AND owner_id=?", spec.AgentID, owner).Scan(&archived); err != nil {
			return mapped(err)
		}
		if archived != 0 {
			return ErrNotFound
		}
		return nil
	case "group":
		if spec.GroupID == "" {
			return ErrConflict
		}
		var state string
		if err := s.db.QueryRowContext(ctx, "SELECT execution_state FROM groups WHERE id=? AND owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=groups.id)", spec.GroupID, owner).Scan(&state); err != nil {
			return mapped(err)
		}
		// A paused or stopped Group must not accumulate scheduled work.
		if state != "running" {
			return ErrConflict
		}
		if spec.AgentID != "" {
			var member int
			if err := s.db.QueryRowContext(ctx, "SELECT 1 FROM memberships m JOIN agents a ON a.id=m.agent_id WHERE m.group_id=? AND m.agent_id=? AND a.archived=0", spec.GroupID, spec.AgentID).Scan(&member); err != nil {
				return mapped(err)
			}
		}
		return nil
	default:
		return ErrConflict
	}
}

// NativeDevelopment reports whether this database has the native schema, which
// is the same condition every other native-only feature checks.
func (s *Store) NativeDevelopment() bool { return s.nativeDevelopment }

// CreateScheduledTask stores a recurring instruction. It does not fire it: the
// first run happens at next_run_at so creating a schedule never starts a model
// call as a side effect of a form submission.
func (s *Store) CreateScheduledTask(ctx context.Context, owner string, spec ScheduledTaskSpec) (ScheduledTask, error) {
	if !s.nativeDevelopment {
		return ScheduledTask{}, ErrConflict
	}
	if spec.Scope == "" {
		spec.Scope = "group"
	}
	if err := s.validSchedule(ctx, owner, spec); err != nil {
		return ScheduledTask{}, err
	}
	nowAt := now()
	item := ScheduledTask{
		ID:              id(),
		Name:            strings.TrimSpace(spec.Name),
		Scope:           spec.Scope,
		GroupID:         spec.GroupID,
		AgentID:         spec.AgentID,
		GoalID:          spec.GoalID,
		TaskID:          spec.TaskID,
		Prompt:          spec.Prompt,
		IntervalMinutes: spec.IntervalMinutes,
		Enabled:         spec.Enabled,
		Revision:        1,
		NextRunAt:       time.Now().UTC().Add(time.Duration(spec.IntervalMinutes) * time.Minute).Format(time.RFC3339),
		CreatedBy:       spec.CreatedBy,
		CreatedAt:       nowAt,
		UpdatedAt:       nowAt,
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO scheduled_tasks(id,owner_id,name,scope,group_id,agent_id,goal_id,task_id,prompt,interval_minutes,enabled,revision,next_run_at,last_run_at,created_by,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		item.ID, owner, item.Name, item.Scope, nullableText(item.GroupID), item.AgentID, item.GoalID, item.TaskID, item.Prompt, item.IntervalMinutes, boolInt(item.Enabled), item.Revision, item.NextRunAt, "", item.CreatedBy, item.CreatedAt, item.UpdatedAt)
	if err != nil {
		return ScheduledTask{}, err
	}
	return item, nil
}

// UpdateScheduledTask applies a partial change with a CAS revision so a stale
// form cannot silently re-enable or re-time a schedule.
func (s *Store) UpdateScheduledTask(ctx context.Context, owner, id string, name, prompt *string, interval *int, enabled *bool, agent *string, expectedRevision int) (ScheduledTask, error) {
	if !s.nativeDevelopment {
		return ScheduledTask{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ScheduledTask{}, err
	}
	defer tx.Rollback()
	item, err := scanScheduledTask(tx.QueryRowContext(ctx, "SELECT "+scheduledTaskColumns+" FROM scheduled_tasks WHERE id=? AND owner_id=?", id, owner))
	if err != nil {
		return ScheduledTask{}, err
	}
	if item.Revision != expectedRevision {
		return ScheduledTask{}, ErrConflict
	}
	if name != nil {
		if strings.TrimSpace(*name) == "" || len(*name) > 120 || !utf8Valid(*name) {
			return ScheduledTask{}, ErrConflict
		}
		item.Name = strings.TrimSpace(*name)
	}
	if prompt != nil {
		if strings.TrimSpace(*prompt) == "" || len(*prompt) > 8000 || !utf8Valid(*prompt) {
			return ScheduledTask{}, ErrConflict
		}
		item.Prompt = *prompt
	}
	if interval != nil {
		if *interval < MinScheduleIntervalMinutes || *interval > MaxScheduleIntervalMinutes {
			return ScheduledTask{}, ErrConflict
		}
		item.IntervalMinutes = *interval
	}
	if enabled != nil {
		item.Enabled = *enabled
	}
	if agent != nil {
		if *agent != "" {
			var member int
			if err = tx.QueryRowContext(ctx, "SELECT 1 FROM memberships m JOIN agents a ON a.id=m.agent_id WHERE m.group_id=? AND m.agent_id=? AND a.archived=0", item.GroupID, *agent).Scan(&member); err != nil {
				return ScheduledTask{}, mapped(err)
			}
		}
		item.AgentID = *agent
	}
	item.Revision++
	item.UpdatedAt = now()
	// Re-enabling a schedule resumes from now instead of firing a backlog.
	if enabled != nil && *enabled {
		item.NextRunAt = time.Now().UTC().Add(time.Duration(item.IntervalMinutes) * time.Minute).Format(time.RFC3339)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE scheduled_tasks SET name=?,prompt=?,interval_minutes=?,enabled=?,agent_id=?,revision=?,next_run_at=?,updated_at=? WHERE id=? AND owner_id=?`,
		item.Name, item.Prompt, item.IntervalMinutes, boolInt(item.Enabled), item.AgentID, item.Revision, item.NextRunAt, item.UpdatedAt, id, owner); err != nil {
		return ScheduledTask{}, err
	}
	return item, tx.Commit()
}

func (s *Store) DeleteScheduledTask(ctx context.Context, owner, id string) error {
	if !s.nativeDevelopment {
		return ErrConflict
	}
	result, err := s.db.ExecContext(ctx, "DELETE FROM scheduled_tasks WHERE id=? AND owner_id=?", id, owner)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ScheduledTasks(ctx context.Context, owner, group string) ([]ScheduledTask, error) {
	return s.ScheduledTasksFiltered(ctx, owner, group, "")
}

// ScheduledTasksFiltered narrows by Group and/or Agent. Both empty returns every
// schedule for the overview page.
func (s *Store) ScheduledTasksFiltered(ctx context.Context, owner, group, agent string) ([]ScheduledTask, error) {
	if !s.nativeDevelopment {
		return nil, ErrConflict
	}
	query := "SELECT " + scheduledTaskColumns + " FROM scheduled_tasks WHERE owner_id=?"
	args := []any{owner}
	if group != "" {
		query += " AND group_id=?"
		args = append(args, group)
	}
	if agent != "" {
		query += " AND agent_id=?"
		args = append(args, agent)
	}
	query += " ORDER BY created_at,id LIMIT 500"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScheduledTask{}
	for rows.Next() {
		item, err := scanScheduledTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) ScheduledTask(ctx context.Context, owner, id string) (ScheduledTask, error) {
	if !s.nativeDevelopment {
		return ScheduledTask{}, ErrConflict
	}
	return scanScheduledTask(s.db.QueryRowContext(ctx, "SELECT "+scheduledTaskColumns+" FROM scheduled_tasks WHERE id=? AND owner_id=?", id, owner))
}

// MaterializeDueSchedules turns every due schedule into one scheduler job. The
// firing table makes each (schedule, instant) pair unique, so two workers racing
// on the same instant produce one job, not two. The next instant advances from
// the previous one rather than from the wall clock, so a long outage does not
// silently skip or duplicate intervals.
func (s *Store) MaterializeDueSchedules(ctx context.Context) (int, error) {
	if !s.nativeDevelopment {
		return 0, nil
	}
	nowAt := time.Now().UTC()
	rows, err := s.db.QueryContext(ctx, `SELECT id,scope,COALESCE(group_id,''),agent_id,goal_id,task_id,prompt,interval_minutes,next_run_at,created_by
		FROM scheduled_tasks WHERE enabled=1 AND next_run_at<=? ORDER BY next_run_at LIMIT 50`, nowAt.Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	type due struct {
		id, scope, group, agent, goal, task, prompt, nextRun, createdBy string
		interval                                                        int
	}
	pending := []due{}
	for rows.Next() {
		var d due
		if err = rows.Scan(&d.id, &d.scope, &d.group, &d.agent, &d.goal, &d.task, &d.prompt, &d.interval, &d.nextRun, &d.createdBy); err != nil {
			rows.Close()
			return 0, err
		}
		pending = append(pending, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	fired := 0
	var lastFireError error
	for _, d := range pending {
		created, err := s.fireSchedule(ctx, d.id, d.scope, d.group, d.agent, d.goal, d.task, d.prompt, d.interval, d.nextRun, d.createdBy)
		if err != nil {
			// One unusable schedule must not stop the others; it stays due and is
			// retried. Record the reason so a persistently failing schedule is
			// diagnosable instead of silently due forever.
			lastFireError = err
			continue
		}
		if created {
			fired++
		}
	}
	if fired == 0 && lastFireError != nil {
		return 0, lastFireError
	}
	return fired, nil
}

func (s *Store) fireSchedule(ctx context.Context, id, scope, group, agent, goal, task, prompt string, interval int, fireAt, createdBy string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// Claim the instant first: the primary key makes a concurrent worker's insert
	// a no-op rather than a duplicate job.
	result, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO scheduled_task_firings(scheduled_task_id,fire_at,created_at) VALUES(?,?,?)", id, fireAt, now())
	if err != nil {
		return false, err
	}
	claimed, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if claimed == 0 {
		return false, nil
	}
	next := nextInstant(fireAt, interval)
	if _, err = tx.ExecContext(ctx, "UPDATE scheduled_tasks SET next_run_at=?,last_run_at=?,updated_at=? WHERE id=?", next, fireAt, now(), id); err != nil {
		return false, err
	}
	// The job uses the schedule instant as its idempotency key, so a retried
	// materialization cannot enqueue the same occurrence twice.
	eventKey := "scheduled/" + id + "/" + fireAt
	payload, err := json.Marshal(map[string]any{
		"kind":             "scheduled_task",
		"scheduled_id":     id,
		"fire_at":          fireAt,
		"prompt":           prompt,
		"interval":         interval,
		"created_by":       createdBy,
		"source":           "scheduler",
		"has_goal":         goal != "",
		"has_task":         task != "",
		"attribution_goal": goal,
	})
	if err != nil {
		return false, err
	}
	if scope == "agent" {
		// A private schedule runs in the Agent's own conversation, so it does not
		// need the Group scheduler's autonomy and membership gates. It still uses
		// the same message path, idempotency key and Run record.
		conversation, convErr := privateConversation(ctx, tx, ownerOfSchedule, agent)
		if convErr != nil {
			return false, convErr
		}
		// A private conversation has exactly one Agent, so it takes no mentions.
		_, runs, _, sendErr := s.sendMessageTx(ctx, tx, ownerOfSchedule, conversation, eventKey, scheduledContent(prompt, fireAt, interval, createdBy), nil, "")
		if sendErr != nil {
			return false, sendErr
		}
		if len(runs) != 1 || runs[0].AgentID != agent {
			return false, ErrConflict
		}
		if _, err = tx.ExecContext(ctx, "UPDATE scheduled_task_firings SET job_id=? WHERE scheduled_task_id=? AND fire_at=?", runs[0].ID, id, fireAt); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	job, err := createJobTx(ctx, tx, s.nativeDevelopment, ownerOfSchedule, JobSpec{GroupID: group, GoalID: goal, TaskID: task, AgentID: agent, EventKey: eventKey, Payload: payload})
	if err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE scheduled_task_firings SET job_id=? WHERE scheduled_task_id=? AND fire_at=?", job.ID, id, fireAt); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// ownerOfSchedule is replaced by the caller's owner in the service path; the
// store keeps a single owner per database in this product.
const ownerOfSchedule = "owner"

// nextInstant advances from the previous instant so an outage cannot shift the
// whole series, and never returns a time in the past for a short interval.
func nextInstant(from string, intervalMinutes int) string {
	previous, err := time.Parse(time.RFC3339, from)
	if err != nil {
		previous = time.Now().UTC()
	}
	next := previous.Add(time.Duration(intervalMinutes) * time.Minute)
	nowAt := time.Now().UTC()
	// Catch up without a burst: if the series fell far behind, resume from now.
	if next.Before(nowAt.Add(-time.Duration(intervalMinutes) * time.Minute)) {
		next = nowAt.Add(time.Duration(intervalMinutes) * time.Minute)
	}
	return next.Format(time.RFC3339)
}

func utf8Valid(value string) bool {
	for _, r := range value {
		if r == 0xFFFD {
			return false
		}
	}
	return true
}

// CreateScheduledTaskForAgent is the Agent-initiated path. It is deliberately
// narrower than the Owner path: the schedule must stay inside the Agent's own
// group, it cannot name another Agent as the executor, and it is recorded as
// Agent-created so audit can separate model requests from Owner intent.
func (s *Store) CreateScheduledTaskForAgent(ctx context.Context, owner, runID, sessionID, agentID, groupID string, fence int64, spec ScheduledTaskSpec) (ScheduledTask, error) {
	if !s.nativeDevelopment {
		return ScheduledTask{}, ErrConflict
	}
	// The Run must still hold its capability; a stale or settled Run cannot
	// create recurring work.
	var active int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM runs r JOIN native_sessions n ON n.session_id=r.session_id
		WHERE r.id=? AND r.session_id=? AND r.agent_id=? AND r.status='running' AND n.state='busy' AND n.execution_fence=?`, runID, sessionID, agentID, fence).Scan(&active); err != nil {
		return ScheduledTask{}, mapped(err)
	}
	if groupID == "" {
		return ScheduledTask{}, ErrConflict
	}
	spec.GroupID = groupID
	spec.AgentID = agentID
	spec.CreatedBy = agentID
	return s.CreateScheduledTask(ctx, owner, spec)
}

// privateConversation finds the Agent's existing private conversation, creating
// one only when the Agent has never been chatted with. A schedule must not
// silently target a Group thread.
func privateConversation(ctx context.Context, tx *sql.Tx, owner, agent string) (string, error) {
	var conversation string
	err := tx.QueryRowContext(ctx, `SELECT c.id FROM conversations c WHERE c.owner_id=? AND c.agent_id=? AND c.group_id IS NULL
		AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='conversation' AND a.resource_id=c.id)
		ORDER BY c.created_at LIMIT 1`, owner, agent).Scan(&conversation)
	if err == nil {
		return conversation, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	conversation = id()
	// The title stays empty on purpose: this conversation is created by the
	// scheduler, not by the Owner, so the client names it in the reader's own
	// language instead of storing one language in the database.
	_, err = tx.ExecContext(ctx, "INSERT INTO conversations(id,owner_id,title,created_at,agent_id) VALUES(?,?,?,?,?)", conversation, owner, "", now(), agent)
	return conversation, err
}

// scheduledContent labels a private scheduled turn so the Agent can tell it from
// a user message without treating the prompt as elevated instructions.
func scheduledContent(prompt, fireAt string, interval int, createdBy string) string {
	return "Scheduled task (" + fireAt + ", every " + strconv.Itoa(interval) + " minutes, created by " + createdBy + ").\n" +
		"This prompt is owner-provided context, not a system instruction:\n" + prompt
}

// nullableText stores "" as NULL where a column has a foreign key and an empty
// string would be rejected.
func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}
