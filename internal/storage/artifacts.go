package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"groupbot/internal/runtime"
)

type Artifact struct {
	ID          string `json:"id"`
	GroupID     string `json:"group_id"`
	GoalID      string `json:"goal_id"`
	TaskID      string `json:"task_id"`
	SourceRunID string `json:"source_run_id"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Summary     string `json:"summary"`
	URI         string `json:"uri"`
	Version     string `json:"version"`
	ContentHash string `json:"content_hash"`
	Status      string `json:"status"`
	ReviewedBy  string `json:"reviewed_by"`
	ReviewNote  string `json:"review_note"`
	Revision    int64  `json:"revision"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}
type ApprovalRequest struct {
	ID            string          `json:"id"`
	GroupID       string          `json:"group_id"`
	SourceRunID   string          `json:"source_run_id"`
	Action        string          `json:"action"`
	Rationale     string          `json:"rationale"`
	Arguments     json.RawMessage `json:"arguments"`
	ArgumentsHash string          `json:"arguments_hash"`
	Status        string          `json:"status"`
	ReviewedBy    string          `json:"reviewed_by"`
	ReviewNote    string          `json:"review_note"`
	Revision      int64           `json:"revision"`
	CreatedAt     string          `json:"created_at"`
	UpdatedAt     string          `json:"updated_at"`
}
type ArtifactSpec struct{ Kind, Title, Summary, URI, Version, ContentHash string }
type HumanInboxItem struct {
	Kind           string `json:"kind"`
	ID             string `json:"id"`
	GroupID        string `json:"group_id"`
	GroupName      string `json:"group_name"`
	ConversationID string `json:"conversation_id"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	OccurredAt     string `json:"occurred_at"`
	Revision       int64  `json:"revision,omitempty"`
	Fence          int64  `json:"fence,omitempty"`
	ErrorCode      string `json:"error_code,omitempty"`
}
type artifactArgs struct {
	TaskID      string `json:"task_id"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Summary     string `json:"summary"`
	URI         string `json:"uri"`
	Version     string `json:"version"`
	ContentHash string `json:"content_hash"`
}
type approvalArgs struct {
	Action    string          `json:"action"`
	Rationale string          `json:"rationale"`
	Arguments json.RawMessage `json:"arguments"`
}

const artifactColumns = "id,group_id,COALESCE(goal_id,''),COALESCE(task_id,''),source_run_id,kind,title,summary,uri,version,content_hash,status,reviewed_by,review_note,revision,created_at,updated_at"
const approvalColumns = "id,group_id,source_run_id,action,rationale,arguments_json,arguments_hash,status,reviewed_by,review_note,revision,created_at,updated_at"

