package storage

import (
	"context"
	"database/sql"
)

// NativeToolPolicy is the effective tool-execution decision for one native Run.
// Both levels must permit it: plan-v3 requires that a lower level can never
// widen a higher one, so the effective value is a conjunction, not a choice.
//
// Allowing tools is not a sandbox change. Pi's bash tool has no command
// allowlist, so it executes arbitrary shell with the service account's
// privileges. The default is therefore off at both levels.
type NativeToolPolicy struct {
	AgentAllow bool
	GroupAllow bool
	// GroupID is empty for a private chat.
	GroupID string
	// Inherited reports whether the Agent level is the only reason tools run.
	Inherited bool
}

// Allowed reports the effective decision.
func (p NativeToolPolicy) Allowed() bool {
	return p.AgentAllow && (p.GroupID == "" || p.GroupAllow)
}

// NativeToolPolicyFor resolves the effective policy for an Agent, optionally
// inside a Group.
func (s *Store) NativeToolPolicyFor(ctx context.Context, owner, agent, group string) (NativeToolPolicy, error) {
	if !s.nativeDevelopment {
		return NativeToolPolicy{}, ErrConflict
	}
	policy := NativeToolPolicy{GroupID: group}
	var archived int
	if err := s.db.QueryRowContext(ctx, "SELECT archived FROM agents WHERE id=? AND owner_id=?", agent, owner).Scan(&archived); err != nil {
		return policy, mapped(err)
	}
	if archived != 0 {
		return policy, ErrNotFound
	}
	var allow int
	err := s.db.QueryRowContext(ctx, "SELECT allow_tools FROM native_agent_tool_policies WHERE agent_id=?", agent).Scan(&allow)
	if err != nil && err != sql.ErrNoRows {
		return policy, err
	}
	policy.AgentAllow = allow == 1
	if group == "" {
		return policy, nil
	}
	var exists int
	if err = s.db.QueryRowContext(ctx, "SELECT 1 FROM memberships WHERE group_id=? AND agent_id=?", group, agent).Scan(&exists); err != nil {
		return policy, mapped(err)
	}
	allow = 0
	err = s.db.QueryRowContext(ctx, "SELECT allow_tools FROM native_group_tool_policies WHERE group_id=?", group).Scan(&allow)
	if err != nil && err != sql.ErrNoRows {
		return policy, err
	}
	policy.GroupAllow = allow == 1
	return policy, nil
}

