package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"groupbot/internal/runtime"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

var (
	ErrNotFound    = errors.New("not found")
	ErrConflict    = errors.New("conflict")
	ErrInactive    = errors.New("run is not active")
	ErrQueueFull   = errors.New("queue is full")
	ErrNoResponder = errors.New("group has no active members")
)

type Store struct {
	db                *sql.DB
	lock              *os.File
	privateRoot       string
	nativeDevelopment bool
	resourceMu        sync.Mutex
}

type Agent struct {
	ModelID      string `json:"model_id"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
	Personality  string `json:"personality"`
	Runtime      string `json:"runtime"`
	CreatedAt    string `json:"created_at"`
}
type Conversation struct {
	GroupID    string   `json:"group_id"`
	ParentID   string   `json:"parent_id"`
	SessionIDs []string `json:"session_ids"`
	ID         string   `json:"id"`
	AgentID    string   `json:"agent_id"`
	Title      string   `json:"title"`
	CreatedAt  string   `json:"created_at"`
}
type Message struct {
	// ReplyToID points at the quoted message in the same conversation. Empty for
	// an ordinary message.
	ReplyToID string `json:"reply_to_id,omitempty"`
	// ContextRefs names excerpts from other conversations that were brought into
	// this message's turn. Stored as references, never as copied text.
	ContextRefs    []ContextRef `json:"context_refs,omitempty"`
	SourceRunID    string       `json:"source_run_id,omitempty"`
	AuthorAgentID  string       `json:"author_agent_id"`
	Mentions       []string     `json:"mentions"`
	ID             string       `json:"id"`
	ConversationID string       `json:"conversation_id"`
	Seq            int64        `json:"seq"`
	Role           string       `json:"role"`
	Content        string       `json:"content"`
	CreatedAt      string       `json:"created_at"`
}
type Run struct {
	NativeFence     int64   `json:"native_fence,omitempty"`
	RootMessageID   string  `json:"root_message_id"`
	ParentRunID     string  `json:"parent_run_id,omitempty"`
	HandoffDepth    int     `json:"handoff_depth"`
	AgentID         string  `json:"agent_id"`
	GroupID         string  `json:"group_id"`
	ModelID         string  `json:"model_id"`
	ID              string  `json:"id"`
	SessionID       string  `json:"session_id"`
	ConversationID  string  `json:"conversation_id"`
	MessageID       string  `json:"message_id"`
	Runtime         string  `json:"runtime"`
	Status          string  `json:"status"`
	InputSeq        int64   `json:"input_seq"`
	ContextUpperSeq int64   `json:"context_upper_seq"`
	ErrorCode       *string `json:"error_code"`
	CreatedAt       string  `json:"created_at"`
	FinishedAt      *string `json:"finished_at"`
}
type Event struct {
	Cursor         int64           `json:"cursor"`
	ConversationID string          `json:"conversation_id"`
	Type           string          `json:"type"`
	Data           json.RawMessage `json:"data"`
	OccurredAt     string          `json:"occurred_at"`
}
type Usage struct {
	RunID       string `json:"run_id"`
	InputBytes  int    `json:"input_bytes"`
	OutputBytes int    `json:"output_bytes"`
	runtime.Usage
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
func id() string  { return uuid.NewString() }

func Open(path string) (*Store, error) { return open(path, false) }

// OpenNativeDevelopment opts a NEW development database into native chat.
// Existing legacy databases are refused, not migrated or silently converted.
func OpenNativeDevelopment(path string) (*Store, error) { return open(path, true) }

func open(path string, nativeDevelopment bool) (_ *Store, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	lock, err := acquireLock(path + ".lock")
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			lock.Close()
		}
	}()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	file.Close()
	uriPath := filepath.ToSlash(path)
	if volume := filepath.VolumeName(path); len(volume) == 2 && volume[1] == ':' {
		uriPath = "/" + uriPath
	}
	u := url.URL{Scheme: "file", Path: uriPath}
	db, err := sql.Open("sqlite", u.String()+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	// Serialize short DB operations; runtime work always happens outside a transaction.
	db.SetMaxOpenConns(1)
	privateRoot, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, lock: lock, privateRoot: filepath.Clean(privateRoot), nativeDevelopment: nativeDevelopment}
	defer func() {
		if err != nil {
			db.Close()
		}
	}()
	if _, err = db.Exec("PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL"); err != nil {
		return nil, err
	}
	if err = s.migrate(); err != nil {
		return nil, err
	}
	// Legacy deployments stay on their qualified migration line, but still
	// receive the small lifecycle ledger needed by the safe archive APIs. This
	// table contains no user history and is created idempotently for old data.
	if err = s.ensureResourceArchives(context.Background()); err != nil {
		return nil, err
	}
	if err = s.ensureAgentDetails(context.Background()); err != nil {
		return nil, err
	}
	if err = s.ensureMessageReplyColumn(context.Background()); err != nil {
		return nil, err
	}
	if err = s.ensureMessageSearch(context.Background()); err != nil {
		return nil, err
	}
	return s, nil
}
func (s *Store) Close() error {
	err := s.db.Close()
	if e := s.lock.Close(); err == nil {
		err = e
	}
	return err
}

// ensureMessageReplyColumn adds reply_to_id lazily for the same reason as the
// other new schema: the legacy line is pinned at 013. ALTER TABLE ADD COLUMN
// fails when the column exists, so existence is checked first.
func (s *Store) ensureMessageReplyColumn(ctx context.Context) error {
	return ensureMessageReplyColumnTx(ctx, s.db)
}

// queryExecer is the subset shared by *sql.DB and *sql.Tx. Reply storage runs
// inside the send transaction, and the store pins a single connection, so it
// must use the transaction handle rather than the pool.
type queryExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func ensureMessageReplyColumnTx(ctx context.Context, q queryExecer) error {
	var count int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('messages') WHERE name='reply_to_id'").Scan(&count); err != nil {
		return err
	}
	if count == 1 {
		return nil
	}
	_, err := q.ExecContext(ctx, "ALTER TABLE messages ADD COLUMN reply_to_id TEXT REFERENCES messages(id) ON DELETE SET NULL")
	// A concurrent open could have added it between the check and the alter.
	if err != nil && strings.Contains(err.Error(), "duplicate column") {
		return nil
	}
	return err
}

// messageSearchSchema is created lazily for both migration lines, like the
// resource archive ledger: the legacy line is pinned at 013 and would otherwise
// never receive the index. Every statement is idempotent.
const messageSearchSchema = `CREATE VIRTUAL TABLE IF NOT EXISTS message_fts USING fts5(content, content='messages', content_rowid='rowid', tokenize='trigram');
CREATE TRIGGER IF NOT EXISTS messages_fts_insert AFTER INSERT ON messages BEGIN
 INSERT INTO message_fts(rowid, content) VALUES(new.rowid, new.content);
END;
CREATE TRIGGER IF NOT EXISTS messages_fts_delete AFTER DELETE ON messages BEGIN
 INSERT INTO message_fts(message_fts, rowid, content) VALUES('delete', old.rowid, old.content);
END;
CREATE TRIGGER IF NOT EXISTS messages_fts_update AFTER UPDATE OF content ON messages BEGIN
 INSERT INTO message_fts(message_fts, rowid, content) VALUES('delete', old.rowid, old.content);
 INSERT INTO message_fts(rowid, content) VALUES(new.rowid, new.content);
END;`

func (s *Store) ensureMessageSearch(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, messageSearchSchema); err != nil {
		return err
	}
	// Backfill once; the NOT IN guard makes repeated opens cheap and safe.
	_, err := s.db.ExecContext(ctx, "INSERT INTO message_fts(rowid,content) SELECT rowid,content FROM messages WHERE rowid NOT IN (SELECT rowid FROM message_fts)")
	return err
}

const resourceArchivesSchema = `CREATE TABLE IF NOT EXISTS resource_archives (
	resource_type TEXT NOT NULL CHECK(resource_type IN ('conversation','group','profile')),
	resource_id TEXT NOT NULL,
	owner_id TEXT NOT NULL,
	archived_at TEXT NOT NULL,
	PRIMARY KEY(resource_type, resource_id)
);
CREATE INDEX IF NOT EXISTS resource_archives_owner ON resource_archives(owner_id, resource_type, archived_at)`

func (s *Store) ensureResourceArchives(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, resourceArchivesSchema)
	return err
}

func ensureResourceArchivesTx(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, resourceArchivesSchema)
	return err
}

func (s *Store) migrate() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS schema_migrations(version TEXT PRIMARY KEY, checksum TEXT NOT NULL)"); err != nil {
		return err
	}
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	const nativeVersion = "014_native_chat.sql"
	known := map[string]bool{}
	for _, file := range files {
		known[file.Name()] = true
	}
	rows, err := tx.Query("SELECT version FROM schema_migrations")
	if err != nil {
		return err
	}
	applied, nativeApplied := 0, false
	for rows.Next() {
		var version string
		if err = rows.Scan(&version); err != nil {
			rows.Close()
			return err
		}
		applied++
		nativeApplied = nativeApplied || version == nativeVersion
		if !known[version] {
			rows.Close()
			return errors.New("database schema is newer than this executable")
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if nativeApplied && !s.nativeDevelopment {
		return errors.New("native development database requires explicit native mode")
	}
	if s.nativeDevelopment && applied > 0 && !nativeApplied {
		return errors.New("legacy database refused: use a new development data directory; migration requires backup, dry run and rollback qualification")
	}
	for _, file := range files {
		// The parallel development migration line starts at 014; default
		// deployments remain pinned to 001–013 until cutover is qualified.
		if file.Name() >= nativeVersion && !s.nativeDevelopment && file.Name() != "029_agent_tools_and_personality.sql" {
			continue
		}
		// 013_acp_runtime.sql is the legacy-table variant. Native development
		// uses 030_acp_runtime.sql after 014_native_chat has established its
		// native Agent constraint.
		if s.nativeDevelopment && file.Name() == "013_acp_runtime.sql" {
			continue
		}
		body, err := migrations.ReadFile("migrations/" + file.Name())
		if err != nil {
			return err
		}
		digest := sha256.Sum256(body)
		checksum := hex.EncodeToString(digest[:])
		var previous string
		err = tx.QueryRow("SELECT checksum FROM schema_migrations WHERE version=?", file.Name()).Scan(&previous)
		if err == nil {
			if previous != checksum {
				return fmt.Errorf("migration checksum mismatch: %s", file.Name())
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err = tx.Exec(string(body)); err != nil {
			return fmt.Errorf("migration %s: %w", file.Name(), err)
		}
		if _, err = tx.Exec("INSERT INTO schema_migrations VALUES(?,?)", file.Name(), checksum); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func mapped(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
func event(ctx context.Context, tx *sql.Tx, conversation, kind string, data any) error {
	body, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO events(conversation_id,type,data,occurred_at) VALUES(?,?,?,?)", conversation, kind, string(body), now())
	return err
}

func (s *Store) CreateAgent(ctx context.Context, owner, name, instructions, runtime string, modelIDs ...string) (Agent, error) {
	return s.CreateAgentWithDetails(ctx, owner, name, instructions, "", runtime, modelIDs...)
}

func (s *Store) CreateAgentWithDetails(ctx context.Context, owner, name, instructions, personality, runtime string, modelIDs ...string) (Agent, error) {
	if runtime == "pi-native" {
		return Agent{}, ErrConflict
	}
	modelID := ""
	if len(modelIDs) > 0 {
		modelID = modelIDs[0]
	}
	a := Agent{ModelID: modelID, ID: id(), Name: name, Instructions: instructions, Personality: personality, Runtime: runtime, CreatedAt: now()}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Agent{}, err
	}
	defer tx.Rollback()
	if err = ensureAgentDetailsTx(ctx, tx); err != nil {
		return Agent{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO agents(id,owner_id,name,instructions,runtime,created_at,model_id) VALUES(?,?,?,?,?,?,?)", a.ID, owner, a.Name, a.Instructions, a.Runtime, a.CreatedAt, a.ModelID); err != nil {
		return Agent{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO agent_details(agent_id,personality,model_id) VALUES(?,?,?) ON CONFLICT(agent_id) DO UPDATE SET personality=excluded.personality,model_id=excluded.model_id", a.ID, a.Personality, a.ModelID); err != nil {
		return Agent{}, err
	}
	return a, tx.Commit()
}
func scanAgent(row interface{ Scan(...any) error }) (Agent, error) {
	var a Agent
	err := row.Scan(&a.ID, &a.Name, &a.Instructions, &a.Personality, &a.Runtime, &a.CreatedAt, &a.ModelID)
	return a, mapped(err)
}
func (s *Store) Agent(ctx context.Context, owner, id string) (Agent, error) {
	return scanAgent(s.db.QueryRowContext(ctx, "SELECT a.id,a.name,a.instructions,COALESCE((SELECT personality FROM agent_details WHERE agent_id=a.id),''),a.runtime,a.created_at,COALESCE(NULLIF(a.model_id,''),(SELECT model_id FROM agent_details WHERE agent_id=a.id),'') FROM agents a WHERE a.id=? AND a.owner_id=? AND a.archived=0", id, owner))
}

// ArchiveConversation hides a conversation while retaining every message,
// Session, Run, task and event row. An active or uncertain execution must be
// settled first so archival cannot hide work that still has an owner.
func (s *Store) ArchiveConversation(ctx context.Context, owner, conversation string) error {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var groupID, mainID string
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(group_id,''),COALESCE((SELECT main_conversation_id FROM groups WHERE id=conversations.group_id),'') FROM conversations WHERE id=? AND owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='conversation' AND a.resource_id=conversations.id)", conversation, owner).Scan(&groupID, &mainID); err != nil {
		return mapped(err)
	}
	if groupID != "" && conversation == mainID {
		return ErrConflict
	}
	var busy int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM runs WHERE conversation_id=? AND status IN ('queued','running','interrupted')", conversation).Scan(&busy); err != nil {
		return err
	}
	if busy > 0 {
		return ErrConflict
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM tasks WHERE conversation_id=? AND status IN ('pending','claimed','needs_review')", conversation).Scan(&busy); err != nil {
		return err
	}
	if busy > 0 {
		return ErrConflict
	}
	if s.nativeDevelopment {
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM native_sessions n JOIN sessions s ON s.id=n.session_id WHERE s.conversation_id=? AND n.state IN ('busy','quarantined')", conversation).Scan(&busy); err != nil {
			return err
		}
		if busy > 0 {
			return ErrConflict
		}
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM resource_writes w JOIN tasks t ON t.id=w.task_id WHERE t.conversation_id=? AND w.status IN ('prepared','uncertain')", conversation).Scan(&busy); err != nil {
			return err
		}
		if busy > 0 {
			return ErrConflict
		}
	}
	if err = event(ctx, tx, conversation, "conversation.archived", map[string]any{"conversation_id": conversation}); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO resource_archives(resource_type,resource_id,owner_id,archived_at) VALUES('conversation',?,?,?)", conversation, owner, now()); err != nil {
		return err
	}
	return tx.Commit()
}

// ArchiveGroup hides a Group and all of its conversations from active product
// entry points. Its durable graph remains intact for audit and backup.
func (s *Store) ArchiveGroup(ctx context.Context, owner, group string) error {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var main string
	if err = tx.QueryRowContext(ctx, "SELECT main_conversation_id FROM groups WHERE id=? AND owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=groups.id)", group, owner).Scan(&main); err != nil {
		return mapped(err)
	}
	var busy int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM runs WHERE group_id=? AND status IN ('queued','running','interrupted')", group).Scan(&busy); err != nil {
		return err
	}
	if busy > 0 {
		return ErrConflict
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM tasks WHERE group_id=? AND status IN ('pending','claimed','needs_review')", group).Scan(&busy); err != nil {
		return err
	}
	if busy > 0 {
		return ErrConflict
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM scheduler_jobs WHERE group_id=? AND status IN ('queued','leased','waiting')", group).Scan(&busy); err != nil {
		return err
	}
	if busy > 0 {
		return ErrConflict
	}
	if s.nativeDevelopment {
		if err = tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM native_sessions n JOIN sessions s ON s.id=n.session_id JOIN conversations c ON c.id=s.conversation_id WHERE c.group_id=? AND n.state IN ('busy','quarantined')) + (SELECT count(*) FROM resource_writes w JOIN tasks t ON t.id=w.task_id WHERE t.group_id=? AND w.status IN ('prepared','uncertain'))", group, group).Scan(&busy); err != nil {
			return err
		}
		if busy > 0 {
			return ErrConflict
		}
	}
	if err = event(ctx, tx, main, "group.archived", map[string]any{"group_id": group}); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO resource_archives(resource_type,resource_id,owner_id,archived_at) VALUES('group',?,?,?)", group, owner, now()); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Agents(ctx context.Context, owner string) ([]Agent, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT a.id,a.name,a.instructions,COALESCE((SELECT personality FROM agent_details WHERE agent_id=a.id),''),a.runtime,a.created_at,COALESCE(NULLIF(a.model_id,''),(SELECT model_id FROM agent_details WHERE agent_id=a.id),'') FROM agents a WHERE a.owner_id=? AND a.archived=0 ORDER BY a.created_at,a.id LIMIT 500", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Agent{}
	for rows.Next() {
		a, err := scanAgent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
func (s *Store) UpdateAgent(ctx context.Context, owner, agentID string, name, instructions *string) (Agent, error) {
	return s.UpdateAgentWithDetails(ctx, owner, agentID, name, instructions, nil)
}

func (s *Store) UpdateAgentWithDetails(ctx context.Context, owner, agentID string, name, instructions, personality *string) (Agent, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Agent{}, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "UPDATE agents SET name=COALESCE(?,name),instructions=COALESCE(?,instructions) WHERE id=? AND owner_id=? AND archived=0", name, instructions, agentID, owner)
	if err != nil {
		return Agent{}, err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return Agent{}, ErrNotFound
	}
	if personality != nil {
		if err = ensureAgentDetailsTx(ctx, tx); err != nil {
			return Agent{}, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO agent_details(agent_id,personality) VALUES(?,?) ON CONFLICT(agent_id) DO UPDATE SET personality=excluded.personality", agentID, *personality); err != nil {
			return Agent{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return Agent{}, err
	}
	return s.Agent(ctx, owner, agentID)
}
func (s *Store) ArchiveAgent(ctx context.Context, owner, agentID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM agents WHERE id=? AND owner_id=? AND archived=0", agentID, owner).Scan(&exists); err != nil {
		return mapped(err)
	}
	var busy int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM runs r JOIN sessions s ON s.id=r.session_id WHERE s.agent_id=? AND r.status IN ('queued','running','interrupted')", agentID).Scan(&busy); err != nil {
		return err
	}
	if busy > 0 {
		return ErrConflict
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM tasks WHERE claimed_by=? AND status IN ('claimed','needs_review')", agentID).Scan(&busy); err != nil {
		return err
	}
	if busy > 0 {
		return ErrConflict
	}
	if s.nativeDevelopment {
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM native_sessions n JOIN sessions s ON s.id=n.session_id WHERE s.agent_id=? AND n.state IN ('busy','quarantined')", agentID).Scan(&busy); err != nil {
			return err
		}
		if busy > 0 {
			return ErrConflict
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE agents SET archived=1 WHERE id=?", agentID); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) CreateConversation(ctx context.Context, owner, agentID, title string) (Conversation, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Conversation{}, err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM agents WHERE id=? AND owner_id=? AND archived=0", agentID, owner).Scan(&exists); err != nil {
		return Conversation{}, mapped(err)
	}
	c := Conversation{ID: id(), AgentID: agentID, Title: title, CreatedAt: now()}
	if _, err = tx.ExecContext(ctx, "INSERT INTO conversations(id,owner_id,agent_id,title,created_at) VALUES(?,?,?,?,?)", c.ID, owner, c.AgentID, c.Title, c.CreatedAt); err != nil {
		return c, err
	}
	if _, err = ensureSession(ctx, tx, c.ID, c.AgentID); err != nil {
		return c, err
	}
	return c, tx.Commit()
}

const conversationColumns = "id,COALESCE(agent_id,''),title,created_at,COALESCE(group_id,''),COALESCE(parent_id,''),COALESCE((SELECT group_concat(id,',') FROM sessions WHERE conversation_id=conversations.id),'')"

func scanConversation(row interface{ Scan(...any) error }) (Conversation, error) {
	var c Conversation
	var sessions string
	err := row.Scan(&c.ID, &c.AgentID, &c.Title, &c.CreatedAt, &c.GroupID, &c.ParentID, &sessions)
	if err == nil {
		c.SessionIDs = []string{}
		if sessions != "" {
			c.SessionIDs = strings.Split(sessions, ",")
		}
	}
	return c, mapped(err)
}
func (s *Store) Conversation(ctx context.Context, owner, id string) (Conversation, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return Conversation{}, err
	}
	return scanConversation(s.db.QueryRowContext(ctx, "SELECT "+conversationColumns+" FROM conversations WHERE id=? AND owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='conversation' AND a.resource_id=conversations.id) AND (group_id IS NULL OR NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=conversations.group_id))", id, owner))
}
func (s *Store) Conversations(ctx context.Context, owner string) ([]Conversation, error) {
	if err := s.ensureResourceArchives(ctx); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+conversationColumns+" FROM conversations WHERE owner_id=? AND NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='conversation' AND a.resource_id=conversations.id) AND (group_id IS NULL OR NOT EXISTS (SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=conversations.group_id)) ORDER BY created_at DESC,id LIMIT 500", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Conversation{}
	for rows.Next() {
		c, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// messageColumns is used both bare and joined, so reply_to is resolved by a
// correlated subquery rather than a second scan in every caller.
const messageColumns = "id,conversation_id,seq,role,content,created_at,COALESCE(author_agent_id,''),mentions,COALESCE(source_run_id,''),COALESCE(reply_to_id,'')"

// qualifiedMessageColumns is the same list for queries that join other tables.
const qualifiedMessageColumns = "m.id,m.conversation_id,m.seq,m.role,m.content,m.created_at,COALESCE(m.author_agent_id,''),m.mentions,COALESCE(m.source_run_id,''),COALESCE(m.reply_to_id,'')"

func scanMessage(row interface{ Scan(...any) error }) (Message, error) {
	var m Message
	var mentions string
	err := row.Scan(&m.ID, &m.ConversationID, &m.Seq, &m.Role, &m.Content, &m.CreatedAt, &m.AuthorAgentID, &mentions, &m.SourceRunID, &m.ReplyToID)
	if err == nil {
		err = json.Unmarshal([]byte(mentions), &m.Mentions)
	}
	return m, mapped(err)
}
func (s *Store) MessagesBefore(ctx context.Context, owner, conversation string, before int64, limit int) ([]Message, error) {
	if _, err := s.Conversation(ctx, owner, conversation); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+messageColumns+" FROM messages WHERE conversation_id=? AND seq<? ORDER BY seq DESC LIMIT ?", conversation, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for left, right := 0, len(out)-1; left < right; left, right = left+1, right-1 {
		out[left], out[right] = out[right], out[left]
	}
	return out, nil
}

func (s *Store) Messages(ctx context.Context, owner, conversation string, after int64, limit int) ([]Message, error) {
	if _, err := s.Conversation(ctx, owner, conversation); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+messageColumns+" FROM messages WHERE conversation_id=? AND seq>? ORDER BY seq LIMIT ?", conversation, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// References are resolved in one query for the page, so a long page does not
	// turn into one lookup per message.
	if err = s.ensureMessageContextRefs(ctx); err != nil {
		return nil, err
	}
	if err = s.contextRefsForConversation(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}
func (s *Store) EventCursor(ctx context.Context, owner, conversation string) (int64, error) {
	if _, err := s.Conversation(ctx, owner, conversation); err != nil {
		return 0, err
	}
	var cursor int64
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(cursor),0) FROM events WHERE conversation_id=?", conversation).Scan(&cursor)
	return cursor, err
}

func (s *Store) Events(ctx context.Context, owner, conversation string, after int64, limit int) ([]Event, error) {
	if _, err := s.Conversation(ctx, owner, conversation); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT cursor,conversation_id,type,data,occurred_at FROM events WHERE conversation_id=? AND cursor>? ORDER BY cursor LIMIT ?", conversation, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		var data string
		if err := rows.Scan(&e.Cursor, &e.ConversationID, &e.Type, &data, &e.OccurredAt); err != nil {
			return nil, err
		}
		e.Data = json.RawMessage(data)
		out = append(out, e)
	}
	return out, rows.Err()
}

// MessageSearchHit is one Owner-visible match. It carries only what a result
// list needs: where it is and a bounded preview, never the full transcript.
type MessageSearchHit struct {
	Message
	ConversationTitle string `json:"conversation_title"`
	GroupID           string `json:"group_id"`
	GroupName         string `json:"group_name"`
}

// SearchMessages searches the Owner's own messages. Scope is filtered in SQL
// before ranking so a query can never surface a conversation the caller cannot
// open. Short queries fall back to instr because trigram needs three characters.
func (s *Store) SearchMessages(ctx context.Context, owner, query string, limit int) ([]MessageSearchHit, error) {
	return s.SearchMessagesIn(ctx, owner, "", query, limit)
}

// SearchMessagesIn narrows the search to one conversation. A conversation-bound
// API token must use this: filtering the results afterwards would still run the
// query across every conversation and could leak match counts or titles.
func (s *Store) SearchMessagesIn(ctx context.Context, owner, conversation, query string, limit int) ([]MessageSearchHit, error) {
	query = strings.TrimSpace(query)
	if query == "" || len(query) > 200 || limit < 1 || limit > 50 {
		return nil, ErrConflict
	}
	base := `SELECT ` + messageColumns + `,c.title,COALESCE(c.group_id,''),COALESCE(g.name,'') FROM messages m
		JOIN conversations c ON c.id=m.conversation_id
		LEFT JOIN groups g ON g.id=c.group_id
		WHERE c.owner_id=? AND NOT EXISTS(SELECT 1 FROM resource_archives a WHERE a.resource_type='conversation' AND a.resource_id=c.id)
		AND (c.group_id IS NULL OR NOT EXISTS(SELECT 1 FROM resource_archives a WHERE a.resource_type='group' AND a.resource_id=c.group_id))`
	// messageColumns is unqualified, so qualify the table for this join.
	base = strings.Replace(base, messageColumns, qualifiedMessageColumns, 1)
	// The conversation restriction is part of the SQL, so a bound token cannot
	// observe anything about other conversations, not even how many rows matched.
	scope := ""
	args := []any{owner}
	if conversation != "" {
		scope = " AND c.id=?"
		args = append(args, conversation)
	}
	var rows *sql.Rows
	var err error
	if utf8.RuneCountInString(query) >= 3 {
		rows, err = s.db.QueryContext(ctx, base+scope+` AND m.rowid IN(SELECT rowid FROM message_fts WHERE message_fts MATCH ?) ORDER BY m.created_at DESC,m.id LIMIT ?`, append(args, `"`+strings.ReplaceAll(query, `"`, `""`)+`"`, limit)...)
	} else {
		rows, err = s.db.QueryContext(ctx, base+scope+` AND instr(lower(m.content),lower(?))>0 ORDER BY m.created_at DESC,m.id LIMIT ?`, append(args, query, limit)...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MessageSearchHit{}
	for rows.Next() {
		var hit MessageSearchHit
		var mentions string
		if err = rows.Scan(&hit.ID, &hit.ConversationID, &hit.Seq, &hit.Role, &hit.Content, &hit.CreatedAt, &hit.AuthorAgentID, &mentions, &hit.SourceRunID, &hit.ReplyToID, &hit.ConversationTitle, &hit.GroupID, &hit.GroupName); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(mentions), &hit.Mentions) != nil {
			hit.Mentions = []string{}
		}
		hit.Content = boundedPreview(hit.Content, 240)
		out = append(out, hit)
	}
	return out, rows.Err()
}

// boundedPreview collapses whitespace and truncates on rune boundaries so a
// single long message cannot dominate a result list.
func boundedPreview(content string, limit int) string {
	flat := strings.Join(strings.Fields(content), " ")
	runes := []rune(flat)
	if len(runes) <= limit {
		return flat
	}
	return string(runes[:limit]) + "…"
}
