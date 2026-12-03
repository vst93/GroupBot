package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"groupbot/internal/runtime"
)

// GroupCheckpoint is a versioned organizational projection. It is deliberately
// separate from an Agent's native model history and contains only structured
// work state that can be re-authorized for another Session.
type GroupCheckpoint struct {
	ID            string   `json:"id"`
	GroupID       string   `json:"group_id"`
	Revision      int64    `json:"revision"`
	Status        string   `json:"status"`
	Objective     string   `json:"objective"`
	Constraints   []string `json:"constraints"`
	ArtifactRefs  []string `json:"artifact_refs"`
	OpenQuestions []string `json:"open_questions"`
	SourceRunID   string   `json:"source_run_id"`
	AuthorAgentID string   `json:"author_agent_id"`
	CreatedAt     string   `json:"created_at"`
	UpdatedAt     string   `json:"updated_at"`
}

type CheckpointSpec struct {
	Objective     string
	Constraints   []string
	ArtifactRefs  []string
	OpenQuestions []string
}

type GroupBlackboardEntry struct {
	ID            string `json:"id"`
	GroupID       string `json:"group_id"`
	Key           string `json:"key"`
	Value         string `json:"value"`
	Revision      int64  `json:"revision"`
	Status        string `json:"status"`
	SourceRunID   string `json:"source_run_id"`
	AuthorAgentID string `json:"author_agent_id"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

type MemoryBatchDecision struct {
	MemoryID         string `json:"memory_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	Decision         string `json:"decision"`
}

type MemoryBatchResult struct {
	BatchID string   `json:"batch_id"`
	Items   []Memory `json:"items"`
}

const checkpointColumns = "id,group_id,revision,status,objective,constraints_json,artifact_refs_json,open_questions_json,COALESCE(source_run_id,''),COALESCE(author_agent_id,''),created_at,updated_at"
const blackboardColumns = "id,group_id,key,value,revision,status,COALESCE(source_run_id,''),COALESCE(author_agent_id,''),created_at,updated_at"

func validateCheckpointText(value string, max int, allowEmpty bool) bool {
	if !utf8.ValidString(value) || len(value) > max || strings.ContainsAny(value, "\x00\r") {
		return false
	}
	return allowEmpty || strings.TrimSpace(value) != ""
}

func normalizeCheckpointList(values []string, maxItems, itemMax int) ([]string, error) {
	if len(values) > maxItems {
		return nil, ErrConflict
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if !validateCheckpointText(value, itemMax, false) || seen[value] {
			return nil, ErrConflict
		}
		seen[value] = true
		out = append(out, value)
	}
	return out, nil
}

func validateCheckpoint(ctx context.Context, tx *sql.Tx, owner, group string, spec *CheckpointSpec) error {
	if !validateCheckpointText(spec.Objective, 4000, false) {
		return ErrConflict
	}
	var err error
	if spec.Constraints, err = normalizeCheckpointList(spec.Constraints, 32, 500); err != nil {
		return err
	}
	if spec.ArtifactRefs, err = normalizeCheckpointList(spec.ArtifactRefs, 64, 100); err != nil {
		return err
	}
	if spec.OpenQuestions, err = normalizeCheckpointList(spec.OpenQuestions, 32, 500); err != nil {
		return err
	}
	for _, artifactID := range spec.ArtifactRefs {
		var exists int
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM artifacts WHERE id=? AND owner_id=? AND group_id=?", artifactID, owner, group).Scan(&exists); err != nil {
			return err
		}
		if exists != 1 {
			return ErrNotFound
		}
	}
	return nil
}

func encodeCheckpointLists(spec CheckpointSpec) (string, string, string, error) {
	constraints, err := json.Marshal(spec.Constraints)
	if err != nil {
		return "", "", "", err
	}
	artifacts, err := json.Marshal(spec.ArtifactRefs)
	if err != nil {
		return "", "", "", err
	}
	questions, err := json.Marshal(spec.OpenQuestions)
	if err != nil {
		return "", "", "", err
	}
	return string(constraints), string(artifacts), string(questions), nil
}

