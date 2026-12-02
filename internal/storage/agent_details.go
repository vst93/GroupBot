package storage

import (
	"context"
	"database/sql"
)

// ensureAgentDetails is additive and deliberately outside the numbered
// migration line. It keeps legacy 001-013 and native 014-028 schema versions
// unchanged while allowing the new Agent metadata to be stored safely.
func (s *Store) ensureAgentDetails(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS agent_details (
		agent_id TEXT PRIMARY KEY REFERENCES agents(id),
		personality TEXT NOT NULL DEFAULT '',
		model_id TEXT NOT NULL DEFAULT ''
	)`); err != nil {
		return err
	}
	if err := addAgentDetailsModelColumn(ctx, s.db); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO agent_details(agent_id)
		SELECT id FROM agents`)
	return err
}

func ensureAgentDetailsTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS agent_details (
		agent_id TEXT PRIMARY KEY REFERENCES agents(id),
		personality TEXT NOT NULL DEFAULT '',
		model_id TEXT NOT NULL DEFAULT ''
	)`); err != nil {
		return err
	}
	if err := addAgentDetailsModelColumn(ctx, tx); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO agent_details(agent_id)
		SELECT id FROM agents`)
	return err
}

type agentDetailsDB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func addAgentDetailsModelColumn(ctx context.Context, db agentDetailsDB) error {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info(agent_details)")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultValue, &pk); err != nil {
			return err
		}
		if name == "model_id" {
			return rows.Err()
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "ALTER TABLE agent_details ADD COLUMN model_id TEXT NOT NULL DEFAULT ''")
	return err
}