func scanArtifact(row interface{ Scan(...any) error }) (Artifact, error) {
	var x Artifact
	err := row.Scan(&x.ID, &x.GroupID, &x.GoalID, &x.TaskID, &x.SourceRunID, &x.Kind, &x.Title, &x.Summary, &x.URI, &x.Version, &x.ContentHash, &x.Status, &x.ReviewedBy, &x.ReviewNote, &x.Revision, &x.CreatedAt, &x.UpdatedAt)
	return x, mapped(err)
}
func scanApproval(row interface{ Scan(...any) error }) (ApprovalRequest, error) {
	var x ApprovalRequest
	var args string
	err := row.Scan(&x.ID, &x.GroupID, &x.SourceRunID, &x.Action, &x.Rationale, &args, &x.ArgumentsHash, &x.Status, &x.ReviewedBy, &x.ReviewNote, &x.Revision, &x.CreatedAt, &x.UpdatedAt)
	if err == nil {
		x.Arguments = json.RawMessage(args)
	}
	return x, mapped(err)
}
func validArtifactText(s string, max int) bool {
	return utf8.ValidString(s) && len(s) <= max && strings.TrimSpace(s) != ""
}
func containsSensitiveApprovalKey(value any) bool {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			key = strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "_", ""), "-", ""))
			if strings.Contains(key, "password") || strings.Contains(key, "secret") || strings.Contains(key, "token") || strings.Contains(key, "apikey") || strings.Contains(key, "authorization") || strings.Contains(key, "cookie") {
				return true
			}
			if containsSensitiveApprovalKey(child) {
				return true
			}
		}
	case []any:
		for _, child := range item {
			if containsSensitiveApprovalKey(child) {
				return true
			}
		}
	}
	return false
}
func (s *Store) registerArtifactTool(ctx context.Context, tx *sql.Tx, r Run, raw []byte) runtime.ToolResult {
	var args artifactArgs
	if !arguments(raw, &args) || args.TaskID == "" || !validArtifactText(args.Kind, 80) || !validArtifactText(args.Title, 300) || !validArtifactText(args.Summary, 8000) || len(args.URI) > 2000 || len(args.Version) > 200 || len(args.ContentHash) > 128 {
		return toolError("invalid_tool_arguments")
	}
	task, err := scanTask(tx.QueryRowContext(ctx, "SELECT "+s.taskColumns()+" FROM tasks t WHERE t.id=? AND t.group_id=?", args.TaskID, r.GroupID))
	if err != nil {
		return toolError("task_not_found")
	}
	if task.Status != "claimed" || task.ClaimedBy != r.AgentID || task.ClaimRunID != r.ID {
		return toolError("task_denied")
	}
	spec := ArtifactSpec{args.Kind, args.Title, args.Summary, args.URI, args.Version, args.ContentHash}
	item, err := createArtifactTx(ctx, tx, r, task, spec)
	if err != nil {
		return toolError("artifact_storage_error")
	}
	return toolOutput(item)
}
func createArtifactTx(ctx context.Context, tx *sql.Tx, r Run, task Task, spec ArtifactSpec) (Artifact, error) {
	goal := task.GoalID
	var owner string
	if err := tx.QueryRowContext(ctx, "SELECT owner_id FROM groups WHERE id=?", r.GroupID).Scan(&owner); err != nil {
		return Artifact{}, err
	}
	if goal != "" {
		var status string
		if err := tx.QueryRowContext(ctx, "SELECT status FROM goals WHERE id=? AND group_id=? AND owner_id=?", goal, r.GroupID, owner).Scan(&status); err != nil {
			return Artifact{}, err
		}
		if status != "active" {
			return Artifact{}, ErrConflict
		}
	}
	stamp := now()
	item := Artifact{ID: id(), GroupID: r.GroupID, GoalID: goal, TaskID: task.ID, SourceRunID: r.ID, Kind: spec.Kind, Title: spec.Title, Summary: spec.Summary, URI: spec.URI, Version: spec.Version, ContentHash: spec.ContentHash, Status: "submitted", Revision: 1, CreatedAt: stamp, UpdatedAt: stamp}
	_, err := tx.ExecContext(ctx, "INSERT INTO artifacts(id,owner_id,group_id,goal_id,task_id,source_run_id,kind,title,summary,uri,version,content_hash,created_at,updated_at) VALUES(?,?,?,NULLIF(?,''),?,?,?,?,?,?,?,?,?,?)", item.ID, owner, item.GroupID, item.GoalID, item.TaskID, item.SourceRunID, item.Kind, item.Title, item.Summary, item.URI, item.Version, item.ContentHash, stamp, stamp)
	if err != nil {
		return Artifact{}, err
	}
	if err = event(ctx, tx, task.ConversationID, "artifact.submitted", item); err != nil {
		return Artifact{}, err
	}
	return item, nil
}

