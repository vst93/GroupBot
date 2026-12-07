package storage

import (
	"context"
	"database/sql"
)

func (s *Store) NativeGroup(ctx context.Context, owner, group string) (bool, error) {
	if _, err := s.Group(ctx, owner, group); err != nil {
		return false, err
	}
	if !s.nativeDevelopment {
		return false, nil
	}
	var native bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM native_groups WHERE group_id=?)", group).Scan(&native)
	return native, err
}
func nativeGroup(ctx context.Context, tx *sql.Tx, group string) (bool, error) {
	var native bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM native_groups WHERE group_id=?)", group).Scan(&native)
	return native, err
}
func (s *Store) CreateNativeGroup(ctx context.Context, owner, name string, agents []string) (Group, error) {
	return s.CreateNativeGroupWithLeader(ctx, owner, name, agents, "")
}

// CreateNativeGroupWithLeader also assigns a leader, which must be a member.
func (s *Store) CreateNativeGroupWithLeader(ctx context.Context, owner, name string, agents []string, leader string) (Group, error) {
	if !s.nativeDevelopment {
		return Group{}, ErrConflict
	}
	return s.createGroup(ctx, owner, name, agents, leader, true)
}

// Membership removal is a context revocation, never implicit permission to
// resume old model history after rejoining. A later explicit Profile rebind
// must change the binding generation before this member can rejoin.
func revokeNativeMembership(ctx context.Context, tx *sql.Tx, group, agent string) error {
	var busy int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM native_sessions n JOIN sessions s ON s.id=n.session_id JOIN conversations c ON c.id=s.conversation_id WHERE c.group_id=? AND s.agent_id=? AND n.state IN ('busy','quarantined')`, group, agent).Scan(&busy); err != nil {
		return err
	}
	if busy != 0 {
		return ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO native_membership_revocations(group_id,agent_id,binding_generation) SELECT ?,agent_id,generation FROM native_agent_profiles WHERE agent_id=? ON CONFLICT(group_id,agent_id) DO UPDATE SET binding_generation=excluded.binding_generation`, group, agent); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE native_sessions SET state='retired',error_code='membership_revoked' WHERE session_id IN(SELECT s.id FROM sessions s JOIN conversations c ON c.id=s.conversation_id WHERE c.group_id=? AND s.agent_id=?)`, group, agent)
	return err
}
