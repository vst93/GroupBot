package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"groupbot/internal/runtime"
)

// createTaskTool lets an authorized active Group Run add one bounded work item
// to an existing active Goal. The Run identity and Group are always server-bound.
func createTaskTool(ctx context.Context, tx *sql.Tx, run Run, raw []byte) runtime.ToolResult {
	var args struct {
		GoalID          string `json:"goal_id"`
		Title           string `json:"title"`
		WorkType        string `json:"work_type"`
		Target          string `json:"target"`
		TargetVersion   string `json:"target_version"`
		Lane            string `json:"lane"`
		Variant         string `json:"variant"`
		WorkspaceRootID string `json:"workspace_root_id"`
		ResourcePath    string `json:"resource_path"`
	}
	if run.GroupID == "" || !arguments(raw, &args) || args.GoalID == "" {
		return toolError("invalid_tool_arguments")
	}
	var owner, control string
	if err := tx.QueryRowContext(ctx, `SELECT c.owner_id,g.execution_state FROM conversations c JOIN groups g ON g.id=c.group_id WHERE c.id=? AND g.id=?`, run.ConversationID, run.GroupID).Scan(&owner, &control); err != nil {
		return toolError("task_creation_denied")
	}
	if control != "running" {
		return toolError("task_creation_denied")
	}
	var active int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM goals goal LEFT JOIN missions mission ON mission.id=goal.mission_id WHERE goal.id=? AND goal.owner_id=? AND goal.group_id=? AND goal.status='active' AND (goal.mission_id IS NULL OR mission.status='active')`, args.GoalID, owner, run.GroupID).Scan(&active); err != nil {
		return toolError("tool_storage_error")
	}
	if active != 1 {
		return toolError("task_creation_denied")
	}
	task, err := createTaskTx(ctx, tx, owner, run.GroupID, run.ConversationID, run.ID, TaskSpec{
		Title: args.Title, WorkType: args.WorkType, Target: args.Target, TargetVersion: args.TargetVersion,
		Lane: args.Lane, Variant: args.Variant, WorkspaceRootID: args.WorkspaceRootID,
		ResourcePath: args.ResourcePath, GoalID: args.GoalID,
	})
	if err != nil {
		if errors.Is(err, ErrConflict) {
			return toolError("task_creation_conflict")
		}
		return toolError("task_creation_denied")
	}
	encoded, err := json.Marshal(task)
	if err != nil {
		return toolError("tool_storage_error")
	}
	return runtime.ToolResult{Output: encoded}
}
