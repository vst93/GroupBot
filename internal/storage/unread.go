package storage

import "context"

// Unread state is a single Owner-level read cursor per conversation. It is
// deliberately not derived from "the tab was open": a badge that clears while
// the window is in the background would be a false read, and there is no
// per-device identity to attribute a read to.
type ConversationUnread struct {
	ConversationID string `json:"conversation_id"`
	LastReadSeq    int64  `json:"last_read_seq"`
	Unread         int64  `json:"unread"`
	LatestSeq      int64  `json:"latest_seq"`
}

const conversationReadsSchema = `CREATE TABLE IF NOT EXISTS conversation_reads (
 owner_id TEXT NOT NULL,
 conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
 last_read_seq INTEGER NOT NULL DEFAULT 0 CHECK(last_read_seq >= 0),
 updated_at TEXT NOT NULL,
 PRIMARY KEY(owner_id,conversation_id)
)`

func (s *Store) ensureConversationReads(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, conversationReadsSchema)
	return err
}

// UnreadCounts returns the unread count for every conversation the Owner can
// see, in one query so the sidebar does not fan out per conversation.
//
// Only assistant messages count. The Owner's own messages are theirs by
// definition, and counting them would make a badge appear the moment you type.
// An IM message becomes visible through the agent reply it triggers, so nothing
// is silently swallowed.
func (s *Store) UnreadCounts(ctx context.Context, owner string) (map[string]ConversationUnread, error) {
	if err := s.ensureConversationReads(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id,
		       COALESCE(r.last_read_seq,0),
		       COALESCE((SELECT MAX(seq) FROM messages WHERE conversation_id=c.id),0),
		       (SELECT count(*) FROM messages m
		         WHERE m.conversation_id=c.id AND m.role='assistant'
		           AND m.seq>COALESCE(r.last_read_seq,0))
		FROM conversations c
		LEFT JOIN conversation_reads r ON r.conversation_id=c.id AND r.owner_id=c.owner_id
		WHERE c.owner_id=?
		  AND NOT EXISTS(SELECT 1 FROM resource_archives a WHERE a.resource_type='conversation' AND a.resource_id=c.id)
		  AND (c.group_id IS NULL OR NOT EXISTS(SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=c.group_id))`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]ConversationUnread{}
	for rows.Next() {
		var item ConversationUnread
		if err = rows.Scan(&item.ConversationID, &item.LastReadSeq, &item.LatestSeq, &item.Unread); err != nil {
			return nil, err
		}
		out[item.ConversationID] = item
	}
	return out, rows.Err()
}

// MarkConversationRead advances the cursor to the newest message. It only ever
// moves forward: a late "mark read" from a stale tab cannot un-read newer
// messages.
func (s *Store) MarkConversationRead(ctx context.Context, owner, conversationID string, throughSeq int64) (ConversationUnread, error) {
	if throughSeq < -1 {
		return ConversationUnread{}, ErrConflict
	}
	if _, err := s.Conversation(ctx, owner, conversationID); err != nil {
		return ConversationUnread{}, err
	}
	if err := s.ensureConversationReads(ctx); err != nil {
		return ConversationUnread{}, err
	}
	var latest int64
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM messages WHERE conversation_id=?", conversationID).Scan(&latest); err != nil {
		return ConversationUnread{}, err
	}
	// -1 means "through the newest message"; any other value is the exact
	// message the Owner actually reached.
	if throughSeq < 0 {
		throughSeq = latest
	}
	// An explicit "mark all read" passes the latest seq; a partial read passes
	// the message the Owner actually reached.
	if throughSeq > latest {
		throughSeq = latest
	}
	stamp := now()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO conversation_reads(owner_id,conversation_id,last_read_seq,updated_at) VALUES(?,?,?,?)
		ON CONFLICT(owner_id,conversation_id) DO UPDATE SET last_read_seq=MAX(last_read_seq,excluded.last_read_seq),updated_at=excluded.updated_at`, owner, conversationID, throughSeq, stamp); err != nil {
		return ConversationUnread{}, err
	}
	var item ConversationUnread
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT last_read_seq FROM conversation_reads WHERE owner_id=? AND conversation_id=?),0),COALESCE((SELECT MAX(seq) FROM messages WHERE conversation_id=?),0)`, owner, conversationID, conversationID).Scan(&item.LastReadSeq, &item.LatestSeq); err != nil {
		return ConversationUnread{}, err
	}
	item.ConversationID = conversationID
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM messages WHERE conversation_id=? AND role='assistant' AND seq>?", conversationID, item.LastReadSeq).Scan(&item.Unread); err != nil {
		return ConversationUnread{}, err
	}
	return item, nil
}

// UnreadTotal is the badge on the navigation rail. It sums the per-conversation
// counts so the rail and the sidebar cannot disagree.
func UnreadTotal(counts map[string]ConversationUnread) int64 {
	var total int64
	for _, item := range counts {
		total += item.Unread
	}
	return total
}
