package pi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSameSessionFileAcceptsCleanAndResolvedPaths(t *testing.T) {
	root := t.TempDir()
	actual := filepath.Join(root, "sessions", "session.jsonl")
	if err := os.MkdirAll(filepath.Dir(actual), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(actual, []byte("session"), 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias.jsonl")
	if err := os.Symlink(actual, alias); err != nil {
		t.Fatal(err)
	}
	if !sameSessionFile(actual, actual) {
		t.Fatal("clean absolute path was rejected")
	}
	if !sameSessionFile(actual, alias) || !sameSessionFile(alias, actual) {
		t.Fatal("symlink-resolved path was rejected")
	}
	if sameSessionFile(actual, "relative/session.jsonl") {
		t.Fatal("relative path was accepted")
	}
	if sameSessionFile(actual, filepath.Join(root, "other.jsonl")) {
		t.Fatal("different file was accepted")
	}
}

func TestValidSessionStateRetainsSessionIdentityBoundary(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "session.jsonl")
	if !validSessionState(file, file, "session-1", "session-1", false) {
		t.Fatal("matching existing session was rejected")
	}
	if validSessionState(file, file, "session-1", "session-2", false) {
		t.Fatal("different existing Session ID was accepted")
	}
	if !validSessionState(file, file, "", "new-session", true) {
		t.Fatal("new session with matching path was rejected")
	}
	if validSessionState(file, filepath.Join(root, "other.jsonl"), "", "new-session", true) {
		t.Fatal("new session with different path was accepted")
	}
}
