package storage

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

// IM platforms are a closed set because each one has its own signature scheme
// and reply window. A generic "webhook" platform would let a caller bypass the
// per-platform verification, so the platform is validated rather than free text.
var imPlatforms = map[string]bool{
	"feishu":   true,
	"dingtalk": true,
	"wecom":    true,
	"telegram": true,
	"slack":    true,
	"discord":  true,
	"qq":       true,
	"wechat":   true,
}

// IMBinding is one chat on one platform bound to one Group. The token used to
// verify that platform's callbacks is NOT stored here: it lives in server
// configuration, so a database backup never contains a signing secret.
type IMBinding struct {
	ID        string `json:"id"`
	Platform  string `json:"platform"`
	GroupID   string `json:"group_id"`
	ChatID    string `json:"chat_id"`
	Status    string `json:"status"`
	Revision  int64  `json:"revision"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

const imBindingColumns = "id,platform,group_id,chat_id,status,revision,created_at,updated_at"

// imBindingSchema is lazy for the same reason as the other new tables: the
// legacy migration line is pinned at 013. It generalizes the existing
// feishu_bindings table, which is kept in place and copied once so an existing
// deployment keeps its bindings.
const imBindingSchema = `CREATE TABLE IF NOT EXISTS im_bindings (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 platform TEXT NOT NULL,
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 chat_id TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','revoked')),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 UNIQUE(owner_id,platform,chat_id)
);
CREATE INDEX IF NOT EXISTS im_bindings_group ON im_bindings(owner_id,group_id,status);`

// ensureIMBindings creates the table and copies any legacy Feishu rows once.
// The copy is idempotent because of the UNIQUE key plus OR IGNORE.
func (s *Store) ensureIMBindings(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, imBindingSchema); err != nil {
		return err
	}
	var legacy int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='feishu_bindings'").Scan(&legacy); err != nil {
		return err
	}
	if legacy != 1 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO im_bindings(id,owner_id,platform,group_id,chat_id,status,revision,created_at,updated_at)
		SELECT id,owner_id,'feishu',group_id,chat_id,status,revision,created_at,updated_at FROM feishu_bindings`)
	return err
}

func ensureIMBindingsTx(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, imBindingSchema)
	return err
}

func validIMChatID(value string) bool {
	return utf8.ValidString(value) && len(value) >= 1 && len(value) <= 200 && !strings.ContainsAny(value, "\x00\r\n")
}

func scanIMBinding(row interface{ Scan(...any) error }) (IMBinding, error) {
	var item IMBinding
	err := row.Scan(&item.ID, &item.Platform, &item.GroupID, &item.ChatID, &item.Status, &item.Revision, &item.CreatedAt, &item.UpdatedAt)
	return item, mapped(err)
}

