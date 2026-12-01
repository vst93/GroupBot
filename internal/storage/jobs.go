package storage

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type GroupControl struct {
	GroupID        string `json:"group_id"`
	ExecutionState string `json:"execution_state"`
	Revision       int64  `json:"revision"`
	StopReason     string `json:"stop_reason"`
}
type SchedulerJob struct {
	ID          string          `json:"id"`
	GroupID     string          `json:"group_id"`
	GoalID      string          `json:"goal_id"`
	TaskID      string          `json:"task_id"`
	AgentID     string          `json:"agent_id"`
	RunID       string          `json:"run_id"`
	EventKey    string          `json:"event_key"`
	Status      string          `json:"status"`
	Attempt     int             `json:"attempt"`
	Fence       int64           `json:"fence"`
	LeaseOwner  string          `json:"lease_owner"`
	LeaseUntil  string          `json:"lease_until"`
	HeartbeatAt string          `json:"heartbeat_at"`
	Payload     json.RawMessage `json:"payload"`
	Result      string          `json:"result"`
	ErrorCode   string          `json:"error_code"`
	CreatedAt   string          `json:"created_at"`
	UpdatedAt   string          `json:"updated_at"`
}
type JobSpec struct {
	GroupID, GoalID, TaskID, AgentID, EventKey string
	Payload                                    json.RawMessage
}

const jobColumns = "id,group_id,COALESCE(goal_id,''),COALESCE(task_id,''),agent_id,COALESCE(run_id,''),event_key,status,attempt,fence,lease_owner,COALESCE(lease_until,''),COALESCE(heartbeat_at,''),payload,result,error_code,created_at,updated_at"

func scanJob(row interface{ Scan(...any) error }) (SchedulerJob, error) {
	var j SchedulerJob
	var payload []byte
	err := row.Scan(&j.ID, &j.GroupID, &j.GoalID, &j.TaskID, &j.AgentID, &j.RunID, &j.EventKey, &j.Status, &j.Attempt, &j.Fence, &j.LeaseOwner, &j.LeaseUntil, &j.HeartbeatAt, &payload, &j.Result, &j.ErrorCode, &j.CreatedAt, &j.UpdatedAt)
	if err == nil {
		j.Payload = append(json.RawMessage(nil), payload...)
	}
	return j, mapped(err)
}

