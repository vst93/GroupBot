package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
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

type ApprovalExecutionBinding struct {
	ApprovalID    string `json:"approval_id"`
	RunID         string `json:"run_id"`
	AgentID       string `json:"agent_id"`
	BoundAt       string `json:"bound_at"`
	ExpiresAt     string `json:"expires_at"`
	ArgumentsHash string `json:"arguments_hash"`
}

const approvalExecutionLifetime = 15 * time.Minute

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
	// Scope carries a memory candidate's scope so the UI can open the right tab.
	Scope   string `json:"scope,omitempty"`
	ScopeID string `json:"scope_id,omitempty"`
}

// boundedInboxTitle keeps a memory candidate preview on one line and short, so
// the inbox never becomes a second copy of stored content.
func boundedInboxTitle(content string) string {
	flat := strings.Join(strings.Fields(content), " ")
	runes := []rune(flat)
	if len(runes) > 80 {
		return string(runes[:80]) + "…"
	}
	return flat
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
			UNION ALL
			SELECT 'run',r.id,r.group_id,g.name,g.main_conversation_id,'Native session run requires recovery',r.status,r.finished_at,0,0,COALESCE(r.error_code,'')
			FROM runs r JOIN groups g ON g.id=r.group_id WHERE g.owner_id=? AND r.runtime IN ('pi-native','acp') AND r.status='interrupted'
		) ORDER BY occurred_at DESC,kind,id LIMIT 500`, owner, owner, owner, owner, owner, owner)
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
	if err = rows.Err(); err != nil {
		return nil, err
	}
	// Agent-proposed memories wait for Owner review; without this they would sit
	// invisible and the model's "I will remember" would never be honoured.
	memoryRows, queryErr := s.db.QueryContext(ctx, `
		SELECT 'memory',m.id,COALESCE(m.scope_group_id,''),COALESCE(g.name,''),'',m.content,m.status,m.updated_at,m.revision,0,'',m.scope_type,COALESCE(m.scope_agent_id,m.scope_group_id,m.scope_session_id,'')
		FROM memories m LEFT JOIN groups g ON g.id=m.scope_group_id
		WHERE m.owner_id=? AND m.status='candidate'
		ORDER BY m.updated_at DESC,m.id LIMIT 200`, owner)
	if queryErr != nil {
		return nil, queryErr
	}
	defer memoryRows.Close()
	for memoryRows.Next() {
		var item HumanInboxItem
		if err = memoryRows.Scan(&item.Kind, &item.ID, &item.GroupID, &item.GroupName, &item.ConversationID, &item.Title, &item.Status, &item.OccurredAt, &item.Revision, &item.Fence, &item.ErrorCode, &item.Scope, &item.ScopeID); err != nil {
			return nil, err
		}
		item.Title = boundedInboxTitle(item.Title)
		// A memory candidate has no group. Substituting a Chinese placeholder here
		// put it in front of English users; the client names the case itself.
		items = append(items, item)
	}
	if err = memoryRows.Err(); err != nil {
		return nil, err
	}
	var reflectionTables int
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='reflection_requests'").Scan(&reflectionTables); err != nil {
		return nil, err
	}
	if reflectionTables == 1 {
		reflectionRows, queryErr := s.db.QueryContext(ctx, `
			SELECT 'reflection',r.id,r.group_id,g.name,g.main_conversation_id,'Reflection result requires review',r.status,r.updated_at,0,0,r.error_code
			FROM reflection_requests r JOIN groups g ON g.id=r.group_id WHERE r.owner_id=? AND r.status IN ('completed','rejected','cancelled')
			UNION ALL
			SELECT 'strategy',p.id,p.group_id,g.name,g.main_conversation_id,p.title,p.status,p.updated_at,p.revision,0,''
			FROM strategy_proposals p JOIN groups g ON g.id=p.group_id WHERE p.owner_id=? AND p.status='candidate'
			ORDER BY 8 DESC,2 LIMIT 200`, owner, owner)
		if queryErr != nil {
			return nil, queryErr
		}
		defer reflectionRows.Close()
		for reflectionRows.Next() {
			var item HumanInboxItem
			if err = reflectionRows.Scan(&item.Kind, &item.ID, &item.GroupID, &item.GroupName, &item.ConversationID, &item.Title, &item.Status, &item.OccurredAt, &item.Revision, &item.Fence, &item.ErrorCode); err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		if err = reflectionRows.Err(); err != nil {
			return nil, err
		}
	}
	return items, nil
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
	if item.Status == "approved" {
		if err = s.enqueueApprovedArtifactDependents(ctx, tx, item); err != nil {
			return item, err
		}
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
func ensureApprovalBindingsTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS approval_execution_bindings (
		approval_id TEXT PRIMARY KEY REFERENCES approval_requests(id) ON DELETE CASCADE,
		arguments_hash TEXT NOT NULL,
		expires_at TEXT NOT NULL,
		bound_run_id TEXT NOT NULL DEFAULT '',
		bound_agent_id TEXT NOT NULL DEFAULT '',
		bound_at TEXT NOT NULL DEFAULT '',
		revoked_at TEXT NOT NULL DEFAULT ''
	)`); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info(approval_execution_bindings)")
	if err != nil {
		return err
	}
	hasRevokedAt := false
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue any
		if err = rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		if name == "revoked_at" {
			hasRevokedAt = true
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if !hasRevokedAt {
		_, err = tx.ExecContext(ctx, "ALTER TABLE approval_execution_bindings ADD COLUMN revoked_at TEXT NOT NULL DEFAULT ''")
	}
	return err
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
	if item.Status == "approved" {
		if err = ensureApprovalBindingsTx(ctx, tx); err != nil {
			return item, err
		}
		expires := time.Now().UTC().Add(approvalExecutionLifetime).Format(time.RFC3339Nano)
		if _, err = tx.ExecContext(ctx, `INSERT INTO approval_execution_bindings(approval_id,arguments_hash,expires_at)
			VALUES(?,?,?) ON CONFLICT(approval_id) DO UPDATE SET arguments_hash=excluded.arguments_hash,expires_at=excluded.expires_at,bound_run_id='',bound_agent_id='',bound_at='',revoked_at=''`, item.ID, item.ArgumentsHash, expires); err != nil {
			return item, err
		}
	}
	return item, tx.Commit()
}