// BindIMGroup binds a platform chat to a Group. Re-binding a revoked chat is an
// explicit revive; binding a chat that is active on another Group is refused
// rather than silently re-pointed, because that would redirect another Group's
// traffic.
func (s *Store) BindIMGroup(ctx context.Context, owner, platform, groupID, chatID string) (IMBinding, error) {
	platform = strings.ToLower(strings.TrimSpace(platform))
	if !imPlatforms[platform] || !validIMChatID(chatID) {
		return IMBinding{}, ErrConflict
	}
	if _, err := s.Group(ctx, owner, groupID); err != nil {
		return IMBinding{}, err
	}
	if err := s.ensureIMBindings(ctx); err != nil {
		return IMBinding{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return IMBinding{}, err
	}
	defer tx.Rollback()
	stamp := now()
	item, scanErr := scanIMBinding(tx.QueryRowContext(ctx, "SELECT "+imBindingColumns+" FROM im_bindings WHERE owner_id=? AND platform=? AND chat_id=?", owner, platform, chatID))
	switch {
	case scanErr == nil:
		if item.Status == "active" && item.GroupID != groupID {
			return item, ErrConflict
		}
		if item.Status == "active" {
			return item, nil
		}
		item.GroupID, item.Status, item.Revision, item.UpdatedAt = groupID, "active", item.Revision+1, stamp
		if _, err = tx.ExecContext(ctx, "UPDATE im_bindings SET group_id=?,status='active',revision=?,updated_at=? WHERE owner_id=? AND id=? AND revision=?", groupID, item.Revision, stamp, owner, item.ID, item.Revision-1); err != nil {
			return item, mappedConstraint(err)
		}
	case errors.Is(scanErr, ErrNotFound):
		item = IMBinding{ID: id(), Platform: platform, GroupID: groupID, ChatID: chatID, Status: "active", Revision: 1, CreatedAt: stamp, UpdatedAt: stamp}
		if _, err = tx.ExecContext(ctx, "INSERT INTO im_bindings("+imBindingColumns+",owner_id) VALUES(?,?,?,?,?,?,?,?,?)", item.ID, item.Platform, item.GroupID, item.ChatID, item.Status, item.Revision, item.CreatedAt, item.UpdatedAt, owner); err != nil {
			return item, mappedConstraint(err)
		}
	default:
		return IMBinding{}, scanErr
	}
	return item, tx.Commit()
}

func (s *Store) RevokeIMBinding(ctx context.Context, owner, bindingID string, expectedRevision int64) (IMBinding, error) {
	if err := s.ensureIMBindings(ctx); err != nil {
		return IMBinding{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return IMBinding{}, err
	}
	defer tx.Rollback()
	item, err := scanIMBinding(tx.QueryRowContext(ctx, "SELECT "+imBindingColumns+" FROM im_bindings WHERE owner_id=? AND id=?", owner, bindingID))
	if err != nil {
		return item, err
	}
	if item.Status != "active" || item.Revision != expectedRevision {
		return item, ErrConflict
	}
	item.Status = "revoked"
	item.Revision++
	item.UpdatedAt = now()
	if _, err = tx.ExecContext(ctx, "UPDATE im_bindings SET status='revoked',revision=?,updated_at=? WHERE owner_id=? AND id=? AND revision=?", item.Revision, item.UpdatedAt, owner, bindingID, expectedRevision); err != nil {
		return item, mappedConstraint(err)
	}
	return item, tx.Commit()
}

// IMBindings lists a Group's bindings. A platform filter of "" returns all.
func (s *Store) IMBindings(ctx context.Context, owner, groupID, platform string) ([]IMBinding, error) {
	if err := s.ensureIMBindings(ctx); err != nil {
		return nil, err
	}
	if _, err := s.Group(ctx, owner, groupID); err != nil {
		return nil, err
	}
	query := "SELECT " + imBindingColumns + " FROM im_bindings WHERE owner_id=? AND group_id=?"
	args := []any{owner, groupID}
	if platform = strings.ToLower(strings.TrimSpace(platform)); platform != "" {
		if !imPlatforms[platform] {
			return nil, ErrConflict
		}
		query += " AND platform=?"
		args = append(args, platform)
	}
	query += " ORDER BY platform,created_at,id"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []IMBinding{}
	for rows.Next() {
		item, scanErr := scanIMBinding(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// IngestIMMessage routes an inbound platform message into the bound Group's main
// conversation. The event id is the idempotency key, so a platform retry cannot
// produce a second Run.
func (s *Store) IngestIMMessage(ctx context.Context, owner, platform, eventID, chatID, content string) (Message, []Run, bool, error) {
	platform = strings.ToLower(strings.TrimSpace(platform))
	if !imPlatforms[platform] || !validIMChatID(eventID) || !validIMChatID(chatID) || !utf8.ValidString(content) || strings.TrimSpace(content) == "" || len(content) > 32*1024 {
		return Message{}, nil, false, ErrConflict
	}
	if err := s.ensureIMBindings(ctx); err != nil {
		return Message{}, nil, false, err
	}
	var conversation string
	if err := s.db.QueryRowContext(ctx, "SELECT c.id FROM im_bindings b JOIN groups g ON g.id=b.group_id JOIN conversations c ON c.id=g.main_conversation_id WHERE b.owner_id=? AND b.platform=? AND b.chat_id=? AND b.status='active'", owner, platform, chatID).Scan(&conversation); err != nil {
		return Message{}, nil, false, mapped(err)
	}
	// The platform label is prepended so the model can tell an IM message from a
	// web one; the raw content is unchanged after it.
	return s.SendMessage(ctx, owner, conversation, platform+"/"+eventID, "["+imLabel(platform)+"] "+content, nil)
}

func imLabel(platform string) string {
	switch platform {
	case "feishu":
		return "Feishu"
	case "dingtalk":
		return "DingTalk"
	case "wecom":
		return "WeCom"
	case "telegram":
		return "Telegram"
	case "slack":
		return "Slack"
	case "discord":
		return "Discord"
	case "qq":
		return "QQ"
	case "wechat":
		return "WeChat"
	}
	return platform
}
