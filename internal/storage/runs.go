package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"groupbot/internal/runtime"
	"strings"
)

const runColumns = "r.id,r.session_id,r.conversation_id,r.message_id,r.runtime,r.status,r.input_seq,r.context_upper_seq,r.error_code,r.created_at,r.finished_at,r.model_id"

func scanRun(row interface{ Scan(...any) error }) (Run, error) {
	var r Run
	err := row.Scan(&r.ID, &r.SessionID, &r.ConversationID, &r.MessageID, &r.Runtime, &r.Status, &r.InputSeq, &r.ContextUpperSeq, &r.ErrorCode, &r.CreatedAt, &r.FinishedAt, &r.ModelID)
	return r, mapped(err)
}

func (s *Store) Send(ctx context.Context, owner, conversation, key, content string) (Message, Run, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Message{}, Run{}, false, err
	}
	defer tx.Rollback()
	var session, runtime, modelID string
	var archived bool
	err = tx.QueryRowContext(ctx, "SELECT s.id,a.runtime,a.archived,a.model_id FROM conversations c JOIN sessions s ON s.conversation_id=c.id JOIN agents a ON a.id=c.agent_id WHERE c.id=? AND c.owner_id=?", conversation, owner).Scan(&session, &runtime, &archived, &modelID)
	if err != nil {
		return Message{}, Run{}, false, mapped(err)
	}
	r, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs r WHERE conversation_id=? AND idempotency_key=?", conversation, key))
	if err == nil {
		m, err := scanMessage(tx.QueryRowContext(ctx, "SELECT id,conversation_id,seq,role,content,created_at FROM messages WHERE id=?", r.MessageID))
		if err != nil {
			return m, r, false, err
		}
		if m.Content != content {
			return m, r, false, ErrConflict
		}
		return m, r, true, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Message{}, Run{}, false, err
	}
	if archived {
		return Message{}, Run{}, false, ErrConflict
	}
	var pending int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM runs WHERE status IN ('queued','running','interrupted')").Scan(&pending); err != nil {
		return Message{}, Run{}, false, err
	}
	if pending >= 1000 {
		return Message{}, Run{}, false, ErrQueueFull
	}
	m := Message{ID: id(), ConversationID: conversation, Role: "user", Content: content, CreatedAt: now()}
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0)+1 FROM messages WHERE conversation_id=?", conversation).Scan(&m.Seq); err != nil {
		return m, Run{}, false, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO messages VALUES(?,?,?,?,?,?)", m.ID, conversation, m.Seq, m.Role, m.Content, m.CreatedAt); err != nil {
		return m, Run{}, false, err
	}
	r = Run{ModelID: modelID, ID: id(), SessionID: session, ConversationID: conversation, MessageID: m.ID, Runtime: runtime, Status: "queued", InputSeq: m.Seq, CreatedAt: now()}
	if _, err = tx.ExecContext(ctx, "INSERT INTO runs(id,session_id,conversation_id,message_id,idempotency_key,runtime,status,input_seq,created_at,model_id) VALUES(?,?,?,?,?,?,?,?,?,?)", r.ID, session, conversation, m.ID, key, runtime, r.Status, r.InputSeq, r.CreatedAt, r.ModelID); err != nil {
		return m, r, false, err
	}
	if err = event(ctx, tx, conversation, "message.created", m); err != nil {
		return m, r, false, err
	}
	if err = event(ctx, tx, conversation, "run.queued", r); err != nil {
		return m, r, false, err
	}
	return m, r, false, tx.Commit()
}
func (s *Store) Run(ctx context.Context, owner, runID string) (Run, error) {
	return scanRun(s.db.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs r JOIN conversations c ON c.id=r.conversation_id WHERE r.id=? AND c.owner_id=?", runID, owner))
}

// Claim is a durable queue claim. A partial unique index independently prevents two active runs.
func (s *Store) Claim(ctx context.Context, blockedSessions ...string) (Run, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback()
	query := "SELECT " + runColumns + " FROM runs r WHERE status='queued' AND NOT EXISTS (SELECT 1 FROM runs active WHERE active.session_id=r.session_id AND active.status IN ('running','interrupted')) AND NOT EXISTS (SELECT 1 FROM runs earlier WHERE earlier.session_id=r.session_id AND earlier.status='queued' AND earlier.input_seq<r.input_seq)"
	args := []any{}
	if len(blockedSessions) > 0 {
		query += " AND r.session_id NOT IN (" + strings.TrimSuffix(strings.Repeat("?,", len(blockedSessions)), ",") + ")"
		for _, session := range blockedSessions {
			args = append(args, session)
		}
	}
	query += " ORDER BY r.created_at,r.input_seq,r.id LIMIT 1"
	r, err := scanRun(tx.QueryRowContext(ctx, query, args...))
	if err != nil {
		return r, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM messages WHERE conversation_id=?", r.ConversationID).Scan(&r.ContextUpperSeq); err != nil {
		return r, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE runs SET status='running',context_upper_seq=? WHERE id=? AND status='queued'", r.ContextUpperSeq, r.ID); err != nil {
		return r, err
	}
	r.Status = "running"
	if err = event(ctx, tx, r.ConversationID, "run.started", r); err != nil {
		return r, err
	}
	return r, tx.Commit()
}

type Input struct {
	LastCommittedRunID string
	Agent              Agent
	Current            Message
	History            []Message
	HistoryCount       int
}

func (s *Store) Input(ctx context.Context, r Run) (Input, error) {
	var in Input
	a, err := scanAgent(s.db.QueryRowContext(ctx, "SELECT a.id,a.name,a.instructions,a.runtime,a.created_at,a.model_id FROM agents a JOIN sessions s ON s.agent_id=a.id WHERE s.id=?", r.SessionID))
	if err != nil {
		return in, err
	}
	in.Agent = a
	if err = s.db.QueryRowContext(ctx, "SELECT last_run_id FROM sessions WHERE id=?", r.SessionID).Scan(&in.LastCommittedRunID); err != nil {
		return in, err
	}
	in.Current, err = scanMessage(s.db.QueryRowContext(ctx, "SELECT id,conversation_id,seq,role,content,created_at FROM messages WHERE id=?", r.MessageID))
	if err != nil {
		return in, err
	}
	// Queued user turns are not injected early. Previously completed assistant replies
	// may have a later message seq than this turn's user message, so include them up to the claim boundary.
	const predicate = "conversation_id=? AND (seq<? OR (role='assistant' AND seq<=?))"
	if err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM messages WHERE "+predicate, r.ConversationID, r.InputSeq, r.ContextUpperSeq).Scan(&in.HistoryCount); err != nil {
		return in, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,conversation_id,seq,role,content,created_at FROM messages WHERE "+predicate+" ORDER BY seq DESC LIMIT 100", r.ConversationID, r.InputSeq, r.ContextUpperSeq)
	if err != nil {
		return in, err
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return in, err
		}
		in.History = append(in.History, m)
	}
	return in, rows.Err()
}