// RevokeApproval invalidates an approved proposal before an execution port uses
// it. The request becomes rejected so the revocation is visible in the Inbox.
func (s *Store) RevokeApproval(ctx context.Context, owner, id, note string, revision int64) (ApprovalRequest, error) {
	if !utf8.ValidString(note) || len(note) > 2000 {
		return ApprovalRequest{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ApprovalRequest{}, err
	}
	defer tx.Rollback()
	if err = ensureApprovalBindingsTx(ctx, tx); err != nil {
		return ApprovalRequest{}, err
	}
	item, err := scanApproval(tx.QueryRowContext(ctx, "SELECT "+approvalColumns+" FROM approval_requests WHERE id=? AND owner_id=?", id, owner))
	if err != nil {
		return item, err
	}
	if item.Revision != revision || item.Status != "approved" {
		return item, ErrConflict
	}
	var boundRun string
	if err = tx.QueryRowContext(ctx, "SELECT bound_run_id FROM approval_execution_bindings WHERE approval_id=?", id).Scan(&boundRun); err != nil {
		return item, mapped(err)
	}
	if boundRun != "" {
		return item, ErrConflict
	}
	item.Status = "rejected"
	item.ReviewedBy = owner
	item.ReviewNote = note
	item.Revision++
	item.UpdatedAt = now()
	result, err := tx.ExecContext(ctx, "UPDATE approval_requests SET status='rejected',reviewed_by=?,review_note=?,revision=?,updated_at=? WHERE id=? AND owner_id=? AND revision=? AND status='approved'", owner, note, item.Revision, item.UpdatedAt, id, owner, revision)
	if err != nil {
		return item, err
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return item, ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "UPDATE approval_execution_bindings SET revoked_at=? WHERE approval_id=?", item.UpdatedAt, id); err != nil {
		return item, err
	}
	var conversation string
	if err = tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=?", item.GroupID).Scan(&conversation); err != nil {
		return item, err
	}
	if err = event(ctx, tx, conversation, "approval.revoked", map[string]any{"approval_id": item.ID, "group_id": item.GroupID, "revision": item.Revision}); err != nil {
		return item, err
	}
	return item, tx.Commit()
}

