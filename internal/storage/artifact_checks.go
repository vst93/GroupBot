package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"unicode/utf8"
)

const MaxArtifactCheckBytes = 1 << 20
const jsonChecker = "utf8-json-syntax/v1"

type ArtifactCheck struct {
	ArtifactID  string `json:"artifact_id"`
	TaskID      string `json:"task_id"`
	SourceRunID string `json:"source_run_id"`
	Checker     string `json:"checker"`
	ContentHash string `json:"content_hash"`
	ByteCount   int    `json:"byte_count"`
	Passed      bool   `json:"passed"`
	CheckedAt   string `json:"checked_at"`
}

const readArtifactCheck = `SELECT a.id, a.task_id, a.source_run_id, c.checker, c.content_hash, c.byte_count, c.passed, c.checked_at
 FROM artifact_json_checks c JOIN artifacts a ON a.id=c.artifact_id WHERE a.id=? AND a.owner_id=? AND c.checker=?`

func scanArtifactCheck(row *sql.Row) (ArtifactCheck, error) {
	var c ArtifactCheck
	err := row.Scan(&c.ArtifactID, &c.TaskID, &c.SourceRunID, &c.Checker, &c.ContentHash, &c.ByteCount, &c.Passed, &c.CheckedAt)
	return c, mapped(err)
}

func (s *Store) ArtifactJSONCheck(ctx context.Context, owner, artifactID string) (ArtifactCheck, error) {
	if !s.nativeDevelopment {
		return ArtifactCheck{}, ErrConflict
	}
	return scanArtifactCheck(s.db.QueryRowContext(ctx, readArtifactCheck, artifactID, owner, jsonChecker))
}

func (s *Store) CheckArtifactJSON(ctx context.Context, owner, artifactID string, data []byte) (ArtifactCheck, error) {
	if !s.nativeDevelopment || len(data) > MaxArtifactCheckBytes {
		return ArtifactCheck{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ArtifactCheck{}, err
	}
	defer tx.Rollback()
	var hash, conversation string
	err = tx.QueryRowContext(ctx, `SELECT a.content_hash,t.conversation_id FROM artifacts a JOIN tasks t ON t.id=a.task_id AND t.group_id=a.group_id WHERE a.id=? AND a.owner_id=?`, artifactID, owner).Scan(&hash, &conversation)
	if err != nil {
		return ArtifactCheck{}, mapped(err)
	}
	if hash != "sha256:"+digest(data) {
		return ArtifactCheck{}, ErrConflict
	}
	passed := utf8.Valid(data) && json.Valid(data)
	res, err := tx.ExecContext(ctx, `INSERT INTO artifact_json_checks(artifact_id,checker,content_hash,byte_count,passed,checked_at) VALUES(?,?,?,?,?,?) ON CONFLICT(artifact_id,checker) DO NOTHING`, artifactID, jsonChecker, hash, len(data), passed, now())
	if err != nil {
		return ArtifactCheck{}, err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return ArtifactCheck{}, err
	}
	c, err := scanArtifactCheck(tx.QueryRowContext(ctx, readArtifactCheck, artifactID, owner, jsonChecker))
	if err != nil {
		return ArtifactCheck{}, err
	}
	if count == 1 {
		if err = event(ctx, tx, conversation, "artifact.json_checked", c); err != nil {
			return ArtifactCheck{}, err
		}
	}
	return c, tx.Commit()
}
