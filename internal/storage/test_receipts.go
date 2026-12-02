package storage

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// TestReceipt is attested by an external, explicitly trusted Go test runner.
// The byte sequence for signing is stable across JSON serializers.
type TestReceipt struct {
	ExecutionID  string `json:"execution_id"`
	ArtifactID   string `json:"artifact_id"`
	TaskID       string `json:"task_id"`
	SourceRunID  string `json:"source_run_id"`
	Commit       string `json:"commit"`
	Command      string `json:"command"`
	OutputSHA256 string `json:"output_sha256"`
	ExitCode     *int   `json:"exit_code"`
	Signature    []byte `json:"signature"`
}

const TestReceiptChecker = "go-test/v1"

const TestReceiptCommand = "go test -count=1 ./..."

var gitCommitPattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

func (r TestReceipt) signingBytes() []byte {
	return []byte(strings.Join([]string{"groupbot/test-receipt/v1", r.ExecutionID, r.ArtifactID, r.TaskID, r.SourceRunID, r.Commit, r.Command, r.OutputSHA256, strconv.Itoa(*r.ExitCode), ""}, "\n"))
}

func (r TestReceipt) verifiedBy(key ed25519.PublicKey) bool {
	if len(key) != ed25519.PublicKeySize || len(r.Signature) != ed25519.SignatureSize || r.ExitCode == nil || *r.ExitCode < 0 || *r.ExitCode > 255 || r.Command != TestReceiptCommand || !gitCommitPattern.MatchString(r.Commit) {
		return false
	}
	for _, field := range []string{r.ExecutionID, r.ArtifactID, r.TaskID, r.SourceRunID} {
		parsed, err := uuid.Parse(field)
		if err != nil || parsed == uuid.Nil || parsed.String() != field {
			return false
		}
	}
	if len(r.OutputSHA256) != 64 || r.OutputSHA256 != strings.ToLower(r.OutputSHA256) {
		return false
	}
	if _, err := hex.DecodeString(r.OutputSHA256); err != nil {
		return false
	}
	return ed25519.Verify(key, r.signingBytes(), r.Signature)
}

type RecordedTestReceipt struct {
	TestReceipt
	PublicKey  []byte `json:"public_key"`
	RecordedAt string `json:"recorded_at"`
}

func (s *Store) RecordTestReceipt(ctx context.Context, owner, artifactID string, key ed25519.PublicKey, r TestReceipt) (RecordedTestReceipt, error) {
	if !s.nativeDevelopment || r.ArtifactID != artifactID || !r.verifiedBy(key) {
		return RecordedTestReceipt{}, ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RecordedTestReceipt{}, err
	}
	defer tx.Rollback()
	var taskID, sourceRun, version, conversation string
	err = tx.QueryRowContext(ctx, `SELECT a.task_id,a.source_run_id,a.version,t.conversation_id FROM artifacts a JOIN tasks t ON t.id=a.task_id AND t.group_id=a.group_id WHERE a.id=? AND a.owner_id=?`, artifactID, owner).Scan(&taskID, &sourceRun, &version, &conversation)
	if err != nil {
		return RecordedTestReceipt{}, mapped(err)
	}
	if taskID != r.TaskID || sourceRun != r.SourceRunID || version != "git:"+r.Commit {
		return RecordedTestReceipt{}, ErrConflict
	}
	encoded, err := json.Marshal(r)
	if err != nil {
		return RecordedTestReceipt{}, err
	}
	item := RecordedTestReceipt{TestReceipt: r, PublicKey: key, RecordedAt: now()}
	res, err := tx.ExecContext(ctx, `INSERT INTO artifact_test_receipts(execution_id,artifact_id,public_key,receipt,recorded_at) VALUES(?,?,?,?,?) ON CONFLICT(execution_id) DO NOTHING`, r.ExecutionID, artifactID, []byte(key), string(encoded), item.RecordedAt)
	if err != nil {
		return RecordedTestReceipt{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return RecordedTestReceipt{}, err
	}
	if n == 0 {
		err = tx.QueryRowContext(ctx, `SELECT recorded_at FROM artifact_test_receipts WHERE execution_id=? AND artifact_id=? AND public_key=? AND receipt=?`, r.ExecutionID, artifactID, []byte(key), string(encoded)).Scan(&item.RecordedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return RecordedTestReceipt{}, ErrConflict
		}
		if err != nil {
			return RecordedTestReceipt{}, err
		}
	} else if err = event(ctx, tx, conversation, "artifact.test_recorded", map[string]any{"artifact_id": artifactID, "execution_id": r.ExecutionID, "exit_code": *r.ExitCode}); err != nil {
		return RecordedTestReceipt{}, err
	}
	return item, tx.Commit()
}

func (s *Store) TestReceipt(ctx context.Context, owner, artifactID, executionID string) (RecordedTestReceipt, error) {
	if !s.nativeDevelopment {
		return RecordedTestReceipt{}, ErrConflict
	}
	var item RecordedTestReceipt
	var encoded string
	err := s.db.QueryRowContext(ctx, `SELECT r.receipt,r.public_key,r.recorded_at FROM artifact_test_receipts r JOIN artifacts a ON a.id=r.artifact_id WHERE a.owner_id=? AND a.id=? AND r.execution_id=?`, owner, artifactID, executionID).Scan(&encoded, &item.PublicKey, &item.RecordedAt)
	if err != nil {
		return RecordedTestReceipt{}, mapped(err)
	}
	err = json.Unmarshal([]byte(encoded), &item.TestReceipt)
	return item, err
}
