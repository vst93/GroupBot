package storage

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"

	"groupbot/internal/runtime"
)

const runColumns = "r.id,r.session_id,r.conversation_id,r.message_id,r.runtime,r.status,r.input_seq,r.context_upper_seq,r.error_code,r.created_at,r.finished_at,r.model_id,r.agent_id,COALESCE(r.group_id,''),COALESCE(r.root_message_id,r.message_id),COALESCE(r.parent_run_id,''),r.handoff_depth"

func scanRun(row interface{ Scan(...any) error }) (Run, error) {
	var r Run
	err := row.Scan(&r.ID, &r.SessionID, &r.ConversationID, &r.MessageID, &r.Runtime, &r.Status, &r.InputSeq, &r.ContextUpperSeq, &r.ErrorCode, &r.CreatedAt, &r.FinishedAt, &r.ModelID, &r.AgentID, &r.GroupID, &r.RootMessageID, &r.ParentRunID, &r.HandoffDepth)
	return r, mapped(err)
}

// Send preserves the private-chat convenience API; group callers use SendMessage.
func (s *Store) Send(ctx context.Context, owner, conversation, key, content string) (Message, Run, bool, error) {
	m, runs, replayed, err := s.SendMessage(ctx, owner, conversation, key, content, nil)
	var r Run
	if len(runs) > 0 {
		r = runs[0]
	}
	return m, r, replayed, err
}
func (s *Store) Run(ctx context.Context, owner, runID string) (Run, error) {
	r, err := scanRun(s.db.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs r JOIN conversations c ON c.id=r.conversation_id WHERE r.id=? AND c.owner_id=?", runID, owner))
	if err == nil && r.Runtime == "pi-native" {
		err = s.db.QueryRowContext(ctx, "SELECT COALESCE((SELECT fence FROM native_execution_claims WHERE run_id=?),0)", r.ID).Scan(&r.NativeFence)
	}
	return r, err
}

// Claim is a durable queue claim. A partial unique index independently prevents two active runs.
type ClaimLimits struct {
	Sessions, Agents, Groups []string
	Native                   bool
	NativeResources          *NativeResourceConfig
}

func (s *Store) Claim(ctx context.Context, blockedSessions ...string) (Run, error) {
	return s.ClaimAvailable(ctx, ClaimLimits{Sessions: blockedSessions})
}
func (s *Store) ClaimAvailable(ctx context.Context, limits ClaimLimits) (Run, error) {
	if limits.Native && !s.nativeDevelopment {
		return Run{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback()
	query := "SELECT " + runColumns + " FROM runs r WHERE status='queued' AND (r.group_id IS NULL OR EXISTS(SELECT 1 FROM memberships m JOIN groups g ON g.id=m.group_id WHERE m.group_id=r.group_id AND m.agent_id=r.agent_id AND g.execution_state='running')) AND NOT EXISTS (SELECT 1 FROM runs active WHERE active.session_id=r.session_id AND active.status IN ('running','interrupted')) AND NOT EXISTS (SELECT 1 FROM runs earlier WHERE earlier.session_id=r.session_id AND earlier.status='queued' AND earlier.input_seq<r.input_seq)"
	if !limits.Native {
		query += " AND r.runtime<>'pi-native'"
	} else {
		// Fine-grained admission is opt-in. Until supervisor release evidence is
		// qualified, retain the durable global busy/quarantine barrier.
		query += " AND (r.runtime<>'pi-native' OR EXISTS(SELECT 1 FROM native_sessions n WHERE n.session_id=r.session_id AND n.state IN ('new','ready'))"
		if limits.NativeResources == nil || !limits.NativeResources.AllowParallel {
			query += " AND NOT EXISTS(SELECT 1 FROM native_sessions WHERE state IN ('busy','quarantined'))"
		}
		query += ")"
	}
	// Older servers could commit a scheduler Run before linking it to its Job.
	// Hold that Run until Owner reconciliation restores the link.
	query += ` AND NOT EXISTS (
		SELECT 1 FROM scheduler_jobs j WHERE j.id=substr(r.idempotency_key,11)
		AND r.idempotency_key='scheduler/'||j.id AND j.group_id=r.group_id AND j.agent_id=r.agent_id
		AND j.run_id IS NULL)`
	args := []any{}
	for _, block := range []struct {
		column string
		ids    []string
	}{{"session_id", limits.Sessions}, {"agent_id", limits.Agents}, {"group_id", limits.Groups}} {
		if len(block.ids) == 0 {
			continue
		}
		query += " AND (r." + block.column + " IS NULL OR r." + block.column + " NOT IN (" + strings.TrimSuffix(strings.Repeat("?,", len(block.ids)), ",") + "))"
		for _, id := range block.ids {
			args = append(args, id)
		}
	}
	query += " ORDER BY r.created_at,r.input_seq,r.id LIMIT 500"
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return Run{}, err
	}
	defer rows.Close()
	var candidates []Run
	for rows.Next() {
		candidate, scanErr := scanRun(rows)
		if scanErr != nil {
			return Run{}, scanErr
		}
		candidates = append(candidates, candidate)
	}
	if err = rows.Err(); err != nil {
		return Run{}, err
	}
	var r Run
	claimed := false
	for _, candidate := range candidates {
		if candidate.Runtime == "pi-native" {
			if err = claimNativeExecution(ctx, tx, &candidate, limits.NativeResources); err != nil {
				if errors.Is(err, ErrNativeResourceBusy) {
					continue
				}
				return Run{}, err
			}
		}
		if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM messages WHERE conversation_id=?", candidate.ConversationID).Scan(&candidate.ContextUpperSeq); err != nil {
			return Run{}, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE runs SET status='running',context_upper_seq=? WHERE id=? AND status='queued'", candidate.ContextUpperSeq, candidate.ID); err != nil {
			return Run{}, err
		}
		candidate.Status = "running"
		r = candidate
		claimed = true
		if candidate.Runtime != "pi-native" {
			// Native claims are inserted above; ordinary runs have no resource gate.
			break
		}
		break
	}
	if !claimed {
		return Run{}, ErrNotFound
	}
	if r.Runtime == "pi-native" {
		// Ownership survives manager crashes and even user cancellation. Only
		// explicit execution settlement may make this reference reusable.
		if _, err = tx.ExecContext(ctx, "UPDATE native_sessions SET state='busy',error_code='execution_unreconciled' WHERE session_id=?", r.SessionID); err != nil {
			return r, err
		}
	}
	if err = event(ctx, tx, r.ConversationID, "run.started", r); err != nil {
		return r, err
	}
	return r, tx.Commit()
}

type Input struct {
	GroupID, GroupName string
	LastCommittedRunID string
	Agent              Agent
	Current            Message
	History            []Message
	HistoryCount       int
	Memories           []Memory
	MemoryCount        int
	// Attachments carry filenames and already-extracted text only. A path is
	// never placed in a prompt, so an upload cannot become a file-read tool.
	Attachments []AttachmentContext
}

func (s *Store) Input(ctx context.Context, r Run) (Input, error) {
	var in Input
	if native, err := nativeRun(ctx, s.db, r); err != nil {
		return in, err
	} else if native {
		return in, ErrConflict
	}
	a, err := scanAgent(s.db.QueryRowContext(ctx, "SELECT a.id,a.name,a.instructions,COALESCE((SELECT personality FROM agent_details WHERE agent_id=a.id),''),a.runtime,a.created_at,COALESCE(NULLIF(a.model_id,''),(SELECT model_id FROM agent_details WHERE agent_id=a.id),'') FROM agents a JOIN sessions s ON s.agent_id=a.id WHERE s.id=?", r.SessionID))
	if err != nil {
		return in, err
	}
	in.Agent = a
	if err = s.db.QueryRowContext(ctx, "SELECT last_run_id FROM sessions WHERE id=?", r.SessionID).Scan(&in.LastCommittedRunID); err != nil {
		return in, err
	}
	in.Current, err = scanMessage(s.db.QueryRowContext(ctx, "SELECT "+messageColumns+" FROM messages WHERE id=?", r.MessageID))
	if err != nil {
		return in, err
	}
	in.GroupID = r.GroupID
	// A quoted message is added to the prompt as labelled data. The native path
	// handles it separately because it keeps its own history.
	if in.Current.ReplyToID != "" {
		// The Owner is the only identity that can open this conversation, so the
		// conversation id is the scope check; QuotedMessage re-verifies it.
		var owner string
		if ownerErr := s.db.QueryRowContext(ctx, "SELECT owner_id FROM conversations WHERE id=?", r.ConversationID).Scan(&owner); ownerErr != nil {
			return in, ownerErr
		}
		if quoted, quoteErr := s.QuotedMessage(ctx, owner, r.ConversationID, in.Current.ReplyToID); quoteErr == nil {
			author := ""
			if quoted.AuthorAgentID != "" {
				_ = s.db.QueryRowContext(ctx, "SELECT name FROM agents WHERE id=?", quoted.AuthorAgentID).Scan(&author)
			}
			in.Current.Content += QuotePrompt(quoted, author)
		}
	}
	owner := ""
	if err = s.db.QueryRowContext(ctx, "SELECT owner_id FROM conversations WHERE id=?", r.ConversationID).Scan(&owner); err != nil {
		return in, err
	}
	// Cross-conversation references reach the legacy runtime the same way: as
	// bounded, labelled excerpts in this turn's prompt.
	if excerpts, refErr := s.resolveContextRefsDB(ctx, r.MessageID); refErr == nil {
		in.Current.Content += ContextRefsPrompt(excerpts)
	}
	in.Attachments, err = s.attachmentsForMessage(ctx, owner, r.MessageID)
	return in, err
}

func (s *Store) Delta(ctx context.Context, r Run, text string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status, runtime string
	if err = tx.QueryRowContext(ctx, "SELECT status,runtime FROM runs WHERE id=?", r.ID).Scan(&status, &runtime); err != nil {
		return err
	}
	if runtime == "pi-native" || r.Runtime == "pi-native" {
		if _, _, err = verifyNativeExecution(ctx, tx, r, false); err != nil {
			return err
		}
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
	if native, err := nativeRun(ctx, s.db, r); err != nil {
		return err
	} else if native {
		return ErrConflict
	}
	text := output.Text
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
	m := Message{ID: id(), ConversationID: r.ConversationID, Role: "assistant", Content: text, CreatedAt: finished, AuthorAgentID: r.AgentID, Mentions: []string{}}
	publish := r.GroupID == "" || text != ""
	if publish {
		if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0)+1 FROM messages WHERE conversation_id=?", r.ConversationID).Scan(&m.Seq); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO messages(id,conversation_id,seq,role,content,created_at,author_agent_id,source_run_id) VALUES(?,?,?,?,?,?,?,?)", m.ID, m.ConversationID, m.Seq, m.Role, m.Content, m.CreatedAt, m.AuthorAgentID, r.ID); err != nil {
			return err
		}
	}
	if err = writeUsage(ctx, tx, r, output, inputBytes); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE sessions SET committed_seq=MAX(committed_seq,?),last_run_id=? WHERE id=?", r.InputSeq, r.ID, r.SessionID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE inbox SET acknowledged=1 WHERE session_id=? AND run_id=?", r.SessionID, r.ID); err != nil {
		return err
	}
	if publish {
		m.SourceRunID = r.ID
		if err = event(ctx, tx, m.ConversationID, "message.created", m); err != nil {
			return err
		}
		if r.GroupID != "" {
			if err = deliverReply(ctx, tx, r, m); err != nil {
				return err
			}
		}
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
	if native, err := nativeRun(ctx, tx, r); err != nil {
		return err
	} else if native {
		return ErrConflict
	}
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
	s.resourceMu.Lock()
	defer s.resourceMu.Unlock()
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
	if err := cancelRunTx(ctx, tx, &r); err != nil {
		return r, err
	}
	return r, tx.Commit()
}

