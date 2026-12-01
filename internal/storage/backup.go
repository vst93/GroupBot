package storage

import (
	"context"
	"errors"
	"fmt"
)

// PrepareBackup flushes the WAL while the Store's process lock remains held.
// Callers may copy the database file before closing the Store.
func (s *Store) PrepareBackup(ctx context.Context) error {
	if s.nativeDevelopment {
		var unresolved int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM native_sessions WHERE state IN ('busy','quarantined')").Scan(&unresolved); err != nil {
			return err
		}
		if unresolved != 0 {
			return errors.New("native execution requires reconciliation before consistent backup")
		}
	}
	var busy, logFrames, checkpointed int
	if err := s.db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed); err != nil {
		return err
	}
	if busy != 0 || logFrames != checkpointed {
		return fmt.Errorf("database checkpoint incomplete: busy=%d log=%d checkpointed=%d", busy, logFrames, checkpointed)
	}
	return s.IntegrityCheck(ctx)
}

func (s *Store) IntegrityCheck(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := false
	for rows.Next() {
		var result string
		if err = rows.Scan(&result); err != nil {
			return err
		}
		seen = true
		if result != "ok" {
			return errors.New("database integrity check failed")
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if !seen {
		return errors.New("database integrity check returned no result")
	}
	return nil
}

func (s *Store) WorkspaceCount(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM workspace_roots").Scan(&count)
	return count, err
}