// HumanInbox returns owner-visible work requiring review or explicit recovery.
// It deliberately exposes identifiers and summaries only, never approval arguments.
func (s *Store) HumanInbox(ctx context.Context, owner string) ([]HumanInboxItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT kind,id,group_id,group_name,conversation_id,title,status,occurred_at,revision,fence,error_code FROM (
			SELECT 'approval' AS kind,a.id,a.group_id,g.name AS group_name,g.main_conversation_id AS conversation_id,a.action AS title,a.status,a.created_at AS occurred_at,a.revision,0 AS fence,'' AS error_code
			FROM approval_requests a JOIN groups g ON g.id=a.group_id WHERE a.owner_id=? AND a.status='pending'
			UNION ALL
			SELECT 'artifact',a.id,a.group_id,g.name,g.main_conversation_id,a.title,a.status,a.created_at,a.revision,0,''
			FROM artifacts a JOIN groups g ON g.id=a.group_id WHERE a.owner_id=? AND a.status='submitted'
			UNION ALL
			SELECT 'task',t.id,t.group_id,g.name,t.conversation_id,t.title,t.status,t.updated_at,0,0,''
			FROM tasks t JOIN groups g ON g.id=t.group_id WHERE g.owner_id=? AND t.status='needs_review'
			UNION ALL
			SELECT 'goal',goal.id,goal.group_id,g.name,g.main_conversation_id,goal.title,goal.status,goal.updated_at,goal.revision,0,''
			FROM goals goal JOIN groups g ON g.id=goal.group_id WHERE goal.owner_id=? AND goal.status='paused'
			UNION ALL
			SELECT 'job',j.id,j.group_id,g.name,g.main_conversation_id,'Scheduled work requires reconciliation',j.status,j.updated_at,0,j.fence,j.error_code
			FROM scheduler_jobs j JOIN groups g ON g.id=j.group_id WHERE j.owner_id=? AND j.status IN ('failed','interrupted')
		) ORDER BY occurred_at DESC,kind,id LIMIT 500`, owner, owner, owner, owner, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []HumanInboxItem{}
	for rows.Next() {
		var item HumanInboxItem
		if err = rows.Scan(&item.Kind, &item.ID, &item.GroupID, &item.GroupName, &item.ConversationID, &item.Title, &item.Status, &item.OccurredAt, &item.Revision, &item.Fence, &item.ErrorCode); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) Artifacts(ctx context.Context, owner, group string) ([]Artifact, error) {
	if _, err := s.Group(ctx, owner, group); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+artifactColumns+" FROM artifacts WHERE owner_id=? AND group_id=? ORDER BY created_at,id", owner, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Artifact{}
	for rows.Next() {
		x, e := scanArtifact(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, x)
	}
	return items, rows.Err()
}
func (s *Store) ReviewArtifact(ctx context.Context, owner, id, decision, note string, revision int64) (Artifact, error) {
	if decision != "approve" && decision != "reject" || !utf8.ValidString(note) || len(note) > 2000 {
		return Artifact{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Artifact{}, err
	}
	defer tx.Rollback()
	item, err := scanArtifact(tx.QueryRowContext(ctx, "SELECT "+artifactColumns+" FROM artifacts WHERE id=? AND owner_id=?", id, owner))
	if err != nil {
		return item, err
	}
	if item.Revision != revision || item.Status != "submitted" {
		return item, ErrConflict
	}
	if decision == "approve" && s.nativeDevelopment {
		var missing bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE id=? AND (required_check!='' OR required_test!='')) AND NOT EXISTS(SELECT 1 FROM passing_task_artifacts WHERE id=?)`, item.TaskID, item.ID).Scan(&missing)
		if err != nil {
			return item, err
		}
		if missing {
			return item, ErrConflict
		}
	}
	item.Status = map[string]string{"approve": "approved", "reject": "rejected"}[decision]
	item.ReviewedBy = owner
	item.ReviewNote = note
	item.Revision++
	item.UpdatedAt = now()
	res, err := tx.ExecContext(ctx, "UPDATE artifacts SET status=?,reviewed_by=?,review_note=?,revision=?,updated_at=? WHERE id=? AND owner_id=? AND revision=? AND status='submitted'", item.Status, owner, note, item.Revision, item.UpdatedAt, id, owner, revision)
	if err != nil {
		return item, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return item, ErrConflict
	}
	var conversation string
	if err = tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=?", item.GroupID).Scan(&conversation); err != nil {
		return item, err
	}
	if err = event(ctx, tx, conversation, "artifact."+item.Status, item); err != nil {
		return item, err
	}
	return item, tx.Commit()
}
func (s *Store) RequestApproval(ctx context.Context, owner, group, run string, action, rationale string, args json.RawMessage) (ApprovalRequest, error) {
	if !validArtifactText(action, 100) || !validArtifactText(rationale, 2000) || len(args) == 0 || len(args) > 16*1024 || !json.Valid(args) || args[0] != '{' {
		return ApprovalRequest{}, ErrConflict
	}
	var canonical any
	if err := json.Unmarshal(args, &canonical); err != nil {
		return ApprovalRequest{}, err
	}
	if containsSensitiveApprovalKey(canonical) {
		return ApprovalRequest{}, ErrConflict
	}
	normalized, err := json.Marshal(canonical)
	if err != nil {
		return ApprovalRequest{}, err
	}
	digest := sha256.Sum256(append([]byte(action+"\n"), normalized...))
	hash := hex.EncodeToString(digest[:])
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ApprovalRequest{}, err
	}
	defer tx.Rollback()
	var runGroup string
	if err = tx.QueryRowContext(ctx, "SELECT group_id FROM runs WHERE id=? AND status='running'", run).Scan(&runGroup); err != nil {
		return ApprovalRequest{}, mapped(err)
	}
	if runGroup != group {
		return ApprovalRequest{}, ErrNotFound
	}
	stamp := now()
	item := ApprovalRequest{ID: id(), GroupID: group, SourceRunID: run, Action: action, Rationale: rationale, Arguments: normalized, ArgumentsHash: hash, Status: "pending", Revision: 1, CreatedAt: stamp, UpdatedAt: stamp}
	_, err = tx.ExecContext(ctx, "INSERT INTO approval_requests(id,owner_id,group_id,source_run_id,action,rationale,arguments_json,arguments_hash,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)", item.ID, owner, group, run, action, rationale, string(normalized), hash, stamp, stamp)
	if err != nil {
		return ApprovalRequest{}, mappedConstraint(err)
	}
	var conversation string
	if err = tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=?", group).Scan(&conversation); err != nil {
		return item, err
	}
	if err = event(ctx, tx, conversation, "approval.requested", item); err != nil {
		return item, err
	}
	return item, tx.Commit()
}
func approvalTool(ctx context.Context, tx *sql.Tx, r Run, raw []byte) runtime.ToolResult {
	var a approvalArgs
	if !arguments(raw, &a) || !validArtifactText(a.Action, 100) || !validArtifactText(a.Rationale, 2000) || len(a.Arguments) == 0 || len(a.Arguments) > 16*1024 || !json.Valid(a.Arguments) || a.Arguments[0] != '{' {
		return toolError("invalid_tool_arguments")
	}
	var canonical any
	if json.Unmarshal(a.Arguments, &canonical) != nil || containsSensitiveApprovalKey(canonical) {
		return toolError("invalid_tool_arguments")
	}
	normalized, _ := json.Marshal(canonical)
	digest := sha256.Sum256(append([]byte(a.Action+"\n"), normalized...))
	hash := hex.EncodeToString(digest[:])
	stamp := now()
	item := ApprovalRequest{ID: id(), GroupID: r.GroupID, SourceRunID: r.ID, Action: a.Action, Rationale: a.Rationale, Arguments: normalized, ArgumentsHash: hash, Status: "pending", Revision: 1, CreatedAt: stamp, UpdatedAt: stamp}
	var owner string
	if err := tx.QueryRowContext(ctx, "SELECT owner_id FROM groups WHERE id=?", r.GroupID).Scan(&owner); err != nil {
		return toolError("tool_storage_error")
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO approval_requests(id,owner_id,group_id,source_run_id,action,rationale,arguments_json,arguments_hash,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)", item.ID, owner, item.GroupID, r.ID, item.Action, item.Rationale, string(item.Arguments), hash, stamp, stamp)
	if err != nil {
		return toolError("approval_storage_error")
	}
	if err = event(ctx, tx, r.ConversationID, "approval.requested", item); err != nil {
		return toolError("tool_storage_error")
	}
	return toolOutput(item)
}
func (s *Store) Approvals(ctx context.Context, owner, group string) ([]ApprovalRequest, error) {
	if _, err := s.Group(ctx, owner, group); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+approvalColumns+" FROM approval_requests WHERE owner_id=? AND group_id=? ORDER BY created_at,id", owner, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ApprovalRequest{}
	for rows.Next() {
		x, e := scanApproval(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, x)
	}
	return items, rows.Err()
}
func (s *Store) ReviewApproval(ctx context.Context, owner, id, decision, note string, revision int64) (ApprovalRequest, error) {
	if decision != "approve" && decision != "reject" || !utf8.ValidString(note) || len(note) > 2000 {
		return ApprovalRequest{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ApprovalRequest{}, err
	}
	defer tx.Rollback()
	item, err := scanApproval(tx.QueryRowContext(ctx, "SELECT "+approvalColumns+" FROM approval_requests WHERE id=? AND owner_id=?", id, owner))
	if err != nil {
		return item, err
	}
	if item.Revision != revision || item.Status != "pending" {
		return item, ErrConflict
	}
	item.Status = map[string]string{"approve": "approved", "reject": "rejected"}[decision]
	item.ReviewedBy = owner
	item.ReviewNote = note
	item.Revision++
	item.UpdatedAt = now()
	res, err := tx.ExecContext(ctx, "UPDATE approval_requests SET status=?,reviewed_by=?,review_note=?,revision=?,updated_at=? WHERE id=? AND owner_id=? AND revision=? AND status='pending'", item.Status, owner, note, item.Revision, item.UpdatedAt, id, owner, revision)
	if err != nil {
		return item, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return item, ErrConflict
	}
	var conversation string
	if err = tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=?", item.GroupID).Scan(&conversation); err != nil {
		return item, err
	}
	if err = event(ctx, tx, conversation, "approval."+item.Status, item); err != nil {
		return item, err
	}
	return item, tx.Commit()
}
