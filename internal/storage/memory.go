package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"groupbot/internal/runtime"
)

type Memory struct {
	Cursor               int64    `json:"cursor"`
	ID                   string   `json:"id"`
	ScopeType            string   `json:"scope_type"`
	ScopeAgentID         string   `json:"scope_agent_id"`
	ScopeGroupID         string   `json:"scope_group_id"`
	ScopeSessionID       string   `json:"scope_session_id"`
	OriginGroupID        string   `json:"origin_group_id"`
	OriginConversationID string   `json:"origin_conversation_id"`
	Kind                 string   `json:"kind"`
	Content              string   `json:"content"`
	SourceRefs           []string `json:"source_refs"`
	AuthorAgentID        string   `json:"author_agent_id"`
	CreatedAt            string   `json:"created_at"`
	UpdatedAt            string   `json:"updated_at"`
	Revision             int64    `json:"revision"`
	Status               string   `json:"status"`
	Sensitivity          string   `json:"sensitivity"`
	SupersedesID         string   `json:"supersedes_id"`
	Tags                 []string `json:"tags"`
	ContentHash          string   `json:"content_hash"`
}
type MemorySpec struct {
	ScopeType, AgentID, GroupID, SessionID, Kind, Content, Status, Sensitivity, SupersedesID string
	SourceRefs, Tags                                                                         []string
}
type MemoryPatch struct {
	ExpectedRevision int64
	Content          *string
	Status           *string
	Sensitivity      *string
	SourceRefs       *[]string
	Tags             *[]string
}

const memoryColumns = "m.rowid,m.id,m.scope_type,COALESCE(m.scope_agent_id,''),COALESCE(m.scope_group_id,''),COALESCE(m.scope_session_id,''),COALESCE(m.origin_group_id,''),COALESCE(m.origin_conversation_id,''),m.kind,m.content,m.source_refs,COALESCE(m.author_agent_id,''),m.created_at,m.updated_at,m.revision,m.status,m.sensitivity,COALESCE(m.supersedes_id,''),m.tags,m.content_hash"

func scanMemory(row interface{ Scan(...any) error }) (Memory, error) {
	var m Memory
	var sources, tags string
	err := row.Scan(&m.Cursor, &m.ID, &m.ScopeType, &m.ScopeAgentID, &m.ScopeGroupID, &m.ScopeSessionID, &m.OriginGroupID, &m.OriginConversationID, &m.Kind, &m.Content, &sources, &m.AuthorAgentID, &m.CreatedAt, &m.UpdatedAt, &m.Revision, &m.Status, &m.Sensitivity, &m.SupersedesID, &tags, &m.ContentHash)
	if err == nil {
		err = json.Unmarshal([]byte(sources), &m.SourceRefs)
	}
	if err == nil {
		err = json.Unmarshal([]byte(tags), &m.Tags)
	}
	return m, mapped(err)
}
func validMemoryKind(value string) bool {
	switch value {
	case "fact", "preference", "experience", "decision", "procedure", "relationship", "observation":
		return true
	}
	return false
}
func validMemoryStatus(value string) bool {
	switch value {
	case "candidate", "active", "superseded", "archived":
		return true
	}
	return false
}
func validSensitivity(value string) bool {
	return value == "normal" || value == "sensitive" || value == "restricted"
}

var credentialShapedMemoryPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(^|[^a-z])(api[_-]?key|access[_-]?(key|token)|refresh[_-]?token|client[_-]?secret|password|authorization|cookie)\s*[:=]\s*\S+`),
	regexp.MustCompile(`(?i)(^|[^a-z])bearer\s+[a-z0-9._~+/=-]{16,}`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9_]{20,}\b`),
}

