package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func fixture(t *testing.T) (*Store, Conversation) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	a, err := s.CreateAgent(context.Background(), "owner", "Agent", "Be concise", "mock")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateConversation(context.Background(), "owner", a.ID, "Private")
	if err != nil {
		t.Fatal(err)
	}
	return s, c
}

func TestArchiveConversationRetainsHistoryAndBlocksWrites(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	run := send(t, s, c, "before-archive", "retained history")
	if _, err := s.ClaimAvailable(ctx, ClaimLimits{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Fail(ctx, run, "test_settled"); err != nil {
		t.Fatal(err)
	}
	if err := s.ArchiveConversation(ctx, "owner", c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Conversation(ctx, "owner", c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archived conversation remained visible: %v", err)
	}
	messages, err := s.Messages(ctx, "owner", c.ID, 0, 20)
	if err == nil || len(messages) != 0 {
		t.Fatalf("archived conversation exposed messages: %+v %v", messages, err)
	}
	if _, _, _, err = s.SendMessage(ctx, "owner", c.ID, "after-archive", "must be refused", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archived conversation accepted new work: %v", err)
	}
	var count int
	if err = s.db.QueryRow("SELECT count(*) FROM messages WHERE conversation_id=?", c.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("history was deleted: %d %v", count, err)
	}
	if err = s.db.QueryRow("SELECT count(*) FROM events WHERE conversation_id=? AND type='conversation.archived'", c.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("archive event was not retained: %d %v", count, err)
	}
	if err = s.ArchiveConversation(ctx, "other-owner", c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner archive returned %v", err)
	}
}

func TestArchiveGroupRejectsActiveWork(t *testing.T) {
	t.Run("active run", func(t *testing.T) {
		s, group, agents := groupFixture(t)
		defer s.Close()
		_ = groupSend(t, s, group.MainConversationID, "active-run", "must settle first", agents[0].ID)
		if err := s.ArchiveGroup(context.Background(), "owner", group.ID); !errors.Is(err, ErrConflict) {
			t.Fatalf("active Run archive returned %v", err)
		}
	})
	t.Run("pending task", func(t *testing.T) {
		s, group, _ := groupFixture(t)
		defer s.Close()
		if _, err := s.CreateTask(context.Background(), "owner", group.ID, "", TaskSpec{Title: "pending task", WorkType: "test", Target: "target", TargetVersion: "v1", Lane: "execute"}); err != nil {
			t.Fatal(err)
		}
		if err := s.ArchiveGroup(context.Background(), "owner", group.ID); !errors.Is(err, ErrConflict) {
			t.Fatalf("pending Task archive returned %v", err)
		}
	})
	t.Run("queued job", func(t *testing.T) {
		s, group, agents := groupFixture(t)
		defer s.Close()
		task, err := s.CreateTask(context.Background(), "owner", group.ID, "", TaskSpec{Title: "queued job task", WorkType: "test", Target: "target", TargetVersion: "v1", Lane: "execute"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.CreateJob(context.Background(), "owner", JobSpec{GroupID: group.ID, TaskID: task.ID, AgentID: agents[0].ID, EventKey: "archive-guard"}); err != nil {
			t.Fatal(err)
		}
		if err := s.ArchiveGroup(context.Background(), "owner", group.ID); !errors.Is(err, ErrConflict) {
			t.Fatalf("queued Job archive returned %v", err)
		}
	})
}

func TestArchiveGroupRetainsGraphAndRejectsMainConversationArchive(t *testing.T) {
	s, group, agents := groupFixture(t)
	ctx := context.Background()
	thread, err := s.CreateThread(ctx, "owner", group.ID, "Retained topic")
	if err != nil {
		t.Fatal(err)
	}
	runs := groupSend(t, s, thread.ID, "history", "retained group history", agents[0].ID)
	if len(runs) != 1 {
		t.Fatalf("expected one group run, got %d", len(runs))
	}
	if _, err = s.ClaimAvailable(ctx, ClaimLimits{}); err != nil {
		t.Fatal(err)
	}
	if err = s.Fail(ctx, runs[0], "test_settled"); err != nil {
		t.Fatal(err)
	}
	if err = s.ArchiveConversation(ctx, "owner", group.MainConversationID); !errors.Is(err, ErrConflict) {
		t.Fatalf("main conversation archive returned %v", err)
	}
	if err = s.ArchiveGroup(ctx, "owner", group.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Group(ctx, "owner", group.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archived group remained visible: %v", err)
	}
	if _, err = s.Conversation(ctx, "owner", thread.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archived group conversation remained visible: %v", err)
	}
	var count int
	if err = s.db.QueryRow("SELECT count(*) FROM messages WHERE conversation_id=?", thread.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("group history was deleted: %d %v", count, err)
	}
	if _, _, _, err = s.SendMessage(ctx, "owner", group.MainConversationID, "after-group", "must be refused", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archived group accepted new work: %v", err)
	}
}

func TestOpenRefusesSecondStoreForDataDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := Open(path); err == nil {
		_ = second.Close()
		t.Fatal("second Store opened the same data directory")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("data directory did not reopen after first Store closed: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func send(t *testing.T, s *Store, c Conversation, key, content string) Run {
	t.Helper()
	_, r, _, err := s.Send(context.Background(), "owner", c.ID, key, content)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestConcurrentIdempotencyAndOwnership(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	ids := make(chan string, 16)
	errs := make(chan error, 16)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			_, r, _, err := s.Send(ctx, "owner", c.ID, "one-key", "hello")
			if err != nil {
				errs <- err
			} else {
				ids <- r.ID
			}
		})
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	first := ""
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Fatal("duplicate run created")
		}
	}
	messages, err := s.Messages(ctx, "owner", c.ID, 0, 100)
	if err != nil || len(messages) != 1 {
		t.Fatalf("messages=%v err=%v", messages, err)
	}
	events, err := s.Events(ctx, "owner", c.ID, 0, 100)
	if err != nil || len(events) != 2 {
		t.Fatalf("events=%v err=%v", events, err)
	}
	if _, _, _, err := s.Send(ctx, "owner", c.ID, "one-key", "changed"); !errors.Is(err, ErrConflict) {
		t.Fatalf("idempotency conflict: %v", err)
	}
	if _, _, _, err := s.Send(ctx, "other", c.ID, "other-key", "injected"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign owner send: %v", err)
	}
	if _, err := s.Events(ctx, "other", c.ID, 0, 100); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign owner events: %v", err)
	}
	if _, err := s.Run(ctx, "other", first); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign owner run: %v", err)
	}
}

func TestRestartReconcilesUnknownRunAndRetainsQueuedMessages(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "data.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAgent(ctx, "owner", "Agent", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateConversation(ctx, "owner", a.ID, "Chat")
	if err != nil {
		t.Fatal(err)
	}
	first := send(t, s, c, "one", "unknown outcome")
	second := send(t, s, c, "two", "queued")
	if _, err := s.Claim(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("second server acquired live data directory")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := s.Run(ctx, "owner", first.ID)
	if err != nil || r.Status != "interrupted" || r.ErrorCode == nil || *r.ErrorCode != "recovery_required" {
		t.Fatalf("recovery: %+v %v", r, err)
	}
	if _, err := s.Claim(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown outcome did not block its session")
	}
	if _, err := s.Cancel(ctx, "owner", first.ID); err != nil {
		t.Fatal(err)
	}
	r, err = s.Claim(ctx)
	if err != nil || r.ID != second.ID {
		t.Fatalf("durable queued run lost: %+v %v", r, err)
	}
	messages, err := s.Messages(ctx, "owner", c.ID, 0, 100)
	if err != nil || len(messages) != 2 {
		t.Fatalf("messages lost: %v %v", messages, err)
	}
	events, err := s.Events(ctx, "owner", c.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range events {
		if e.Type == "run.interrupted" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("recovery repeated its event: %d", count)
	}
}

func TestMigrationChecksumDetectsUnexpectedSchemaEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE schema_migrations SET checksum='wrong'"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s, err = Open(path); err == nil {
		s.Close()
		t.Fatal("changed migration silently accepted")
	}
}

func TestSessionQueueUsesMessageOrderEvenWhenWallClockMovesBack(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	first := send(t, s, c, "first", "first")
	second := send(t, s, c, "second", "second")
	if _, err := s.db.Exec("UPDATE runs SET created_at='2000-01-01T00:00:00Z' WHERE id=?", second.ID); err != nil {
		t.Fatal(err)
	}
	claimed, err := s.Claim(ctx)
	if err != nil || claimed.ID != first.ID {
		t.Fatalf("clock skew reordered the session: %+v %v", claimed, err)
	}
}

func TestUpgradeFromOriginalSchemaPreservesReferencesAndUsage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	body, err := migrations.ReadFile("migrations/001_private_chat.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(string(body)); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(body)
	if _, err = db.Exec("CREATE TABLE schema_migrations(version TEXT PRIMARY KEY,checksum TEXT NOT NULL); INSERT INTO schema_migrations VALUES(?,?)", "001_private_chat.sql", hex.EncodeToString(digest[:])); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO agents VALUES('agent','owner','Legacy','','mock',0,'old'); INSERT INTO conversations VALUES('chat','owner','agent','Legacy','old'); INSERT INTO sessions VALUES('session','chat','agent',1,1); INSERT INTO messages VALUES('message','chat',1,'user','retained','old'); INSERT INTO runs(id,session_id,conversation_id,message_id,idempotency_key,runtime,status,input_seq,created_at) VALUES('run','session','chat','message','key','mock','completed',1,'old'); INSERT INTO usage_records(run_id,source,input_bytes,output_bytes) VALUES('run','mock',20,5);`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	agent, err := store.Agent(context.Background(), "owner", "agent")
	if err != nil || agent.ModelID != "" || agent.Name != "Legacy" {
		t.Fatalf("agent changed: %+v %v", agent, err)
	}
	messages, err := store.Messages(context.Background(), "owner", "chat", 0, 10)
	if err != nil || len(messages) != 1 || messages[0].Content != "retained" {
		t.Fatalf("lost conversation: %+v %v", messages, err)
	}
	usage, err := store.Usage(context.Background(), "owner", "run")
	if err != nil || usage.InputTokens != nil || usage.NetworkAttempts != nil {
		t.Fatalf("unknown usage fabricated: %+v %v", usage, err)
	}
	if _, err = store.CreateAgent(context.Background(), "owner", "Native", "", "mock"); err != nil {
		t.Fatal(err)
	}
	rows, err := store.db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("upgrade broke foreign key integrity")
	}
}

func TestLegacyGroupMigrationPreservesGraphAndForeignKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-group.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE schema_migrations(version TEXT PRIMARY KEY,checksum TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.Name() >= "012_codex_runtime.sql" {
			break
		}
		body, readErr := migrations.ReadFile("migrations/" + file.Name())
		if readErr != nil {
			t.Fatal(readErr)
		}
		if _, err = db.Exec(string(body)); err != nil {
			t.Fatalf("apply legacy migration %s: %v", file.Name(), err)
		}
		digest := sha256.Sum256(body)
		if _, err = db.Exec("INSERT INTO schema_migrations VALUES(?,?)", file.Name(), hex.EncodeToString(digest[:])); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("PRAGMA defer_foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`INSERT INTO agents(id,owner_id,name,instructions,runtime,archived,created_at,model_id) VALUES('legacy-agent','owner','Legacy member','','mock',0,'old','')`,
		`INSERT INTO groups(id,owner_id,name,leader_id,main_conversation_id,created_at) VALUES('legacy-group','owner','Legacy group','legacy-agent','legacy-conversation','old')`,
		`INSERT INTO conversations(id,owner_id,agent_id,title,created_at,group_id) VALUES('legacy-conversation','owner',NULL,'Legacy group','old','legacy-group')`,
		`INSERT INTO memberships(group_id,agent_id) VALUES('legacy-group','legacy-agent')`,
		`INSERT INTO sessions(id,conversation_id,agent_id,generation,committed_seq,last_run_id) VALUES('legacy-session','legacy-conversation','legacy-agent',1,2,'legacy-run')`,
		`INSERT INTO messages(id,conversation_id,seq,role,content,created_at,author_agent_id,mentions) VALUES('legacy-input','legacy-conversation',1,'user','retained request','old',NULL,'[]'),('legacy-reply','legacy-conversation',2,'assistant','retained reply','old','legacy-agent','[]')`,
		`INSERT INTO runs(id,session_id,conversation_id,message_id,idempotency_key,runtime,status,input_seq,created_at,model_id,agent_id,group_id) VALUES('legacy-run','legacy-session','legacy-conversation','legacy-input','legacy-idem','mock','completed',1,'old','','legacy-agent','legacy-group')`,
	}
	for _, statement := range statements {
		if _, err = tx.Exec(statement); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	agent, err := store.Agent(ctx, "owner", "legacy-agent")
	if err != nil || agent.Runtime != "mock" {
		t.Fatalf("legacy agent altered: %+v %v", agent, err)
	}
	group, err := store.Group(ctx, "owner", "legacy-group")
	if err != nil || group.MainConversationID != "legacy-conversation" {
		t.Fatalf("group graph lost: %+v %v", group, err)
	}
	messages, err := store.Messages(ctx, "owner", "legacy-conversation", 0, 20)
	if err != nil || len(messages) != 2 || messages[1].AuthorAgentID != "legacy-agent" {
		t.Fatalf("group messages lost: %+v %v", messages, err)
	}
	rows, err := store.db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("legacy group graph violates foreign keys after upgrade")
	}
}

func TestBackfillLegacyTaskCompletionRunUsesLastClaim(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "backfill.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE tasks(id TEXT PRIMARY KEY,status TEXT,completion_run_id TEXT,claim_run_id TEXT);
CREATE TABLE artifacts(task_id TEXT,source_run_id TEXT,status TEXT);
INSERT INTO tasks VALUES('current','completed',NULL,'run-current'),('reset','pending',NULL,NULL),('incomplete','completed',NULL,NULL);
INSERT INTO artifacts VALUES('current','run-old','approved');`); err != nil {
		t.Fatal(err)
	}
	migration, err := migrations.ReadFile("migrations/011_backfill_task_completion_run.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(string(migration)); err != nil {
		t.Fatal(err)
	}
	var current, reset, incomplete sql.NullString
	if err = db.QueryRow("SELECT completion_run_id FROM tasks WHERE id='current'").Scan(&current); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow("SELECT completion_run_id FROM tasks WHERE id='reset'").Scan(&reset); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow("SELECT completion_run_id FROM tasks WHERE id='incomplete'").Scan(&incomplete); err != nil {
		t.Fatal(err)
	}
	if !current.Valid || current.String != "run-current" || reset.Valid || incomplete.Valid {
		t.Fatalf("unexpected migration backfill: current=%+v reset=%+v incomplete=%+v", current, reset, incomplete)
	}
}

func TestBackfillTaskScopedSchedulerJobGoal(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "job-scope-backfill.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE tasks(id TEXT PRIMARY KEY,goal_id TEXT);
CREATE TABLE scheduler_jobs(id TEXT PRIMARY KEY,goal_id TEXT,task_id TEXT);
INSERT INTO tasks VALUES('linked-task','linked-goal'),('plain-task',NULL);
INSERT INTO scheduler_jobs VALUES('legacy-linked',NULL,'linked-task'),('legacy-plain',NULL,'plain-task'),('explicit-goal','explicit','linked-task');`); err != nil {
		t.Fatal(err)
	}
	migration, err := migrations.ReadFile("migrations/013_backfill_task_scoped_jobs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(string(migration)); err != nil {
		t.Fatal(err)
	}
	var linked, plain, explicit sql.NullString
	for id, target := range map[string]*sql.NullString{"legacy-linked": &linked, "legacy-plain": &plain, "explicit-goal": &explicit} {
		if err = db.QueryRow("SELECT goal_id FROM scheduler_jobs WHERE id=?", id).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if !linked.Valid || linked.String != "linked-goal" || plain.Valid || !explicit.Valid || explicit.String != "explicit" {
		t.Fatalf("unexpected Goal backfill: linked=%+v plain=%+v explicit=%+v", linked, plain, explicit)
	}
}
