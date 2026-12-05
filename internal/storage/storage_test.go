package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"groupbot/internal/runtime"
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

func TestQueuedContextIncludesPriorReplyButNotFutureUser(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	r1 := send(t, s, c, "one", "first")
	r2 := send(t, s, c, "two", "second")
	send(t, s, c, "three", "future-user")
	claimed, err := s.Claim(ctx)
	if err != nil || claimed.ID != r1.ID {
		t.Fatalf("claim: %+v %v", claimed, err)
	}
	if _, err := s.Claim(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session double active: %v", err)
	}
	input, err := s.Input(ctx, claimed)
	if err != nil || len(input.History) != 0 {
		t.Fatalf("future input leaked: %+v %v", input, err)
	}
	if err := s.PrepareContext(ctx, claimed, 100, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, claimed, runtime.Result{Text: "first-reply", Usage: runtime.Usage{Source: "mock"}}, 100); err != nil {
		t.Fatal(err)
	}
	claimed, err = s.Claim(ctx)
	if err != nil || claimed.ID != r2.ID {
		t.Fatalf("second claim: %+v %v", claimed, err)
	}
	input, err = s.Input(ctx, claimed)
	if err != nil {
		t.Fatal(err)
	}
	if len(input.History) != 2 || input.History[0].Content != "first-reply" || input.Current.Content != "second" {
		t.Fatalf("wrong queued context: %+v", input)
	}
	for _, m := range input.History {
		if m.Content == "future-user" {
			t.Fatal("future user leaked")
		}
	}
	if _, err := s.Cancel(ctx, "owner", r2.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, claimed, runtime.Result{Text: "late reply", Usage: runtime.Usage{Source: "mock"}}, 100); !errors.Is(err, ErrInactive) {
		t.Fatalf("late completion accepted: %v", err)
	}
	messages, err := s.Messages(ctx, "owner", c.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 4 {
		t.Fatalf("late message persisted: %+v", messages)
	}
	u, err := s.Usage(ctx, "owner", r1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if u.Source != "mock" || u.InputTokens != nil || u.CostUSD != nil {
		t.Fatalf("mock usage misrepresented: %+v", u)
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
	if _, err = store.CreateAgent(context.Background(), "owner", "Native", "", "pi", "local"); err != nil {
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

func TestNativeCompletionRequiresMatchingReceipt(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	a, err := s.CreateAgent(ctx, "owner", "Pi", "", "pi", "local")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateConversation(ctx, "owner", a.ID, "Private")
	if err != nil {
		t.Fatal(err)
	}
	r := send(t, s, c, "one", "hello")
	r, err = s.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.PrepareContext(ctx, r, 100, 0); err != nil {
		t.Fatal(err)
	}
	result := runtime.Result{Text: "unconfirmed", Usage: runtime.Usage{Source: "unknown"}}
	if err = s.Finish(ctx, r, result, 100); !errors.Is(err, ErrConflict) {
		t.Fatalf("missing receipt committed: %v", err)
	}
	result.Receipt = &runtime.Receipt{RunID: r.ID, SessionID: "another-session"}
	if err = s.Finish(ctx, r, result, 100); !errors.Is(err, ErrConflict) {
		t.Fatalf("foreign receipt committed: %v", err)
	}
	current, err := s.Run(ctx, "owner", r.ID)
	if err != nil || current.Status != "running" {
		t.Fatalf("state mutated: %+v %v", current, err)
	}
}

func TestGroupMigrationPreservesNativeCommitChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "native-v2.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE schema_migrations(version TEXT PRIMARY KEY,checksum TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"001_private_chat.sql", "002_pi_sessions.sql"} {
		body, err := migrations.ReadFile("migrations/" + version)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(string(body)); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(body)
		if _, err = db.Exec("INSERT INTO schema_migrations VALUES(?,?)", version, hex.EncodeToString(sum[:])); err != nil {
			t.Fatal(err)
		}
	}
	receipt := `{"run_id":"native-run","session_id":"native-session","native_file":"retained.jsonl"}`
	if _, err = db.Exec(`INSERT INTO agents VALUES('native-agent','owner','Native','','pi',0,'old','legacy-model'); INSERT INTO conversations VALUES('native-chat','owner','native-agent','Private','old'); INSERT INTO sessions VALUES('native-session','native-chat','native-agent',1,1,'native-run'); INSERT INTO messages VALUES('input','native-chat',1,'user','original','old'),('reply','native-chat',2,'assistant','retained reply','old'); INSERT INTO runs(id,session_id,conversation_id,message_id,idempotency_key,runtime,status,input_seq,created_at,model_id) VALUES('native-run','native-session','native-chat','input','native-key','pi','completed',1,'old','legacy-model'); INSERT INTO context_batches VALUES('native-run','native-session',1,1,100,0,'committed',?); INSERT INTO usage_records(run_id,source,input_bytes,output_bytes,input_tokens,cached_input_tokens,network_attempts) VALUES('native-run','provider-stream',100,14,21,5,1);`, receipt); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	r, err := s.Run(ctx, "owner", "native-run")
	if err != nil || r.AgentID != "native-agent" || r.ModelID != "legacy-model" || r.GroupID != "" {
		t.Fatalf("run identity changed: %+v %v", r, err)
	}
	input, err := s.Input(ctx, r)
	if err != nil || input.LastCommittedRunID != "native-run" {
		t.Fatalf("native pointer lost: %+v %v", input, err)
	}
	var stored string
	if err = s.db.QueryRow("SELECT runtime_receipt FROM context_batches WHERE run_id=?", r.ID).Scan(&stored); err != nil || stored != receipt {
		t.Fatalf("receipt changed: %s %v", stored, err)
	}
	usage, err := s.Usage(ctx, "owner", r.ID)
	if err != nil || usage.CachedInputTokens == nil || *usage.CachedInputTokens != 5 || usage.CostUSD != nil {
		t.Fatalf("usage changed: %+v %v", usage, err)
	}
	messages, err := s.Messages(ctx, "owner", "native-chat", 0, 100)
	if err != nil || len(messages) != 2 || messages[1].AuthorAgentID != "native-agent" {
		t.Fatalf("authorship lost: %+v %v", messages, err)
	}
	_, runs, replayed, err := s.SendMessage(ctx, "owner", "native-chat", "native-key", "original", nil)
	if err != nil || !replayed || len(runs) != 1 || runs[0].ID != r.ID {
		t.Fatalf("legacy retry re-executed: %+v %v", runs, err)
	}
	codexAgent, err := s.CreateAgent(ctx, "owner", "Codex member", "", "codex", "codex-main")
	if err != nil || codexAgent.Runtime != "codex" || codexAgent.ModelID != "codex-main" {
		t.Fatalf("Codex Agent migration constraint failed: %+v %v", codexAgent, err)
	}
	if _, err = s.CreateConversation(ctx, "owner", codexAgent.ID, "Codex session"); err != nil {
		t.Fatal(err)
	}
	foreignKeys, err := s.db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer foreignKeys.Close()
	if foreignKeys.Next() {
		t.Fatal("Codex Agent table rebuild broke existing foreign keys")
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

func TestCodexRuntimeMigrationPreservesLegacyGroupGraph(t *testing.T) {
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
		`INSERT INTO agents(id,owner_id,name,instructions,runtime,archived,created_at,model_id) VALUES('legacy-agent','owner','Legacy Pi member','','pi',0,'old','legacy-model')`,
		`INSERT INTO groups(id,owner_id,name,leader_id,main_conversation_id,created_at) VALUES('legacy-group','owner','Legacy group','legacy-agent','legacy-conversation','old')`,
		`INSERT INTO conversations(id,owner_id,agent_id,title,created_at,group_id) VALUES('legacy-conversation','owner',NULL,'Legacy group','old','legacy-group')`,
		`INSERT INTO memberships(group_id,agent_id) VALUES('legacy-group','legacy-agent')`,
		`INSERT INTO sessions(id,conversation_id,agent_id,generation,committed_seq,last_run_id) VALUES('legacy-session','legacy-conversation','legacy-agent',1,2,'legacy-run')`,
		`INSERT INTO messages(id,conversation_id,seq,role,content,created_at,author_agent_id,mentions) VALUES('legacy-input','legacy-conversation',1,'user','retained group request','old',NULL,'[]'),('legacy-reply','legacy-conversation',2,'assistant','retained group reply','old','legacy-agent','[]')`,
		`INSERT INTO runs(id,session_id,conversation_id,message_id,idempotency_key,runtime,status,input_seq,created_at,model_id,agent_id,group_id) VALUES('legacy-run','legacy-session','legacy-conversation','legacy-input','legacy-idem','pi','completed',1,'old','legacy-model','legacy-agent','legacy-group')`,
	}
	for _, statement := range statements {
		if _, err = tx.Exec(statement); err != nil {
			_ = tx.Rollback()
			t.Fatalf("insert legacy group graph (%s): %v", statement, err)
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
	if err != nil || agent.Runtime != "pi" || agent.ModelID != "legacy-model" {
		t.Fatalf("legacy agent altered: %+v %v", agent, err)
	}
	group, err := store.Group(ctx, "owner", "legacy-group")
	if err != nil || group.MainConversationID != "legacy-conversation" {
		t.Fatalf("group graph lost: %+v %v", group, err)
	}
	members, err := store.Members(ctx, "owner", "legacy-group")
	if err != nil || len(members) != 1 || members[0].AgentID != "legacy-agent" {
		t.Fatalf("membership lost: %+v %v", members, err)
	}
	run, err := store.Run(ctx, "owner", "legacy-run")
	if err != nil || run.AgentID != "legacy-agent" || run.GroupID != "legacy-group" || run.Runtime != "pi" {
		t.Fatalf("run linkage lost: %+v %v", run, err)
	}
	messages, err := store.Messages(ctx, "owner", "legacy-conversation", 0, 20)
	if err != nil || len(messages) != 2 || messages[1].AuthorAgentID != "legacy-agent" {
		t.Fatalf("group messages lost: %+v %v", messages, err)
	}
	if _, err = store.CreateAgent(ctx, "owner", "New Codex member", "", "codex", "codex-model"); err != nil {
		t.Fatalf("Codex Agent CHECK unavailable after populated upgrade: %v", err)
	}
	rows, err := store.db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("legacy group graph violates foreign keys after Codex migration")
	}
}
