package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func nativeFixture(t *testing.T) (*Store, NativeProfile, Agent, Conversation) {
	t.Helper()
	s, err := OpenNativeDevelopment(filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	p, err := s.SaveNativeProfile(context.Background(), "owner", "", 0, NativeProfile{Name: "Existing Pi", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateNativeAgent(context.Background(), "owner", "Assistant", "Be concise", p.ID, p.Generation)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateConversation(context.Background(), "owner", a.ID, "Private")
	if err != nil {
		t.Fatal(err)
	}
	return s, p, a, c
}

func nativeSession(t *testing.T, s *Store, c Conversation) NativeSession {
	t.Helper()
	ns, err := s.NativeSessions(context.Background(), "owner", c.ID)
	if err != nil || len(ns) == 0 {
		t.Fatalf("sessions: %+v %v", ns, err)
	}
	return ns[len(ns)-1]
}

func TestNativeSessionGetsOnlyBoundedAuthorizedMemoryAtBootstrap(t *testing.T) {
	s, _, a, c := nativeFixture(t)
	ctx := context.Background()
	global := createMemory(t, s, MemorySpec{ScopeType: "global", Kind: "fact", Content: "PUBLIC_BOOTSTRAP", Status: "active", Sensitivity: "normal"})
	personal := createMemory(t, s, MemorySpec{ScopeType: "agent", AgentID: a.ID, Kind: "preference", Content: "PERSONAL_BOOTSTRAP", Status: "active", Sensitivity: "normal"})
	foreignGroup, err := s.CreateNativeGroup(ctx, "owner", "Foreign project", []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	group := createMemory(t, s, MemorySpec{ScopeType: "group", GroupID: foreignGroup.ID, Kind: "decision", Content: "FOREIGN_GROUP_SECRET", Status: "active", Sensitivity: "normal"})
	membership := createMemory(t, s, MemorySpec{ScopeType: "membership", AgentID: a.ID, GroupID: foreignGroup.ID, Kind: "observation", Content: "FOREIGN_MEMBERSHIP_SECRET", Status: "active", Sensitivity: "normal"})
	restricted := createMemory(t, s, MemorySpec{ScopeType: "global", Kind: "fact", Content: "RESTRICTED_BOOTSTRAP", Status: "active", Sensitivity: "restricted"})
	run := send(t, s, c, "bootstrap-first", "first native turn")
	run, err = s.ClaimAvailable(ctx, ClaimLimits{Native: true})
	if err != nil || run.ID == "" {
		t.Fatalf("claim: %+v %v", run, err)
	}
	input, err := s.NativeInput(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(input.Memories) != 2 || input.Memories[0].ID == "" || (input.Memories[0].ID != global.ID && input.Memories[1].ID != global.ID) || (input.Memories[0].ID != personal.ID && input.Memories[1].ID != personal.ID) || input.Memories[0].ID == group.ID || input.Memories[1].ID == group.ID || input.Memories[0].ID == membership.ID || input.Memories[1].ID == membership.ID || input.Memories[0].ID == restricted.ID || input.Memories[1].ID == restricted.ID || !strings.Contains(input.Text, "PUBLIC_BOOTSTRAP") || !strings.Contains(input.Text, "PERSONAL_BOOTSTRAP") || strings.Contains(input.Text, "FOREIGN_GROUP_SECRET") || strings.Contains(input.Text, "FOREIGN_MEMBERSHIP_SECRET") || strings.Contains(input.Text, "RESTRICTED_BOOTSTRAP") {
		t.Fatalf("wrong new-session bootstrap: %+v", input)
	}
	if len(input.Text) > 12*1024 {
		t.Fatalf("bootstrap exceeded bounded input: %d bytes", len(input.Text))
	}
	if err = s.NativeDeliverySubmitted(ctx, run, "native-session-1"); err != nil {
		t.Fatal(err)
	}
	if err = s.NativeDeliveryAccepted(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err = s.CompleteNative(ctx, run, NativeOutcome{Text: "done", Settled: true, Stopped: true, Persisted: true}); err != nil {
		t.Fatal(err)
	}
	second := send(t, s, c, "bootstrap-second", "second native turn")
	second, err = s.ClaimAvailable(ctx, ClaimLimits{Native: true})
	if err != nil || second.ID == "" {
		t.Fatalf("second claim: %+v %v", second, err)
	}
	later, err := s.NativeInput(ctx, second)
	if err != nil || len(later.Memories) != 0 || strings.Contains(later.Text, "PUBLIC_BOOTSTRAP") || strings.Contains(later.Text, "PERSONAL_BOOTSTRAP") {
		t.Fatalf("memory snapshot repeated into existing Session: %+v %v", later, err)
	}
	search, err := s.NativeMemoryQuery(ctx, second.ID, second.SessionID, second.AgentID, second.NativeFence, "memory_search", "private-memory-search", json.RawMessage(`{"query":"BOOTSTRAP"}`))
	if err != nil || !strings.Contains(string(search), global.ID) || !strings.Contains(string(search), personal.ID) || strings.Contains(string(search), group.ID) || strings.Contains(string(search), membership.ID) || strings.Contains(string(search), restricted.ID) {
		t.Fatalf("private Session memory search crossed scope: %s %v", search, err)
	}
	archived := "archived"
	if _, err = s.UpdateMemory(ctx, "owner", global.ID, MemoryPatch{ExpectedRevision: 1, Status: &archived}); !errors.Is(err, ErrConflict) {
		t.Fatalf("active native Run allowed memory revocation: %v", err)
	}
	if err = s.NativeDeliverySubmitted(ctx, second, "native-session-1"); err != nil {
		t.Fatal(err)
	}
	if err = s.NativeDeliveryAccepted(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err = s.CompleteNative(ctx, second, NativeOutcome{Text: "done", Settled: true, Stopped: true, Persisted: true}); err != nil {
		t.Fatal(err)
	}
	queued := send(t, s, c, "queued-before-retirement", "pending instruction on old context")
	independent, err := s.CreateConversation(ctx, "owner", a.ID, "Unexposed context")
	if err != nil {
		t.Fatal(err)
	}
	pending := send(t, s, independent, "independent", "pending instruction on unexposed context")
	if _, err = s.db.ExecContext(ctx, `CREATE TRIGGER fail_memory_cancel_event BEFORE INSERT ON events
		WHEN NEW.type='run.cancelled' BEGIN SELECT RAISE(ABORT,'injected memory retirement failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateMemory(ctx, "owner", global.ID, MemoryPatch{ExpectedRevision: 1, Status: &archived}); err == nil || !strings.Contains(err.Error(), "injected memory retirement failure") {
		t.Fatalf("expected cancellation event persistence failure: %v", err)
	}
	if got, err := s.Memory(ctx, "owner", global.ID); err != nil || got.Revision != 1 || got.Status != "active" {
		t.Fatalf("memory change escaped rollback: %+v %v", got, err)
	}
	if got := nativeSession(t, s, c); got.State != "ready" {
		t.Fatalf("Session retirement escaped rollback: %+v", got)
	}
	if got, err := s.Run(ctx, "owner", queued.ID); err != nil || got.Status != "queued" {
		t.Fatalf("Run cancellation escaped rollback: %+v %v", got, err)
	}
	if _, err = s.db.ExecContext(ctx, `DROP TRIGGER fail_memory_cancel_event`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateMemory(ctx, "owner", global.ID, MemoryPatch{ExpectedRevision: 1, Status: &archived}); err != nil {
		t.Fatalf("archive after settled native context failed: %v", err)
	}
	if got, err := s.Run(ctx, "owner", queued.ID); err != nil || got.Status != "cancelled" || got.ErrorCode == nil || *got.ErrorCode != "memory_context_invalidated" || got.NativeFence != 0 {
		t.Fatalf("queued Run survived Session retirement: %+v %v", got, err)
	}
	if got, err := s.Run(ctx, "owner", pending.ID); err != nil || got.Status != "queued" {
		t.Fatalf("unexposed Session lost its queued Run: %+v %v", got, err)
	}
	if next := claimNative(t, s); next.ID != pending.ID {
		t.Fatalf("wrong Run claimed after retirement: %+v", next)
	}
	if got := nativeSession(t, s, c); got.State != "retired" || got.ErrorCode != "memory_context_invalidated" {
		t.Fatalf("memory revocation left old native context usable: %+v", got)
	}
	if _, _, _, err = s.SendMessage(ctx, "owner", c.ID, "old-context-reuse", "must not reuse invalidated context", nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("message reused memory-invalidated native Session: %v", err)
	}
}

func TestRecoverCancelsPreviouslyQueuedRunOnMemoryRetiredSession(t *testing.T) {
	s, _, _, chat := nativeFixture(t)
	ctx := t.Context()
	run := send(t, s, chat, "previously-queued", "instruction on retired context")
	if _, err := s.db.ExecContext(ctx, `UPDATE native_sessions SET state='retired',error_code='memory_context_invalidated' WHERE session_id=?`, run.SessionID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.Recover(ctx); err != nil {
			t.Fatal(err)
		}
	}
	_, replay, replayed, err := s.Send(ctx, "owner", chat.ID, "previously-queued", "instruction on retired context")
	if err != nil || !replayed || replay.ID != run.ID || replay.Status != "cancelled" || replay.ErrorCode == nil || *replay.ErrorCode != "memory_context_invalidated" {
		t.Fatalf("replay after recovery: %+v %v %v", replay, replayed, err)
	}
	var events, claims int
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM events WHERE conversation_id=? AND type='run.cancelled'),
		(SELECT count(*) FROM native_execution_claims WHERE run_id=?)`, chat.ID, run.ID).Scan(&events, &claims); err != nil || events != 1 || claims != 0 {
		t.Fatalf("recovery events=%d claims=%d: %v", events, claims, err)
	}
}

func TestArchiveNativeProfileRejectsBoundAgentAndRetainsGenerations(t *testing.T) {
	s, profile, agent, _ := nativeFixture(t)
	ctx := context.Background()
	if err := s.ArchiveNativeProfile(ctx, "owner", profile.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("bound Profile archive returned %v", err)
	}
	if err := s.ArchiveAgent(ctx, "owner", agent.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.ArchiveNativeProfile(ctx, "owner", profile.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.NativeProfile(ctx, "owner", profile.ID, profile.Generation); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archived Profile remained visible: %v", err)
	}
	var generations int
	if err := s.db.QueryRow("SELECT count(*) FROM native_profiles WHERE id=?", profile.ID).Scan(&generations); err != nil || generations != 1 {
		t.Fatalf("Profile generation was deleted: %d %v", generations, err)
	}
}

func TestNativeProfilesAreImmutableReferencesAndOwnerScoped(t *testing.T) {
	s, p, a, _ := nativeFixture(t)
	ctx := context.Background()
	if _, err := s.NativeProfile(ctx, "other", p.ID, p.Generation); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign profile read: %v", err)
	}
	if profiles, err := s.NativeProfiles(ctx, "other"); err != nil || len(profiles) != 0 {
		t.Fatalf("foreign list: %+v %v", profiles, err)
	}
	if _, err := s.SaveNativeProfile(ctx, "other", p.ID, 1, p); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign update: %v", err)
	}
	if _, err := s.CreateNativeAgent(ctx, "other", "Injected", "", p.ID, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign binding: %v", err)
	}
	if _, err := s.NativeBinding(ctx, "other", a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign binding read: %v", err)
	}
	if _, err := s.CreateAgent(ctx, "owner", "Bypass", "", "pi-native"); !errors.Is(err, ErrConflict) {
		t.Fatalf("unbound native Agent created: %v", err)
	}

	changed := p
	changed.CWD = "/other-work"
	changed.AgentDir = "/selected/pi-profile"
	p2, err := s.SaveNativeProfile(ctx, "owner", p.ID, 1, changed)
	if err != nil || p2.Generation != 2 {
		t.Fatalf("revision: %+v %v", p2, err)
	}
	old, err := s.NativeProfile(ctx, "owner", p.ID, 1)
	if err != nil || old != p {
		t.Fatalf("old profile mutated: %+v %v", old, err)
	}
	binding, err := s.NativeBinding(ctx, "owner", a.ID)
	if err != nil || binding.ProfileGeneration != 1 {
		t.Fatalf("implicit rebind: %+v %v", binding, err)
	}
	profiles, err := s.NativeProfiles(ctx, "owner")
	if err != nil || len(profiles) != 1 || profiles[0] != p2 {
		t.Fatalf("latest list: %+v %v", profiles, err)
	}
	if _, err := s.SaveNativeProfile(ctx, "owner", p.ID, 1, changed); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	for _, mode := range []string{"isolated", "autonomous", ""} {
		bad := p
		bad.TrustMode = mode
		if _, err := s.SaveNativeProfile(ctx, "owner", "", 0, bad); !errors.Is(err, ErrConflict) {
			t.Fatalf("unsupported trust mode %q: %v", mode, err)
		}
	}
	for _, path := range []string{"relative", "/work/../other", "/work\x00bad"} {
		bad := p
		bad.CWD = path
		if _, err := s.SaveNativeProfile(ctx, "owner", "", 0, bad); !errors.Is(err, ErrConflict) {
			t.Fatalf("bad path %q: %v", path, err)
		}
	}
	for _, duration := range []int{0, 4, 3601} {
		bad := p
		bad.MaxRunSeconds = duration
		if _, err := s.SaveNativeProfile(ctx, "owner", "", 0, bad); !errors.Is(err, ErrConflict) {
			t.Fatalf("unbounded duration %d: %v", duration, err)
		}
	}
	// Paths intentionally don't exist: saving a reference must not launch Pi,
	// read account files, validate login or claim enforceable OS isolation.
}

func TestNativeProfileConcurrentCASHasOneWinner(t *testing.T) {
	s, p, _, _ := nativeFixture(t)
	results := make(chan error, 8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { _, err := s.SaveNativeProfile(context.Background(), "owner", p.ID, 1, p); results <- err })
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatalf("revision winners=%d", success)
	}
}

func TestNativeConversationGenerationAndAtomicCurrentTurnQueue(t *testing.T) {
	s, p, a, c := nativeFixture(t)
	ctx := context.Background()
	first := nativeSession(t, s, c)
	other, err := s.CreateConversation(ctx, "owner", a.ID, "Separate")
	if err != nil {
		t.Fatal(err)
	}
	if next := nativeSession(t, s, other); next.SessionID == first.SessionID || next.Reference == first.Reference {
		t.Fatal("private contexts shared")
	}
	if first.NativeID != "" || first.State != "new" || filepath.IsAbs(first.Reference) || filepath.Base(first.Reference) != first.Reference {
		t.Fatalf("fabricated native reference: %+v", first)
	}
	r1 := send(t, s, c, "one", "first current turn")
	r2 := send(t, s, c, "two", "second current turn")
	if r1.SessionID != first.SessionID || r2.SessionID != first.SessionID {
		t.Fatal("task switch recreated session")
	}
	var delivery, attempt int
	if err = s.db.QueryRow("SELECT count(*),sum(attempt) FROM native_deliveries WHERE state='pending'").Scan(&delivery, &attempt); err != nil || delivery != 2 || attempt != 0 {
		t.Fatalf("delivery transaction: %d %d %v", delivery, attempt, err)
	}
	_, replay, replayed, err := s.Send(ctx, "owner", c.ID, "one", "first current turn")
	if err != nil || !replayed || replay.ID != r1.ID {
		t.Fatalf("duplicate delivery: %+v %v %v", replay, replayed, err)
	}
	if _, err = s.Claim(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("legacy service claimed native work: %v", err)
	}
	if _, err = s.Input(ctx, r1); !errors.Is(err, ErrConflict) {
		t.Fatalf("legacy history assembler input: %v", err)
	}
	if _, err = s.RebindNativeAgent(ctx, "owner", a.ID, p.ID, 1, 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("no-op bind accepted: %v", err)
	}
	p2, err := s.SaveNativeProfile(ctx, "owner", p.ID, 1, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RebindNativeAgent(ctx, "owner", a.ID, p.ID, p2.Generation, 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("rebind while queued: %v", err)
	}
	if _, err = s.CreateGroup(ctx, "owner", "Not yet supported", []string{a.ID}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("native member admitted to legacy group: %v", err)
	}
	if _, err = s.NativeSessions(ctx, "other", c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign native references: %v", err)
	}

	for _, r := range []Run{r1, r2} {
		if _, err = s.Cancel(ctx, "owner", r.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.RebindNativeAgent(ctx, "other", a.ID, p.ID, 2, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign rebind: %v", err)
	}
	binding, err := s.RebindNativeAgent(ctx, "owner", a.ID, p.ID, 2, 1)
	if err != nil || binding.Generation != 2 {
		t.Fatalf("explicit rebind: %+v %v", binding, err)
	}
	if _, err = s.RebindNativeAgent(ctx, "owner", a.ID, p.ID, 1, 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale rebind accepted: %v", err)
	}
	r3 := send(t, s, c, "three", "new authorized profile")
	next := nativeSession(t, s, c)
	if r3.SessionID == first.SessionID || next.Generation != 2 || next.ProfileGeneration != 2 {
		t.Fatalf("wrong generation: %+v", next)
	}
	sessions, err := s.NativeSessions(ctx, "owner", c.ID)
	if err != nil || len(sessions) != 2 || sessions[0].State != "retired" || sessions[0].Reference != first.Reference {
		t.Fatalf("old reference lost: %+v %v", sessions, err)
	}
	var history int
	if err = s.db.QueryRow("SELECT count(*) FROM context_batches").Scan(&history); err != nil || history != 0 {
		t.Fatalf("platform model history created: %d %v", history, err)
	}
	var count int
	if err = s.db.QueryRow("SELECT count(*) FROM messages WHERE conversation_id=?", c.ID).Scan(&count); err != nil || count != 3 {
		t.Fatalf("business chat not preserved: %d %v", count, err)
	}
}

func TestNativeDegradedAndQuarantinedReferencesDoNotRebuild(t *testing.T) {
	for _, state := range []string{"degraded", "quarantined", "retired"} {
		t.Run(state, func(t *testing.T) {
			s, p, a, c := nativeFixture(t)
			ctx := context.Background()
			n := nativeSession(t, s, c)
			if _, err := s.db.Exec("UPDATE native_sessions SET state=? WHERE session_id=?", state, n.SessionID); err != nil {
				t.Fatal(err)
			}
			if _, _, _, err := s.Send(ctx, "owner", c.ID, "blocked", "must not be sent"); !errors.Is(err, ErrConflict) {
				t.Fatalf("unsafe reference accepted: %v", err)
			}
			var messages, deliveries int
			if err := s.db.QueryRow("SELECT (SELECT count(*) FROM messages),(SELECT count(*) FROM native_deliveries)").Scan(&messages, &deliveries); err != nil || messages != 0 || deliveries != 0 {
				t.Fatalf("rejected send not atomic: %d %d %v", messages, deliveries, err)
			}
			if state == "quarantined" {
				p2, err := s.SaveNativeProfile(ctx, "owner", p.ID, 1, p)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = s.RebindNativeAgent(ctx, "owner", a.ID, p2.ID, 2, 1); !errors.Is(err, ErrConflict) {
					t.Fatalf("quarantine cleared by rebind: %v", err)
				}
			}
			if current := nativeSession(t, s, c); current.SessionID != n.SessionID || current.State != state {
				t.Fatal("reference silently replaced")
			}
		})
	}
}

func TestNativeModeIsExplicitAndNeverMigratesLegacyDeployment(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "legacy.db")
	s, err := Open(legacy)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a, err := s.CreateAgent(ctx, "owner", "Preserved", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateConversation(ctx, "owner", a.ID, "Old chat")
	if err != nil {
		t.Fatal(err)
	}
	send(t, s, c, "key", "preserve me")
	if err = s.PrepareBackup(ctx); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if bad, err := OpenNativeDevelopment(legacy); err == nil {
		bad.Close()
		t.Fatal("legacy deployment silently opted into native schema")
	}
	s, err = Open(legacy)
	if err != nil {
		t.Fatal(err)
	}
	var versions int
	if err = s.db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&versions); err != nil || versions != 14 {
		t.Fatalf("legacy schema changed: %d %v", versions, err)
	}
	msgs, err := s.Messages(ctx, "owner", c.ID, 0, 10)
	if err != nil || len(msgs) != 1 || msgs[0].Content != "preserve me" {
		t.Fatalf("legacy data mutated: %+v %v", msgs, err)
	}
	s.Close()
	native := filepath.Join(root, "native.db")
	s, err = OpenNativeDevelopment(native)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if bad, err := Open(native); err == nil {
		bad.Close()
		t.Fatal("legacy executor can open native database")
	}
	s, err = OpenNativeDevelopment(native)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&versions); err != nil || versions != 37 {
		t.Fatalf("native migrations=%d %v", versions, err)
	}
}

// Dry-run/rollback on generated legacy data ONLY. This is schema evidence, not
// qualification to migrate a deployment's references or unknown side effects.
func TestNativeMigrationDryRunBackupAndRollback(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	send(t, s, c, "retained", "legacy message")
	if err := s.PrepareBackup(ctx); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(s.privateRoot, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(t.TempDir(), "backup.db")
	if err = os.WriteFile(backup, original, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(backup)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("backup permissions: %v %v", info, err)
	}
	db, err := sql.Open("sqlite", backup+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	snapshot := func(q interface {
		Query(string, ...any) (*sql.Rows, error)
	}) map[string]int {
		t.Helper()
		out := map[string]int{}
		rows, err := q.Query("SELECT name FROM sqlite_master WHERE type='table'")
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for rows.Next() {
			var name string
			if err = rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			names = append(names, name)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			rows, err = q.Query(`SELECT count(*) FROM "` + strings.ReplaceAll(name, `"`, `""`) + `"`)
			if err != nil {
				t.Fatal(err)
			}
			if !rows.Next() {
				t.Fatal("missing count")
			}
			var n int
			if err = rows.Scan(&n); err != nil {
				t.Fatal(err)
			}
			rows.Close()
			out[name] = n
		}
		return out
	}
	before := snapshot(db)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	body, err := migrations.ReadFile("migrations/014_native_chat.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(string(body)); err != nil {
		t.Fatal(err)
	}
	after := snapshot(tx)
	for table, count := range before {
		if after[table] != count {
			t.Fatalf("lost rows in %s: %d -> %d", table, count, after[table])
		}
	}
	rows, err := tx.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("migration broke foreign keys")
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		t.Fatal(err)
	}
	var content string
	if err = tx.QueryRow("SELECT content FROM messages WHERE conversation_id=?", c.ID).Scan(&content); err != nil || content != "legacy message" {
		t.Fatalf("legacy content: %q %v", content, err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if restored := snapshot(db); !reflect.DeepEqual(before, restored) {
		t.Fatalf("rollback changed schema/counts: %v != %v", before, restored)
	}
	db.Close()
	restored, err := Open(backup)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	msgs, err := restored.Messages(ctx, "owner", c.ID, 0, 10)
	if err != nil || len(msgs) != 1 || msgs[0].Content != "legacy message" {
		t.Fatalf("backup restore: %+v %v", msgs, err)
	}
}

func TestNativeSingleWriterAndCancellationCannotReleaseUnreconciledReference(t *testing.T) {
	s, p, a, c := nativeFixture(t)
	ctx := context.Background()
	r1 := send(t, s, c, "first", "first")
	r2 := send(t, s, c, "second", "queued before claim")
	claimed, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true})
	if err != nil || claimed.ID != r1.ID {
		t.Fatalf("native claim: %+v %v", claimed, err)
	}
	if ns := nativeSession(t, s, c); ns.State != "busy" {
		t.Fatalf("no durable process ownership: %+v", ns)
	}
	r3 := send(t, s, c, "third", "queued while running")
	if r3.SessionID != r2.SessionID {
		t.Fatal("busy session replaced")
	}
	if _, err = s.ClaimAvailable(ctx, ClaimLimits{Native: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("double writer: %v", err)
	}
	other, err := s.CreateConversation(ctx, "owner", a.ID, "Independent")
	if err != nil {
		t.Fatal(err)
	}
	independent := send(t, s, other, "one", "independent")
	if _, err := s.ClaimAvailable(ctx, ClaimLimits{Native: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("durable ownership did not serialize native claims: %v", err)
	}
	// Cancellation records user intent, not evidence the native process exited.
	if _, err = s.Cancel(ctx, "owner", r1.ID); err != nil {
		t.Fatal(err)
	}
	if ns := nativeSession(t, s, c); ns.State != "quarantined" {
		t.Fatalf("cancel released resources: %+v", ns)
	}
	if _, err = s.ClaimAvailable(ctx, ClaimLimits{Native: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("queued run bypassed quarantine: %v", err)
	}
	var state string
	if err = s.db.QueryRow("SELECT state FROM native_deliveries WHERE run_id=?", r1.ID).Scan(&state); err != nil || state != "unknown" {
		t.Fatalf("cancel delivered certainty: %s %v", state, err)
	}
	// Even after the operator cancels every queued run, changing Profile cannot
	// serve as a shortcut around unknown native resource ownership.
	for _, r := range []Run{r2, r3, independent} {
		if _, err = s.Cancel(ctx, "owner", r.ID); err != nil {
			t.Fatal(err)
		}
	}
	p2, err := s.SaveNativeProfile(ctx, "owner", p.ID, 1, p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RebindNativeAgent(ctx, "owner", a.ID, p2.ID, 2, 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("profile change cleared unknown resources: %v", err)
	}
	if err = s.ArchiveAgent(ctx, "owner", a.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("archive hid unknown native ownership: %v", err)
	}
}

func TestNativeRestartKeepsUnknownWorkAndDoesNotAssembleHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "native.db")
	s, err := OpenNativeDevelopment(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p, err := s.SaveNativeProfile(ctx, "owner", "", 0, NativeProfile{Name: "Pi", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 30})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateNativeAgent(ctx, "owner", "Pi", "", p.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateConversation(ctx, "owner", a.ID, "Restart")
	if err != nil {
		t.Fatal(err)
	}
	first := send(t, s, c, "one", "first")
	queued := send(t, s, c, "two", "queued")
	if _, err = s.ClaimAvailable(ctx, ClaimLimits{Native: true}); err != nil {
		t.Fatal(err)
	}
	original := nativeSession(t, s, c)
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = OpenNativeDevelopment(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	restored := nativeSession(t, s, c)
	if restored.Reference != original.Reference || restored.SessionID != original.SessionID || restored.State != "quarantined" {
		t.Fatalf("restart silently rebuilt: %+v", restored)
	}
	run, err := s.Run(ctx, "owner", first.ID)
	if err != nil || run.Status != "interrupted" {
		t.Fatalf("unknown run: %+v %v", run, err)
	}
	run, err = s.Run(ctx, "owner", queued.ID)
	if err != nil || run.Status != "queued" {
		t.Fatalf("pending user instruction discarded: %+v %v", run, err)
	}
	if _, err = s.ClaimAvailable(ctx, ClaimLimits{Native: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown replay: %v", err)
	}
	var history int
	if err = s.db.QueryRow("SELECT count(*) FROM context_batches").Scan(&history); err != nil || history != 0 {
		t.Fatalf("history recreated: %d %v", history, err)
	}
	events, err := s.Events(ctx, "owner", c.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if events[len(events)-1].Type != "run.interrupted" {
		t.Fatal("restart state unavailable to existing SSE")
	}
}
