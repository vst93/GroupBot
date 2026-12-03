package storage

import (
	"context"
	"database/sql"
	"errors"
)

// claimNativeExecution allocates a monotonic writer generation and inserts all
// resolved shared-resource claims in the same transaction. A claim is never
// proof of native delivery or process termination.
func claimNativeExecution(ctx context.Context, tx *sql.Tx, r *Run, cfg *NativeResourceConfig) error {
	// A missing pre-resolved configuration is an unknown identity. The resource
	// resolver turns it into the global serial fallback; it is never treated as
	// an isolated Profile by legacy callers.
	resources, err := nativeResourceKeys(ctx, tx, *r, cfg)
	if err != nil {
		return err
	}
	available, err := nativeResourcesAvailable(ctx, tx, resources)
	if err != nil {
		return err
	}
	if !available {
		return ErrNativeResourceBusy
	}
	if err = tx.QueryRowContext(ctx, `UPDATE native_sessions SET execution_fence=execution_fence+1 WHERE session_id=? AND state IN ('new','ready') RETURNING execution_fence`, r.SessionID).Scan(&r.NativeFence); err != nil {
		return mapped(err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO native_execution_claims(run_id,session_id,fence,state,created_at) VALUES(?,?,?,'open',?)`, r.ID, r.SessionID, r.NativeFence, now()); err != nil {
		return err
	}
	return insertNativeResources(ctx, tx, r.ID, resources)
}

// verifyNativeExecution fences every callback with persisted identity and the
// exact still-open writer claim. Caller-provided runtime/status alone is not
// authority. Cancellation may finish resource checks but cannot publish output.
func verifyNativeExecution(ctx context.Context, tx *sql.Tx, r Run, finishing bool) (status, delivery string, err error) {
	if r.Runtime != "pi-native" || r.NativeFence < 1 {
		return "", "", ErrInactive
	}
	err = tx.QueryRowContext(ctx, `SELECT r.status,d.state FROM runs r
 JOIN native_deliveries d ON d.run_id=r.id
 JOIN native_execution_claims x ON x.run_id=r.id AND x.session_id=r.session_id
 JOIN native_sessions n ON n.session_id=r.session_id AND n.execution_fence=x.fence
 WHERE r.id=? AND r.session_id=? AND r.agent_id=? AND r.conversation_id=? AND r.message_id=? AND COALESCE(r.group_id,'')=? AND r.runtime='pi-native'
 AND x.fence=? AND x.state='open'`, r.ID, r.SessionID, r.AgentID, r.ConversationID, r.MessageID, r.GroupID, r.NativeFence).Scan(&status, &delivery)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrInactive
	}
	if err != nil {
		return "", "", err
	}
	if status != "running" && !(finishing && (status == "cancelled" || status == "interrupted")) {
		return "", "", ErrInactive
	}
	return status, delivery, nil
}

// nativeRun is used by legacy mutation paths. The durable runtime, not a copied
// Run struct, decides whether the old Assembler/Finish APIs may touch this run.
func nativeRun(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, r Run) (bool, error) {
	var runtime string
	err := q.QueryRowContext(ctx, "SELECT runtime FROM runs WHERE id=?", r.ID).Scan(&runtime)
	return runtime == "pi-native" || r.Runtime == "pi-native", mapped(err)
}
