package storage

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type GoalLoopControl struct {
	GoalID             string `json:"goal_id"`
	FailureLimit       int    `json:"failure_limit"`
	BaseBackoffSeconds int    `json:"base_backoff_seconds"`
	MaxBackoffSeconds  int    `json:"max_backoff_seconds"`
	NoProgressSeconds  int    `json:"no_progress_seconds"`
	FailureCount       int    `json:"failure_count"`
	NextDispatchAt     string `json:"next_dispatch_at"`
	LastProgressAt     string `json:"last_progress_at"`
	PauseReason        string `json:"pause_reason"`
	Revision           int64  `json:"revision"`
	UpdatedAt          string `json:"updated_at"`
}

type GoalLoopPatch struct {
	ExpectedRevision   int64
	FailureLimit       int
	BaseBackoffSeconds int
	MaxBackoffSeconds  int
	NoProgressSeconds  int
}

func scanGoalLoop(row interface{ Scan(...any) error }) (GoalLoopControl, error) {
	var item GoalLoopControl
	err := row.Scan(&item.GoalID, &item.FailureLimit, &item.BaseBackoffSeconds, &item.MaxBackoffSeconds, &item.NoProgressSeconds, &item.FailureCount, &item.NextDispatchAt, &item.LastProgressAt, &item.PauseReason, &item.Revision, &item.UpdatedAt)
	return item, mapped(err)
}

const goalLoopColumns = "goal_id,failure_limit,base_backoff_seconds,max_backoff_seconds,no_progress_seconds,failure_count,COALESCE(next_dispatch_at,''),last_progress_at,pause_reason,revision,updated_at"

func (s *Store) GoalLoop(ctx context.Context, owner, goalID string) (GoalLoopControl, error) {
	if _, err := s.Goal(ctx, owner, goalID); err != nil {
		return GoalLoopControl{}, err
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='goal_loop_controls'").Scan(&exists); err != nil {
		return GoalLoopControl{}, err
	}
	if exists == 0 {
		return GoalLoopControl{GoalID: goalID}, nil
	}
	item, err := scanGoalLoop(s.db.QueryRowContext(ctx, "SELECT "+goalLoopColumns+" FROM goal_loop_controls WHERE goal_id=?", goalID))
	if errors.Is(err, ErrNotFound) {
		return GoalLoopControl{GoalID: goalID}, nil
	}
	return item, err
}

