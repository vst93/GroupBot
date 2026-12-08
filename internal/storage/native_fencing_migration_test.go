package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestNativeFencingMigrationDryRunRollbackAndRecovery(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	path := filepath.Join(root, "v15.db")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer func() { db.Close() }()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.Exec("CREATE TABLE schema_migrations(version TEXT PRIMARY KEY,checksum TEXT NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.Name() > "015_native_execution_fencing.sql" {
			continue
		}
		body, err := migrations.ReadFile("migrations/" + file.Name())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(string(body)); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(body)
		if _, err = tx.Exec("INSERT INTO schema_migrations VALUES(?,?)", file.Name(), hex.EncodeToString(sum[:])); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	// Seed only generated old development state, without running the new claimer.
	// The Profile row is written with the v15 column set: current SaveNativeProfile
	// also writes columns that only exist in later migrations.
	old := &Store{db: db, nativeDevelopment: true}
	p := NativeProfile{ID: "profile-v15", Generation: 1, Name: "v14 reference", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 30, CreatedAt: now()}
	if _, err = db.Exec("INSERT INTO native_profiles(id,generation,owner_id,name,binary_path,cwd,agent_dir,trust_mode,max_run_seconds,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)", p.ID, p.Generation, "owner", p.Name, p.BinaryPath, p.CWD, p.AgentDir, p.TrustMode, p.MaxRunSeconds, p.CreatedAt); err != nil {
		t.Fatal(err)
	}
	a, err := old.CreateNativeAgent(ctx, "owner", "Preserved native identity", "", p.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	c, err := old.CreateConversation(ctx, "owner", a.ID, "Preserved conversation")
	if err != nil {
		t.Fatal(err)
	}
	first := send(t, old, c, "one", "preserved uncertain input")
	second := send(t, old, c, "two", "preserved pending input")
	if _, err = db.Exec("UPDATE runs SET status='running' WHERE id=?", first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE native_sessions SET state='busy',native_id='original-native-id' WHERE session_id=?", first.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE native_deliveries SET state='submitted',attempt=1 WHERE run_id=?", first.ID); err != nil {
		t.Fatal(err)
	}
	before := nativeSession(t, old, c)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(root, "v15-backup.db")
	if err = os.WriteFile(backup, bytes, 0600); err != nil {
		t.Fatal(err)
	}
	db, err = sql.Open("sqlite", path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	tx, err = db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	body, err := migrations.ReadFile("migrations/016_native_group_delivery.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(string(body)); err != nil {
		t.Fatal(err)
	}
	var count, fence int
	if err = tx.QueryRow("SELECT count(*) FROM native_execution_claims").Scan(&count); err != nil || count != 0 {
		t.Fatal("migration fabricated old claims")
	}
	if err = tx.QueryRow("SELECT execution_fence FROM native_sessions WHERE session_id=?", first.SessionID).Scan(&fence); err != nil || fence != 0 {
		t.Fatal("migration fabricated old fence")
	}
	rows, err := tx.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("migration broke foreign keys")
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='native_message_deliveries'").Scan(&count); err != nil || count != 0 {
		t.Fatal("dry run was not rolled back")
	}
	db.Close()
	store, err := OpenNativeDevelopment(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	after := nativeSession(t, store, c)
	if after.Reference != before.Reference || after.NativeID != before.NativeID || after.State != "quarantined" {
		t.Fatal("upgrade rebuilt or released unreconciled context")
	}
	r, err := store.Run(ctx, "owner", first.ID)
	if err != nil || r.Status != "interrupted" || r.NativeFence != 0 {
		t.Fatalf("old unknown work changed: %+v %v", r, err)
	}
	if r, err = store.Run(ctx, "owner", second.ID); err != nil || r.Status != "queued" {
		t.Fatal("upgrade dropped pending user work")
	}
	if _, err = store.ClaimAvailable(ctx, ClaimLimits{Native: true}); err == nil {
		t.Fatal("upgraded unknown resource was reused")
	}
	for table, want := range map[string]int{"agents": 1, "messages": 2, "runs": 2, "native_profiles": 1, "native_sessions": 1, "native_deliveries": 2, "native_execution_claims": 0, "schema_migrations": 43} {
		if err = store.db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != want {
			t.Fatalf("%s count=%d want=%d err=%v", table, count, want, err)
		}
	}
	if err = store.IntegrityCheck(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	// Restoring the generated v15 backup is the rollback, not a reverse migration.
	restored, err := sql.Open("sqlite", backup+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if err = restored.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&count); err != nil || count != 16 {
		t.Fatal("backup no longer v15")
	}
	var state, content string
	if err = restored.QueryRow("SELECT status FROM runs WHERE id=?", first.ID).Scan(&state); err != nil || state != "running" {
		t.Fatal("rollback backup modified")
	}
	if err = restored.QueryRow("SELECT content FROM messages WHERE id=?", first.MessageID).Scan(&content); err != nil || content != "preserved uncertain input" {
		t.Fatal("rollback lost original input")
	}
	for _, p := range []string{path, backup} {
		if info, err := os.Stat(p); err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("private database permissions changed")
		}
	}
}
