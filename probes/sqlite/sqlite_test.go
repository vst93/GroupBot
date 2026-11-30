// Package sqliteprobe verifies the selected driver before production schema design.
package sqliteprobe

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	_ "modernc.org/sqlite"
)

func open(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWALChineseSearch(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "probe.db"))
	var mode, version string
	if err := db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatalf("journal mode = %q", mode)
	}
	if err := db.QueryRow("SELECT sqlite_version()").Scan(&version); err != nil {
		t.Fatal(err)
	}
	t.Logf("SQLite %s; WAL enabled", version)
	exec(t, db, "CREATE VIRTUAL TABLE unicode_docs USING fts5(body, tokenize='unicode61')")
	exec(t, db, "CREATE VIRTUAL TABLE trigram_docs USING fts5(body, tokenize='trigram')")
	for _, table := range []string{"unicode_docs", "trigram_docs"} {
		exec(t, db, "INSERT INTO "+table+"(body) VALUES (?)", "小组协作记忆隔离")
	}
	if n := count(t, db, "SELECT count(*) FROM unicode_docs WHERE unicode_docs MATCH ?", "协作"); n != 0 {
		t.Fatalf("unicode61 behavior changed: two-character substring matched %d", n)
	}
	if n := count(t, db, "SELECT count(*) FROM trigram_docs WHERE trigram_docs MATCH ?", "协作记忆"); n != 1 {
		t.Fatalf("trigram four-character query matched %d", n)
	}
	if n := count(t, db, "SELECT count(*) FROM trigram_docs WHERE trigram_docs MATCH ?", "协作"); n != 0 {
		t.Fatalf("trigram short-query behavior changed: %d", n)
	}
	if n := count(t, db, "SELECT count(*) FROM trigram_docs WHERE instr(body, ?) > 0", "协作"); n != 1 {
		t.Fatalf("short-query substring fallback matched %d", n)
	}
	// Authorization must be applied within the query, before returning or ranking hits.
	exec(t, db, "CREATE TABLE memories(id INTEGER PRIMARY KEY, scope TEXT NOT NULL, body TEXT NOT NULL)")
	exec(t, db, "INSERT INTO memories(scope, body) VALUES ('group-a','协作计划'),('group-b','协作秘密')")
	if n := count(t, db, "SELECT count(*) FROM memories WHERE scope = ? AND instr(body, ?) > 0", "group-a", "协作"); n != 1 {
		t.Fatalf("scope-filtered query matched %d", n)
	}
}

func TestTransactionalMigrationAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "probe.db")
	db := open(t, path)
	exec(t, db, "PRAGMA journal_mode=WAL")
	migrate := func() error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		var version int
		if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		if version == 0 {
			if _, err := tx.Exec("CREATE TABLE messages(id INTEGER PRIMARY KEY, body TEXT NOT NULL); PRAGMA user_version=1"); err != nil {
				return err
			}
		}
		return tx.Commit()
	}
	for range 2 {
		if err := migrate(); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("CREATE TABLE should_rollback(id INTEGER); PRAGMA user_version=2"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("THIS IS INVALID SQL"); err == nil {
		t.Fatal("expected migration failure")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "PRAGMA user_version"); n != 1 {
		t.Fatalf("version after rollback: %d", n)
	}
	if n := count(t, db, "SELECT count(*) FROM sqlite_master WHERE name='should_rollback'"); n != 0 {
		t.Fatal("partial DDL survived")
	}
	exec(t, db, "INSERT INTO messages(body) VALUES ('已持久化')")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := open(t, path)
	if n := count(t, reopened, "SELECT count(*) FROM messages WHERE body='已持久化'"); n != 1 {
		t.Fatal("message lost on reopen")
	}
}

func TestConcurrentUpdatesAndClaim(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "probe.db"))
	exec(t, db, "PRAGMA journal_mode=WAL")
	exec(t, db, "CREATE TABLE revisions(id INTEGER PRIMARY KEY, revision INTEGER NOT NULL); INSERT INTO revisions VALUES(1,0)")
	exec(t, db, "CREATE TABLE claims(fingerprint TEXT PRIMARY KEY, owner TEXT NOT NULL)")
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := range workers {
		wg.Go(func() {
			if _, err := db.Exec("UPDATE revisions SET revision=revision+1 WHERE id=1"); err != nil {
				errs <- err
				return
			}
			_, err := db.Exec("INSERT INTO claims VALUES('same-task-v1',?) ON CONFLICT DO NOTHING", fmt.Sprint(i))
			if err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if n := count(t, db, "SELECT revision FROM revisions WHERE id=1"); n != workers {
		t.Fatalf("lost update: %d", n)
	}
	if n := count(t, db, "SELECT count(*) FROM claims"); n != 1 {
		t.Fatalf("claim count: %d", n)
	}
}
