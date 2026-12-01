package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
)

var nativeOperationID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

// NativeCollaborationQuery is a read-only, group-scoped capability endpoint.
// The audit row and its deterministic result are committed atomically so a
// retry with the same operation ID cannot repeat or widen the operation.
func (s *Store) NativeCollaborationQuery(ctx context.Context, runID, sessionID, agentID, groupID string, fence int64, operation, operationID string) (json.RawMessage, error) {
	if !s.nativeDevelopment || groupID == "" || !nativeOperationID.MatchString(operationID) {
		return nil, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var active int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM runs r JOIN native_execution_claims c ON c.run_id=r.id AND c.state='open' AND c.fence=? JOIN sessions s ON s.id=r.session_id JOIN native_groups ng ON ng.group_id=r.group_id JOIN memberships m ON m.group_id=r.group_id AND m.agent_id=r.agent_id WHERE r.id=? AND r.session_id=? AND r.agent_id=? AND r.group_id=? AND r.runtime='pi-native' AND r.status='running' AND s.agent_id=r.agent_id`, fence, runID, sessionID, agentID, groupID).Scan(&active)
	if err != nil {
		return nil, ErrInactive
	}
	requestHashBytes := sha256.Sum256([]byte(operation))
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
	var body any
	outcome = "succeeded"
	switch operation {
	case "list_members":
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
		var name, state string
		if err = tx.QueryRowContext(ctx, `SELECT name,execution_state FROM groups WHERE id=?`, groupID).Scan(&name, &state); err != nil {
			return nil, mapped(err)
		}
		body = map[string]string{"group_id": groupID, "name": name, "execution_state": state}
	default:
		outcome = "refused"
		body = map[string]string{"error": "operation_not_authorized", "message": "This collaboration operation is not enabled for this execution."}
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
