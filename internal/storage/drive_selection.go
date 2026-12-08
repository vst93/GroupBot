package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// DriveSelection is an owner-visible suggestion from a single database snapshot.
// It grants no claim or execution authority.
type DriveSelection struct {
	Reason    string              `json:"reason"`
	Candidate *DriveTaskCandidate `json:"candidate"`
}

type DriveTaskCandidate struct {
	TaskID               string `json:"task_id"`
	Title                string `json:"title"`
	ConversationID       string `json:"conversation_id"`
	TaskUpdatedAt        string `json:"task_updated_at"`
	GoalRevision         int64  `json:"goal_revision"`
	DriveRevision        int64  `json:"drive_revision"`
	GroupControlRevision int64  `json:"group_control_revision"`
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
	var goalRevision, driveRevision, groupControlRevision int64
	err = tx.QueryRowContext(ctx, `SELECT g.id, COALESCE(d.focus,''),
		COALESCE(d.enabled AND d.initiative_level >= 2, 0),
		g.execution_state='running' AND goal.status='active' AND (goal.mission_id IS NULL OR m.status='active'),
		goal.revision,g.control_revision,COALESCE(d.revision,0)
		FROM goals goal JOIN groups g ON g.id=goal.group_id AND g.owner_id=goal.owner_id
		JOIN memberships member ON member.group_id=g.id
		JOIN agents a ON a.id=member.agent_id AND a.owner_id=g.owner_id AND a.archived=0
		LEFT JOIN agent_drives d ON d.agent_id=a.id LEFT JOIN missions m ON m.id=goal.mission_id
		WHERE goal.id=? AND goal.owner_id=? AND a.id=?`, goalID, owner, agentID).Scan(&groupID, &focus, &discovering, &active, &goalRevision, &groupControlRevision, &driveRevision)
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
	err = tx.QueryRowContext(ctx, `SELECT t.id,t.title,t.conversation_id,t.updated_at
		FROM tasks t
		WHERE t.goal_id=? AND t.group_id=? AND t.status='pending'
		AND NOT EXISTS(SELECT 1 FROM task_dependencies d JOIN tasks p ON p.id=d.depends_on_task_id
			WHERE d.task_id=t.id AND (p.status!='completed' OR ((COALESCE(p.goal_id,'')!='' OR p.required_check!='' OR p.required_test!='') AND NOT EXISTS(
				SELECT 1 FROM artifacts evidence
				WHERE evidence.task_id=p.id AND evidence.source_run_id=p.completion_run_id AND evidence.status='approved'
			))))
		AND t.id NOT IN (SELECT j.task_id FROM scheduler_jobs j WHERE j.group_id=? AND j.task_id IS NOT NULL)
		ORDER BY (instr(lower(t.title),lower(?))>0 OR instr(lower(t.work_type),lower(?))>0) DESC,
			t.created_at,t.id LIMIT 1`, goalID, groupID, groupID, focus, focus).Scan(&candidate.TaskID, &candidate.Title, &candidate.ConversationID, &candidate.TaskUpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DriveSelection{Reason: "idle"}, nil
	}
	if err != nil {
		return DriveSelection{}, err
	}
	candidate.GoalRevision = goalRevision
	candidate.DriveRevision = driveRevision
	candidate.GroupControlRevision = groupControlRevision
	return DriveSelection{Reason: "ready", Candidate: &candidate}, nil
}