func (s *Store) PrepareContext(ctx context.Context, r Run, bytes, omitted int) error {
	result, err := s.db.ExecContext(ctx, "INSERT INTO context_batches(run_id,session_id,generation,through_seq,input_bytes,omitted_messages,status) SELECT r.id,s.id,s.generation,r.context_upper_seq,?,?,'prepared' FROM runs r JOIN sessions s ON s.id=r.session_id WHERE r.id=? AND r.status='running'", bytes, omitted, r.ID)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return ErrInactive
	}
	return nil
}
func (s *Store) Delta(ctx context.Context, r Run, text string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	if err = tx.QueryRowContext(ctx, "SELECT status FROM runs WHERE id=?", r.ID).Scan(&status); err != nil {
		return err
	}
	if status != "running" {
		return ErrInactive
	}
	if err = event(ctx, tx, r.ConversationID, "run.delta", map[string]any{"run_id": r.ID, "text": text}); err != nil {
		return err
	}
	return tx.Commit()
}

// Finish commits the final message, usage, context acknowledgement and final event together.
func (s *Store) Finish(ctx context.Context, r Run, output runtime.Result, inputBytes int) error {
	text := output.Text
	if r.Runtime == "pi" && (output.Receipt == nil || output.Receipt.RunID != r.ID || output.Receipt.SessionID != r.SessionID) {
		return ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	finished := now()
	result, err := tx.ExecContext(ctx, "UPDATE runs SET status='completed',finished_at=? WHERE id=? AND status='running'", finished, r.ID)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return ErrInactive
	}
	m := Message{ID: id(), ConversationID: r.ConversationID, Role: "assistant", Content: text, CreatedAt: finished}
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0)+1 FROM messages WHERE conversation_id=?", r.ConversationID).Scan(&m.Seq); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO messages VALUES(?,?,?,?,?,?)", m.ID, m.ConversationID, m.Seq, m.Role, m.Content, m.CreatedAt); err != nil {
		return err
	}
	if err = writeUsage(ctx, tx, r, output, inputBytes); err != nil {
		return err
	}
	receipt, _ := json.Marshal(output.Receipt)
	if _, err = tx.ExecContext(ctx, "UPDATE context_batches SET status='committed',runtime_receipt=? WHERE run_id=?", string(receipt), r.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE sessions SET committed_seq=MAX(committed_seq,?),last_run_id=? WHERE id=?", r.InputSeq, r.ID, r.SessionID); err != nil {
		return err
	}
	if err = event(ctx, tx, m.ConversationID, "message.created", m); err != nil {
		return err
	}
	r.Status = "completed"
	r.FinishedAt = &finished
	if err = event(ctx, tx, r.ConversationID, "run.completed", r); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Fail(ctx context.Context, r Run, code string) error {
	return s.fail(ctx, r, code, "failed")
}
func (s *Store) Interrupt(ctx context.Context, r Run, code string) error {
	return s.fail(ctx, r, code, "interrupted")
}
func (s *Store) fail(ctx context.Context, r Run, code, status string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	finished := now()
	result, err := tx.ExecContext(ctx, "UPDATE runs SET status=?,error_code=?,finished_at=? WHERE id=? AND status='running'", status, code, finished, r.ID)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return ErrInactive
	}
	r.Status = status
	r.ErrorCode = &code
	r.FinishedAt = &finished
	if err = event(ctx, tx, r.ConversationID, "run."+status, r); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Cancel(ctx context.Context, owner, runID string) (Run, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback()
	r, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs r JOIN conversations c ON c.id=r.conversation_id WHERE r.id=? AND c.owner_id=?", runID, owner))
	if err != nil {
		return r, err
	}
	if r.Status == "cancelled" {
		return r, nil
	}
	if r.Status != "queued" && r.Status != "running" && r.Status != "interrupted" {
		return r, ErrConflict
	}
	finished := now()
	r.Status = "cancelled"
	r.FinishedAt = &finished
	if _, err = tx.ExecContext(ctx, "UPDATE runs SET status='cancelled',finished_at=? WHERE id=?", finished, r.ID); err != nil {
		return r, err
	}
	if err = event(ctx, tx, r.ConversationID, "run.cancelled", r); err != nil {
		return r, err
	}
	return r, tx.Commit()
}

