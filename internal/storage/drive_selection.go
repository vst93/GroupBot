package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// DriveSelection is an owner-visible suggestion from a single database snapshot.
// It grants no claim or execution authority.
type DriveSelection struct {
	Reason    string              `json:"reason"`
	Candidate *DriveTaskCandidate `json:"candidate"`
}

type DriveTaskCandidate struct {
	TaskID         string `json:"task_id"`
	Title          string `json:"title"`
	ConversationID string `json:"conversation_id"`
}

func (s *Store) SelectDriveTask(ctx context.Context, owner, goalID, agentID string) (DriveSelection, error) {
	if !s.nativeDevelopment {
		return DriveSelection{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return DriveSelection{}, err
	}
	defer tx.Rollback()

	var groupID, focus string
	var discovering, active bool
	err = tx.QueryRowContext(ctx, `SELECT g.id, COALESCE(d.focus,''),
		COALESCE(d.enabled AND d.initiative_level >= 2, 0),
		g.execution_state='running' AND goal.status='active' AND (goal.mission_id IS NULL OR m.status='active')
		FROM goals goal JOIN groups g ON g.id=goal.group_id AND g.owner_id=goal.owner_id
		JOIN memberships member ON member.group_id=g.id
		JOIN agents a ON a.id=member.agent_id AND a.owner_id=g.owner_id AND a.archived=0
		LEFT JOIN agent_drives d ON d.agent_id=a.id LEFT JOIN missions m ON m.id=goal.mission_id
		WHERE goal.id=? AND goal.owner_id=? AND a.id=?`, goalID, owner, agentID).Scan(&groupID, &focus, &discovering, &active)
	if err != nil {
		return DriveSelection{}, mapped(err)
	}
	if !discovering {
		return DriveSelection{Reason: "drive_inactive"}, nil
	}
	if !active {
		return DriveSelection{Reason: "scope_inactive"}, nil
	}

	// Manual native Runs may have external effects without a Task/Goal link.
	var uncertain bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs r
		LEFT JOIN native_deliveries d ON d.run_id=r.id
		WHERE r.group_id=? AND (r.status='interrupted' OR d.state='unknown'))
		OR EXISTS(SELECT 1 FROM scheduler_jobs WHERE group_id=? AND status='interrupted')
		OR EXISTS(SELECT 1 FROM resource_writes w JOIN tasks t ON t.id=w.task_id
			WHERE t.group_id=? AND w.status IN ('prepared','uncertain'))
		OR EXISTS(SELECT 1 FROM native_sessions WHERE state='quarantined')`,
		groupID, groupID, groupID).Scan(&uncertain)
	if err != nil {
		return DriveSelection{}, err
	}
	if uncertain {
		return DriveSelection{Reason: "reconciliation_required"}, nil
	}
	allowed, err := goalBudgetAllows(ctx, tx, goalID)
	if err != nil {
		return DriveSelection{}, err
	}
	if !allowed {
		return DriveSelection{Reason: "budget"}, nil
	}
	allowed, err = goalLoopAllows(ctx, tx, goalID)
	if err != nil {
		return DriveSelection{}, err
	}
	if !allowed {
		return DriveSelection{Reason: "backoff"}, nil
	}

	var candidate DriveTaskCandidate
	focus = strings.TrimSpace(focus)
	err = tx.QueryRowContext(ctx, `SELECT t.id,t.title,t.conversation_id FROM tasks t
		WHERE t.goal_id=? AND t.group_id=? AND t.status='pending'
		AND NOT EXISTS(SELECT 1 FROM task_dependencies d JOIN tasks p ON p.id=d.depends_on_task_id
			WHERE d.task_id=t.id AND p.status!='completed')
		AND t.id NOT IN (SELECT j.task_id FROM scheduler_jobs j WHERE j.group_id=? AND j.task_id IS NOT NULL)
		ORDER BY (instr(lower(t.title),lower(?))>0 OR instr(lower(t.work_type),lower(?))>0) DESC,
			t.created_at,t.id LIMIT 1`, goalID, groupID, groupID, focus, focus).Scan(&candidate.TaskID, &candidate.Title, &candidate.ConversationID)
	if errors.Is(err, sql.ErrNoRows) {
		return DriveSelection{Reason: "idle"}, nil
	}
	if err != nil {
		return DriveSelection{}, err
	}
	return DriveSelection{Reason: "ready", Candidate: &candidate}, nil
}