// BindApprovalExecution authorizes one exact, approved proposal for one running
// Agent Run. Approval is single-use: a second run cannot reuse the same decision.
func (s *Store) BindApprovalExecution(ctx context.Context, owner, approvalID, runID, agentID, action, argumentsHash string) (ApprovalExecutionBinding, error) {
	if approvalID == "" || runID == "" || agentID == "" || action == "" || len(argumentsHash) != 64 {
		return ApprovalExecutionBinding{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ApprovalExecutionBinding{}, err
	}
	defer tx.Rollback()
	if err = ensureApprovalBindingsTx(ctx, tx); err != nil {
		return ApprovalExecutionBinding{}, err
	}
	var groupID, sourceRunID, approvedAction, approvedHash, status string
	if err = tx.QueryRowContext(ctx, `SELECT group_id,source_run_id,action,arguments_hash,status FROM approval_requests WHERE id=? AND owner_id=?`, approvalID, owner).Scan(&groupID, &sourceRunID, &approvedAction, &approvedHash, &status); err != nil {
		return ApprovalExecutionBinding{}, mapped(err)
	}
	if status != "approved" || approvedAction != action || approvedHash != argumentsHash {
		return ApprovalExecutionBinding{}, ErrConflict
	}
	var runGroup, runAgent, runStatus string
	if err = tx.QueryRowContext(ctx, `SELECT r.group_id,r.agent_id,r.status FROM runs r JOIN groups g ON g.id=r.group_id WHERE r.id=? AND g.owner_id=?`, runID, owner).Scan(&runGroup, &runAgent, &runStatus); err != nil {
		return ApprovalExecutionBinding{}, mapped(err)
	}
	if runID != sourceRunID || runGroup != groupID || runAgent != agentID || runStatus != "running" {
		return ApprovalExecutionBinding{}, ErrConflict
	}
	var binding ApprovalExecutionBinding
	var boundRun, boundAgent, boundAt, revokedAt string
	if err = tx.QueryRowContext(ctx, `SELECT arguments_hash,expires_at,bound_run_id,bound_agent_id,bound_at,revoked_at FROM approval_execution_bindings WHERE approval_id=?`, approvalID).Scan(&binding.ArgumentsHash, &binding.ExpiresAt, &boundRun, &boundAgent, &boundAt, &revokedAt); err != nil {
		return ApprovalExecutionBinding{}, mapped(err)
	}
	if boundRun != "" || revokedAt != "" {
		return ApprovalExecutionBinding{}, ErrConflict
	}
	if expiry, parseErr := time.Parse(time.RFC3339Nano, binding.ExpiresAt); parseErr != nil || !time.Now().UTC().Before(expiry) {
		stamp := now()
		result, updateErr := tx.ExecContext(ctx, "UPDATE approval_requests SET status='expired',revision=revision+1,updated_at=? WHERE id=? AND status='approved'", stamp, approvalID)
		if updateErr != nil {
			return ApprovalExecutionBinding{}, updateErr
		}
		if affected, _ := result.RowsAffected(); affected == 1 {
			var conversation string
			if updateErr = tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=?", groupID).Scan(&conversation); updateErr == nil {
				updateErr = event(ctx, tx, conversation, "approval.expired", map[string]any{"approval_id": approvalID, "group_id": groupID})
			}
		}
		if updateErr != nil {
			return ApprovalExecutionBinding{}, updateErr
		}
		if updateErr = tx.Commit(); updateErr != nil {
			return ApprovalExecutionBinding{}, updateErr
		}
		return ApprovalExecutionBinding{}, ErrConflict
	}
	boundAt = now()
	result, err := tx.ExecContext(ctx, `UPDATE approval_execution_bindings SET bound_run_id=?,bound_agent_id=?,bound_at=? WHERE approval_id=? AND bound_run_id=''`, runID, agentID, boundAt, approvalID)
	if err != nil {
		return ApprovalExecutionBinding{}, err
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return ApprovalExecutionBinding{}, ErrConflict
	}
	binding.ApprovalID = approvalID
	binding.RunID = runID
	binding.AgentID = agentID
	binding.BoundAt = boundAt
	if err = tx.Commit(); err != nil {
		return ApprovalExecutionBinding{}, err
	}
	return binding, nil
}