func scanCheckpoint(row interface{ Scan(...any) error }) (GroupCheckpoint, error) {
	var item GroupCheckpoint
	var constraints, artifacts, questions string
	err := row.Scan(&item.ID, &item.GroupID, &item.Revision, &item.Status, &item.Objective, &constraints, &artifacts, &questions, &item.SourceRunID, &item.AuthorAgentID, &item.CreatedAt, &item.UpdatedAt)
	if err == nil {
		err = json.Unmarshal([]byte(constraints), &item.Constraints)
	}
	if err == nil {
		err = json.Unmarshal([]byte(artifacts), &item.ArtifactRefs)
	}
	if err == nil {
		err = json.Unmarshal([]byte(questions), &item.OpenQuestions)
	}
	return item, mapped(err)
}

func (s *Store) GroupCheckpoint(ctx context.Context, owner, group string) (GroupCheckpoint, error) {
	if _, err := s.Group(ctx, owner, group); err != nil {
		return GroupCheckpoint{}, err
	}
	return scanCheckpoint(s.db.QueryRowContext(ctx, "SELECT "+checkpointColumns+" FROM group_checkpoint_revisions WHERE owner_id=? AND group_id=? AND status='current' ORDER BY revision DESC LIMIT 1", owner, group))
}

func (s *Store) CheckpointHistory(ctx context.Context, owner, group string, after int64, limit int) ([]GroupCheckpoint, error) {
	if _, err := s.Group(ctx, owner, group); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+checkpointColumns+" FROM group_checkpoint_revisions WHERE owner_id=? AND group_id=? AND revision>? ORDER BY revision LIMIT ?", owner, group, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []GroupCheckpoint{}
	for rows.Next() {
		item, scanErr := scanCheckpoint(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func nextCheckpointRevision(ctx context.Context, tx *sql.Tx, group string) (int64, error) {
	var revision int64
	err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(revision),0)+1 FROM group_checkpoint_revisions WHERE group_id=?", group).Scan(&revision)
	return revision, err
}

func insertCheckpoint(ctx context.Context, tx *sql.Tx, owner, group, status, sourceRun, author string, spec CheckpointSpec) (GroupCheckpoint, error) {
	if err := validateCheckpoint(ctx, tx, owner, group, &spec); err != nil {
		return GroupCheckpoint{}, err
	}
	constraints, artifacts, questions, err := encodeCheckpointLists(spec)
	if err != nil {
		return GroupCheckpoint{}, err
	}
	revision, err := nextCheckpointRevision(ctx, tx, group)
	if err != nil {
		return GroupCheckpoint{}, err
	}
	stamp := now()
	item := GroupCheckpoint{ID: id(), GroupID: group, Revision: revision, Status: status, Objective: spec.Objective, Constraints: spec.Constraints, ArtifactRefs: spec.ArtifactRefs, OpenQuestions: spec.OpenQuestions, SourceRunID: sourceRun, AuthorAgentID: author, CreatedAt: stamp, UpdatedAt: stamp}
	if _, err = tx.ExecContext(ctx, `INSERT INTO group_checkpoint_revisions(id,owner_id,group_id,revision,status,objective,constraints_json,artifact_refs_json,open_questions_json,source_run_id,author_agent_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),?,?)`, item.ID, owner, group, item.Revision, status, item.Objective, constraints, artifacts, questions, sourceRun, author, stamp, stamp); err != nil {
		return GroupCheckpoint{}, mappedConstraint(err)
	}
	return item, nil
}

func (s *Store) CreateCheckpoint(ctx context.Context, owner, group string, spec CheckpointSpec) (GroupCheckpoint, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GroupCheckpoint{}, err
	}
	defer tx.Rollback()
	g, err := scanGroup(tx.QueryRowContext(ctx, "SELECT "+groupColumns+" FROM groups WHERE id=? AND owner_id=?", group, owner))
	if err != nil {
		return GroupCheckpoint{}, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE group_checkpoint_revisions SET status='archived',updated_at=? WHERE owner_id=? AND group_id=? AND status='current'", now(), owner, group); err != nil {
		return GroupCheckpoint{}, err
	}
	item, err := insertCheckpoint(ctx, tx, owner, group, "current", "", "", spec)
	if err != nil {
		return item, err
	}
	if err = event(ctx, tx, g.MainConversationID, "checkpoint.updated", item); err != nil {
		return item, err
	}
	return item, tx.Commit()
}

func (s *Store) ProposeCheckpoint(ctx context.Context, runID string, spec CheckpointSpec) (GroupCheckpoint, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GroupCheckpoint{}, err
	}
	defer tx.Rollback()
	var owner, group, agent, conversation string
	if err = tx.QueryRowContext(ctx, `SELECT g.owner_id,r.group_id,r.agent_id,g.main_conversation_id FROM runs r JOIN groups g ON g.id=r.group_id WHERE r.id=? AND r.status='running'`, runID).Scan(&owner, &group, &agent, &conversation); err != nil {
		return GroupCheckpoint{}, mapped(err)
	}
	item, err := insertCheckpoint(ctx, tx, owner, group, "candidate", runID, agent, spec)
	if err != nil {
		return item, err
	}
	if err = event(ctx, tx, conversation, "checkpoint.proposed", map[string]any{"checkpoint": item}); err != nil {
		return item, err
	}
	return item, tx.Commit()
}

