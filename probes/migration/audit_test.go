// Package migrationprobe audits the schema produced by the existing migration
// chain without opening or modifying an operator's data directory.
package migrationprobe

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"groupbot/internal/storage"
	_ "modernc.org/sqlite"
)

func TestCurrentSchemaInventory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.db")
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var integrity string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity: %q, error: %v", integrity, err)
	}
	rows, err := db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("foreign key violation")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	var migrations int
	if err := db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&migrations); err != nil {
		t.Fatal(err)
	}
	rows, err = db.Query("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("temporary DB only: %d applied migrations; %d tables (includes FTS internals); integrity=ok; no foreign key violations", migrations, len(names))
	t.Logf("tables: %s", strings.Join(names, ", "))
}
