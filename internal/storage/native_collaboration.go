package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"groupbot/internal/runtime"
)

var nativeOperationID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

type NativeCollaborationAudit struct {
	Cursor      int64  `json:"cursor"`
	RunID       string `json:"run_id"`
	OperationID string `json:"operation_id"`
	AgentID     string `json:"agent_id"`
	Operation   string `json:"operation"`
	Outcome     string `json:"outcome"`
	OccurredAt  string `json:"occurred_at"`
}

// NativeCollaborationAudits returns only owner-visible audit metadata. The
// tool response and request hash are intentionally not exposed in this ledger.
func (s *Store) NativeCollaborationAudits(ctx context.Context, owner, groupID string, after int64, limit int) ([]NativeCollaborationAudit, bool, error) {
	if !s.nativeDevelopment || after < 0 || limit < 1 || limit > 199 {
		return nil, false, ErrConflict
	}
	if _, err := s.Group(ctx, owner, groupID); err != nil {
		return nil, false, err
	}
	var native bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM native_groups WHERE group_id=?)", groupID).Scan(&native); err != nil {
		return nil, false, err
	}
	if !native {
		return nil, false, ErrConflict
	}
	rows, err := s.db.QueryContext(ctx, `SELECT rowid,run_id,operation_id,agent_id,operation,outcome,occurred_at FROM native_collaboration_audit WHERE group_id=? AND rowid>? ORDER BY rowid LIMIT ?`, groupID, after, limit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := []NativeCollaborationAudit{}
	for rows.Next() {
		var item NativeCollaborationAudit
		if err = rows.Scan(&item.Cursor, &item.RunID, &item.OperationID, &item.AgentID, &item.Operation, &item.Outcome, &item.OccurredAt); err != nil {
			return nil, false, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	return items, hasMore, nil
}

func recordNativeMemoryExposure(ctx context.Context, tx *sql.Tx, sessionID string, body json.RawMessage) error {
	var decoded struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
		Items    []struct {
			MemoryID string `json:"memory_id"`
			Revision int64  `json:"revision"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return err
	}
	if decoded.ID != "" && decoded.Revision > 0 {
		decoded.Items = append(decoded.Items, struct {
			MemoryID string `json:"memory_id"`
			Revision int64  `json:"revision"`
		}{decoded.ID, decoded.Revision})
	}
	for _, item := range decoded.Items {
		if item.MemoryID == "" || item.Revision < 1 {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO native_session_memories(session_id,memory_id,revision,exposed_at) VALUES(?,?,?,?)", sessionID, item.MemoryID, item.Revision, now()); err != nil {
			return err
		}
	}
	return nil
}

// nativeMemoryArgumentLimit bounds each operation separately. A propose carries
// record content, so it needs more room than a search or a read.
func nativeMemoryArgumentLimit(operation string) int {
	if operation == "memory_propose" {
		return 20 * 1024
	}
	return 4096
}

func (s *Store) NativeMemoryQuery(ctx context.Context, runID, sessionID, agentID string, fence int64, operation, operationID string, arguments json.RawMessage) (json.RawMessage, error) {
	if !s.nativeDevelopment || !nativeOperationID.MatchString(operationID) || len(arguments) > nativeMemoryArgumentLimit(operation) {
		return nil, ErrConflict
	}
	r := Run{ID: runID, SessionID: sessionID, AgentID: agentID, Runtime: "pi-native", NativeFence: fence}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// input_seq/context_upper_seq are required so a proposed memory can cite the
	// current user message as its source without trusting model-supplied ids.
	if err = tx.QueryRowContext(ctx, `SELECT conversation_id,message_id,COALESCE(group_id,''),input_seq,context_upper_seq FROM runs WHERE id=? AND session_id=? AND agent_id=?`, runID, sessionID, agentID).Scan(&r.ConversationID, &r.MessageID, &r.GroupID, &r.InputSeq, &r.ContextUpperSeq); err != nil {
		return nil, ErrInactive
	}
	r.NativeFence = fence
	if _, _, err = verifyNativeExecution(ctx, tx, r, false); err != nil {
		return nil, ErrInactive
	}
	var reused int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM native_memory_tool_audit WHERE run_id=? AND operation_id=?", runID, operationID).Scan(&reused); err != nil {
		return nil, err
	}
	if reused != 0 {
		return nil, ErrConflict
	}
	var result runtime.ToolResult
	switch operation {
	case "memory_search":
		result = memorySearchTool(ctx, tx, r, arguments)
	case "memory_read":
		result = memoryReadTool(ctx, tx, r, arguments)
	case "memory_propose":
		result = memoryProposeTool(ctx, tx, r, arguments)
	default:
		result = toolError("operation_not_authorized")
	}
	outcome := "succeeded"
	body := result.Output
	if result.Error != "" {
		outcome = "denied"
		body, _ = json.Marshal(map[string]string{"error": result.Error})
	}
	if result.Error == "" {
		if err = recordNativeMemoryExposure(ctx, tx, sessionID, body); err != nil {
			return nil, err
		}
	}
	requestHash := sha256.Sum256(append(append([]byte(operation), 0), arguments...))
	resultHash := sha256.Sum256(body)
	if _, err = tx.ExecContext(ctx, `INSERT INTO native_memory_tool_audit(run_id,operation_id,session_id,agent_id,operation,request_hash,outcome,result_hash,occurred_at) VALUES(?,?,?,?,?,?,?,?,?)`, runID, operationID, sessionID, agentID, operation, hex.EncodeToString(requestHash[:]), outcome, hex.EncodeToString(resultHash[:]), now()); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return body, nil
}

func (s *Store) NativeCollaborationQuery(ctx context.Context, runID, sessionID, agentID, groupID string, fence int64, operation, operationID string) (json.RawMessage, error) {
	return s.NativeCollaboration(ctx, runID, sessionID, agentID, groupID, fence, operation, operationID, json.RawMessage(`{}`))
}

// NativeCollaboration commits effects, result and audit together. The identity
// is supplied by the scoped capability, never by model arguments.
func (s *Store) NativeCollaboration(ctx context.Context, runID, sessionID, agentID, groupID string, fence int64, operation, operationID string, raw json.RawMessage) (json.RawMessage, error) {
	if !s.nativeDevelopment || groupID == "" || !nativeOperationID.MatchString(operationID) || len(raw) > 16*1024 || len(operation) > 80 {
		return nil, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs r WHERE id=?", runID))
	if err != nil || r.SessionID != sessionID || r.AgentID != agentID || r.GroupID != groupID {
		return nil, ErrInactive
	}
	r.NativeFence = fence
	if _, _, err = verifyNativeExecution(ctx, tx, r, false); err != nil {
		return nil, ErrInactive
	}
	var active int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM runs r JOIN native_execution_claims c ON c.run_id=r.id AND c.state='open' AND c.fence=? JOIN sessions s ON s.id=r.session_id JOIN native_groups ng ON ng.group_id=r.group_id JOIN memberships m ON m.group_id=r.group_id AND m.agent_id=r.agent_id JOIN agents a ON a.id=r.agent_id AND a.archived=0 WHERE r.id=? AND r.session_id=? AND r.agent_id=? AND r.group_id=? AND r.runtime='pi-native' AND r.status='running' AND s.agent_id=r.agent_id`, fence, runID, sessionID, agentID, groupID).Scan(&active)
	if err != nil {
		return nil, ErrInactive
	}
	var decoded map[string]any
	if json.Unmarshal(raw, &decoded) != nil || decoded == nil {
		return nil, ErrConflict
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		return nil, err
	}
	// Preserve hashes for the existing zero-argument query receipts.
	requestBytes := []byte(operation)
	if string(canonical) != "{}" {
		requestBytes = append(append(requestBytes, 0), canonical...)
	}
	requestHashBytes := sha256.Sum256(requestBytes)
	requestHash := hex.EncodeToString(requestHashBytes[:])
	var existingHash, outcome, response string
	err = tx.QueryRowContext(ctx, `SELECT request_hash,outcome,response_json FROM native_collaboration_audit WHERE run_id=? AND operation_id=?`, runID, operationID).Scan(&existingHash, &outcome, &response)
	if err == nil {
		if existingHash != requestHash {
			return nil, ErrConflict
		}
		return json.RawMessage(response), nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	var attempts int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM native_collaboration_audit WHERE run_id=?", runID).Scan(&attempts); err != nil {
		return nil, err
	}
	if attempts >= runtime.MaxToolCalls {
		return nil, ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "SAVEPOINT native_tool"); err != nil {
		return nil, err
	}
	var body any
	outcome = "succeeded"
	switch operation {
	case "get_checkpoint":
		if string(canonical) != "{}" {
			outcome = "refused"
			body = map[string]string{"error": "invalid_tool_arguments"}
			break
		}
		result := checkpointTool(ctx, tx, r, canonical)
		if result.Error != "" {
			outcome = "refused"
			body = map[string]string{"error": result.Error}
		} else {
			if err = json.Unmarshal(result.Output, &body); err != nil {
				return nil, err
			}
		}
	case "get_blackboard":
		if string(canonical) != "{}" {
			outcome = "refused"
			body = map[string]string{"error": "invalid_tool_arguments"}
			break
		}
		result := blackboardTool(ctx, tx, r, canonical)
		if result.Error != "" {
			outcome = "refused"
			body = map[string]string{"error": result.Error}
		} else {
			if err = json.Unmarshal(result.Output, &body); err != nil {
				return nil, err
			}
		}
	case "propose_checkpoint":
		result := checkpointProposalTool(ctx, tx, r, canonical)
		if result.Error != "" {
			outcome = "refused"
			body = map[string]string{"error": result.Error}
		} else {
			if err = json.Unmarshal(result.Output, &body); err != nil {
				return nil, err
			}
		}
	case "request_reflection":
		if string(canonical) != "{}" {
			outcome = "refused"
			body = map[string]string{"error": "invalid_tool_arguments"}
			break
		}
		var owner string
		if err = tx.QueryRowContext(ctx, "SELECT owner_id FROM groups WHERE id=?", groupID).Scan(&owner); err != nil {
			return nil, err
		}
		reflection, enqueueErr := enqueueReflectionTx(ctx, tx, owner, groupID, "", r.ID, "owner.requested", "native-reflection/"+r.ID+"/"+operationID)
		if enqueueErr != nil {
			outcome = "refused"
			body = map[string]string{"error": mapToolError(enqueueErr)}
		} else {
			body = map[string]any{"reflection": reflection}
		}
	case "get_charter", "discover_capabilities", "propose_organization_change", "request_cross_group", "offer_result":
		var toolError string
		body, toolError = p2NativeTool(ctx, tx, r, operation, operationID, canonical)
		if toolError != "" {
			outcome = "refused"
			body = map[string]string{"error": toolError}
		}
	case "schedule_task":
		// An Agent may schedule recurring work only inside the Group it is
		// currently running in, and only attributed to that Agent.
		scheduled, scheduleErr := scheduleTaskTool(ctx, tx, r, groupID, operationID, canonical)
		if scheduleErr != "" {
			outcome = "refused"
			body = map[string]string{"error": scheduleErr}
		} else {
			body = scheduled
		}
	case "list_members":
		if string(canonical) != "{}" {
			outcome = "refused"
			body = map[string]string{"error": "invalid_tool_arguments"}
			break
		}
		rows, queryErr := tx.QueryContext(ctx, `SELECT a.id,a.name FROM memberships m JOIN agents a ON a.id=m.agent_id WHERE m.group_id=? AND a.archived=0 ORDER BY m.ordinal`, groupID)
		if queryErr != nil {
			return nil, queryErr
		}
		type member struct {
			AgentID string `json:"agent_id"`
			Name    string `json:"name"`
		}
		members := []member{}
		for rows.Next() {
			var item member
			if err = rows.Scan(&item.AgentID, &item.Name); err != nil {
				rows.Close()
				return nil, err
			}
			members = append(members, item)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		body = map[string]any{"items": members}
	case "get_group_state":
		if string(canonical) != "{}" {
			outcome = "refused"
			body = map[string]string{"error": "invalid_tool_arguments"}
			break
		}
		var name, state string
		if err = tx.QueryRowContext(ctx, `SELECT name,execution_state FROM groups WHERE id=?`, groupID).Scan(&name, &state); err != nil {
			return nil, mapped(err)
		}
		body = map[string]string{"group_id": groupID, "name": name, "execution_state": state}
	default:
		result := s.nativeTaskTool(ctx, tx, r, operation, canonical)
		body = result.Output
		if result.Error != "" {
			outcome = "refused"
			body = map[string]string{"error": result.Error}
		}
	}
	if outcome == "refused" {
		if _, err = tx.ExecContext(ctx, "ROLLBACK TO native_tool"); err != nil {
			return nil, err
		}
	}
	if _, err = tx.ExecContext(ctx, "RELEASE native_tool"); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO native_collaboration_audit(run_id,operation_id,group_id,agent_id,operation,request_hash,outcome,response_json,occurred_at) VALUES(?,?,?,?,?,?,?,?,?)`, runID, operationID, groupID, agentID, operation, requestHash, outcome, string(encoded), now()); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return encoded, nil
}

// NativeAgentDirectory is the read-only organizational view available to an
// Agent regardless of conversation scope. A private chat has no group, so the
// model still needs a way to answer "who is in my groups".
type NativeAgentDirectory struct {
	AgentID   string
	AgentName string
	Groups    []NativeDirectoryGroup
}

type NativeDirectoryGroup struct {
	ID            string
	Name          string
	LeaderID      string
	ExecutionMode string
	Native        bool
	Members       []Member
}

// NativeDirectory returns the Agent's own groups and their members. It is bound
// to the capability's Agent, never to caller-supplied identity.
func (s *Store) NativeDirectory(ctx context.Context, owner, agent string) (NativeAgentDirectory, error) {
	out := NativeAgentDirectory{AgentID: agent}
	if !s.nativeDevelopment {
		return out, ErrConflict
	}
	if err := s.db.QueryRowContext(ctx, "SELECT name FROM agents WHERE id=? AND owner_id=? AND archived=0", agent, owner).Scan(&out.AgentName); err != nil {
		return out, mapped(err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT g.id,g.name,COALESCE(g.leader_id,''),COALESCE(g.execution_state,'idle'),EXISTS(SELECT 1 FROM native_groups ng WHERE ng.group_id=g.id)
		FROM memberships m JOIN groups g ON g.id=m.group_id JOIN agents a ON a.id=m.agent_id
		WHERE m.agent_id=? AND a.owner_id=? AND a.archived=0
		  AND NOT EXISTS (SELECT 1 FROM resource_archives ar WHERE ar.resource_type='group' AND ar.resource_id=g.id)
		ORDER BY g.created_at,g.id`, agent, owner)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var item NativeDirectoryGroup
		var native int
		if err = rows.Scan(&item.ID, &item.Name, &item.LeaderID, &item.ExecutionMode, &native); err != nil {
			return out, err
		}
		item.Native = native == 1
		out.Groups = append(out.Groups, item)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	// Members are read per group after the outer cursor is closed: SQLite allows
	// one active statement per connection.
	for i := range out.Groups {
		members, memberErr := s.Members(ctx, owner, out.Groups[i].ID)
		if memberErr != nil {
			return out, memberErr
		}
		out.Groups[i].Members = members
	}
	return out, nil
}

// scheduleTaskTool lets the model create a recurring instruction for its own
// Group. Bounds and attribution match the Owner path; the only differences are
// that the Agent and Group come from the Run rather than the request, so the
// model cannot schedule work elsewhere or on another Agent's behalf.
func scheduleTaskTool(ctx context.Context, tx *sql.Tx, r Run, groupID, operationID string, raw json.RawMessage) (map[string]any, string) {
	// The owner comes from the Run, never from model arguments.
	var owner string
	if err := tx.QueryRowContext(ctx, "SELECT c.owner_id FROM runs r JOIN conversations c ON c.id=r.conversation_id WHERE r.id=?", r.ID).Scan(&owner); err != nil {
		return nil, mapToolError(err)
	}
	var args struct {
		Name            string `json:"name"`
		Prompt          string `json:"prompt"`
		IntervalMinutes int    `json:"interval_minutes"`
		GoalID          string `json:"goal_id"`
		TaskID          string `json:"task_id"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, "invalid_tool_arguments"
	}
	if strings.TrimSpace(args.Name) == "" || strings.TrimSpace(args.Prompt) == "" {
		return nil, "invalid_tool_arguments"
	}
	if args.IntervalMinutes < MinScheduleIntervalMinutes || args.IntervalMinutes > MaxScheduleIntervalMinutes {
		return nil, "invalid_interval"
	}
	// The Group must still be running; a paused Group must not gain new work.
	var state string
	if err := tx.QueryRowContext(ctx, "SELECT execution_state FROM groups WHERE id=? AND owner_id=?", groupID, owner).Scan(&state); err != nil {
		return nil, mapToolError(err)
	}
	if state != "running" {
		return nil, "group_not_running"
	}
	// A native Group needs the autonomy switch plus Goal/Task attribution before
	// its own background work can be queued.
	native, err := nativeGroup(ctx, tx, groupID)
	if err != nil {
		return nil, mapToolError(err)
	}
	if native {
		enabled, err := nativeAutonomyEnabled(ctx, tx, groupID)
		if err != nil {
			return nil, mapToolError(err)
		}
		if !enabled {
			return nil, "native_autonomy_disabled"
		}
		if args.GoalID == "" && args.TaskID == "" {
			return nil, "attribution_required"
		}
	}
	stamp := now()
	id := id()
	next := time.Now().UTC().Add(time.Duration(args.IntervalMinutes) * time.Minute).Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `INSERT INTO scheduled_tasks(id,owner_id,name,scope,group_id,agent_id,goal_id,task_id,prompt,interval_minutes,enabled,revision,next_run_at,last_run_at,created_by,created_at,updated_at)
		VALUES(?,?,?,'group',?,?,?,?,?,?,1,1,?,'',?,?,?)`,
		id, owner, strings.TrimSpace(args.Name), groupID, r.AgentID, args.GoalID, args.TaskID, args.Prompt, args.IntervalMinutes, next, r.AgentID, stamp, stamp); err != nil {
		return nil, mapToolError(err)
	}
	return map[string]any{
		"scheduled_id":     id,
		"name":             strings.TrimSpace(args.Name),
		"interval_minutes": args.IntervalMinutes,
		"next_run_at":      next,
		"created_by":       r.AgentID,
		"operation_id":     operationID,
	}, ""
}
