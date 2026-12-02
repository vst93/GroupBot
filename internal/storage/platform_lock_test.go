package storage

import (
	"path/filepath"
	"testing"
)

func TestSecondStoreCannotOpenSameDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "group bot #1.db")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if first != nil {
			_ = first.Close()
		}
	})
	if duplicate, err := Open(path); err == nil {
		duplicate.Close()
		t.Fatal("two independent stores opened the same database")
	}
	if err = first.Close(); err != nil {
		t.Fatal(err)
	}
	first = nil
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = reopened.Close(); err != nil {
		t.Fatal(err)
	}
}
