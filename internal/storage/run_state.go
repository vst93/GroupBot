package storage

import (
	"context"
	"encoding/json"
	"strings"
)

// ConversationRunState is a display-only snapshot. Its cursor and run states
// share a SQLite read transaction so reconnect never misses the boundary. It
// does not read, reconstruct or replay any native model history.
type ConversationRunState struct {
	Cursor           int64             `json:"cursor"`
	Runs             []Run             `json:"runs"`
	Previews         map[string]string `json:"previews"`
	PreviewTruncated map[string]bool   `json:"preview_truncated"`
}

func (s *Store) ConversationRunState(ctx context.Context, owner, conversation string) (ConversationRunState, error) {
	out := ConversationRunState{Runs: []Run{}, Previews: map[string]string{}, PreviewTruncated: map[string]bool{}}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err = ensureResourceArchivesTx(ctx, tx); err != nil {
		return out, err
	}
	var authorized int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM conversations WHERE id=? AND owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='conversation' AND a.resource_id=conversations.id) AND (group_id IS NULL OR NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=conversations.group_id))", conversation, owner).Scan(&authorized); err != nil {
		return out, mapped(err)
	}
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(cursor),0) FROM events WHERE conversation_id=?", conversation).Scan(&out.Cursor); err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+runColumns+" FROM runs r WHERE conversation_id=? AND (status IN ('queued','running','interrupted') OR id IN (SELECT id FROM runs WHERE conversation_id=? ORDER BY created_at DESC,input_seq DESC LIMIT 20)) ORDER BY created_at,input_seq", conversation, conversation)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			rows.Close()
			return out, err
		}
		out.Runs = append(out.Runs, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	for _, r := range out.Runs {
		if r.Status != "running" {
			continue
		}
		rows, err = tx.QueryContext(ctx, "SELECT data FROM events WHERE conversation_id=? AND type='run.delta' AND json_extract(data,'$.run_id')=? ORDER BY cursor DESC LIMIT 257", conversation, r.ID)
		if err != nil {
			return out, err
		}
		pieces := []string{}
		size := 0
		for rows.Next() {
			var data []byte
			if err = rows.Scan(&data); err != nil {
				rows.Close()
				return out, err
			}
			var delta struct {
				Text string `json:"text"`
			}
			if err = json.Unmarshal(data, &delta); err != nil {
				rows.Close()
				return out, err
			}
			if len(pieces) >= 256 || size+len(delta.Text) > 64*1024 {
				out.PreviewTruncated[r.ID] = true
				break
			}
			pieces = append(pieces, delta.Text)
			size += len(delta.Text)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return out, err
		}
		var text strings.Builder
		for i := len(pieces) - 1; i >= 0; i-- {
			text.WriteString(pieces[i])
		}
		out.Previews[r.ID] = text.String()
	}
	return out, tx.Commit()
}