func (s *Store) ReviewCheckpoint(ctx context.Context, owner, checkpointID, decision string, revision int64) (GroupCheckpoint, error) {
	if decision != "approve" && decision != "reject" {
		return GroupCheckpoint{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GroupCheckpoint{}, err
	}
	defer tx.Rollback()
	item, err := scanCheckpoint(tx.QueryRowContext(ctx, "SELECT "+checkpointColumns+" FROM group_checkpoint_revisions WHERE id=? AND owner_id=?", checkpointID, owner))
	if err != nil {
		return item, err
	}
	if item.Status != "candidate" || item.Revision != revision {
		return item, ErrConflict
	}
	if decision == "approve" {
		if _, err = tx.ExecContext(ctx, "UPDATE group_checkpoint_revisions SET status='archived',updated_at=? WHERE group_id=? AND status='current'", now(), item.GroupID); err != nil {
			return item, err
		}
		item.Status = "current"
	} else {
		item.Status = "rejected"
	}
	item.UpdatedAt = now()
	if _, err = tx.ExecContext(ctx, "UPDATE group_checkpoint_revisions SET status=?,updated_at=? WHERE id=? AND owner_id=? AND status='candidate' AND revision=?", item.Status, item.UpdatedAt, item.ID, owner, revision); err != nil {
		return item, err
	}
	var conversation string
	if err = tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=?", item.GroupID).Scan(&conversation); err != nil {
		return item, err
	}
	if err = event(ctx, tx, conversation, "checkpoint."+item.Status, item); err != nil {
		return item, err
	}
	return item, tx.Commit()
}

func scanBlackboard(row interface{ Scan(...any) error }) (GroupBlackboardEntry, error) {
	var item GroupBlackboardEntry
	err := row.Scan(&item.ID, &item.GroupID, &item.Key, &item.Value, &item.Revision, &item.Status, &item.SourceRunID, &item.AuthorAgentID, &item.CreatedAt, &item.UpdatedAt)
	return item, mapped(err)
}

