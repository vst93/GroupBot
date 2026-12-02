package storage

import (
	"context"
	"strings"
	"unicode/utf8"
)

type FeishuBinding struct {
	ID        string `json:"id"`
	OwnerID   string `json:"owner_id"`
	GroupID   string `json:"group_id"`
	ChatID    string `json:"chat_id"`
	Status    string `json:"status"`
	Revision  int64  `json:"revision"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

const feishuBindingColumns = "id,owner_id,group_id,chat_id,status,revision,created_at,updated_at"

func scanFeishuBinding(row interface{ Scan(...any) error }) (FeishuBinding, error) {
	var item FeishuBinding
	err := row.Scan(&item.ID, &item.OwnerID, &item.GroupID, &item.ChatID, &item.Status, &item.Revision, &item.CreatedAt, &item.UpdatedAt)
	return item, mapped(err)
}

func validFeishuID(value string) bool {
	return utf8.ValidString(value) && len(value) >= 1 && len(value) <= 200 && !strings.ContainsAny(value, "\x00\r\n")
}

func (s *Store) BindFeishuGroup(ctx context.Context, owner, groupID, chatID string) (FeishuBinding, error) {
	if !validFeishuID(chatID) {
		return FeishuBinding{}, ErrConflict
	}
	if _, err := s.Group(ctx, owner, groupID); err != nil {
		return FeishuBinding{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FeishuBinding{}, err
	}
	defer tx.Rollback()
	stamp := now()
	item, scanErr := scanFeishuBinding(tx.QueryRowContext(ctx, "SELECT "+feishuBindingColumns+" FROM feishu_bindings WHERE owner_id=? AND chat_id=?", owner, chatID))
	if scanErr == nil {
		if item.Status == "active" && item.GroupID != groupID {
			return item, ErrConflict
		}
		if item.Status == "active" {
			return item, nil
		}
		item.GroupID, item.Status, item.Revision, item.UpdatedAt = groupID, "active", item.Revision+1, stamp
		if _, err = tx.ExecContext(ctx, "UPDATE feishu_bindings SET group_id=?,status='active',revision=?,updated_at=? WHERE owner_id=? AND id=? AND revision=?", groupID, item.Revision, stamp, owner, item.ID, item.Revision-1); err != nil {
			return item, mappedConstraint(err)
		}
	} else if scanErr == ErrNotFound {
		item = FeishuBinding{ID: id(), OwnerID: owner, GroupID: groupID, ChatID: chatID, Status: "active", Revision: 1, CreatedAt: stamp, UpdatedAt: stamp}
		if _, err = tx.ExecContext(ctx, "INSERT INTO feishu_bindings("+feishuBindingColumns+") VALUES(?,?,?,?,?,?,?,?)", item.ID, owner, groupID, chatID, item.Status, 1, stamp, stamp); err != nil {
			return item, mappedConstraint(err)
		}
	} else {
		return FeishuBinding{}, scanErr
	}
	if err = tx.Commit(); err != nil {
		return item, err
	}
	return item, nil
}

func (s *Store) RevokeFeishuBinding(ctx context.Context, owner, bindingID string, expectedRevision int64) (FeishuBinding, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FeishuBinding{}, err
	}
	defer tx.Rollback()
	item, err := scanFeishuBinding(tx.QueryRowContext(ctx, "SELECT "+feishuBindingColumns+" FROM feishu_bindings WHERE owner_id=? AND id=?", owner, bindingID))
	if err != nil {
		return item, err
	}
	if item.Status != "active" || item.Revision != expectedRevision {
		return item, ErrConflict
	}
	item.Status = "revoked"
	item.Revision++
	item.UpdatedAt = now()
	if _, err = tx.ExecContext(ctx, "UPDATE feishu_bindings SET status='revoked',revision=?,updated_at=? WHERE owner_id=? AND id=? AND revision=?", item.Revision, item.UpdatedAt, owner, bindingID, expectedRevision); err != nil {
		return item, mappedConstraint(err)
	}
	if err = tx.Commit(); err != nil {
		return item, err
	}
	return item, nil
}

func (s *Store) FeishuBindings(ctx context.Context, owner, groupID string) ([]FeishuBinding, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+feishuBindingColumns+" FROM feishu_bindings WHERE owner_id=? AND group_id=? ORDER BY created_at,id", owner, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []FeishuBinding{}
	for rows.Next() {
		item, scanErr := scanFeishuBinding(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) IngestFeishuMessage(ctx context.Context, owner, eventID, chatID, content string) (Message, []Run, bool, error) {
	if !validFeishuID(eventID) || !validFeishuID(chatID) || !utf8.ValidString(content) || strings.TrimSpace(content) == "" || len(content) > 32*1024 {
		return Message{}, nil, false, ErrConflict
	}
	var conversation string
	if err := s.db.QueryRowContext(ctx, "SELECT c.id FROM feishu_bindings b JOIN groups g ON g.id=b.group_id JOIN conversations c ON c.id=g.main_conversation_id WHERE b.owner_id=? AND b.chat_id=? AND b.status='active'", owner, chatID).Scan(&conversation); err != nil {
		return Message{}, nil, false, mapped(err)
	}
	return s.SendMessage(ctx, owner, conversation, "feishu/"+eventID, "[Feishu] "+content, nil)
}