func (s *Store) GroupControl(ctx context.Context, owner, group string) (GroupControl, error) {
	var c GroupControl
	err := s.db.QueryRowContext(ctx, "SELECT id,execution_state,control_revision,stop_reason FROM groups WHERE id=? AND owner_id=?", group, owner).Scan(&c.GroupID, &c.ExecutionState, &c.Revision, &c.StopReason)
	return c, mapped(err)
}
func (s *Store) SetGroupControl(ctx context.Context, owner, group, state, reason string, expected int64) (GroupControl, error) {
	if state != "running" && state != "paused" && state != "stopped" || len(reason) > 1000 {
		return GroupControl{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GroupControl{}, err
	}
	defer tx.Rollback()
	var current GroupControl
	err = tx.QueryRowContext(ctx, "SELECT id,execution_state,control_revision,stop_reason FROM groups WHERE id=? AND owner_id=?", group, owner).Scan(&current.GroupID, &current.ExecutionState, &current.Revision, &current.StopReason)
	if err != nil {
		return current, mapped(err)
	}
	if expected != current.Revision {
		return current, ErrConflict
	}
	if state == "running" && current.ExecutionState == "stopped" {
		return current, ErrConflict
	}
	if state == current.ExecutionState {
		return current, ErrConflict
	}
	if state == "paused" || state == "stopped" {
		var active int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM runs WHERE group_id=? AND status IN ('queued','running','interrupted')", group).Scan(&active); err != nil {
			return current, err
		}
		if active > 0 {
			return current, ErrConflict
		}
	}
	current.ExecutionState = state
	current.StopReason = strings.TrimSpace(reason)
	current.Revision++
	_, err = tx.ExecContext(ctx, "UPDATE groups SET execution_state=?,stop_reason=?,control_revision=? WHERE id=? AND owner_id=? AND control_revision=?", state, current.StopReason, current.Revision, group, owner, expected)
	if err != nil {
		return current, err
	}
	var conversation string
	if err = tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=?", group).Scan(&conversation); err != nil {
		return current, err
	}
	if state != "running" {
		if _, err = tx.ExecContext(ctx, "UPDATE scheduler_jobs SET status='cancelled',lease_owner='',lease_until=NULL,updated_at=? WHERE group_id=? AND status IN ('queued','waiting')", now(), group); err != nil {
			return current, err
		}
	}
	if err = event(ctx, tx, conversation, "group.control", current); err != nil {
		return current, err
	}
	return current, tx.Commit()
}
func (s *Store) CreateJob(ctx context.Context, owner string, spec JobSpec) (SchedulerJob, error) {
	if spec.GroupID == "" || spec.AgentID == "" || !validWorkText(spec.EventKey, 200) {
		return SchedulerJob{}, ErrConflict
	}
	if len(spec.Payload) == 0 {
		spec.Payload = json.RawMessage(`{}`)
	}
	if len(spec.Payload) > 16*1024 || !json.Valid(spec.Payload) || spec.Payload[0] != '{' {
		return SchedulerJob{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SchedulerJob{}, err
	}
	defer tx.Rollback()
	if s.nativeDevelopment {
		native, err := nativeGroup(ctx, tx, spec.GroupID)
		if err != nil {
			return SchedulerJob{}, err
		}
		if native {
			return SchedulerJob{}, ErrConflict
		}
	} // No native background authorization in manual mode.
	var state string
	if err = tx.QueryRowContext(ctx, "SELECT execution_state FROM groups WHERE id=? AND owner_id=?", spec.GroupID, owner).Scan(&state); err != nil {
		return SchedulerJob{}, mapped(err)
	}
	if state != "running" {
		return SchedulerJob{}, ErrConflict
	}
	var member int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM memberships m JOIN agents a ON a.id=m.agent_id WHERE m.group_id=? AND m.agent_id=? AND a.owner_id=? AND a.archived=0", spec.GroupID, spec.AgentID, owner).Scan(&member); err != nil {
		return SchedulerJob{}, err
	}
	if member != 1 {
		return SchedulerJob{}, ErrNotFound
	}
	if spec.TaskID != "" {
		var status string
		var taskGoal string
		if err = tx.QueryRowContext(ctx, "SELECT status,COALESCE(goal_id,'') FROM tasks WHERE id=? AND group_id=?", spec.TaskID, spec.GroupID).Scan(&status, &taskGoal); err != nil {
			return SchedulerJob{}, mapped(err)
		}
		if status != "pending" {
			return SchedulerJob{}, ErrConflict
		}
		if !taskDependenciesReady(ctx, tx, spec.TaskID) {
			return SchedulerJob{}, ErrConflict
		}
		if spec.GoalID != "" && taskGoal != spec.GoalID {
			return SchedulerJob{}, ErrConflict
		}
		if spec.GoalID == "" {
			spec.GoalID = taskGoal
		}
	}
	if spec.GoalID != "" {
		var status string
		if err = tx.QueryRowContext(ctx, "SELECT status FROM goals WHERE id=? AND owner_id=? AND group_id=?", spec.GoalID, owner, spec.GroupID).Scan(&status); err != nil {
			return SchedulerJob{}, mapped(err)
		}
		if status != "active" {
			return SchedulerJob{}, ErrConflict
		}
	}
	stamp := now()
	job := SchedulerJob{ID: id(), GroupID: spec.GroupID, GoalID: spec.GoalID, TaskID: spec.TaskID, AgentID: spec.AgentID, EventKey: spec.EventKey, Status: "queued", Payload: spec.Payload, CreatedAt: stamp, UpdatedAt: stamp}
	_, err = tx.ExecContext(ctx, "INSERT INTO scheduler_jobs(id,owner_id,group_id,goal_id,task_id,agent_id,event_key,payload,created_at,updated_at) VALUES(?,?,?,NULLIF(?,''),NULLIF(?,''),?,?,?,?,?)", job.ID, owner, job.GroupID, job.GoalID, job.TaskID, job.AgentID, job.EventKey, string(job.Payload), stamp, stamp)
	if err != nil {
		return SchedulerJob{}, mappedConstraint(err)
	}
	var conversation string
	if err = tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=?", spec.GroupID).Scan(&conversation); err != nil {
		return SchedulerJob{}, err
	}
	if err = event(ctx, tx, conversation, "scheduler.job_queued", job); err != nil {
		return SchedulerJob{}, err
	}
	return job, tx.Commit()
}
func (s *Store) Job(ctx context.Context, owner, id string) (SchedulerJob, error) {
	return scanJob(s.db.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE id=? AND owner_id=?", id, owner))
}
func (s *Store) Jobs(ctx context.Context, owner, group string) ([]SchedulerJob, error) {
	if _, err := s.Group(ctx, owner, group); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE owner_id=? AND group_id=? ORDER BY created_at,id", owner, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []SchedulerJob{}
	for rows.Next() {
		j, e := scanJob(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, j)
	}
	return items, rows.Err()
}
func (s *Store) ClaimJob(ctx context.Context, worker string, lease time.Duration) (SchedulerJob, error) {
	if worker == "" || lease < time.Second || lease > time.Hour {
		return SchedulerJob{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SchedulerJob{}, err
	}
	defer tx.Rollback()
	var id string
	query := "SELECT j.id FROM scheduler_jobs j JOIN groups g ON g.id=j.group_id LEFT JOIN tasks linked_task ON linked_task.id=j.task_id WHERE j.status='queued' AND g.execution_state='running' AND (COALESCE(j.goal_id,linked_task.goal_id) IS NULL OR EXISTS(SELECT 1 FROM goals goal LEFT JOIN missions mission ON mission.id=goal.mission_id WHERE goal.id=COALESCE(j.goal_id,linked_task.goal_id) AND goal.status='active' AND (goal.mission_id IS NULL OR mission.status='active'))) AND (j.task_id IS NULL OR EXISTS(SELECT 1 FROM tasks task WHERE task.id=j.task_id AND task.group_id=j.group_id AND task.status='pending'))"
	var dependenciesEnabled int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='task_dependencies'").Scan(&dependenciesEnabled); err != nil {
		return SchedulerJob{}, err
	}
	if dependenciesEnabled > 0 {
		query += " AND (j.task_id IS NULL OR NOT EXISTS(SELECT 1 FROM task_dependencies d JOIN tasks predecessor ON predecessor.id=d.depends_on_task_id WHERE d.task_id=j.task_id AND predecessor.status!='completed'))"
	}
	query += " ORDER BY j.created_at,j.id LIMIT 1"
	err = tx.QueryRowContext(ctx, query).Scan(&id)
	if err != nil {
		return SchedulerJob{}, mapped(err)
	}
	stamp := time.Now().UTC()
	until := stamp.Add(lease).Format(time.RFC3339Nano)
	heartbeat := stamp.Format(time.RFC3339Nano)
	res, err := tx.ExecContext(ctx, "UPDATE scheduler_jobs SET status='leased',attempt=attempt+1,fence=fence+1,lease_owner=?,lease_until=?,heartbeat_at=?,updated_at=? WHERE id=? AND status='queued'", worker, until, heartbeat, heartbeat, id)
	if err != nil {
		return SchedulerJob{}, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return SchedulerJob{}, ErrConflict
	}
	job, err := scanJob(tx.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE id=?", id))
	if err != nil {
		return job, err
	}
	return job, tx.Commit()
}
func (s *Store) HeartbeatJob(ctx context.Context, id, worker string, fence int64, lease time.Duration) (SchedulerJob, error) {
	if lease < time.Second || lease > time.Hour {
		return SchedulerJob{}, ErrConflict
	}
	nowTime := time.Now().UTC()
	heartbeat := nowTime.Format(time.RFC3339Nano)
	until := nowTime.Add(lease).Format(time.RFC3339Nano)
	res, err := s.db.ExecContext(ctx, "UPDATE scheduler_jobs SET heartbeat_at=?,lease_until=?,updated_at=? WHERE id=? AND status='leased' AND lease_owner=? AND fence=? AND lease_until>?", heartbeat, until, heartbeat, id, worker, fence, heartbeat)
	if err != nil {
		return SchedulerJob{}, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return SchedulerJob{}, ErrInactive
	}
	return scanJob(s.db.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE id=?", id))
}
func (s *Store) FinishJob(ctx context.Context, id, worker string, fence int64, status, result, code string) (SchedulerJob, error) {
	if status != "completed" && status != "failed" && status != "waiting" {
		return SchedulerJob{}, ErrConflict
	}
	if len(result) > 16*1024 || len(code) > 100 {
		return SchedulerJob{}, ErrConflict
	}
	stamp := now()
	res, err := s.db.ExecContext(ctx, "UPDATE scheduler_jobs SET status=?,result=?,error_code=?,run_id=CASE WHEN ?='waiting' THEN ? ELSE run_id END,lease_owner='',lease_until=NULL,updated_at=? WHERE id=? AND status='leased' AND lease_owner=? AND fence=? AND lease_until>?", status, result, code, status, result, stamp, id, worker, fence, stamp)
	if err != nil {
		return SchedulerJob{}, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return SchedulerJob{}, ErrInactive
	}
	return scanJob(s.db.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE id=?", id))
}
func (s *Store) ReapExpiredJobs(ctx context.Context) (int64, error) {
	stamp := now()
	res, err := s.db.ExecContext(ctx, "UPDATE scheduler_jobs SET status='interrupted',error_code='lease_expired',lease_owner='',updated_at=? WHERE status='leased' AND lease_until<=?", stamp, stamp)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
func (s *Store) SettleWaitingJob(ctx context.Context, id, status, code string) error {
	if status != "completed" && status != "failed" && status != "cancelled" && status != "interrupted" {
		return ErrConflict
	}
	res, err := s.db.ExecContext(ctx, "UPDATE scheduler_jobs SET status=?,error_code=?,updated_at=? WHERE id=? AND status='waiting'", status, code, now(), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return ErrInactive
	}
	return nil
}

func (s *Store) WaitingJobs(ctx context.Context, owner string) ([]SchedulerJob, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE owner_id=? AND status='waiting' ORDER BY created_at,id", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []SchedulerJob{}
	for rows.Next() {
		item, e := scanJob(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ResolveExpiredJob only re-queues a watchdog-expired dispatch after explicit Owner
// confirmation. Delivery uses scheduler/<jobID> as an idempotency key so an
// already-persisted inbox Run is re-associated rather than blindly re-executed.
func (s *Store) ResolveExpiredJob(ctx context.Context, owner, id string, expectedFence int64) (SchedulerJob, error) {
	stamp := now()
	res, err := s.db.ExecContext(ctx, "UPDATE scheduler_jobs SET status='queued',lease_owner='',lease_until=NULL,error_code='',updated_at=? WHERE id=? AND owner_id=? AND status='interrupted' AND error_code='lease_expired' AND fence=?", stamp, id, owner, expectedFence)
	if err != nil {
		return SchedulerJob{}, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return SchedulerJob{}, ErrConflict
	}
	return s.Job(ctx, owner, id)
}
func (s *Store) CancelJob(ctx context.Context, owner, id string) (SchedulerJob, error) {
	stamp := now()
	res, err := s.db.ExecContext(ctx, "UPDATE scheduler_jobs SET status='cancelled',lease_owner='',lease_until=NULL,updated_at=? WHERE id=? AND owner_id=? AND status IN ('queued','waiting')", stamp, id, owner)
	if err != nil {
		return SchedulerJob{}, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return SchedulerJob{}, ErrConflict
	}
	return s.Job(ctx, owner, id)
}
