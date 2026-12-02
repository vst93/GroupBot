package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"groupbot/internal/runtime"
)

// Native task writes operate only on Owner-assigned metadata-only work. No
// resource lock may be acquired/released before process supervision qualifies it.
func (s *Store) nativeTaskTool(ctx context.Context, tx *sql.Tx, r Run, operation string, raw json.RawMessage) runtime.ToolResult {
	if operation == "list_tasks" {
		return s.listTasksTool(ctx, tx, r, raw)
	}
	switch operation {
	case "claim_task", "update_task", "register_artifact":
	default:
		return toolError("operation_not_authorized")
	}
	var args struct {
		TaskID string `json:"task_id"`
	}
	if json.Unmarshal(raw, &args) != nil || args.TaskID == "" {
		return toolError("invalid_tool_arguments")
	}
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+s.taskColumns()+" FROM tasks t WHERE t.id=? AND t.group_id=?", args.TaskID, r.GroupID))
	if err != nil {
		return toolError("task_not_found")
	}
	if task.NativeAgentID != r.AgentID || task.WorkspaceRootID != "" || task.ResourcePath != "" {
		return toolError("task_not_authorized")
	}
	var active bool
	err = tx.QueryRowContext(ctx, `SELECT g.execution_state='running' AND (?='' OR EXISTS(SELECT 1 FROM goals goal LEFT JOIN missions m ON m.id=goal.mission_id WHERE goal.id=? AND goal.group_id=g.id AND goal.status='active' AND (goal.mission_id IS NULL OR m.status='active'))) FROM groups g WHERE g.id=?`, task.GoalID, task.GoalID, r.GroupID).Scan(&active)
	if err != nil {
		return toolError("tool_storage_error")
	}
	if !active {
		return toolError("task_scope_inactive")
	}
	if operation != "claim_task" && task.ClaimRunID != r.ID {
		return toolError("task_denied")
	}
	switch operation {
	case "claim_task":
		return s.claimTaskTool(ctx, tx, r, raw)
	case "update_task":
		return s.updateTaskTool(ctx, tx, r, raw)
	case "register_artifact":
		return s.registerArtifactTool(ctx, tx, r, raw)
	}
	return toolError("operation_not_authorized")
}