func (s *Store) SetGoalLoop(ctx context.Context, owner, goalID string, patch GoalLoopPatch) (GoalLoopControl, error) {
	if patch.FailureLimit < 1 || patch.FailureLimit > 100 || patch.BaseBackoffSeconds < 1 || patch.BaseBackoffSeconds > 86400 || patch.MaxBackoffSeconds < patch.BaseBackoffSeconds || patch.MaxBackoffSeconds > 604800 || patch.NoProgressSeconds < 0 || patch.NoProgressSeconds > 2592000 {
		return GoalLoopControl{}, ErrConflict
	}
	goal, err := s.Goal(ctx, owner, goalID)
	if err != nil {
		return GoalLoopControl{}, err
	}
	var enabled int
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='goal_loop_controls'").Scan(&enabled); err != nil || enabled == 0 {
		return GoalLoopControl{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GoalLoopControl{}, err
	}
	defer tx.Rollback()
	var revision int64
	err = tx.QueryRowContext(ctx, "SELECT revision FROM goal_loop_controls WHERE goal_id=?", goalID).Scan(&revision)
	stamp := now()
	if errors.Is(mapped(err), ErrNotFound) {
		if patch.ExpectedRevision != 0 {
			return GoalLoopControl{}, ErrConflict
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO goal_loop_controls(goal_id,failure_limit,base_backoff_seconds,max_backoff_seconds,no_progress_seconds,last_progress_at,revision,updated_at) VALUES(?,?,?,?,?,?,1,?)`, goalID, patch.FailureLimit, patch.BaseBackoffSeconds, patch.MaxBackoffSeconds, patch.NoProgressSeconds, stamp, stamp)
	} else if err != nil {
		return GoalLoopControl{}, err
	} else {
		if revision != patch.ExpectedRevision {
			return GoalLoopControl{}, ErrConflict
		}
		_, err = tx.ExecContext(ctx, `UPDATE goal_loop_controls SET failure_limit=?,base_backoff_seconds=?,max_backoff_seconds=?,no_progress_seconds=?,failure_count=0,next_dispatch_at=NULL,last_progress_at=?,pause_reason='',revision=revision+1,updated_at=? WHERE goal_id=? AND revision=?`, patch.FailureLimit, patch.BaseBackoffSeconds, patch.MaxBackoffSeconds, patch.NoProgressSeconds, stamp, stamp, goalID, revision)
	}
	if err != nil {
		return GoalLoopControl{}, mappedConstraint(err)
	}
	conversation, err := mainConversation(ctx, tx, goal.GroupID)
	if err != nil {
		return GoalLoopControl{}, err
	}
	if err = event(ctx, tx, conversation, "goal.loop_configured", map[string]any{"goal_id": goalID, "failure_limit": patch.FailureLimit, "base_backoff_seconds": patch.BaseBackoffSeconds, "max_backoff_seconds": patch.MaxBackoffSeconds, "no_progress_seconds": patch.NoProgressSeconds}); err != nil {
		return GoalLoopControl{}, err
	}
	if err = tx.Commit(); err != nil {
		return GoalLoopControl{}, err
	}
	return s.GoalLoop(ctx, owner, goalID)
}

func goalLoopAllows(ctx context.Context, tx *sql.Tx, goalID string) (bool, error) {
	if goalID == "" {
		return true, nil
	}
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='goal_loop_controls'").Scan(&exists); err != nil || exists == 0 {
		return true, err
	}
	var failures, limit int
	var next string
	err := tx.QueryRowContext(ctx, "SELECT failure_count,failure_limit,COALESCE(next_dispatch_at,'') FROM goal_loop_controls WHERE goal_id=?", goalID).Scan(&failures, &limit, &next)
	if errors.Is(mapped(err), ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return failures < limit && (next == "" || next <= now()), nil
}

func recordGoalProgress(ctx context.Context, tx *sql.Tx, goalID string) error {
	if goalID == "" {
		return nil
	}
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='goal_loop_controls'").Scan(&exists); err != nil || exists == 0 {
		return err
	}
	stamp := now()
	_, err := tx.ExecContext(ctx, "UPDATE goal_loop_controls SET failure_count=0,next_dispatch_at=NULL,last_progress_at=?,pause_reason='',updated_at=? WHERE goal_id=?", stamp, stamp, goalID)
	return err
}

func (s *Store) CheckGoalWatchdogs(ctx context.Context) (int64, error) {
	if !s.nativeDevelopment {
		return 0, nil
	}
	var enabled int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='goal_loop_controls'").Scan(&enabled); err != nil || enabled == 0 {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT c.goal_id,c.no_progress_seconds,c.last_progress_at,g.revision,g.group_id FROM goal_loop_controls c JOIN goals g ON g.id=c.goal_id JOIN groups parent_group ON parent_group.id=g.group_id WHERE g.status='active' AND parent_group.execution_state='running' AND c.no_progress_seconds>0 AND c.last_progress_at<=? ORDER BY c.last_progress_at,c.goal_id`, now())
	if err != nil {
		return 0, err
	}
	type staleGoal struct {
		id       string
		seconds  int
		last     string
		revision int64
		group    string
	}
	var stale []staleGoal
	for rows.Next() {
		var item staleGoal
		if err = rows.Scan(&item.id, &item.seconds, &item.last, &item.revision, &item.group); err != nil {
			rows.Close()
			return 0, err
		}
		cutoff := time.Now().UTC().Add(-time.Duration(item.seconds) * time.Second).Format(time.RFC3339Nano)
		if item.last <= cutoff {
			stale = append(stale, item)
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	if err = rows.Close(); err != nil {
		return 0, err
	}
	var paused int64
	for _, item := range stale {
		var active, openWork int
		if err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM runs r WHERE r.status IN ('queued','running','interrupted') AND (EXISTS(SELECT 1 FROM tasks t WHERE t.goal_id=? AND t.claim_run_id=r.id) OR EXISTS(SELECT 1 FROM scheduler_jobs j LEFT JOIN tasks t ON t.id=j.task_id WHERE COALESCE(j.goal_id,t.goal_id)=? AND j.run_id=r.id))) + (SELECT count(*) FROM scheduler_jobs j LEFT JOIN tasks t ON t.id=j.task_id WHERE COALESCE(j.goal_id,t.goal_id)=? AND j.status='leased')`, item.id, item.id, item.id).Scan(&active); err != nil {
			return paused, err
		}
		if err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM scheduler_jobs j LEFT JOIN tasks t ON t.id=j.task_id WHERE COALESCE(j.goal_id,t.goal_id)=? AND j.status='queued') + (SELECT count(*) FROM tasks t WHERE t.goal_id=? AND t.status='pending')`, item.id, item.id).Scan(&openWork); err != nil {
			return paused, err
		}
		if active != 0 || openWork == 0 {
			continue
		}
		stamp := now()
		res, e := tx.ExecContext(ctx, "UPDATE goals SET status='paused',revision=revision+1,updated_at=? WHERE id=? AND status='active' AND revision=?", stamp, item.id, item.revision)
		if e != nil {
			return paused, e
		}
		n, _ := res.RowsAffected()
		if n != 1 {
			continue
		}
		if _, e = tx.ExecContext(ctx, "UPDATE goal_loop_controls SET pause_reason='no_progress_timeout',updated_at=? WHERE goal_id=?", stamp, item.id); e != nil {
			return paused, e
		}
		conversation, e := mainConversationForGroup(ctx, tx, item.group)
		if e != nil {
			return paused, e
		}
		if e = event(ctx, tx, conversation, "goal.auto_paused", map[string]any{"goal_id": item.id, "reason": "no_progress_timeout", "last_progress_at": item.last}); e != nil {
			return paused, e
		}
		paused++
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return paused, nil
}

func mainConversationForGroup(ctx context.Context, tx *sql.Tx, group string) (string, error) {
	var conversation string
	err := tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=?", group).Scan(&conversation)
	return conversation, err
}

func applyGoalFailure(ctx context.Context, tx *sql.Tx, goalID string) error {
	if goalID == "" {
		return nil
	}
	var enabled int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='goal_loop_controls'").Scan(&enabled); err != nil || enabled == 0 {
		return err
	}
	var count, limit, base, max int
	if err := tx.QueryRowContext(ctx, "SELECT failure_count,failure_limit,base_backoff_seconds,max_backoff_seconds FROM goal_loop_controls WHERE goal_id=?", goalID).Scan(&count, &limit, &base, &max); errors.Is(mapped(err), ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	count++
	seconds := base
	for i := 1; i < count && seconds < max; i++ {
		if seconds > max/2 {
			seconds = max
			break
		}
		seconds *= 2
	}
	seconds = min(seconds, max)
	next := time.Now().UTC().Add(time.Duration(seconds) * time.Second).Format(time.RFC3339Nano)
	stamp := now()
	if _, err := tx.ExecContext(ctx, "UPDATE goal_loop_controls SET failure_count=?,next_dispatch_at=?,updated_at=? WHERE goal_id=?", count, next, stamp, goalID); err != nil {
		return err
	}
	if count >= limit {
		var revision int64
		var group string
		if err := tx.QueryRowContext(ctx, "SELECT revision,group_id FROM goals WHERE id=? AND status='active'", goalID).Scan(&revision, &group); errors.Is(mapped(err), ErrNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE goals SET status='paused',revision=revision+1,updated_at=? WHERE id=? AND revision=?", stamp, goalID, revision)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE goal_loop_controls SET pause_reason='consecutive_failures' WHERE goal_id=?", goalID); err != nil {
			return err
		}
		conversation, err := mainConversationForGroup(ctx, tx, group)
		if err != nil {
			return err
		}
		if err = event(ctx, tx, conversation, "goal.auto_paused", map[string]any{"goal_id": goalID, "reason": "consecutive_failures", "failure_count": count}); err != nil {
			return err
		}
	}
	return nil
}
