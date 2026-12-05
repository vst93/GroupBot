package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"groupbot/internal/runtime"
)

type WorkspaceRoot struct {
	ID        string `json:"id"`
	GroupID   string `json:"group_id"`
	Name      string `json:"name"`
	RootPath  string `json:"root_path"`
	CreatedAt string `json:"created_at"`
}
type Task struct {
	RequiredCheck   string   `json:"required_check,omitempty"`
	RequiredTest    string   `json:"required_test,omitempty"`
	NativeAgentID   string   `json:"native_agent_id,omitempty"`
	Cursor          int64    `json:"cursor"`
	ID              string   `json:"id"`
	GroupID         string   `json:"group_id"`
	GoalID          string   `json:"goal_id"`
	DependsOn       []string `json:"depends_on"`
	ConversationID  string   `json:"conversation_id"`
	Title           string   `json:"title"`
	WorkType        string   `json:"work_type"`
	Target          string   `json:"target"`
	TargetVersion   string   `json:"target_version"`
	Lane            string   `json:"lane"`
	Variant         string   `json:"variant"`
	Fingerprint     string   `json:"fingerprint"`
	WorkspaceRootID string   `json:"workspace_root_id"`
	ResourcePath    string   `json:"resource_path"`
	Status          string   `json:"status"`
	ClaimedBy       string   `json:"claimed_by"`
	ClaimRunID      string   `json:"claim_run_id"`
	CompletionRunID string   `json:"completion_run_id"`
	CreatedByRunID  string   `json:"created_by_run_id"`
	ResultNote      string   `json:"result_note"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
}
type TaskSpec struct {
	RequiredCheck, RequiredTest, NativeAgentID                                                   string
	Title, WorkType, Target, TargetVersion, Lane, Variant, WorkspaceRootID, ResourcePath, GoalID string
	DependsOn                                                                                    []string
}

func (s *Store) taskColumns() string {
	const base = "t.rowid,t.id,t.group_id,COALESCE(t.goal_id,''),t.conversation_id,t.title,t.work_type,t.target,t.target_version,t.lane,t.variant,t.fingerprint,COALESCE(t.workspace_root_id,''),t.resource_path,t.status,COALESCE(t.claimed_by,''),COALESCE(t.claim_run_id,''),COALESCE(t.completion_run_id,''),COALESCE(t.created_by_run_id,''),t.result_note,t.created_at,t.updated_at"

	if s.nativeDevelopment {
		return base + ",t.required_check,t.required_test,COALESCE(t.native_agent_id,'')"
	}
	return base + ",'','',''"
}
func scanTask(row interface{ Scan(...any) error }) (Task, error) {
	var t Task
	err := row.Scan(&t.Cursor, &t.ID, &t.GroupID, &t.GoalID, &t.ConversationID, &t.Title, &t.WorkType, &t.Target, &t.TargetVersion, &t.Lane, &t.Variant, &t.Fingerprint, &t.WorkspaceRootID, &t.ResourcePath, &t.Status, &t.ClaimedBy, &t.ClaimRunID, &t.CompletionRunID, &t.CreatedByRunID, &t.ResultNote, &t.CreatedAt, &t.UpdatedAt, &t.RequiredCheck, &t.RequiredTest, &t.NativeAgentID)
	return t, mapped(err)
}
func mappedConstraint(err error) error {
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "constraint") {
		return ErrConflict
	}
	return err
}
func validWorkText(value string, max int) bool {
	return strings.TrimSpace(value) != "" && utf8.ValidString(value) && len(value) <= max
}
func canonicalResource(value string) (string, bool) {
	if value == "" || !filepath.IsLocal(value) {
		return "", false
	}
	clean := filepath.Clean(value)
	if clean == "." || clean == string(filepath.Separator) || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", false
	}
	return clean, true
}
func workFingerprint(group string, s TaskSpec, resourceIdentity string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{group, s.WorkType, s.Target, s.TargetVersion, s.Lane, s.Variant, resourceIdentity}, "\x00")))
	return hex.EncodeToString(sum[:])
}

func pathWithin(base, target string) bool {
	relative, err := filepath.Rel(base, target)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative)
}

func (s *Store) CreateWorkspaceRoot(ctx context.Context, owner, group, name, path string) (WorkspaceRoot, error) {
	if !validWorkText(name, 120) || !filepath.IsAbs(path) {
		return WorkspaceRoot{}, ErrConflict
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return WorkspaceRoot{}, ErrConflict
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return WorkspaceRoot{}, ErrConflict
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() || pathWithin(resolved, s.privateRoot) || pathWithin(s.privateRoot, resolved) {
		return WorkspaceRoot{}, ErrConflict
	}
	device, inode, identified := fileIdentityPath(resolved)
	if !identified {
		return WorkspaceRoot{}, ErrConflict
	}
	if _, err = s.Group(ctx, owner, group); err != nil {
		return WorkspaceRoot{}, err
	}
	root := WorkspaceRoot{ID: id(), GroupID: group, Name: name, RootPath: resolved, CreatedAt: now()}
	_, err = s.db.ExecContext(ctx, "INSERT INTO workspace_roots(id,owner_id,group_id,name,root_path,root_device,root_inode,created_at) VALUES(?,?,?,?,?,?,?,?)", root.ID, owner, group, name, resolved, device, inode, root.CreatedAt)
	if err != nil {
		return WorkspaceRoot{}, mappedConstraint(err)
	}
	return root, nil
}
func (s *Store) WorkspaceRoots(ctx context.Context, owner, group string) ([]WorkspaceRoot, error) {
	if _, err := s.Group(ctx, owner, group); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,group_id,name,root_path,created_at FROM workspace_roots WHERE owner_id=? AND group_id=? ORDER BY created_at,id", owner, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []WorkspaceRoot{}
	for rows.Next() {
		var item WorkspaceRoot
		if err = rows.Scan(&item.ID, &item.GroupID, &item.Name, &item.RootPath, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func createTaskTx(ctx context.Context, tx *sql.Tx, owner, group, conversation, createdBy string, spec TaskSpec) (Task, error) {
	if !validWorkText(spec.Title, 300) || !validWorkText(spec.WorkType, 100) || !validWorkText(spec.Target, 500) || !validWorkText(spec.TargetVersion, 200) || !utf8.ValidString(spec.Variant) || len(spec.Variant) > 200 {
		return Task{}, ErrConflict
	}
	if spec.Lane != "execute" && spec.Lane != "review" && spec.Lane != "experiment" {
		return Task{}, ErrConflict
	}
	if spec.Lane == "experiment" && strings.TrimSpace(spec.Variant) == "" {
		return Task{}, ErrConflict
	}
	if spec.Lane != "experiment" && spec.Variant != "" {
		return Task{}, ErrConflict
	}
	var main string
	if err := tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=? AND owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=groups.id)", group, owner).Scan(&main); err != nil {
		return Task{}, mapped(err)
	}
	if conversation == "" {
		conversation = main
	}
	var valid int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM conversations WHERE id=? AND group_id=?", conversation, group).Scan(&valid); err != nil || valid != 1 {
		return Task{}, ErrNotFound
	}
	if spec.GoalID != "" {
		var goalGroup, goalStatus string
		if err := tx.QueryRowContext(ctx, "SELECT group_id,status FROM goals WHERE id=? AND owner_id=?", spec.GoalID, owner).Scan(&goalGroup, &goalStatus); err != nil {
			return Task{}, mapped(err)
		}
		if goalGroup != group || goalStatus == "cancelled" || goalStatus == "completed" {
			return Task{}, ErrConflict
		}
	}
	resourceIdentity := ""
	if spec.WorkspaceRootID == "" {
		if spec.ResourcePath != "" {
			return Task{}, ErrConflict
		}
	} else {
		resource, ok := canonicalResource(spec.ResourcePath)
		if !ok {
			return Task{}, ErrConflict
		}
		spec.ResourcePath = resource
		var rootPath string
		if err := tx.QueryRowContext(ctx, "SELECT root_path FROM workspace_roots WHERE id=? AND owner_id=? AND group_id=?", spec.WorkspaceRootID, owner, group).Scan(&rootPath); err != nil {
			return Task{}, mapped(err)
		}
		resourceIdentity = filepath.Join(rootPath, resource)
	}
	stamp := now()
	task := Task{NativeAgentID: spec.NativeAgentID, RequiredCheck: spec.RequiredCheck, RequiredTest: spec.RequiredTest, ID: id(), GroupID: group, GoalID: spec.GoalID, ConversationID: conversation, Title: spec.Title, WorkType: spec.WorkType, Target: spec.Target, TargetVersion: spec.TargetVersion, Lane: spec.Lane, Variant: spec.Variant, WorkspaceRootID: spec.WorkspaceRootID, ResourcePath: spec.ResourcePath, CreatedByRunID: createdBy, Status: "pending", CreatedAt: stamp, UpdatedAt: stamp}
	task.Fingerprint = workFingerprint(group, spec, resourceIdentity)
	task.DependsOn = append([]string(nil), spec.DependsOn...)
	_, err := tx.ExecContext(ctx, `INSERT INTO tasks(id,group_id,conversation_id,title,work_type,target,target_version,lane,variant,fingerprint,workspace_root_id,resource_path,created_by_run_id,created_at,updated_at,goal_id) VALUES(?,?,?,?,?,?,?,?,?,?,NULLIF(?,''),?,NULLIF(?,''),?,?,NULLIF(?,''))`, task.ID, group, conversation, task.Title, task.WorkType, task.Target, task.TargetVersion, task.Lane, task.Variant, task.Fingerprint, task.WorkspaceRootID, task.ResourcePath, createdBy, stamp, stamp, task.GoalID)
	if err != nil {
		return Task{}, mappedConstraint(err)
	}
	if spec.RequiredCheck != "" {
		if _, err = tx.ExecContext(ctx, "UPDATE tasks SET required_check=? WHERE id=?", spec.RequiredCheck, task.ID); err != nil {
			return Task{}, err
		}
	}
	if spec.RequiredTest != "" {
		if _, err = tx.ExecContext(ctx, "UPDATE tasks SET required_test=? WHERE id=?", spec.RequiredTest, task.ID); err != nil {
			return Task{}, err
		}
	}
	if spec.NativeAgentID != "" {
		if spec.WorkspaceRootID != "" || spec.ResourcePath != "" {
			return Task{}, ErrConflict
		}
		var member bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM native_groups n JOIN memberships m ON m.group_id=n.group_id JOIN agents a ON a.id=m.agent_id WHERE n.group_id=? AND m.agent_id=? AND a.archived=0 AND a.runtime='pi-native')`, group, spec.NativeAgentID).Scan(&member); err != nil {
			return Task{}, err
		}
		if !member {
			return Task{}, ErrConflict
		}
		if _, err = tx.ExecContext(ctx, "UPDATE tasks SET native_agent_id=? WHERE id=?", spec.NativeAgentID, task.ID); err != nil {
			return Task{}, err
		}
	}
	if len(spec.DependsOn) > 32 {
		return Task{}, ErrConflict
	}
	seenDependencies := map[string]bool{}
	for _, dependencyID := range spec.DependsOn {
		if dependencyID == task.ID || seenDependencies[dependencyID] {
			return Task{}, ErrConflict
		}
		seenDependencies[dependencyID] = true
		var dependencyGroup, dependencyGoal, dependencyStatus string
		if err := tx.QueryRowContext(ctx, "SELECT group_id,COALESCE(goal_id,''),status FROM tasks WHERE id=?", dependencyID).Scan(&dependencyGroup, &dependencyGoal, &dependencyStatus); err != nil {
			return Task{}, mapped(err)
		}
		if dependencyGroup != group || dependencyGoal != task.GoalID || dependencyStatus == "cancelled" {
			return Task{}, ErrConflict
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO task_dependencies(task_id,depends_on_task_id,created_at) VALUES(?,?,?)", task.ID, dependencyID, stamp); err != nil {
			return Task{}, mappedConstraint(err)
		}
	}
	if err = event(ctx, tx, conversation, "task.created", task); err != nil {
		return Task{}, err
	}
	return task, nil
}
func (s *Store) CreateTask(ctx context.Context, owner, group, conversation string, spec TaskSpec) (Task, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return Task{}, err
	}
	if spec.RequiredCheck != "" && (spec.RequiredCheck != jsonChecker || !s.nativeDevelopment) {
		return Task{}, ErrConflict
	}
	if spec.RequiredTest != "" && (spec.RequiredTest != TestReceiptChecker || !s.nativeDevelopment || !strings.HasPrefix(spec.TargetVersion, "git:") || !gitCommitPattern.MatchString(strings.TrimPrefix(spec.TargetVersion, "git:"))) {
		return Task{}, ErrConflict
	}
	if (len(spec.DependsOn) > 0 || spec.NativeAgentID != "") && !s.nativeDevelopment {
		return Task{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback()
	task, err := createTaskTx(ctx, tx, owner, group, conversation, "", spec)
	if err != nil {
		return task, err
	}
	return task, tx.Commit()
}
func (s *Store) Tasks(ctx context.Context, owner, group string, after int64, limit int) ([]Task, error) {
	if _, err := s.Group(ctx, owner, group); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+s.taskColumns()+" FROM tasks t WHERE group_id=? AND t.rowid>? ORDER BY t.rowid LIMIT ?", group, after, limit)
	if err != nil {
		return nil, err
	}
	items := []Task{}
	for rows.Next() {
		item, err := scanTask(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	for i := range items {
		if err = s.loadTaskDependencies(ctx, &items[i]); err != nil {
			return nil, err
		}
	}
	return items, nil
}
func (s *Store) Task(ctx context.Context, owner, id string) (Task, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return Task{}, err
	}
	item, err := scanTask(s.db.QueryRowContext(ctx, "SELECT "+s.taskColumns()+" FROM tasks t JOIN groups g ON g.id=t.group_id WHERE t.id=? AND g.owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=g.id)", id, owner))
	if err != nil {
		return item, err
	}
	return item, s.loadTaskDependencies(ctx, &item)
}
func (s *Store) loadTaskDependencies(ctx context.Context, task *Task) error {
	task.DependsOn = []string{}
	if !s.nativeDevelopment {
		return nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT depends_on_task_id FROM task_dependencies WHERE task_id=? ORDER BY depends_on_task_id", task.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		task.DependsOn = append(task.DependsOn, id)
	}
	return rows.Err()
}
func (s *Store) ResolveTask(ctx context.Context, owner, id, action string) (Task, error) {
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback()
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+s.taskColumns()+" FROM tasks t JOIN groups g ON g.id=t.group_id WHERE t.id=? AND g.owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=g.id)", id, owner))
	if err != nil {
		return task, err
	}
	if task.NativeAgentID != "" && task.ClaimRunID != "" {
		var unsafe bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs r JOIN native_sessions n ON n.session_id=r.session_id WHERE r.id=? AND (r.status IN ('queued','running','interrupted') OR n.state IN ('busy','quarantined')))`, task.ClaimRunID).Scan(&unsafe); err != nil {
			return task, err
		}
		if unsafe {
			return task, ErrConflict
		}
	}
	if task.Status != "needs_review" && task.Status != "claimed" && !(task.Status == "completed" && action == "reset") {
		return task, ErrConflict
	}
	if task.Status == "completed" {
		var rejected int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM artifacts WHERE task_id=? AND status='rejected'", task.ID).Scan(&rejected); err != nil {
			return task, err
		}
		if rejected == 0 {
			return task, ErrConflict
		}
	}
	if task.Status == "claimed" {
		var runStatus string
		if err = tx.QueryRowContext(ctx, "SELECT status FROM runs WHERE id=?", task.ClaimRunID).Scan(&runStatus); err != nil {
			return task, err
		}
		if runStatus == "queued" || runStatus == "running" || runStatus == "interrupted" {
			return task, ErrConflict
		}
	}
	status := "pending"
	if action == "cancel" {
		status = "cancelled"
	} else if action != "reset" {
		return task, ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM resource_locks WHERE task_id=?", id); err != nil {
		return task, err
	}
	stamp := now()
	if _, err = tx.ExecContext(ctx, "UPDATE tasks SET status=?,claimed_by=NULL,claim_run_id=NULL,completion_run_id=NULL,result_note='',updated_at=?", status, stamp, id); err != nil {
		return task, err
	}
	task.Status = status
	task.ClaimedBy = ""
	task.ClaimRunID = ""
	task.CompletionRunID = ""
	task.ResultNote = ""
	task.UpdatedAt = stamp
	if err = event(ctx, tx, task.ConversationID, "task.resolved", task); err != nil {
		return task, err
	}
	return task, tx.Commit()
}

func (s *Store) listTasksTool(ctx context.Context, tx *sql.Tx, r Run, raw []byte) runtime.ToolResult {
	var args struct {
		After  int64  `json:"after"`
		Status string `json:"status"`
	}
	if !arguments(raw, &args) || args.After < 0 {
		return toolError("invalid_tool_arguments")
	}
	query := "SELECT " + s.taskColumns() + " FROM tasks t WHERE group_id=? AND t.rowid>?"
	values := []any{r.GroupID, args.After}
	if args.Status != "" {
		switch args.Status {
		case "pending", "claimed", "completed", "cancelled", "needs_review":
		default:
			return toolError("invalid_tool_arguments")
		}
		query += " AND status=?"
		values = append(values, args.Status)
	}
	query += " ORDER BY t.rowid LIMIT 8"
	rows, err := tx.QueryContext(ctx, query, values...)
	if err != nil {
		return toolError("tool_storage_error")
	}
	defer rows.Close()
	items := []Task{}
	next := args.After
	for rows.Next() {
		item, err := scanTask(rows)
		if err != nil {
			return toolError("tool_storage_error")
		}
		items = append(items, item)
		next = item.Cursor
	}
	if rows.Err() != nil {
		return toolError("tool_storage_error")
	}
	return toolOutput(map[string]any{"items": items, "next_cursor": next})
}
func (s *Store) claimTaskTool(ctx context.Context, tx *sql.Tx, r Run, raw []byte) runtime.ToolResult {
	var args struct {
		TaskID string `json:"task_id"`
	}
	if !arguments(raw, &args) || args.TaskID == "" {
		return toolError("invalid_tool_arguments")
	}
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+s.taskColumns()+" FROM tasks t WHERE id=? AND group_id=?", args.TaskID, r.GroupID))
	if errors.Is(err, ErrNotFound) {
		return toolError("task_not_found")
	}
	if err != nil {
		return toolError("tool_storage_error")
	}
	if task.Status != "pending" {
		return toolError("task_unavailable")
	}
	if !taskDependenciesReady(ctx, tx, task.ID) {
		return toolError("task_blocked")
	}
	if task.GoalID != "" {
		var status, missionStatus string
		if err := tx.QueryRowContext(ctx, "SELECT g.status,COALESCE(m.status,'active') FROM goals g LEFT JOIN missions m ON m.id=g.mission_id WHERE g.id=? AND g.group_id=?", task.GoalID, r.GroupID).Scan(&status, &missionStatus); err != nil {
			return toolError("tool_storage_error")
		}
		if status != "active" || missionStatus != "active" {
			return toolError("task_unavailable")
		}
	}
	stamp := now()
	result, err := tx.ExecContext(ctx, "UPDATE tasks SET status='claimed',claimed_by=?,claim_run_id=?,updated_at=? WHERE id=? AND status='pending'", r.AgentID, r.ID, stamp, task.ID)
	if err != nil {
		return toolError("tool_storage_error")
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return toolError("task_unavailable")
	}
	if task.WorkspaceRootID != "" && (task.Lane == "execute" || task.Lane == "experiment") {
		var rootPath string
		if err = tx.QueryRowContext(ctx, "SELECT root_path FROM workspace_roots WHERE id=?", task.WorkspaceRootID).Scan(&rootPath); err != nil {
			return toolError("tool_storage_error")
		}
		key := filepath.Join(rootPath, task.ResourcePath)
		if _, err = tx.ExecContext(ctx, "INSERT INTO resource_locks(resource_key,task_id,group_id,agent_id,claim_run_id,acquired_at) VALUES(?,?,?,?,?,?)", key, task.ID, r.GroupID, r.AgentID, r.ID, stamp); err != nil {
			if errors.Is(mappedConstraint(err), ErrConflict) {
				return toolError("resource_locked")
			}
			return toolError("tool_storage_error")
		}
	}
	task.Status = "claimed"
	task.ClaimedBy = r.AgentID
	task.ClaimRunID = r.ID
	task.UpdatedAt = stamp
	if err = event(ctx, tx, task.ConversationID, "task.claimed", task); err != nil {
		return toolError("tool_storage_error")
	}
	return toolOutput(task)
}
func (s *Store) updateTaskTool(ctx context.Context, tx *sql.Tx, r Run, raw []byte) runtime.ToolResult {
	var args struct {
		TaskID string `json:"task_id"`
		Action string `json:"action"`
		Note   string `json:"note"`
	}
	if !arguments(raw, &args) || args.TaskID == "" || !utf8.ValidString(args.Note) || len(args.Note) > 2000 {
		return toolError("invalid_tool_arguments")
	}
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+s.taskColumns()+" FROM tasks t WHERE id=? AND group_id=?", args.TaskID, r.GroupID))
	if errors.Is(err, ErrNotFound) {
		return toolError("task_not_found")
	}
	if err != nil {
		return toolError("tool_storage_error")
	}
	if task.Status != "claimed" || task.ClaimedBy != r.AgentID || task.ClaimRunID != r.ID {
		return toolError("task_denied")
	}
	status := "completed"
	eventType := "task.completed"
	if args.Action == "release" {
		status = "pending"
		eventType = "task.released"
	} else if args.Action != "complete" {
		return toolError("invalid_tool_arguments")
	}
	if status == "completed" && strings.TrimSpace(args.Note) == "" {
		return toolError("task_evidence_required")
	}
	if status == "completed" && (task.RequiredCheck != "" || task.RequiredTest != "") {
		var verified bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM passing_task_artifacts WHERE task_id=? AND source_run_id=?)", task.ID, r.ID).Scan(&verified); err != nil {
			return toolError("tool_storage_error")
		}
		if !verified || task.ClaimRunID != r.ID {
			return toolError("task_verified_artifact_required")
		}
	}
	if status == "completed" && task.GoalID != "" && task.RequiredCheck == "" && task.RequiredTest == "" {
		var submitted int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM artifacts WHERE task_id=? AND source_run_id=? AND status='submitted'", task.ID, r.ID).Scan(&submitted); err != nil {
			return toolError("tool_storage_error")
		}
		if submitted == 0 {
			return toolError("task_artifact_required")
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM resource_locks WHERE task_id=?", task.ID); err != nil {
		return toolError("tool_storage_error")
	}
	stamp := now()
	var claimed any = r.AgentID
	var claimRun any = r.ID
	if status == "pending" {
		claimed = nil
		claimRun = nil
	}
	var completionRun any
	if status == "completed" {
		completionRun = r.ID
	}
	if _, err = tx.ExecContext(ctx, "UPDATE tasks SET status=?,claimed_by=?,claim_run_id=?,completion_run_id=?,result_note=?,updated_at=? WHERE id=?", status, claimed, claimRun, completionRun, args.Note, stamp, task.ID); err != nil {
		return toolError("tool_storage_error")
	}
	task.Status = status
	task.ResultNote = args.Note
	if status == "completed" {
		task.CompletionRunID = r.ID
	} else {
		task.CompletionRunID = ""
	}
	task.UpdatedAt = stamp
	if status == "pending" {
		task.ClaimedBy = ""
		task.ClaimRunID = ""
	}
	if err = event(ctx, tx, task.ConversationID, eventType, task); err != nil {
		return toolError("tool_storage_error")
	}
	if status == "completed" {
		if err = recordGoalProgress(ctx, tx, task.GoalID); err != nil {
			return toolError("tool_storage_error")
		}
		var reflectionOwner string
		if err = tx.QueryRowContext(ctx, "SELECT owner_id FROM groups WHERE id=?", r.GroupID).Scan(&reflectionOwner); err != nil {
			return toolError("tool_storage_error")
		}
		if _, err = enqueueReflectionTx(ctx, tx, reflectionOwner, r.GroupID, task.GoalID, r.ID, "task.completed", "task-completed/"+task.ID+"/"+r.ID); err != nil {
			return toolError("tool_storage_error")
		}
		if err = enqueueReadyDependentJobs(ctx, tx, r, task.ID); err != nil {
			return toolError("tool_storage_error")
		}
	}
	return toolOutput(task)
}

func taskDependenciesReady(ctx context.Context, tx *sql.Tx, taskID string) bool {
	var exists, blocked int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='task_dependencies'").Scan(&exists); err != nil || exists == 0 {
		return true
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM task_dependencies d JOIN tasks predecessor ON predecessor.id=d.depends_on_task_id WHERE d.task_id=? AND (predecessor.status!='completed' OR ((COALESCE(predecessor.goal_id,'')!='' OR predecessor.required_check!='' OR predecessor.required_test!='') AND NOT EXISTS(SELECT 1 FROM artifacts evidence WHERE evidence.task_id=predecessor.id AND evidence.source_run_id=predecessor.completion_run_id AND evidence.status='approved')))`, taskID).Scan(&blocked); err != nil {
		return false
	}
	return blocked == 0
}

