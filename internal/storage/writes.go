package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"groupbot/internal/runtime"
)

type writeArgs struct {
	TaskID  string `json:"task_id"`
	Content string `json:"content"`
}
type writePlan struct {
	run                                                         Run
	task                                                        Task
	rootPath, resourceKey, callHash, argHash, writeID, tempPath string
	rootDevice, rootInode                                       string
}

func canonicalToolHash(name string, raw json.RawMessage) string {
	canonical := raw
	var decoded any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&decoded) == nil && errors.Is(d.Decode(new(any)), io.EOF) {
		if body, err := json.Marshal(decoded); err == nil {
			canonical = body
		}
	}
	return digest(append([]byte(name+"\n"), canonical...))
}
func (s *Store) recordStandaloneTool(ctx context.Context, p writePlan, result runtime.ToolResult, replayed bool, writeStatus string) runtime.ToolResult {
	dbctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(dbctx, nil)
	if err != nil {
		return toolError("tool_storage_error")
	}
	defer tx.Rollback()
	encoded, err := json.Marshal(result)
	if err != nil {
		return toolError("tool_storage_error")
	}
	if _, err = tx.ExecContext(dbctx, "INSERT INTO tool_calls VALUES(?,?,?,?,?) ON CONFLICT(run_id,call_id) DO UPDATE SET result_json=excluded.result_json", p.run.ID, p.callHash, "write_resource", p.argHash, string(encoded)); err != nil {
		return toolError("tool_storage_error")
	}
	if p.writeID != "" {
		finished := now()
		updated, updateErr := tx.ExecContext(dbctx, "UPDATE resource_writes SET status=?,error_code=?,finished_at=? WHERE id=?", writeStatus, result.Error, finished, p.writeID)
		if updateErr != nil {
			return toolError("tool_storage_error")
		}
		if count, countErr := updated.RowsAffected(); countErr != nil || count != 1 {
			return toolError("tool_storage_error")
		}
		if writeStatus == "uncertain" {
			if _, err = tx.ExecContext(dbctx, "UPDATE tasks SET status='needs_review',updated_at=? WHERE id=? AND status='claimed'", finished, p.task.ID); err != nil {
				return toolError("tool_storage_error")
			}
		}
	}
	outcome := "allowed"
	if result.Error != "" {
		outcome = result.Error
	}
	if _, err = tx.ExecContext(dbctx, "INSERT INTO tool_audit(run_id,call_id,name,argument_hash,outcome,replayed,occurred_at) VALUES(?,?,?,?,?,?,?)", p.run.ID, p.callHash, "write_resource", p.argHash, outcome, replayed, now()); err != nil {
		return toolError("tool_storage_error")
	}
	if err = event(dbctx, tx, p.run.ConversationID, "tool.completed", map[string]any{"run_id": p.run.ID, "call_hash": p.callHash, "name": "write_resource", "outcome": outcome, "replayed": replayed}); err != nil {
		return toolError("tool_storage_error")
	}
	if err = tx.Commit(); err != nil {
		return toolError("tool_storage_error")
	}
	return result
}
func (s *Store) executeWriteTool(ctx context.Context, runID string, call runtime.ToolCall) runtime.ToolResult {
	var args writeArgs
	callHash := digest([]byte(call.CallID))
	argHash := canonicalToolHash(call.Name, call.Arguments)
	plan := writePlan{callHash: callHash, argHash: argHash}
	invalid := len(call.CallID) == 0 || len(call.CallID) > 200 || len(call.Arguments) > 16*1024 || !arguments(call.Arguments, &args) || args.TaskID == "" || len(args.Content) > 12*1024
	dbctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(dbctx, nil)
	if err != nil {
		return toolError("tool_storage_error")
	}
	defer tx.Rollback()
	plan.run, err = scanRun(tx.QueryRowContext(dbctx, "SELECT "+runColumns+" FROM runs r WHERE id=?", runID))
	if err != nil {
		return toolError("tool_denied")
	}
	var allowed int
	if err = tx.QueryRowContext(dbctx, `SELECT count(*) FROM runs r JOIN conversations c ON c.id=r.conversation_id JOIN agents a ON a.id=r.agent_id JOIN memberships m ON m.group_id=r.group_id AND m.agent_id=r.agent_id WHERE r.id=? AND r.status='running' AND a.archived=0 AND a.owner_id=c.owner_id`, runID).Scan(&allowed); err != nil {
		return toolError("tool_storage_error")
	}
	if allowed != 1 || ctx.Err() != nil {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("tool_denied"))
	}
	if invalid {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("invalid_tool_arguments"))
	}
	var previousHash, previous string
	err = tx.QueryRowContext(dbctx, "SELECT argument_hash,result_json FROM tool_calls WHERE run_id=? AND call_id=?", runID, callHash).Scan(&previousHash, &previous)
	if err == nil {
		if previousHash != argHash {
			return s.auditDeniedWrite(dbctx, tx, plan, toolError("tool_call_conflict"))
		}
		var result runtime.ToolResult
		if json.Unmarshal([]byte(previous), &result) != nil {
			return toolError("tool_storage_error")
		}
		result.Replayed = true
		return s.auditDeniedWrite(dbctx, tx, plan, result)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return toolError("tool_storage_error")
	}
	var attempts int
	if err = tx.QueryRowContext(dbctx, "SELECT count(*) FROM tool_audit WHERE run_id=?", runID).Scan(&attempts); err != nil {
		return toolError("tool_storage_error")
	}
	if attempts >= runtime.MaxToolCalls {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("tool_call_limit"))
	}
	plan.task, err = scanTask(tx.QueryRowContext(dbctx, "SELECT "+s.taskColumns()+" FROM tasks t WHERE id=? AND group_id=?", args.TaskID, plan.run.GroupID))
	if errors.Is(err, ErrNotFound) {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("task_not_found"))
	}
	if err != nil {
		return toolError("tool_storage_error")
	}
	if plan.task.Status != "claimed" || plan.task.ClaimedBy != plan.run.AgentID || plan.task.WorkspaceRootID == "" || plan.task.Lane == "review" {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("task_denied"))
	}
	if err = tx.QueryRowContext(dbctx, "SELECT root_path,root_device,root_inode FROM workspace_roots WHERE id=? AND group_id=?", plan.task.WorkspaceRootID, plan.run.GroupID).Scan(&plan.rootPath, &plan.rootDevice, &plan.rootInode); err != nil {
		return toolError("tool_storage_error")
	}
	plan.resourceKey = filepath.Join(plan.rootPath, plan.task.ResourcePath)
	var locked int
	if err = tx.QueryRowContext(dbctx, "SELECT count(*) FROM resource_locks WHERE resource_key=? AND task_id=? AND agent_id=?", plan.resourceKey, plan.task.ID, plan.run.AgentID).Scan(&locked); err != nil || locked != 1 {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("resource_lock_required"))
	}
	plan.writeID = id()
	dir := filepath.Dir(plan.task.ResourcePath)
	plan.tempPath = filepath.Join(dir, "."+filepath.Base(plan.task.ResourcePath)+".groupbot-"+uuid.NewString()+".tmp")
	root, err := os.OpenRoot(plan.rootPath)
	if err != nil {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("resource_unavailable"))
	}
	defer root.Close()
	rootFile, err := root.Open(".")
	if err != nil {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("resource_root_changed"))
	}
	device, inode, identified := fileIdentityFile(rootFile)
	_ = rootFile.Close()
	if !identified || device != plan.rootDevice || inode != plan.rootInode {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("resource_root_changed"))
	}
	if info, e := root.Lstat(plan.task.ResourcePath); e == nil && info.Mode()&os.ModeSymlink != 0 {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("resource_symlink_rejected"))
	} else if e != nil && !errors.Is(e, os.ErrNotExist) {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("resource_unavailable"))
	}
	file, err := root.OpenFile(plan.tempPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("resource_unavailable"))
	}
	removeTemp := true
	defer func() {
		if removeTemp {
			_ = root.Remove(plan.tempPath)
		}
	}()
	if _, err = file.WriteString(args.Content); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return s.auditDeniedWrite(dbctx, tx, plan, toolError("resource_write_failed"))
	}
	if _, err = tx.ExecContext(dbctx, "INSERT INTO resource_writes(id,task_id,run_id,call_hash,resource_key,final_path,temp_path,content_hash,status,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)", plan.writeID, plan.task.ID, runID, callHash, plan.resourceKey, plan.task.ResourcePath, plan.tempPath, digest([]byte(args.Content)), "prepared", now()); err != nil {
		return toolError("tool_storage_error")
	}
	if err = tx.Commit(); err != nil {
		return toolError("tool_storage_error")
	}
	if ctx.Err() != nil {
		result := toolError("tool_cancelled")
		recorded := s.recordStandaloneTool(ctx, plan, result, false, "failed")
		if recorded.Error == result.Error {
			removeTemp = false
			_ = root.Remove(plan.tempPath)
		}
		return recorded
	}
	if err = root.Rename(plan.tempPath, plan.task.ResourcePath); err != nil {
		result := toolError("write_outcome_unknown")
		recorded := s.recordStandaloneTool(ctx, plan, result, false, "uncertain")
		removeTemp = false
		_ = root.Remove(plan.tempPath)
		return recorded
	}
	removeTemp = false
	directory, err := root.Open(dir)
	if err == nil {
		err = directory.Sync()
		_ = directory.Close()
	}
	if err != nil {
		return s.recordStandaloneTool(ctx, plan, toolError("write_outcome_unknown"), false, "uncertain")
	}
	result := toolOutput(map[string]any{"task_id": plan.task.ID, "resource_path": plan.task.ResourcePath, "content_hash": digest([]byte(args.Content)), "write_id": plan.writeID})
	recorded := s.recordStandaloneTool(ctx, plan, result, false, "committed")
	if recorded.Error == "tool_storage_error" {
		_ = s.recordStandaloneTool(ctx, plan, toolError("write_outcome_unknown"), false, "uncertain")
		return toolError("write_outcome_unknown")
	}
	return recorded
}
func (s *Store) auditDeniedWrite(ctx context.Context, tx *sql.Tx, p writePlan, result runtime.ToolResult) runtime.ToolResult {
	encoded, _ := json.Marshal(result)
	replayed := result.Replayed
	if !replayed {
		if _, err := tx.ExecContext(ctx, "INSERT INTO tool_calls VALUES(?,?,?,?,?) ON CONFLICT(run_id,call_id) DO NOTHING", p.run.ID, p.callHash, "write_resource", p.argHash, string(encoded)); err != nil {
			return toolError("tool_storage_error")
		}
	}
	outcome := "allowed"
	if result.Error != "" {
		outcome = result.Error
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO tool_audit(run_id,call_id,name,argument_hash,outcome,replayed,occurred_at) VALUES(?,?,?,?,?,?,?)", p.run.ID, p.callHash, "write_resource", p.argHash, outcome, replayed, now()); err != nil {
		return toolError("tool_storage_error")
	}
	if err := event(ctx, tx, p.run.ConversationID, "tool.completed", map[string]any{"run_id": p.run.ID, "call_hash": p.callHash, "name": "write_resource", "outcome": outcome, "replayed": replayed}); err != nil {
		return toolError("tool_storage_error")
	}
	_ = encoded
	if err := tx.Commit(); err != nil {
		return toolError("tool_storage_error")
	}
	return result
}