// cancelRunTx records cancellation intent while retaining unreconciled native resources.
func cancelRunTx(ctx context.Context, tx *sql.Tx, r *Run) error {
	if r.Status != "queued" && r.Status != "running" && r.Status != "interrupted" {
		return ErrConflict
	}
	if r.Runtime == "pi-native" && r.Status != "queued" {
		if _, err := tx.ExecContext(ctx, "UPDATE native_sessions SET state='quarantined',error_code='cancel_requires_reconciliation' WHERE session_id=?", r.SessionID); err != nil {
			return err
		}
		if r.GroupID != "" {
			if _, err := tx.ExecContext(ctx, "UPDATE native_message_deliveries SET state='unknown',updated_at=? WHERE run_id=? AND state IN ('pending','submitted','accepted')", now(), r.ID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE native_deliveries SET state='unknown',updated_at=? WHERE run_id=? AND state<>'settled'", now(), r.ID); err != nil {
			return err
		}
	}
	finished := now()
	r.Status = "cancelled"
	r.FinishedAt = &finished
	if _, err := tx.ExecContext(ctx, "UPDATE runs SET status='cancelled',finished_at=?,error_code=? WHERE id=?", finished, r.ErrorCode, r.ID); err != nil {
		return err
	}
	if err := event(ctx, tx, r.ConversationID, "run.cancelled", r); err != nil {
		return err
	}
	return markRunTasksNeedsReview(ctx, tx, r.ID, "run_cancelled")
}

// Recover never replays an execution with an unknown outcome. Queued instructions
// stay queued unless their Session has already been retired by a memory change.
// Store's OS lock ensures another live server cannot have its runs interrupted here.
func (s *Store) Recover(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.nativeDevelopment {
		recoveredAt := now()
		if _, err = tx.ExecContext(ctx, "UPDATE native_execution_claims SET state='abandoned',finished_at=? WHERE state='open'", recoveredAt); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE native_execution_resources SET state='retained' WHERE state='open' AND run_id IN (SELECT run_id FROM native_execution_claims WHERE state='abandoned')"); err != nil {
			return err
		}
		if err = recoverReflectionDispatches(ctx, tx); err != nil {
			return err
		}
		if err = cancelMemoryRetiredRuns(ctx, tx); err != nil {
			return err
		}
	}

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
		if r.Runtime == "pi-native" {
			if _, err = tx.ExecContext(ctx, "UPDATE native_sessions SET state='quarantined',error_code='recovery_required' WHERE session_id=?", r.SessionID); err != nil {
				return err
			}
			if r.GroupID != "" {
				if _, err = tx.ExecContext(ctx, "UPDATE native_message_deliveries SET state='unknown',updated_at=? WHERE run_id=? AND state IN ('pending','submitted','accepted')", now(), r.ID); err != nil {
					return err
				}
			}
			if _, err = tx.ExecContext(ctx, "UPDATE native_deliveries SET state='unknown',updated_at=? WHERE run_id=? AND state<>'settled'", now(), r.ID); err != nil {
				return err
			}
		}
		code := "recovery_required"
		r.Status = "interrupted"
		r.ErrorCode = &code
		if _, err = tx.ExecContext(ctx, "UPDATE runs SET status='interrupted',error_code=? WHERE id=?", code, r.ID); err != nil {
			return err
		}
		if err = event(ctx, tx, r.ConversationID, "run.interrupted", r); err != nil {
			return err
		}
		if err = markRunTasksNeedsReview(ctx, tx, r.ID, "run_interrupted"); err != nil {
			return err
		}
	}
	type abandonedWrite struct{ root, temporary string }
	abandoned := []abandonedWrite{}
	rows, err = tx.QueryContext(ctx, `SELECT w.id,w.task_id,w.temp_path,wr.root_path,t.conversation_id FROM resource_writes w JOIN tasks t ON t.id=w.task_id JOIN workspace_roots wr ON wr.id=t.workspace_root_id WHERE w.status='prepared'`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var writeID, taskID, temporary, root, conversation string
		if err = rows.Scan(&writeID, &taskID, &temporary, &root, &conversation); err != nil {
			rows.Close()
			return err
		}
		finished := now()
		if _, err = tx.ExecContext(ctx, "UPDATE resource_writes SET status='uncertain',error_code='recovery_required',finished_at=? WHERE id=?", finished, writeID); err != nil {
			rows.Close()
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE tasks SET status='needs_review',updated_at=? WHERE id=? AND status='claimed'", finished, taskID); err != nil {
			rows.Close()
			return err
		}
		if err = event(ctx, tx, conversation, "resource.write_uncertain", map[string]any{"write_id": writeID, "task_id": taskID, "error_code": "recovery_required"}); err != nil {
			rows.Close()
			return err
		}
		abandoned = append(abandoned, abandonedWrite{root, temporary})
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if err = tx.Commit(); err != nil {
		return err
	}
	for _, item := range abandoned {
		if root, openErr := os.OpenRoot(item.root); openErr == nil {
			_ = root.Remove(item.temporary)
			_ = root.Close()
		}
	}
	return nil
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
	if native, err := nativeRun(ctx, tx, r); err != nil {
		return err
	} else if native {
		return ErrConflict
	}
	if err = writeUsage(ctx, tx, r, result, inputBytes); err != nil {
		return err
	}
	return tx.Commit()
}