// normalMemoryContentSafe is a bounded defense in depth check. Sensitive or
// restricted memories remain available for explicit Owner-controlled storage,
// while normal memories must not carry common credential-shaped values into
// searchable or promotable content.
func normalMemoryContentSafe(content string) bool {
	if strings.Contains(strings.ToUpper(content), "-----BEGIN ") && strings.Contains(strings.ToUpper(content), "PRIVATE KEY-----") {
		return false
	}
	for _, pattern := range credentialShapedMemoryPatterns {
		if pattern.MatchString(content) {
			return false
		}
	}
	return true
}
func normalizeStrings(values []string, limit, itemLimit int) ([]string, bool) {
	if len(values) > limit {
		return nil, false
	}
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || len(value) > itemLimit || !utf8.ValidString(value) || strings.ContainsAny(value, "\r\n\x00") {
			return nil, false
		}
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out, true
}
func validateMemorySpec(spec *MemorySpec) bool {
	if !validMemoryKind(spec.Kind) || !validMemoryStatus(spec.Status) || !validSensitivity(spec.Sensitivity) || strings.TrimSpace(spec.Content) == "" || len(spec.Content) > 16*1024 || !utf8.ValidString(spec.Content) {
		return false
	}
	if spec.Sensitivity == "normal" && !normalMemoryContentSafe(spec.Content) {
		return false
	}
	var ok bool
	spec.SourceRefs, ok = normalizeStrings(spec.SourceRefs, 16, 200)
	if !ok {
		return false
	}
	spec.Tags, ok = normalizeStrings(spec.Tags, 16, 80)
	return ok
}
func validateMemoryScope(ctx context.Context, tx *sql.Tx, owner string, spec MemorySpec) error {
	var count int
	switch spec.ScopeType {
	case "global":
		if spec.AgentID != "" || spec.GroupID != "" || spec.SessionID != "" {
			return ErrConflict
		}
		return nil
	case "agent":
		if spec.AgentID == "" || spec.GroupID != "" || spec.SessionID != "" {
			return ErrConflict
		}
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM agents WHERE id=? AND owner_id=?", spec.AgentID, owner).Scan(&count); err != nil {
			return err
		}
	case "group":
		if spec.AgentID != "" || spec.GroupID == "" || spec.SessionID != "" {
			return ErrConflict
		}
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM groups WHERE id=? AND owner_id=?", spec.GroupID, owner).Scan(&count); err != nil {
			return err
		}
	case "membership":
		if spec.AgentID == "" || spec.GroupID == "" || spec.SessionID != "" {
			return ErrConflict
		}
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM memberships ms JOIN groups g ON g.id=ms.group_id JOIN agents a ON a.id=ms.agent_id WHERE ms.group_id=? AND ms.agent_id=? AND g.owner_id=? AND a.owner_id=?", spec.GroupID, spec.AgentID, owner, owner).Scan(&count); err != nil {
			return err
		}
	case "session":
		if spec.AgentID != "" || spec.GroupID != "" || spec.SessionID == "" {
			return ErrConflict
		}
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sessions s JOIN conversations c ON c.id=s.conversation_id WHERE s.id=? AND c.owner_id=?", spec.SessionID, owner).Scan(&count); err != nil {
			return err
		}
	default:
		return ErrConflict
	}
	if count != 1 {
		return ErrNotFound
	}
	return nil
}
func parseSource(ref string) (string, string, bool) {
	parts := strings.SplitN(ref, ":", 2)
	if len(parts) != 2 || parts[1] == "" {
		return "", "", false
	}
	switch parts[0] {
	case "message", "task", "memory":
		return parts[0], parts[1], true
	}
	return "", "", false
}
func validateOwnerSources(ctx context.Context, tx *sql.Tx, owner string, refs []string) error {
	for _, ref := range refs {
		kind, value, ok := parseSource(ref)
		if !ok {
			return ErrConflict
		}
		var count int
		var err error
		switch kind {
		case "message":
			err = tx.QueryRowContext(ctx, "SELECT count(*) FROM messages m JOIN conversations c ON c.id=m.conversation_id WHERE m.id=? AND c.owner_id=?", value, owner).Scan(&count)
		case "task":
			err = tx.QueryRowContext(ctx, "SELECT count(*) FROM tasks t JOIN groups g ON g.id=t.group_id WHERE t.id=? AND g.owner_id=?", value, owner).Scan(&count)
		case "memory":
			err = tx.QueryRowContext(ctx, "SELECT count(*) FROM memories WHERE id=? AND owner_id=?", value, owner).Scan(&count)
		}
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrNotFound
		}
	}
	return nil
}
func insertMemory(ctx context.Context, tx *sql.Tx, owner, author, originGroup, originConversation string, spec MemorySpec) (Memory, error) {
	if !validateMemorySpec(&spec) {
		return Memory{}, ErrConflict
	}
	if err := validateMemoryScope(ctx, tx, owner, spec); err != nil {
		return Memory{}, err
	}
	if err := validateOwnerSources(ctx, tx, owner, spec.SourceRefs); err != nil {
		return Memory{}, err
	}
	if spec.SupersedesID != "" {
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM memories WHERE id=? AND owner_id=?", spec.SupersedesID, owner).Scan(&count); err != nil {
			return Memory{}, err
		}
		if count != 1 {
			return Memory{}, ErrNotFound
		}
	}
	stamp := now()
	m := Memory{ID: id(), ScopeType: spec.ScopeType, ScopeAgentID: spec.AgentID, ScopeGroupID: spec.GroupID, ScopeSessionID: spec.SessionID, OriginGroupID: originGroup, OriginConversationID: originConversation, Kind: spec.Kind, Content: spec.Content, SourceRefs: spec.SourceRefs, AuthorAgentID: author, CreatedAt: stamp, UpdatedAt: stamp, Revision: 1, Status: spec.Status, Sensitivity: spec.Sensitivity, SupersedesID: spec.SupersedesID, Tags: spec.Tags, ContentHash: digest([]byte(spec.Content))}
	sources, _ := json.Marshal(m.SourceRefs)
	tags, _ := json.Marshal(m.Tags)
	_, err := tx.ExecContext(ctx, `INSERT INTO memories(id,owner_id,scope_type,scope_agent_id,scope_group_id,scope_session_id,origin_group_id,origin_conversation_id,kind,content,source_refs,author_agent_id,created_at,updated_at,status,sensitivity,supersedes_id,tags,content_hash) VALUES(?,?,?,NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),NULLIF(?,''),?,?,?,NULLIF(?,''),?,?,?,?,NULLIF(?,''),?,?)`, m.ID, owner, m.ScopeType, m.ScopeAgentID, m.ScopeGroupID, m.ScopeSessionID, m.OriginGroupID, m.OriginConversationID, m.Kind, m.Content, string(sources), author, stamp, stamp, m.Status, m.Sensitivity, m.SupersedesID, string(tags), m.ContentHash)
	if err != nil {
		return Memory{}, mappedConstraint(err)
	}
	for pos, ref := range m.SourceRefs {
		kind, value, _ := parseSource(ref)
		if _, err = tx.ExecContext(ctx, "INSERT INTO memory_sources VALUES(?,?,?,?)", m.ID, kind, value, pos); err != nil {
			return Memory{}, err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO memory_audit(memory_id,owner_id,actor_agent_id,action,to_revision,content_hash,occurred_at) VALUES(?,?,NULLIF(?,''),'created',1,?,?)", m.ID, owner, author, m.ContentHash, stamp); err != nil {
		return Memory{}, err
	}
	return m, nil
}
func (s *Store) CreateMemory(ctx context.Context, owner string, spec MemorySpec) (Memory, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Memory{}, err
	}
	defer tx.Rollback()
	m, err := insertMemory(ctx, tx, owner, "", "", "", spec)
	if err != nil {
		return m, err
	}
	return m, tx.Commit()
}
func (s *Store) Memory(ctx context.Context, owner, id string) (Memory, error) {
	return scanMemory(s.db.QueryRowContext(ctx, "SELECT "+memoryColumns+" FROM memories m WHERE id=? AND owner_id=?", id, owner))
}
func (s *Store) Memories(ctx context.Context, owner, scopeType, agent, group, session string, after int64, limit int) ([]Memory, error) {
	spec := MemorySpec{ScopeType: scopeType, AgentID: agent, GroupID: group, SessionID: session, Kind: "fact", Content: "x", Status: "candidate", Sensitivity: "normal"}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = validateMemoryScope(ctx, tx, owner, spec); err != nil {
		return nil, err
	}
	query := "SELECT " + memoryColumns + " FROM memories m WHERE owner_id=? AND scope_type=? AND COALESCE(scope_agent_id,'')=? AND COALESCE(scope_group_id,'')=? AND COALESCE(scope_session_id,'')=? AND m.rowid>? ORDER BY m.rowid LIMIT ?"
	rows, err := tx.QueryContext(ctx, query, owner, scopeType, agent, group, session, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Memory{}
	for rows.Next() {
		m, err := scanMemory(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

// invalidateNativeMemorySessions fails closed while a process may still own the
// context, then retires every Session that received this record. Pi history is
// never rewritten or silently resumed after the authorization/content changes.
func invalidateNativeMemorySessions(ctx context.Context, tx *sql.Tx, memoryID string) error {
	var busy int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM native_session_memories sm JOIN native_sessions n ON n.session_id=sm.session_id WHERE sm.memory_id=? AND n.state IN ('busy','quarantined')`, memoryID).Scan(&busy); err != nil {
		return err
	}
	if busy != 0 {
		return ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `UPDATE native_sessions SET state='retired',error_code='memory_context_invalidated' WHERE session_id IN(SELECT session_id FROM native_session_memories WHERE memory_id=?) AND state!='retired'`, memoryID); err != nil {
		return err
	}
	return cancelMemoryRetiredRuns(ctx, tx)
}

// Queued Runs are bound to the old Session generation. Preserve their messages
// and record cancellation without moving them to a fresh context.
func cancelMemoryRetiredRuns(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT `+runColumns+` FROM runs r JOIN native_sessions n ON n.session_id=r.session_id
		WHERE r.status='queued' AND r.runtime='pi-native' AND n.state='retired' AND n.error_code='memory_context_invalidated'
		ORDER BY r.created_at,r.id`)
	if err != nil {
		return err
	}
	var pending []Run
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, run)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	code := "memory_context_invalidated"
	for i := range pending {
		pending[i].ErrorCode = &code
		if err := cancelRunTx(ctx, tx, &pending[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) UpdateMemory(ctx context.Context, owner, id string, patch MemoryPatch) (Memory, error) {
	if patch.ExpectedRevision < 1 {
		return Memory{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Memory{}, err
	}
	defer tx.Rollback()
	m, err := scanMemory(tx.QueryRowContext(ctx, "SELECT "+memoryColumns+" FROM memories m WHERE id=? AND owner_id=?", id, owner))
	if err != nil {
		return m, err
	}
	if m.Revision != patch.ExpectedRevision {
		return m, ErrConflict
	}
	wasInjectable := m.Status == "active" && m.Sensitivity == "normal"
	if patch.Content != nil {
		if strings.TrimSpace(*patch.Content) == "" || len(*patch.Content) > 16*1024 || !utf8.ValidString(*patch.Content) {
			return m, ErrConflict
		}
		m.Content = *patch.Content
	}
	if patch.Status != nil {
		if !validMemoryStatus(*patch.Status) {
			return m, ErrConflict
		}
		m.Status = *patch.Status
	}
	if patch.Sensitivity != nil {
		if !validSensitivity(*patch.Sensitivity) {
			return m, ErrConflict
		}
		m.Sensitivity = *patch.Sensitivity
	}
	if patch.SourceRefs != nil {
		sources, ok := normalizeStrings(*patch.SourceRefs, 16, 200)
		if !ok {
			return m, ErrConflict
		}
		if err = validateOwnerSources(ctx, tx, owner, sources); err != nil {
			return m, err
		}
		m.SourceRefs = sources
	}
	if patch.Tags != nil {
		tags, ok := normalizeStrings(*patch.Tags, 16, 80)
		if !ok {
			return m, ErrConflict
		}
		m.Tags = tags
	}
	if m.Sensitivity == "normal" && !normalMemoryContentSafe(m.Content) {
		return m, ErrConflict
	}
	if wasInjectable && (m.Status != "active" || m.Sensitivity != "normal") && s.nativeDevelopment {
		if err = invalidateNativeMemorySessions(ctx, tx, m.ID); err != nil {
			return m, err
		}
	}
	from := m.Revision
	m.Revision++
	m.UpdatedAt = now()
	m.ContentHash = digest([]byte(m.Content))
	tags, _ := json.Marshal(m.Tags)
	sources, _ := json.Marshal(m.SourceRefs)
	result, err := tx.ExecContext(ctx, "UPDATE memories SET content=?,status=?,sensitivity=?,source_refs=?,tags=?,content_hash=?,revision=?,updated_at=? WHERE id=? AND revision=?", m.Content, m.Status, m.Sensitivity, string(sources), string(tags), m.ContentHash, m.Revision, m.UpdatedAt, m.ID, from)
	if err != nil {
		return m, mappedConstraint(err)
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return m, ErrConflict
	}
	if patch.SourceRefs != nil {
		if _, err = tx.ExecContext(ctx, "DELETE FROM memory_sources WHERE memory_id=?", m.ID); err != nil {
			return m, err
		}
		for pos, ref := range m.SourceRefs {
			kind, value, _ := parseSource(ref)
			if _, err = tx.ExecContext(ctx, "INSERT INTO memory_sources VALUES(?,?,?,?)", m.ID, kind, value, pos); err != nil {
				return m, err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO memory_audit(memory_id,owner_id,action,from_revision,to_revision,content_hash,occurred_at) VALUES(?,?,'updated',?,?,?,?)", m.ID, owner, from, m.Revision, m.ContentHash, m.UpdatedAt); err != nil {
		return m, err
	}
	if s.nativeDevelopment {
		if err = invalidateNativeMemorySessions(ctx, tx, m.ID); err != nil {
			return m, err
		}
	}
	return m, tx.Commit()
}
func (s *Store) DeleteMemory(ctx context.Context, owner, id string, revision int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	m, err := scanMemory(tx.QueryRowContext(ctx, "SELECT "+memoryColumns+" FROM memories m WHERE id=? AND owner_id=?", id, owner))
	if err != nil {
		return err
	}
	if m.Revision != revision {
		return ErrConflict
	}
	var dependents int
	if err = tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM memory_sources WHERE source_type='memory' AND source_id=?)+(SELECT count(*) FROM memories WHERE supersedes_id=?)", id, id).Scan(&dependents); err != nil {
		return err
	}
	if dependents > 0 {
		return ErrConflict
	}
	if s.nativeDevelopment {
		if err = invalidateNativeMemorySessions(ctx, tx, id); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM memories WHERE id=? AND revision=?", id, revision); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO memory_audit(memory_id,owner_id,action,from_revision,content_hash,occurred_at) VALUES(?,?,'deleted',?,?,?)", id, owner, revision, m.ContentHash, now()); err != nil {
		return err
	}
	return tx.Commit()
}

func memoryAccessSQL() string {
	return `(m.scope_type='global' OR (m.scope_type='agent' AND m.scope_agent_id=? AND ((m.origin_group_id IS NULL AND m.origin_conversation_id IS NULL) OR m.origin_group_id=NULLIF(?,'') OR m.origin_conversation_id=?)) OR (m.scope_type='group' AND m.scope_group_id=NULLIF(?,'')) OR (m.scope_type='membership' AND m.scope_agent_id=? AND m.scope_group_id=NULLIF(?,'')) OR (m.scope_type='session' AND m.scope_session_id=?))`
}
func memoryAccessArgs(r Run) []any {
	return []any{r.AgentID, r.GroupID, r.ConversationID, r.GroupID, r.AgentID, r.GroupID, r.SessionID}
}
func agentMemory(ctx context.Context, tx *sql.Tx, r Run, id string) (Memory, error) {
	args := []any{id}
	args = append(args, memoryAccessArgs(r)...)
	return scanMemory(tx.QueryRowContext(ctx, "SELECT "+memoryColumns+" FROM memories m JOIN conversations c ON c.id=? WHERE m.id=? AND m.owner_id=c.owner_id AND "+memoryAccessSQL(), append([]any{r.ConversationID}, args...)...))
}
func visibleAgentMemory(m Memory, r Run) bool {
	return m.Sensitivity != "restricted" && (m.Status == "active" || (m.Status == "candidate" && m.AuthorAgentID == r.AgentID))
}
func validateAgentSources(ctx context.Context, tx *sql.Tx, r Run, refs []string) error {
	if len(refs) == 0 {
		return ErrConflict
	}
	for _, ref := range refs {
		kind, value, ok := parseSource(ref)
		if !ok {
			return ErrConflict
		}
		var count int
		var err error
		switch kind {
		case "message":
			err = tx.QueryRowContext(ctx, "SELECT count(*) FROM messages WHERE id=? AND conversation_id=? AND (seq<=? OR (role='assistant' AND seq<=?))", value, r.ConversationID, r.InputSeq, r.ContextUpperSeq).Scan(&count)
		case "task":
			if r.GroupID == "" {
				return ErrNotFound
			}
			err = tx.QueryRowContext(ctx, "SELECT count(*) FROM tasks WHERE id=? AND group_id=?", value, r.GroupID).Scan(&count)
		case "memory":
			var source Memory
			source, err = agentMemory(ctx, tx, r, value)
			if err == nil && visibleAgentMemory(source, r) {
				count = 1
			} else if errors.Is(err, ErrNotFound) {
				err = nil
			}
		}
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrNotFound
		}
	}
	return nil
}
func memorySearchTool(ctx context.Context, tx *sql.Tx, r Run, raw json.RawMessage) runtime.ToolResult {
	var args struct {
		Query string `json:"query"`
		After int64  `json:"after"`
	}
	if !arguments(raw, &args) || strings.TrimSpace(args.Query) == "" || len(args.Query) > 200 || args.After < 0 {
		return toolError("invalid_tool_arguments")
	}
	values := []any{r.ConversationID}
	values = append(values, memoryAccessArgs(r)...)
	query := "SELECT " + memoryColumns + " FROM memories m JOIN conversations c ON c.id=? WHERE m.owner_id=c.owner_id AND " + memoryAccessSQL() + " AND m.sensitivity!='restricted' AND (m.status='active' OR (m.status='candidate' AND m.author_agent_id=?)) AND m.rowid>?"
	values = append(values, r.AgentID, args.After)
	if utf8.RuneCountInString(args.Query) >= 3 {
		query += " AND m.rowid IN(SELECT rowid FROM memory_fts WHERE memory_fts MATCH ?)"
		values = append(values, "\""+strings.ReplaceAll(args.Query, "\"", "\"\"")+"\"")
	} else {
		query += " AND instr(lower(m.content),lower(?))>0"
		values = append(values, args.Query)
	}
	query += " ORDER BY m.rowid LIMIT 8"
	rows, err := tx.QueryContext(ctx, query, values...)
	if err != nil {
		return toolError("tool_storage_error")
	}
	defer rows.Close()
	items := []map[string]any{}
	next := args.After
	for rows.Next() {
		m, err := scanMemory(rows)
		if err != nil {
			return toolError("tool_storage_error")
		}
		preview := []rune(m.Content)
		end := min(len(preview), 256)
		items = append(items, map[string]any{"memory_id": m.ID, "revision": m.Revision, "scope_type": m.ScopeType, "kind": m.Kind, "status": m.Status, "sensitivity": m.Sensitivity, "preview": string(preview[:end]), "truncated": end < len(preview), "source_refs": m.SourceRefs, "tags": m.Tags})
		next = m.Cursor
	}
	if rows.Err() != nil {
		return toolError("tool_storage_error")
	}
	return toolOutput(map[string]any{"items": items, "next_cursor": next})
}
func memoryReadTool(ctx context.Context, tx *sql.Tx, r Run, raw json.RawMessage) runtime.ToolResult {
	var args struct {
		ID string `json:"memory_id"`
	}
	if !arguments(raw, &args) || args.ID == "" {
		return toolError("invalid_tool_arguments")
	}
	m, err := agentMemory(ctx, tx, r, args.ID)
	if errors.Is(err, ErrNotFound) {
		return toolError("memory_not_found")
	}
	if err != nil {
		return toolError("tool_storage_error")
	}
	if !visibleAgentMemory(m, r) {
		return toolError("memory_not_found")
	}
	return toolOutput(m)
}
func memoryProposeTool(ctx context.Context, tx *sql.Tx, r Run, raw json.RawMessage) runtime.ToolResult {
	var args struct {
		Scope       string   `json:"scope"`
		Kind        string   `json:"kind"`
		Content     string   `json:"content"`
		Sources     []string `json:"source_refs"`
		Tags        []string `json:"tags"`
		Sensitivity string   `json:"sensitivity"`
		Supersedes  string   `json:"supersedes_id"`
	}
	if !arguments(raw, &args) {
		return toolError("invalid_tool_arguments")
	}
	if args.Sensitivity == "" {
		args.Sensitivity = "normal"
	}
	// A private Agent usually means personal experience; in a group the same
	// record keeps its origin group, so it does not leak to other groups.
	if args.Scope == "" {
		args.Scope = "agent"
	}
	// The model does not know server message ids, and it must not be able to
	// cite arbitrary history. The current user turn is always an authorized,
	// verifiable source for a record created during that turn.
	if len(args.Sources) == 0 && r.MessageID != "" {
		args.Sources = []string{"message:" + r.MessageID}
	}
	spec := MemorySpec{ScopeType: args.Scope, Kind: args.Kind, Content: args.Content, SourceRefs: args.Sources, Tags: args.Tags, Sensitivity: args.Sensitivity, Status: "candidate", SupersedesID: args.Supersedes}
	originGroup, originConversation := "", ""
	switch args.Scope {
	case "agent":
		spec.AgentID = r.AgentID
		if r.GroupID != "" {
			originGroup = r.GroupID
		} else {
			originConversation = r.ConversationID
		}
	case "group":
		if r.GroupID == "" {
			return toolError("memory_scope_denied")
		}
		spec.GroupID = r.GroupID
	case "membership":
		if r.GroupID == "" {
			return toolError("memory_scope_denied")
		}
		spec.GroupID = r.GroupID
		spec.AgentID = r.AgentID
	case "session":
		spec.SessionID = r.SessionID
	default:
		return toolError("memory_scope_denied")
	}
	if args.Sensitivity == "restricted" {
		return toolError("invalid_tool_arguments")
	}
	if args.Sensitivity == "normal" && !normalMemoryContentSafe(args.Content) {
		return toolError("memory_sensitive_content")
	}
	if !validateMemorySpec(&spec) {
		return toolError("invalid_tool_arguments")
	}
	if args.Supersedes != "" {
		previous, previousErr := agentMemory(ctx, tx, r, args.Supersedes)
		if errors.Is(previousErr, ErrNotFound) || previousErr == nil && !visibleAgentMemory(previous, r) {
			return toolError("memory_source_denied")
		} else if previousErr != nil {
			return toolError("tool_storage_error")
		}
	}
	if err := validateAgentSources(ctx, tx, r, spec.SourceRefs); errors.Is(err, ErrNotFound) {
		return toolError("memory_source_denied")
	} else if err != nil {
		return toolError("tool_storage_error")
	}
	var owner string
	if err := tx.QueryRowContext(ctx, "SELECT owner_id FROM conversations WHERE id=?", r.ConversationID).Scan(&owner); err != nil {
		return toolError("tool_storage_error")
	}
	m, err := insertMemory(ctx, tx, owner, r.AgentID, originGroup, originConversation, spec)
	if err != nil {
		return toolError("tool_storage_error")
	}
	return toolOutput(m)
}
func memoryReviseTool(ctx context.Context, tx *sql.Tx, r Run, raw json.RawMessage) runtime.ToolResult {
	var args struct {
		ID       string   `json:"memory_id"`
		Revision int64    `json:"expected_revision"`
		Content  string   `json:"content"`
		Sources  []string `json:"source_refs"`
		Tags     []string `json:"tags"`
	}
	if !arguments(raw, &args) || args.Revision < 1 || strings.TrimSpace(args.Content) == "" || len(args.Content) > 16*1024 {
		return toolError("invalid_tool_arguments")
	}
	m, err := agentMemory(ctx, tx, r, args.ID)
	if errors.Is(err, ErrNotFound) {
		return toolError("memory_not_found")
	}
	if err != nil {
		return toolError("tool_storage_error")
	}
	if m.Status != "candidate" || m.AuthorAgentID != r.AgentID {
		return toolError("memory_revision_denied")
	}
	if m.Sensitivity == "normal" && !normalMemoryContentSafe(args.Content) {
		return toolError("memory_sensitive_content")
	}
	if m.Revision != args.Revision {
		return toolError("memory_revision_conflict")
	}
	sources, ok := normalizeStrings(args.Sources, 16, 200)
	if !ok {
		return toolError("invalid_tool_arguments")
	}
	tags, ok := normalizeStrings(args.Tags, 16, 80)
	if !ok {
		return toolError("invalid_tool_arguments")
	}
	if err = validateAgentSources(ctx, tx, r, sources); errors.Is(err, ErrNotFound) {
		return toolError("memory_source_denied")
	} else if err != nil {
		return toolError("tool_storage_error")
	}
	from := m.Revision
	m.Revision++
	m.Content = args.Content
	m.ContentHash = digest([]byte(args.Content))
	m.SourceRefs = sources
	m.Tags = tags
	m.UpdatedAt = now()
	sourceJSON, _ := json.Marshal(sources)
	tagJSON, _ := json.Marshal(tags)
	result, err := tx.ExecContext(ctx, "UPDATE memories SET content=?,source_refs=?,tags=?,content_hash=?,revision=?,updated_at=? WHERE id=? AND revision=? AND status='candidate' AND author_agent_id=?", m.Content, string(sourceJSON), string(tagJSON), m.ContentHash, m.Revision, m.UpdatedAt, m.ID, from, r.AgentID)
	if errors.Is(mappedConstraint(err), ErrConflict) {
		return toolError("memory_duplicate")
	}
	if err != nil {
		return toolError("tool_storage_error")
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return toolError("memory_revision_conflict")
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM memory_sources WHERE memory_id=?", m.ID); err != nil {
		return toolError("tool_storage_error")
	}
	for pos, ref := range sources {
		kind, value, _ := parseSource(ref)
		if _, err = tx.ExecContext(ctx, "INSERT INTO memory_sources VALUES(?,?,?,?)", m.ID, kind, value, pos); err != nil {
			return toolError("tool_storage_error")
		}
	}
	var owner string
	if err = tx.QueryRowContext(ctx, "SELECT owner_id FROM memories WHERE id=?", m.ID).Scan(&owner); err != nil {
		return toolError("tool_storage_error")
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO memory_audit(memory_id,owner_id,actor_agent_id,action,from_revision,to_revision,content_hash,occurred_at) VALUES(?,?,?,'revised',?,?,?,?)", m.ID, owner, r.AgentID, from, m.Revision, m.ContentHash, m.UpdatedAt); err != nil {
		return toolError("tool_storage_error")
	}
	return toolOutput(m)
}

// nativeInitialMemories supplies only a bounded bootstrap for a new native
// Session. The authorization predicate is applied in SQLite before records are
// selected; later turns use Pi's own Session and never receive this snapshot again.
func nativeInitialMemories(ctx context.Context, tx *sql.Tx, r Run) ([]Memory, error) {
	values := []any{r.ConversationID}
	values = append(values, memoryAccessArgs(r)...)
	query := "SELECT " + memoryColumns + " FROM memories m JOIN conversations c ON c.id=? WHERE m.owner_id=c.owner_id AND " + memoryAccessSQL() + " AND m.status='active' AND m.sensitivity='normal' ORDER BY CASE m.scope_type WHEN 'session' THEN 0 WHEN 'membership' THEN 1 WHEN 'group' THEN 2 WHEN 'agent' THEN 3 ELSE 4 END,m.updated_at DESC,m.id LIMIT 32"
	rows, err := tx.QueryContext(ctx, query, values...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Memory{}
	contentBytes := 0
	for rows.Next() {
		m, scanErr := scanMemory(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if len(items) == 8 || contentBytes+len(m.Content) > 8*1024 {
			continue
		}
		items = append(items, m)
		contentBytes += len(m.Content)
	}
	return items, rows.Err()
}

func (s *Store) loadRunMemories(ctx context.Context, r Run) ([]Memory, int, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	values := []any{r.ConversationID}
	values = append(values, memoryAccessArgs(r)...)
	query := "SELECT " + memoryColumns + " FROM memories m JOIN conversations c ON c.id=? WHERE m.owner_id=c.owner_id AND " + memoryAccessSQL() + " AND m.status='active' AND m.sensitivity='normal' ORDER BY CASE m.scope_type WHEN 'session' THEN 0 WHEN 'membership' THEN 1 WHEN 'group' THEN 2 WHEN 'agent' THEN 3 ELSE 4 END,m.updated_at DESC,m.id LIMIT 32"
	rows, err := tx.QueryContext(ctx, query, values...)
	if err != nil {
		return nil, 0, err
	}
	items := []Memory{}
	for rows.Next() {
		m, err := scanMemory(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		items = append(items, m)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, 0, err
	}
	var count int
	countQuery := "SELECT count(*) FROM memories m JOIN conversations c ON c.id=? WHERE m.owner_id=c.owner_id AND " + memoryAccessSQL() + " AND m.status='active' AND m.sensitivity='normal'"
	if err = tx.QueryRowContext(ctx, countQuery, values...).Scan(&count); err != nil {
		return nil, 0, err
	}
	if err = tx.Commit(); err != nil {
		return nil, 0, err
	}
	return items, count, nil
}

type MemoryAudit struct {
	ID           int64  `json:"id"`
	MemoryID     string `json:"memory_id"`
	ActorAgentID string `json:"actor_agent_id"`
	Action       string `json:"action"`
	FromRevision *int64 `json:"from_revision"`
	ToRevision   *int64 `json:"to_revision"`
	ContentHash  string `json:"content_hash"`
	OccurredAt   string `json:"occurred_at"`
}

func (s *Store) MemoryAudit(ctx context.Context, owner, memoryID string, after int64, limit int) ([]MemoryAudit, error) {
	var exists int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM memory_audit WHERE memory_id=? AND owner_id=?", memoryID, owner).Scan(&exists); err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,memory_id,COALESCE(actor_agent_id,''),action,from_revision,to_revision,content_hash,occurred_at FROM memory_audit WHERE memory_id=? AND owner_id=? AND id>? ORDER BY id LIMIT ?", memoryID, owner, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []MemoryAudit{}
	for rows.Next() {
		var item MemoryAudit
		if err = rows.Scan(&item.ID, &item.MemoryID, &item.ActorAgentID, &item.Action, &item.FromRevision, &item.ToRevision, &item.ContentHash, &item.OccurredAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func markdownInline(value string) string {
	replacer := strings.NewReplacer("\\", "\\\\", "`", "\\`", "*", "\\*", "_", "\\_", "{", "\\{", "}", "\\}", "[", "\\[", "]", "\\]", "<", "&lt;", ">", "&gt;", "#", "\\#", "+", "\\+", "-", "\\-", "!", "\\!", "|", "\\|")
	return replacer.Replace(value)
}
func (s *Store) ExportMemories(ctx context.Context, owner, scopeType, agent, group, session string) (string, error) {
	items := []Memory{}
	var after int64
	for {
		page, err := s.Memories(ctx, owner, scopeType, agent, group, session, after, 500)
		if err != nil {
			return "", err
		}
		items = append(items, page...)
		if len(page) < 500 {
			break
		}
		after = page[len(page)-1].Cursor
	}
	var out strings.Builder
	out.WriteString("# GroupBot Memory Export\n\n")
	out.WriteString("Scope: `" + scopeType + "`\n\n")
	for _, m := range items {
		fmt.Fprintf(&out, "## %s · r%d · %s\n\n", m.ID, m.Revision, m.Status)
		sources, _ := json.Marshal(m.SourceRefs)
		tags, _ := json.Marshal(m.Tags)
		fmt.Fprintf(&out, "- Kind: `%s`\n- Sensitivity: `%s`\n- Updated: `%s`\n- Sources: %s\n- Tags: %s\n\n", m.Kind, m.Sensitivity, m.UpdatedAt, markdownInline(string(sources)), markdownInline(string(tags)))
		escape := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
		for _, line := range strings.Split(m.Content, "\n") {
			out.WriteString("> " + escape.Replace(line) + "\n")
		}
		out.WriteString("\n")
	}
	return out.String(), nil
}