// DispatchDriveTask turns an Owner-selected Drive candidate into one durable,
// queued Job. The candidate is only a read snapshot; every execution gate is
// checked again inside the write transaction.
func (s *Store) DispatchDriveTask(ctx context.Context, owner, goalID, agentID string, candidate DriveTaskCandidate) (SchedulerJob, bool, error) {
	if !s.nativeDevelopment || goalID == "" || agentID == "" || candidate.TaskID == "" || candidate.TaskUpdatedAt == "" || candidate.GoalRevision <= 0 || candidate.DriveRevision <= 0 || candidate.GroupControlRevision <= 0 {
		return SchedulerJob{}, false, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SchedulerJob{}, false, err
	}
	defer tx.Rollback()
	var native bool
	var groupID, taskTitle, taskConversation, taskUpdatedAt string
	var goalStatus, missionStatus, executionState, taskStatus, taskGoalID string
	var goalRevision, driveRevision, groupControlRevision int64
	var initiativeLevel int
	var driveEnabled bool
	err = tx.QueryRowContext(ctx, `SELECT goal.group_id,goal.status,COALESCE(m.status,'active'),goal.revision,
		g.execution_state,g.control_revision,COALESCE(d.initiative_level,0),COALESCE(d.enabled,1),COALESCE(d.revision,0),
		t.status,COALESCE(t.goal_id,''),t.title,t.conversation_id,t.updated_at
		FROM goals goal JOIN groups g ON g.id=goal.group_id AND g.owner_id=goal.owner_id
		JOIN memberships member ON member.group_id=g.id AND member.agent_id=?
		JOIN agents a ON a.id=member.agent_id AND a.owner_id=g.owner_id AND a.archived=0
		LEFT JOIN missions m ON m.id=goal.mission_id
		LEFT JOIN agent_drives d ON d.agent_id=a.id
		JOIN tasks t ON t.id=? AND t.group_id=g.id
		WHERE goal.id=? AND goal.owner_id=?`, agentID, candidate.TaskID, goalID, owner).Scan(
		&groupID, &goalStatus, &missionStatus, &goalRevision, &executionState, &groupControlRevision,
		&initiativeLevel, &driveEnabled, &driveRevision, &taskStatus, &taskGoalID, &taskTitle, &taskConversation, &taskUpdatedAt)
	if err != nil {
		return SchedulerJob{}, false, mapped(err)
	}
	if native, err = nativeGroup(ctx, tx, groupID); err != nil {
		return SchedulerJob{}, false, err
	} else if !native {
		return SchedulerJob{}, false, ErrConflict
	}
	if goalStatus != "active" || missionStatus != "active" || executionState != "running" || !driveEnabled || initiativeLevel < 2 ||
		goalRevision != candidate.GoalRevision || driveRevision != candidate.DriveRevision || groupControlRevision != candidate.GroupControlRevision ||
		taskStatus != "pending" || taskGoalID != goalID || taskUpdatedAt != candidate.TaskUpdatedAt || taskTitle != candidate.Title || taskConversation != candidate.ConversationID ||
		!taskDependenciesReady(ctx, tx, candidate.TaskID) {
		return SchedulerJob{}, false, ErrConflict
	}
	var uncertain bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs r
		LEFT JOIN native_deliveries d ON d.run_id=r.id
		WHERE r.group_id=? AND (r.status='interrupted' OR d.state='unknown'))
		OR EXISTS(SELECT 1 FROM scheduler_jobs WHERE group_id=? AND status='interrupted')
		OR EXISTS(SELECT 1 FROM resource_writes w JOIN tasks t ON t.id=w.task_id
			WHERE t.group_id=? AND w.status IN ('prepared','uncertain'))
		OR EXISTS(SELECT 1 FROM native_sessions WHERE state='quarantined')`, groupID, groupID, groupID).Scan(&uncertain); err != nil {
		return SchedulerJob{}, false, err
	}
	if uncertain {
		return SchedulerJob{}, false, ErrConflict
	}
	allowed, err := goalBudgetAllows(ctx, tx, goalID)
	if err != nil {
		return SchedulerJob{}, false, err
	}
	if !allowed {
		return SchedulerJob{}, false, ErrConflict
	}
	allowed, err = goalLoopAllows(ctx, tx, goalID)
	if err != nil {
		return SchedulerJob{}, false, err
	}
	if !allowed {
		return SchedulerJob{}, false, ErrConflict
	}

	eventKey := fmt.Sprintf("drive/%s/%s/%s", goalID, candidate.TaskID, agentID)
	var existingID string
	err = tx.QueryRowContext(ctx, "SELECT id FROM scheduler_jobs WHERE group_id=? AND event_key=?", groupID, eventKey).Scan(&existingID)
	if err == nil {
		job, scanErr := scanJob(tx.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE id=?", existingID))
		if scanErr != nil {
			return SchedulerJob{}, false, scanErr
		}
		if err = tx.Commit(); err != nil {
			return SchedulerJob{}, false, err
		}
		return job, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return SchedulerJob{}, false, mapped(err)
	}
	payload, err := json.Marshal(map[string]string{
		"source":  "drive",
		"task_id": candidate.TaskID,
		"request": "Advance this task against the current goal's acceptance criteria; submit only verifiable results and never substitute the model's own report for independent verification.",
	})
	if err != nil {
		return SchedulerJob{}, false, err
	}
	stamp := now()
	job := SchedulerJob{ID: id(), GroupID: groupID, GoalID: goalID, TaskID: candidate.TaskID, AgentID: agentID, EventKey: eventKey, Status: "queued", Payload: payload, CreatedAt: stamp, UpdatedAt: stamp}
	result, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO scheduler_jobs(id,owner_id,group_id,goal_id,task_id,agent_id,event_key,payload,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, job.ID, owner, groupID, goalID, candidate.TaskID, agentID, eventKey, string(payload), stamp, stamp)
	if err != nil {
		return SchedulerJob{}, false, mappedConstraint(err)
	}
	created, _ := result.RowsAffected()
	if created == 0 {
		if err = tx.QueryRowContext(ctx, "SELECT id FROM scheduler_jobs WHERE group_id=? AND event_key=?", groupID, eventKey).Scan(&existingID); err != nil {
			return SchedulerJob{}, false, mapped(err)
		}
		job, err = scanJob(tx.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE id=?", existingID))
		if err != nil {
			return SchedulerJob{}, false, err
		}
		if err = tx.Commit(); err != nil {
			return SchedulerJob{}, false, err
		}
		return job, false, nil
	}
	if err = event(ctx, tx, taskConversation, "scheduler.job_queued", job); err != nil {
		return SchedulerJob{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return SchedulerJob{}, false, err
	}
	return job, true, nil
}