// Recover never replays an execution with an unknown outcome. Queued work is untouched.
// Store's OS lock ensures another live server cannot have its runs interrupted here.
func (s *Store) Recover(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT "+runColumns+" FROM runs r WHERE status='running'")
	if err != nil {
		return err
	}
	runs := []Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			rows.Close()
			return err
		}
		runs = append(runs, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, r := range runs {
		code := "recovery_required"
		r.Status = "interrupted"
		r.ErrorCode = &code
		if _, err = tx.ExecContext(ctx, "UPDATE runs SET status='interrupted',error_code=? WHERE id=?", code, r.ID); err != nil {
			return err
		}
		if err = event(ctx, tx, r.ConversationID, "run.interrupted", r); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *Store) Usage(ctx context.Context, owner, runID string) (Usage, error) {
	if _, err := s.Run(ctx, owner, runID); err != nil {
		return Usage{}, err
	}
	var u Usage
	err := s.db.QueryRowContext(ctx, "SELECT run_id,source,input_bytes,output_bytes,input_tokens,output_tokens,cost_usd,provider,model,api,network_attempts,cached_input_tokens,cache_write_tokens FROM usage_records WHERE run_id=?", runID).Scan(&u.RunID, &u.Source, &u.InputBytes, &u.OutputBytes, &u.InputTokens, &u.OutputTokens, &u.CostUSD, &u.Provider, &u.Model, &u.API, &u.NetworkAttempts, &u.CachedInputTokens, &u.CacheWriteTokens)
	return u, mapped(err)
}

func writeUsage(ctx context.Context, tx *sql.Tx, r Run, result runtime.Result, inputBytes int) error {
	u := result.Usage
	_, err := tx.ExecContext(ctx, `INSERT INTO usage_records(run_id,source,input_bytes,output_bytes,input_tokens,output_tokens,cost_usd,provider,model,api,network_attempts,cached_input_tokens,cache_write_tokens) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(run_id) DO UPDATE SET source=excluded.source,input_bytes=excluded.input_bytes,output_bytes=excluded.output_bytes,input_tokens=excluded.input_tokens,output_tokens=excluded.output_tokens,cost_usd=excluded.cost_usd,provider=excluded.provider,model=excluded.model,api=excluded.api,network_attempts=excluded.network_attempts,cached_input_tokens=excluded.cached_input_tokens,cache_write_tokens=excluded.cache_write_tokens`, r.ID, u.Source, inputBytes, len(result.Text), u.InputTokens, u.OutputTokens, u.CostUSD, u.Provider, u.Model, u.API, u.NetworkAttempts, u.CachedInputTokens, u.CacheWriteTokens)
	return err
}

// Failed/cancelled attempts can still report usage. This never changes their status or cursor.
func (s *Store) RecordUsage(ctx context.Context, r Run, result runtime.Result, inputBytes int) error {
	if result.Usage.Source == "" {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = writeUsage(ctx, tx, r, result, inputBytes); err != nil {
		return err
	}
	return tx.Commit()
}
