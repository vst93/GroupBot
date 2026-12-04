package storage

import (
	"context"
	"database/sql"
	"errors"
)

// NativeAutonomyPolicy is the Owner-controlled admission switch for native
// background scheduler work. An absent row is the safe, disabled default.
type NativeAutonomyPolicy struct {
	GroupID   string `json:"group_id"`
	Enabled   bool   `json:"enabled"`
	Revision  int64  `json:"revision"`
	UpdatedAt string `json:"updated_at"`
}

func scanNativeAutonomyPolicy(row interface{ Scan(...any) error }) (NativeAutonomyPolicy, error) {
	var item NativeAutonomyPolicy
	var enabled int
	err := row.Scan(&item.GroupID, &enabled, &item.Revision, &item.UpdatedAt)
	item.Enabled = enabled == 1
	return item, mapped(err)
}

func (s *Store) NativeAutonomyPolicy(ctx context.Context, owner, group string) (NativeAutonomyPolicy, error) {
	if !s.nativeDevelopment {
		return NativeAutonomyPolicy{}, ErrConflict
	}
	if _, err := s.Group(ctx, owner, group); err != nil {
		return NativeAutonomyPolicy{}, err
	}
	var native bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM native_groups WHERE group_id=?)", group).Scan(&native); err != nil {
		return NativeAutonomyPolicy{}, err
	}
	if !native {
		return NativeAutonomyPolicy{}, ErrConflict
	}
	item, err := scanNativeAutonomyPolicy(s.db.QueryRowContext(ctx, "SELECT group_id,enabled,revision,updated_at FROM native_autonomy_policies WHERE group_id=?", group))
	if errors.Is(err, ErrNotFound) {
		return NativeAutonomyPolicy{GroupID: group}, nil
	}
	return item, err
}

func (s *Store) SetNativeAutonomyPolicy(ctx context.Context, owner, group string, enabled bool, expectedRevision int64) (NativeAutonomyPolicy, error) {
	if !s.nativeDevelopment || expectedRevision < 0 {
		return NativeAutonomyPolicy{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return NativeAutonomyPolicy{}, err
	}
	defer tx.Rollback()
	var native bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM native_groups ng JOIN groups g ON g.id=ng.group_id WHERE ng.group_id=? AND g.owner_id=?)", group, owner).Scan(&native); err != nil {
		return NativeAutonomyPolicy{}, err
	}
	if !native {
		return NativeAutonomyPolicy{}, ErrConflict
	}
	var current NativeAutonomyPolicy
	var currentEnabled int
	err = tx.QueryRowContext(ctx, "SELECT group_id,enabled,revision,updated_at FROM native_autonomy_policies WHERE group_id=?", group).Scan(&current.GroupID, &currentEnabled, &current.Revision, &current.UpdatedAt)
	stamp := now()
	switch {
	case errors.Is(mapped(err), ErrNotFound):
		if expectedRevision != 0 {
			return NativeAutonomyPolicy{}, ErrConflict
		}
		current = NativeAutonomyPolicy{GroupID: group, Enabled: enabled, Revision: 1, UpdatedAt: stamp}
		_, err = tx.ExecContext(ctx, "INSERT INTO native_autonomy_policies(group_id,enabled,revision,updated_at) VALUES(?,?,?,?)", group, boolIntNative(enabled), current.Revision, stamp)
	case err != nil:
		return NativeAutonomyPolicy{}, mapped(err)
	default:
		current.Enabled = currentEnabled == 1
		if current.Revision != expectedRevision {
			return NativeAutonomyPolicy{}, ErrConflict
		}
		current.Enabled = enabled
		current.Revision++
		current.UpdatedAt = stamp
		_, err = tx.ExecContext(ctx, "UPDATE native_autonomy_policies SET enabled=?,revision=?,updated_at=? WHERE group_id=? AND revision=?", boolIntNative(enabled), current.Revision, stamp, group, expectedRevision)
	}
	if err != nil {
		return NativeAutonomyPolicy{}, err
	}
	var conversation string
	if err = tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=?", group).Scan(&conversation); err != nil {
		return NativeAutonomyPolicy{}, err
	}
	if err = event(ctx, tx, conversation, "native.autonomy_policy_updated", current); err != nil {
		return NativeAutonomyPolicy{}, err
	}
	if err = tx.Commit(); err != nil {
		return NativeAutonomyPolicy{}, err
	}
	return current, nil
}

func boolIntNative(value bool) int {
	if value {
		return 1
	}
	return 0
}

func nativeAutonomyEnabled(ctx context.Context, tx *sql.Tx, group string) (bool, error) {
	var enabled int
	err := tx.QueryRowContext(ctx, "SELECT enabled FROM native_autonomy_policies WHERE group_id=?", group).Scan(&enabled)
	if errors.Is(mapped(err), ErrNotFound) {
		return false, nil
	}
	return enabled == 1, mapped(err)
}