func (s *Store) Blackboard(ctx context.Context, owner, group string) ([]GroupBlackboardEntry, error) {
	if _, err := s.Group(ctx, owner, group); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+blackboardColumns+" FROM group_blackboard_entries WHERE owner_id=? AND group_id=? AND status='active' ORDER BY key", owner, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []GroupBlackboardEntry{}
	for rows.Next() {
		item, scanErr := scanBlackboard(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) SetBlackboard(ctx context.Context, owner, group, key, value, sourceRun, author string, expectedRevision int64) (GroupBlackboardEntry, error) {
	if !validateCheckpointText(key, 120, false) || !validateCheckpointText(value, 12000, false) || expectedRevision < 0 {
		return GroupBlackboardEntry{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GroupBlackboardEntry{}, err
	}
	defer tx.Rollback()
	g, err := scanGroup(tx.QueryRowContext(ctx, "SELECT "+groupColumns+" FROM groups WHERE id=? AND owner_id=?", group, owner))
	if err != nil {
		return GroupBlackboardEntry{}, err
	}
	var item GroupBlackboardEntry
	err = tx.QueryRowContext(ctx, "SELECT "+blackboardColumns+" FROM group_blackboard_entries WHERE owner_id=? AND group_id=? AND key=?", owner, group, key).Scan(&item.ID, &item.GroupID, &item.Key, &item.Value, &item.Revision, &item.Status, &item.SourceRunID, &item.AuthorAgentID, &item.CreatedAt, &item.UpdatedAt)
	stamp := now()
	if errorsIsNoRows(err) {
		if expectedRevision != 0 {
			return GroupBlackboardEntry{}, ErrConflict
		}
		item = GroupBlackboardEntry{ID: id(), GroupID: group, Key: key, Value: value, Revision: 1, Status: "active", SourceRunID: sourceRun, AuthorAgentID: author, CreatedAt: stamp, UpdatedAt: stamp}
		_, err = tx.ExecContext(ctx, `INSERT INTO group_blackboard_entries(id,owner_id,group_id,key,value,revision,status,source_run_id,author_agent_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),?,?)`, item.ID, owner, group, key, value, item.Revision, item.Status, sourceRun, author, stamp, stamp)
	} else {
		if err != nil {
			return GroupBlackboardEntry{}, err
		}
		if item.Revision != expectedRevision || item.Status != "active" {
			return item, ErrConflict
		}
		from := item.Revision
		item.Value, item.Revision, item.SourceRunID, item.AuthorAgentID, item.UpdatedAt = value, from+1, sourceRun, author, stamp
		_, err = tx.ExecContext(ctx, "UPDATE group_blackboard_entries SET value=?,revision=?,source_run_id=NULLIF(?,''),author_agent_id=NULLIF(?,''),updated_at=? WHERE id=? AND revision=? AND status='active'", value, item.Revision, sourceRun, author, stamp, item.ID, from)
	}
	if err != nil {
		return GroupBlackboardEntry{}, mappedConstraint(err)
	}
	if err = event(ctx, tx, g.MainConversationID, "blackboard.updated", item); err != nil {
		return item, err
	}
	return item, tx.Commit()
}

func errorsIsNoRows(err error) bool {
	return errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound)
}

func (s *Store) ReviewMemoryBatch(ctx context.Context, owner string, decisions []MemoryBatchDecision) (MemoryBatchResult, error) {
	if len(decisions) == 0 || len(decisions) > 64 {
		return MemoryBatchResult{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return MemoryBatchResult{}, err
	}
	defer tx.Rollback()
	batchID := id()
	if _, err = tx.ExecContext(ctx, "INSERT INTO memory_review_batches(id,owner_id,created_at) VALUES(?,?,?)", batchID, owner, now()); err != nil {
		return MemoryBatchResult{}, err
	}
	seen := map[string]bool{}
	items := make([]Memory, 0, len(decisions))
	for _, decision := range decisions {
		if decision.MemoryID == "" || seen[decision.MemoryID] || decision.ExpectedRevision < 1 || decision.Decision != "activate" && decision.Decision != "archive" && decision.Decision != "promote" {
			return MemoryBatchResult{}, ErrConflict
		}
		seen[decision.MemoryID] = true
		item, scanErr := scanMemory(tx.QueryRowContext(ctx, "SELECT "+memoryColumns+" FROM memories m WHERE m.id=? AND m.owner_id=?", decision.MemoryID, owner))
		if scanErr != nil {
			return MemoryBatchResult{}, scanErr
		}
		if item.Revision != decision.ExpectedRevision || item.Status != "candidate" {
			return MemoryBatchResult{}, ErrConflict
		}
		status, action := "archived", "batch_archived"
		if decision.Decision == "activate" || decision.Decision == "promote" {
			if item.Sensitivity == "normal" && !normalMemoryContentSafe(item.Content) {
				return MemoryBatchResult{}, ErrConflict
			}
			if decision.Decision == "promote" && (item.Kind != "experience" || item.Sensitivity != "normal" || len(item.SourceRefs) == 0) {
				return MemoryBatchResult{}, ErrConflict
			}
			status, action = "active", "batch_activated"
			if decision.Decision == "promote" {
				action = "promoted"
			}
		}
		from := item.Revision
		item.Status = status
		item.Revision++
		item.UpdatedAt = now()
		result, updateErr := tx.ExecContext(ctx, "UPDATE memories SET status=?,revision=?,updated_at=? WHERE id=? AND owner_id=? AND status='candidate' AND revision=?", status, item.Revision, item.UpdatedAt, item.ID, owner, from)
		if updateErr != nil {
			return MemoryBatchResult{}, updateErr
		}
		if affected, _ := result.RowsAffected(); affected != 1 {
			return MemoryBatchResult{}, ErrConflict
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO memory_audit(memory_id,owner_id,action,from_revision,to_revision,content_hash,occurred_at) VALUES(?,?,?, ?,?,?,?)", item.ID, owner, action, from, item.Revision, item.ContentHash, item.UpdatedAt); err != nil {
			return MemoryBatchResult{}, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO memory_review_batch_items(batch_id,memory_id,expected_revision,decision,from_revision,to_revision,content_hash) VALUES(?,?,?,?,?,?,?)", batchID, item.ID, decision.ExpectedRevision, decision.Decision, from, item.Revision, item.ContentHash); err != nil {
			return MemoryBatchResult{}, err
		}
		items = append(items, item)
	}
	if err = tx.Commit(); err != nil {
		return MemoryBatchResult{}, err
	}
	return MemoryBatchResult{BatchID: batchID, Items: items}, nil
}

func checkpointTool(ctx context.Context, tx *sql.Tx, r Run, raw json.RawMessage) runtime.ToolResult {
	if r.GroupID == "" || string(raw) != "{}" {
		return toolError("invalid_tool_arguments")
	}
	item, err := scanCheckpoint(tx.QueryRowContext(ctx, "SELECT "+checkpointColumns+" FROM group_checkpoint_revisions WHERE group_id=? AND status='current' ORDER BY revision DESC LIMIT 1", r.GroupID))
	if errorsIsNoRows(err) {
		return toolOutput(map[string]any{"checkpoint": nil})
	}
	if err != nil {
		return toolError("tool_storage_error")
	}
	return toolOutput(map[string]any{"checkpoint": item})
}

func checkpointProposalTool(ctx context.Context, tx *sql.Tx, r Run, raw json.RawMessage) runtime.ToolResult {
	var spec CheckpointSpec
	if !arguments(raw, &spec) {
		return toolError("invalid_tool_arguments")
	}
	var owner, conversation string
	if err := tx.QueryRowContext(ctx, "SELECT owner_id,main_conversation_id FROM groups WHERE id=?", r.GroupID).Scan(&owner, &conversation); err != nil {
		return toolError("tool_storage_error")
	}
	item, err := insertCheckpoint(ctx, tx, owner, r.GroupID, "candidate", r.ID, r.AgentID, spec)
	if err != nil {
		return toolError(mapToolError(err))
	}
	if err = event(ctx, tx, conversation, "checkpoint.proposed", map[string]any{"checkpoint": item}); err != nil {
		return toolError("tool_storage_error")
	}
	return toolOutput(map[string]any{"checkpoint": item})
}

func mapToolError(err error) string {
	switch {
	case errors.Is(err, ErrNotFound):
		return "not_found"
	case errors.Is(err, ErrConflict):
		return "invalid_checkpoint"
	default:
		return "tool_storage_error"
	}
}

func blackboardTool(ctx context.Context, tx *sql.Tx, r Run, raw json.RawMessage) runtime.ToolResult {
	if r.GroupID == "" || string(raw) != "{}" {
		return toolError("invalid_tool_arguments")
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+blackboardColumns+" FROM group_blackboard_entries WHERE group_id=? AND status='active' ORDER BY key LIMIT 64", r.GroupID)
	if err != nil {
		return toolError("tool_storage_error")
	}
	defer rows.Close()
	items := []GroupBlackboardEntry{}
	for rows.Next() {
		item, scanErr := scanBlackboard(rows)
		if scanErr != nil {
			return toolError("tool_storage_error")
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return toolError("tool_storage_error")
	}
	return toolOutput(map[string]any{"items": items})
}
