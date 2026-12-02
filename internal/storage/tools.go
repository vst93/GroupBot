package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"groupbot/internal/runtime"
)

func digest(value []byte) string { sum := sha256.Sum256(value); return hex.EncodeToString(sum[:]) }
func arguments(raw json.RawMessage, value any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) && d.Decode(value) == nil && errors.Is(d.Decode(new(any)), io.EOF)
}
func toolOutput(value any) runtime.ToolResult {
	data, err := json.Marshal(value)
	if err != nil || len(data) > runtime.MaxToolResultBytes {
		return runtime.ToolResult{Error: "tool_output_limit"}
	}
	return runtime.ToolResult{Output: data}
}
func toolError(code string) runtime.ToolResult { return runtime.ToolResult{Error: code} }
func toolName(name string) string {
	switch name {
	case "get_group_state", "get_checkpoint", "get_blackboard", "propose_checkpoint", "search_messages", "read_message", "send_message", "create_task", "list_tasks", "claim_task", "update_task", "write_resource", "register_artifact", "request_approval", "memory_search", "memory_read", "memory_propose", "memory_revise":
		return name
	}
	return "unsupported"
}

// The caller is a Go-bound Run, never an identity provided in model arguments.
// Effects, deduplication, result and audit share a transaction. Denials survive
// an expired execution context, while cancelled requests cannot commit effects.
func (s *Store) ExecuteTool(ctx context.Context, runID string, call runtime.ToolCall) runtime.ToolResult {
	// Legacy tool authority is not a scoped native credential. Native tools remain
	// closed until a separate bound authorization path is implemented.
	if native, err := nativeRun(ctx, s.db, Run{ID: runID}); err != nil || native {
		return toolError("tool_denied")
	}
	if call.Name == "claim_task" || call.Name == "update_task" || call.Name == "write_resource" {
		s.resourceMu.Lock()
		defer s.resourceMu.Unlock()
	}
	if call.Name == "write_resource" {
		return s.executeWriteTool(ctx, runID, call)
	}
	dbctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(dbctx, nil)
	if err != nil {
		return toolError("tool_storage_error")
	}
	defer tx.Rollback()
	r, err := scanRun(tx.QueryRowContext(dbctx, "SELECT "+runColumns+" FROM runs r WHERE id=?", runID))
	if err != nil {
		return toolError("tool_denied")
	}
	name := toolName(call.Name)
	callHash := digest([]byte(call.CallID))
	canonical := call.Arguments
	var decoded any
	d := json.NewDecoder(bytes.NewReader(call.Arguments))
	d.UseNumber()
	if d.Decode(&decoded) == nil && errors.Is(d.Decode(new(any)), io.EOF) {
		if b, e := json.Marshal(decoded); e == nil {
			canonical = b
		}
	}
	hash := digest(append([]byte(call.Name+"\n"), canonical...))
	result := runtime.ToolResult{}
	replayed := false
	cache := true
	var allowed int
	err = tx.QueryRowContext(dbctx, `SELECT count(*) FROM runs r JOIN conversations c ON c.id=r.conversation_id JOIN agents a ON a.id=r.agent_id WHERE r.id=? AND r.status='running' AND a.archived=0 AND a.owner_id=c.owner_id AND (r.group_id IS NULL OR EXISTS(SELECT 1 FROM memberships m JOIN groups g ON g.id=m.group_id WHERE m.group_id=r.group_id AND m.agent_id=r.agent_id AND g.owner_id=c.owner_id))`, r.ID).Scan(&allowed)
	if err != nil {
		return toolError("tool_storage_error")
	}
	switch {
	case allowed != 1:
		result = toolError("tool_denied")
		cache = false
	case ctx.Err() != nil:
		result = toolError("tool_cancelled")
		cache = false
	case len(call.CallID) == 0 || len(call.CallID) > 200 || len(call.Arguments) > 16*1024 || !utf8.Valid(call.Arguments):
		result = toolError("invalid_tool_arguments")
	default:
		var previousHash, previousResult string
		err = tx.QueryRowContext(dbctx, "SELECT argument_hash,result_json FROM tool_calls WHERE run_id=? AND call_id=?", r.ID, callHash).Scan(&previousHash, &previousResult)
		if err == nil {
			cache = false
			if previousHash != hash {
				result = toolError("tool_call_conflict")
			} else if json.Unmarshal([]byte(previousResult), &result) != nil {
				return toolError("tool_storage_error")
			} else {
				result.Replayed = true
				replayed = true
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return toolError("tool_storage_error")
		} else {
			var attempts int
			if err = tx.QueryRowContext(dbctx, "SELECT count(*) FROM tool_audit WHERE run_id=?", r.ID).Scan(&attempts); err != nil {
				return toolError("tool_storage_error")
			}
			if attempts >= runtime.MaxToolCalls {
				result = toolError("tool_call_limit")
			} else {
				if _, err = tx.ExecContext(dbctx, "SAVEPOINT tool_action"); err != nil {
					return toolError("tool_storage_error")
				}
				switch name {
				case "get_checkpoint":
					result = checkpointTool(ctx, tx, r, call.Arguments)
				case "get_blackboard":
					result = blackboardTool(ctx, tx, r, call.Arguments)
				case "propose_checkpoint":
					result = checkpointProposalTool(ctx, tx, r, call.Arguments)
				case "get_group_state":
					result = groupStateTool(ctx, tx, r, call.Arguments)
				case "search_messages":
					result = searchMessagesTool(ctx, tx, r, call.Arguments)
				case "read_message":
					result = readMessageTool(ctx, tx, r, call.Arguments)
				case "send_message":
					result = handoffTool(ctx, tx, r, call.Arguments)
				case "create_task":
					result = createTaskTool(ctx, tx, r, call.Arguments)
				case "list_tasks":
					result = s.listTasksTool(ctx, tx, r, call.Arguments)
				case "claim_task":
					result = s.claimTaskTool(ctx, tx, r, call.Arguments)
				case "update_task":
					result = s.updateTaskTool(ctx, tx, r, call.Arguments)
				case "register_artifact":
					result = s.registerArtifactTool(ctx, tx, r, call.Arguments)
				case "request_approval":
					result = approvalTool(ctx, tx, r, call.Arguments)
				case "memory_search":
					result = memorySearchTool(ctx, tx, r, call.Arguments)
				case "memory_read":
					result = memoryReadTool(ctx, tx, r, call.Arguments)
				case "memory_propose":
					result = memoryProposeTool(ctx, tx, r, call.Arguments)
				case "memory_revise":
					result = memoryReviseTool(ctx, tx, r, call.Arguments)
				default:
					result = toolError("tool_not_available")
				}
				if ctx.Err() != nil {
					result = toolError("tool_cancelled")
				}
				if result.Error != "" {
					if _, err = tx.ExecContext(dbctx, "ROLLBACK TO tool_action"); err != nil {
						return toolError("tool_storage_error")
					}
				}
				if _, err = tx.ExecContext(dbctx, "RELEASE tool_action"); err != nil {
					return toolError("tool_storage_error")
				}
			}
		}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return toolError("tool_storage_error")
	}
	if cache {
		if _, err = tx.ExecContext(dbctx, "INSERT INTO tool_calls VALUES(?,?,?,?,?) ON CONFLICT(run_id,call_id) DO NOTHING", r.ID, callHash, name, hash, string(encoded)); err != nil {
			return toolError("tool_storage_error")
		}
	}
	outcome := "allowed"
	if result.Error != "" {
		outcome = result.Error
	}
	if _, err = tx.ExecContext(dbctx, "INSERT INTO tool_audit(run_id,call_id,name,argument_hash,outcome,replayed,occurred_at) VALUES(?,?,?,?,?,?,?)", r.ID, callHash, name, hash, outcome, replayed, now()); err != nil {
		return toolError("tool_storage_error")
	}
	if err = event(dbctx, tx, r.ConversationID, "tool.completed", map[string]any{"run_id": r.ID, "call_hash": callHash, "name": name, "outcome": outcome, "replayed": replayed}); err != nil {
		return toolError("tool_storage_error")
	}
	if err = tx.Commit(); err != nil {
		return toolError("tool_storage_error")
	}
	return result
}

func groupStateTool(ctx context.Context, tx *sql.Tx, r Run, raw json.RawMessage) runtime.ToolResult {
	var args struct {
		After int64 `json:"after"`
	}
	if !arguments(raw, &args) || args.After < 0 {
		return toolError("invalid_tool_arguments")
	}
	if r.GroupID == "" {
		return toolError("tool_denied")
	}
	g, err := scanGroup(tx.QueryRowContext(ctx, "SELECT "+groupColumns+" FROM groups WHERE id=?", r.GroupID))
	if err != nil {
		return toolError("tool_storage_error")
	}
	type member struct {
		Ordinal  int64  `json:"cursor"`
		ID       string `json:"agent_id"`
		Name     string `json:"name"`
		Archived bool   `json:"archived"`
	}
	rows, err := tx.QueryContext(ctx, "SELECT m.ordinal,a.id,a.name,a.archived FROM memberships m JOIN agents a ON a.id=m.agent_id WHERE m.group_id=? AND m.ordinal>? ORDER BY m.ordinal LIMIT 8", r.GroupID, args.After)
	if err != nil {
		return toolError("tool_storage_error")
	}
	members := []member{}
	next := args.After
	for rows.Next() {
		var m member
		if err = rows.Scan(&m.Ordinal, &m.ID, &m.Name, &m.Archived); err != nil {
			rows.Close()
			return toolError("tool_storage_error")
		}
		members = append(members, m)
		next = m.Ordinal
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return toolError("tool_storage_error")
	}
	var version int64
	var pending int
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(e.cursor),0) FROM events e JOIN conversations c ON c.id=e.conversation_id WHERE c.group_id=? AND e.type NOT IN ('tool.completed','run.delta')", r.GroupID).Scan(&version); err != nil {
		return toolError("tool_storage_error")
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM runs WHERE group_id=? AND status IN ('queued','running','interrupted')", r.GroupID).Scan(&pending); err != nil {
		return toolError("tool_storage_error")
	}
	return toolOutput(map[string]any{"group": g, "members": members, "next_member_cursor": next, "state_version": version, "pending_runs": pending, "conversation_id": r.ConversationID})
}
func searchMessagesTool(ctx context.Context, tx *sql.Tx, r Run, raw json.RawMessage) runtime.ToolResult {
	var args struct {
		Query string `json:"query"`
		After int64  `json:"after"`
		Limit int    `json:"limit"`
	}
	if !arguments(raw, &args) || len(args.Query) > 200 || args.After < 0 {
		return toolError("invalid_tool_arguments")
	}
	if args.Limit == 0 {
		args.Limit = 5
	}
	if args.Limit < 1 || args.Limit > 8 {
		return toolError("invalid_tool_arguments")
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+messageColumns+" FROM messages WHERE conversation_id=? AND seq>? AND (seq<=? OR (role='assistant' AND seq<=? AND NOT EXISTS(SELECT 1 FROM runs future WHERE future.session_id=? AND future.message_id=messages.id AND future.input_seq>?))) AND instr(content,?)>0 ORDER BY seq LIMIT ?", r.ConversationID, args.After, r.InputSeq, r.ContextUpperSeq, r.SessionID, r.InputSeq, args.Query, args.Limit)
	if err != nil {
		return toolError("tool_storage_error")
	}
	defer rows.Close()
	items := []map[string]any{}
	next := args.After
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return toolError("tool_storage_error")
		}
		text := []rune(m.Content)
		end := min(len(text), 256)
		items = append(items, map[string]any{"message_id": m.ID, "seq": m.Seq, "role": m.Role, "author_agent_id": m.AuthorAgentID, "preview": string(text[:end]), "truncated": end < len(text)})
		next = m.Seq
	}
	if rows.Err() != nil {
		return toolError("tool_storage_error")
	}
	return toolOutput(map[string]any{"conversation_id": r.ConversationID, "through_seq": r.ContextUpperSeq, "items": items, "next_cursor": next})
}
func readMessageTool(ctx context.Context, tx *sql.Tx, r Run, raw json.RawMessage) runtime.ToolResult {
	var args struct {
		MessageID string `json:"message_id"`
		Offset    int    `json:"offset"`
		Limit     int    `json:"limit"`
	}
	if !arguments(raw, &args) || args.MessageID == "" || args.Offset < 0 || args.Offset > 65536 {
		return toolError("invalid_tool_arguments")
	}
	if args.Limit == 0 {
		args.Limit = 1000
	}
	if args.Limit < 1 || args.Limit > 2000 {
		return toolError("invalid_tool_arguments")
	}
	m, err := scanMessage(tx.QueryRowContext(ctx, "SELECT "+messageColumns+" FROM messages WHERE id=? AND conversation_id=? AND (seq<=? OR (role='assistant' AND seq<=? AND NOT EXISTS(SELECT 1 FROM runs future WHERE future.session_id=? AND future.message_id=messages.id AND future.input_seq>?)))", args.MessageID, r.ConversationID, r.InputSeq, r.ContextUpperSeq, r.SessionID, r.InputSeq))
	if errors.Is(err, ErrNotFound) {
		return toolError("message_not_found")
	}
	if err != nil {
		return toolError("tool_storage_error")
	}
	runes := []rune(m.Content)
	start := min(args.Offset, len(runes))
	end := min(start+args.Limit, len(runes))
	return toolOutput(map[string]any{"message_id": m.ID, "conversation_id": r.ConversationID, "seq": m.Seq, "role": m.Role, "author_agent_id": m.AuthorAgentID, "content": string(runes[start:end]), "offset": start, "next_offset": end, "complete": end == len(runes)})
}