// SetAgentToolPolicy writes the Agent-level decision. revision is a CAS guard so
// a stale Web form cannot silently overwrite a newer decision.
func (s *Store) SetAgentToolPolicy(ctx context.Context, owner, agent string, allow bool, revision int) (NativeToolPolicy, error) {
	if !s.nativeDevelopment || revision < 0 {
		return NativeToolPolicy{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return NativeToolPolicy{}, err
	}
	defer tx.Rollback()
	var archived int
	if err = tx.QueryRowContext(ctx, "SELECT archived FROM agents WHERE id=? AND owner_id=?", agent, owner).Scan(&archived); err != nil {
		return NativeToolPolicy{}, mapped(err)
	}
	if archived != 0 {
		return NativeToolPolicy{}, ErrNotFound
	}
	current := 0
	if scanErr := tx.QueryRowContext(ctx, "SELECT revision FROM native_agent_tool_policies WHERE agent_id=?", agent).Scan(&current); scanErr != nil && scanErr != sql.ErrNoRows {
		return NativeToolPolicy{}, scanErr
	}
	if current != revision {
		return NativeToolPolicy{}, ErrConflict
	}
	value := 0
	if allow {
		value = 1
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO native_agent_tool_policies(agent_id,allow_tools,revision,updated_at) VALUES(?,?,?,?)
		ON CONFLICT(agent_id) DO UPDATE SET allow_tools=excluded.allow_tools,revision=excluded.revision,updated_at=excluded.updated_at`, agent, value, revision+1, now()); err != nil {
		return NativeToolPolicy{}, err
	}
	if err = tx.Commit(); err != nil {
		return NativeToolPolicy{}, err
	}
	// Report the value that was just written instead of re-reading through the
	// pool: a single-connection store would block behind this transaction.
	return NativeToolPolicy{AgentAllow: allow}, nil
}

// SetGroupToolPolicy writes the Group-level decision with the same CAS guard.
func (s *Store) SetGroupToolPolicy(ctx context.Context, owner, group string, allow bool, revision int) (NativeToolPolicy, error) {
	if !s.nativeDevelopment || revision < 0 {
		return NativeToolPolicy{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return NativeToolPolicy{}, err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM groups WHERE id=? AND owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=groups.id)", group, owner).Scan(&exists); err != nil {
		return NativeToolPolicy{}, mapped(err)
	}
	current := 0
	if scanErr := tx.QueryRowContext(ctx, "SELECT revision FROM native_group_tool_policies WHERE group_id=?", group).Scan(&current); scanErr != nil && scanErr != sql.ErrNoRows {
		return NativeToolPolicy{}, scanErr
	}
	if current != revision {
		return NativeToolPolicy{}, ErrConflict
	}
	value := 0
	if allow {
		value = 1
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO native_group_tool_policies(group_id,allow_tools,revision,updated_at) VALUES(?,?,?,?)
		ON CONFLICT(group_id) DO UPDATE SET allow_tools=excluded.allow_tools,revision=excluded.revision,updated_at=excluded.updated_at`, group, value, revision+1, now()); err != nil {
		return NativeToolPolicy{}, err
	}
	return NativeToolPolicy{GroupAllow: allow, GroupID: group}, tx.Commit()
}

// ToolPolicyRevision exposes the current CAS revisions so the Web form can send
// a value that matches what the operator actually saw.
func (s *Store) ToolPolicyRevisions(ctx context.Context, owner, agent, group string) (agentRevision, groupRevision int, err error) {
	// Zero means "no policy row yet"; the first write uses expected_revision 0
	// and the CAS then matches the absent row.
	agentRevision, groupRevision = 0, 0
	if !s.nativeDevelopment {
		return 0, 0, ErrConflict
	}
	// Either identifier may be omitted: a caller that only manages a group must
	// not have to name an Agent, and vice versa.
	if agent != "" {
		var exists int
		if err = s.db.QueryRowContext(ctx, "SELECT 1 FROM agents WHERE id=? AND owner_id=?", agent, owner).Scan(&exists); err != nil {
			return 0, 0, mapped(err)
		}
		if err = s.db.QueryRowContext(ctx, "SELECT revision FROM native_agent_tool_policies WHERE agent_id=?", agent).Scan(&agentRevision); err != nil && err != sql.ErrNoRows {
			return 0, 0, err
		}
	}
	if group == "" {
		return agentRevision, 0, nil
	}
	if err = s.db.QueryRowContext(ctx, "SELECT revision FROM native_group_tool_policies WHERE group_id=?", group).Scan(&groupRevision); err != nil && err != sql.ErrNoRows {
		return 0, 0, err
	}
	return agentRevision, groupRevision, nil
}

// nativeToolPolicyTx resolves the same decision inside an existing transaction so
// the Run cannot observe a policy that changed between claim and execution.
func nativeToolPolicyTx(ctx context.Context, tx *sql.Tx, agent, group string) (NativeToolPolicy, error) {
	policy := NativeToolPolicy{GroupID: group}
	var allow int
	err := tx.QueryRowContext(ctx, "SELECT allow_tools FROM native_agent_tool_policies WHERE agent_id=?", agent).Scan(&allow)
	if err != nil && err != sql.ErrNoRows {
		return policy, err
	}
	policy.AgentAllow = allow == 1
	if group == "" {
		return policy, nil
	}
	allow = 0
	err = tx.QueryRowContext(ctx, "SELECT allow_tools FROM native_group_tool_policies WHERE group_id=?", group).Scan(&allow)
	if err != nil && err != sql.ErrNoRows {
		return policy, err
	}
	policy.GroupAllow = allow == 1
	return policy, nil
}

// GroupToolPolicy reports the group-level decision alone. The Agent level is
// separate because a group cannot enable tools for an Agent that refused them.
func (s *Store) GroupToolPolicy(ctx context.Context, owner, group string) (bool, error) {
	if !s.nativeDevelopment {
		return false, ErrConflict
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, "SELECT 1 FROM groups WHERE id=? AND owner_id=?", group, owner).Scan(&exists); err != nil {
		return false, mapped(err)
	}
	var allow int
	if err := s.db.QueryRowContext(ctx, "SELECT allow_tools FROM native_group_tool_policies WHERE group_id=?", group).Scan(&allow); err != nil && err != sql.ErrNoRows {
		return false, err
	}
	return allow == 1, nil
}