// WakeEvidenceWaitingJobs is a deterministic reconciliation pass for evidence
// approvals that arrived while a scheduler gate was closed. It never claims a
// Job or starts a Run; it only re-evaluates durable state and may enqueue the
// same idempotent successor Job as the completion path.
func (s *Store) WakeEvidenceWaitingJobs(ctx context.Context) error {
	var enabled int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='task_dependencies'").Scan(&enabled); err != nil || enabled == 0 {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT predecessor.id,predecessor.completion_run_id,predecessor.group_id,completion_run.agent_id
		FROM tasks predecessor
		JOIN runs completion_run ON completion_run.id=predecessor.completion_run_id
		JOIN artifacts evidence ON evidence.task_id=predecessor.id AND evidence.source_run_id=predecessor.completion_run_id AND evidence.status='approved'
		JOIN task_dependencies dependency ON dependency.depends_on_task_id=predecessor.id
		JOIN tasks successor ON successor.id=dependency.task_id AND successor.status='pending'
		WHERE predecessor.status='completed' AND predecessor.completion_run_id!=''`)
	if err != nil {
		return err
	}
	type predecessor struct{ id, runID, groupID, agentID string }
	items := []predecessor{}
	for rows.Next() {
		var item predecessor
		if err = rows.Scan(&item.id, &item.runID, &item.groupID, &item.agentID); err != nil {
			rows.Close()
			return err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, item := range items {
		if err = enqueueReadyDependentJobs(ctx, tx, Run{ID: item.runID, GroupID: item.groupID, AgentID: item.agentID}, item.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func enqueueReadyDependentJobs(ctx context.Context, tx *sql.Tx, r Run, completedTaskID string) error {
	var enabled int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='task_dependencies'").Scan(&enabled); err != nil || enabled == 0 {
		return err
	}
	var executionState string
	if err := tx.QueryRowContext(ctx, "SELECT execution_state FROM groups WHERE id=?", r.GroupID).Scan(&executionState); err != nil {
		return err
	}
	if executionState != "running" {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT t.id,COALESCE(t.goal_id,''),t.conversation_id,COALESCE(t.native_agent_id,'') FROM task_dependencies d JOIN tasks t ON t.id=d.task_id WHERE d.depends_on_task_id=? AND t.status='pending' AND NOT EXISTS(SELECT 1 FROM task_dependencies all_deps JOIN tasks predecessor ON predecessor.id=all_deps.depends_on_task_id WHERE all_deps.task_id=t.id AND (predecessor.status!='completed' OR ((COALESCE(predecessor.goal_id,'')!='' OR predecessor.required_check!='' OR predecessor.required_test!='') AND NOT EXISTS(SELECT 1 FROM artifacts evidence WHERE evidence.task_id=predecessor.id AND evidence.source_run_id=predecessor.completion_run_id AND evidence.status='approved')))) ORDER BY t.created_at,t.id`, completedTaskID)
	if err != nil {
		return err
	}
	type readyTask struct{ id, goalID, conversationID, assignedAgentID string }
	var ready []readyTask
	for rows.Next() {
		var item readyTask
		if err = rows.Scan(&item.id, &item.goalID, &item.conversationID, &item.assignedAgentID); err != nil {
			rows.Close()
			return err
		}
		ready = append(ready, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	for _, item := range ready {
		if item.goalID != "" {
			allowed, e := goalBudgetAllows(ctx, tx, item.goalID)
			if e != nil {
				return e
			}
			if !allowed {
				continue
			}
			allowed, e = goalLoopAllows(ctx, tx, item.goalID)
			if e != nil {
				return e
			}
			if !allowed {
				continue
			}
		}
		key := "task-dependency/" + item.id
		stamp := now()
		var goalValue any
		if item.goalID != "" {
			goalValue = item.goalID
		}
		jobID := id()
		payload := `{"source":"dependency_completed"}`
		targetAgentID := r.AgentID
		if item.assignedAgentID != "" {
			targetAgentID = item.assignedAgentID
		}
		// Repair earlier unclaimed dependency Jobs that selected the predecessor's
		// Agent. Any Job with an execution attempt keeps its original identity.
		result, e := tx.ExecContext(ctx, `INSERT INTO scheduler_jobs(id,owner_id,group_id,goal_id,task_id,agent_id,event_key,payload,created_at,updated_at)
			SELECT ?,g.owner_id,g.id,?,?, ?,?,?,?,? FROM groups g
			WHERE g.id=? AND g.execution_state='running'
			AND (? IS NULL OR EXISTS(SELECT 1 FROM goals goal LEFT JOIN missions mission ON mission.id=goal.mission_id
				WHERE goal.id=? AND goal.status='active' AND (goal.mission_id IS NULL OR mission.status='active')))
			AND EXISTS(SELECT 1 FROM memberships m JOIN agents a ON a.id=m.agent_id
				WHERE m.group_id=g.id AND a.id=? AND a.owner_id=g.owner_id AND a.archived=0)
			ON CONFLICT(group_id,event_key) DO UPDATE SET agent_id=excluded.agent_id,updated_at=excluded.updated_at
			WHERE ? AND scheduler_jobs.status='queued' AND scheduler_jobs.attempt=0 AND scheduler_jobs.run_id IS NULL
				AND scheduler_jobs.task_id=excluded.task_id
				AND scheduler_jobs.agent_id<>excluded.agent_id`,
			jobID, goalValue, item.id, targetAgentID, key, payload, stamp, stamp,
			r.GroupID, goalValue, item.goalID, targetAgentID, item.assignedAgentID != "")
		if e != nil {
			return e
		}
		n, e := result.RowsAffected()
		if e != nil || n == 0 {
			if e != nil {
				return e
			}
			continue
		}
		var job SchedulerJob
		job, e = scanJob(tx.QueryRowContext(ctx, "SELECT "+jobColumns+" FROM scheduler_jobs WHERE group_id=? AND event_key=?", r.GroupID, key))
		if e != nil {
			return e
		}
		eventType := "scheduler.job_queued"
		if job.ID != jobID {
			eventType = "scheduler.job_retargeted"
		}
		if err = event(ctx, tx, item.conversationID, eventType, job); err != nil {
			return err
		}
	}
	return nil
}

// enqueueApprovedArtifactDependents releases successor Jobs after an Owner has
// independently approved the evidence belonging to the predecessor's latest
// completion Run. It is deliberately idempotent through the stable event key.
func (s *Store) enqueueApprovedArtifactDependents(ctx context.Context, tx *sql.Tx, artifact Artifact) error {
	if artifact.TaskID == "" || artifact.Status != "approved" {
		return nil
	}
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+s.taskColumns()+" FROM tasks t WHERE t.id=?", artifact.TaskID))
	if err != nil {
		return err
	}
	if task.Status != "completed" || task.CompletionRunID == "" || task.CompletionRunID != artifact.SourceRunID {
		return nil
	}
	run, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs r WHERE r.id=?", task.CompletionRunID))
	if err != nil {
		return err
	}
	return enqueueReadyDependentJobs(ctx, tx, run, task.ID)
}

func markRunTasksNeedsReview(ctx context.Context, tx *sql.Tx, runID, reason string) error {
	rows, err := tx.QueryContext(ctx, "SELECT id,conversation_id FROM tasks WHERE claim_run_id=? AND status='claimed'", runID)
	if err != nil {
		return err
	}
	type item struct{ id, conversation string }
	items := []item{}
	for rows.Next() {
		var value item
		if err = rows.Scan(&value.id, &value.conversation); err != nil {
			rows.Close()
			return err
		}
		items = append(items, value)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	stamp := now()
	for _, value := range items {
		if _, err = tx.ExecContext(ctx, "UPDATE tasks SET status='needs_review',updated_at=? WHERE id=? AND status='claimed'", stamp, value.id); err != nil {
			return err
		}
		if err = event(ctx, tx, value.conversation, "task.needs_review", map[string]any{"task_id": value.id, "run_id": runID, "reason": reason}); err != nil {
			return err
		}
	}
	return nil
}