func handoffTool(ctx context.Context, tx *sql.Tx, r Run, raw json.RawMessage) runtime.ToolResult {
	var args struct {
		Target  string `json:"agent_id"`
		Content string `json:"content"`
		Key     string `json:"key"`
	}
	if !arguments(raw, &args) || strings.TrimSpace(args.Content) == "" || len(args.Content) > 8000 || !utf8.ValidString(args.Content) || args.Key == "" || len(args.Key) > 128 {
		return toolError("invalid_tool_arguments")
	}
	if r.GroupID == "" || args.Target == r.AgentID {
		return toolError("handoff_denied")
	}
	target, err := scanAgent(tx.QueryRowContext(ctx, "SELECT a.id,a.name,a.instructions,COALESCE((SELECT personality FROM agent_details WHERE agent_id=a.id),''),a.runtime,a.created_at,COALESCE(NULLIF(a.model_id,''),(SELECT model_id FROM agent_details WHERE agent_id=a.id),'') FROM agents a JOIN memberships m ON m.agent_id=a.id WHERE m.group_id=? AND a.id=? AND a.archived=0", r.GroupID, args.Target))
	if errors.Is(err, ErrNotFound) {
		return toolError("handoff_denied")
	}
	if err != nil {
		return toolError("tool_storage_error")
	}
	key := digest([]byte(args.Key))
	payload := digest([]byte(args.Target + "\n" + args.Content))
	var oldHash, messageID, runID string
	err = tx.QueryRowContext(ctx, "SELECT content_hash,message_id,target_run_id FROM handoffs WHERE source_run_id=? AND idempotency_key=?", r.ID, key).Scan(&oldHash, &messageID, &runID)
	if err == nil {
		if oldHash != payload {
			return toolError("handoff_conflict")
		}
		return toolOutput(map[string]any{"message_id": messageID, "run_id": runID, "replayed": true})
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return toolError("tool_storage_error")
	}
	if r.HandoffDepth >= 3 {
		return toolError("handoff_depth_limit")
	}
	var repeated, count, pending int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM handoffs WHERE root_message_id=? AND source_agent_id=? AND target_agent_id=?", r.RootMessageID, r.AgentID, args.Target).Scan(&repeated); err != nil {
		return toolError("tool_storage_error")
	}
	if repeated > 0 {
		return toolError("handoff_cycle_limit")
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM handoffs WHERE root_message_id=?", r.RootMessageID).Scan(&count); err != nil {
		return toolError("tool_storage_error")
	}
	if count >= 8 {
		return toolError("handoff_chain_limit")
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM runs WHERE status IN ('queued','running','interrupted')").Scan(&pending); err != nil {
		return toolError("tool_storage_error")
	}
	if pending >= 1000 {
		return toolError("queue_full")
	}
	m := Message{ID: id(), ConversationID: r.ConversationID, Role: "assistant", AuthorAgentID: r.AgentID, SourceRunID: r.ID, Content: args.Content, CreatedAt: now(), Mentions: []string{args.Target}}
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0)+1 FROM messages WHERE conversation_id=?", r.ConversationID).Scan(&m.Seq); err != nil {
		return toolError("tool_storage_error")
	}
	mentions, _ := json.Marshal(m.Mentions)
	if _, err = tx.ExecContext(ctx, "INSERT INTO messages(id,conversation_id,seq,role,content,created_at,author_agent_id,mentions,source_run_id) VALUES(?,?,?,?,?,?,?,?,?)", m.ID, m.ConversationID, m.Seq, m.Role, m.Content, m.CreatedAt, m.AuthorAgentID, string(mentions), r.ID); err != nil {
		return toolError("tool_storage_error")
	}
	session, err := ensureSession(ctx, tx, r.ConversationID, args.Target)
	if err != nil {
		return toolError("tool_storage_error")
	}
	child := Run{ID: id(), SessionID: session, ConversationID: r.ConversationID, MessageID: m.ID, AgentID: target.ID, GroupID: r.GroupID, Runtime: target.Runtime, ModelID: target.ModelID, InputSeq: m.Seq, Status: "queued", CreatedAt: now(), RootMessageID: r.RootMessageID, ParentRunID: r.ID, HandoffDepth: r.HandoffDepth + 1}
	if _, err = tx.ExecContext(ctx, `INSERT INTO runs(id,session_id,conversation_id,message_id,idempotency_key,runtime,status,input_seq,created_at,model_id,agent_id,group_id,root_message_id,parent_run_id,handoff_depth) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, child.ID, session, child.ConversationID, m.ID, "handoff:"+r.ID+":"+key, child.Runtime, child.Status, child.InputSeq, child.CreatedAt, child.ModelID, child.AgentID, child.GroupID, child.RootMessageID, r.ID, child.HandoffDepth); err != nil {
		return toolError("tool_storage_error")
	}
	if err = deliverReply(ctx, tx, r, m); err != nil {
		return toolError("tool_storage_error")
	}
	if _, err = tx.ExecContext(ctx, "UPDATE inbox SET run_id=?,acknowledged=0 WHERE session_id=? AND message_id=?", child.ID, session, m.ID); err != nil {
		return toolError("tool_storage_error")
	}
	handoffID := id()
	if _, err = tx.ExecContext(ctx, "INSERT INTO handoffs VALUES(?,?,?,?,?,?,?,?,?)", handoffID, r.RootMessageID, r.ID, r.AgentID, target.ID, key, payload, m.ID, child.ID); err != nil {
		return toolError("tool_storage_error")
	}
	if err = event(ctx, tx, r.ConversationID, "message.created", m); err != nil {
		return toolError("tool_storage_error")
	}
	if err = event(ctx, tx, r.ConversationID, "collaboration.handoff", map[string]any{"event_id": handoffID, "causation_id": r.ID, "root_message_id": r.RootMessageID, "scope": r.ConversationID, "from": r.AgentID, "to": target.ID, "type": "message_handoff", "message_id": m.ID, "run_id": child.ID, "depth": child.HandoffDepth, "version": 1}); err != nil {
		return toolError("tool_storage_error")
	}
	if err = event(ctx, tx, r.ConversationID, "run.queued", child); err != nil {
		return toolError("tool_storage_error")
	}
	return toolOutput(map[string]any{"message_id": m.ID, "run_id": child.ID, "replayed": false})
}

type ToolAudit struct {
	ID           int64  `json:"id"`
	CallHash     string `json:"call_hash"`
	Name         string `json:"name"`
	ArgumentHash string `json:"argument_hash"`
	Outcome      string `json:"outcome"`
	Replayed     bool   `json:"replayed"`
	OccurredAt   string `json:"occurred_at"`
}

func (s *Store) ToolAudit(ctx context.Context, owner, run string, after int64, limit int) ([]ToolAudit, error) {
	if _, err := s.Run(ctx, owner, run); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,call_id,name,argument_hash,outcome,replayed,occurred_at FROM tool_audit WHERE run_id=? AND id>? ORDER BY id LIMIT ?", run, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []ToolAudit{}
	for rows.Next() {
		var item ToolAudit
		if err = rows.Scan(&item.ID, &item.CallHash, &item.Name, &item.ArgumentHash, &item.Outcome, &item.Replayed, &item.OccurredAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