// RetryRun re-queues a failed Run without re-sending its message. It is only
// allowed when the Run failed for a reason that did not leave the Session's
// context in an unknown state, so a retry cannot duplicate a side effect that
// may already have happened.
func (s *Store) RetryRun(ctx context.Context, owner, runID string) (Run, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback()
	r, err := scanRun(tx.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs r JOIN conversations c ON c.id=r.conversation_id WHERE r.id=? AND c.owner_id=?", runID, owner))
	if err != nil {
		return Run{}, err
	}
	if r.Status != "failed" && r.Status != "cancelled" {
		return Run{}, ErrConflict
	}
	if r.ErrorCode != nil {
		switch *r.ErrorCode {
		case "native_resource_unknown", "native_delivery_unknown", "native_unknown", "recovery_required", "cancel_requires_reconciliation":
			// Side effects or resource state are unknown; re-running could
			// duplicate work. The Owner must reconcile first.
			return Run{}, ErrConflict
		}
	}
	var busy int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM runs WHERE id=? AND status IN ('queued','running','interrupted')", runID).Scan(&busy); err != nil {
		return Run{}, err
	}
	if busy != 0 {
		return Run{}, ErrConflict
	}
	result, err := tx.ExecContext(ctx, "UPDATE runs SET status='queued',error_code=NULL,finished_at=NULL WHERE id=? AND status IN ('failed','cancelled')", runID)
	if err != nil {
		return Run{}, err
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return Run{}, ErrConflict
	}
	if err = event(ctx, tx, r.ConversationID, "run.queued", map[string]any{"run_id": runID, "retry": true, "agent_id": r.AgentID}); err != nil {
		return Run{}, err
	}
	if err = tx.Commit(); err != nil {
		return Run{}, err
	}
	return s.Run(ctx, owner, runID)
}
