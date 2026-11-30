package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitIsPrivateRepeatableAndDoesNotSerializeToken(t *testing.T) {
	t.Setenv("GROUPBOT_LISTEN", "")
	t.Setenv("GROUPBOT_MAX_CONCURRENT_RUNS", "")
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	first, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	again, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if first.Token != again.Token || len(first.Token) != 64 {
		t.Fatal("credential changed or is incomplete")
	}
	info, err := os.Stat(filepath.Join(root, "owner.token"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("credential permissions: %v %v", info, err)
	}
	body, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), first.Token) {
		t.Fatal("credential serialized")
	}
	if err := os.Chmod(filepath.Join(root, "owner.token"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Fatal("public credential file accepted")
	}
}
func TestInvalidConfigAndCredentialSymlinkAreRejected(t *testing.T) {
	t.Setenv("GROUPBOT_LISTEN", "")
	t.Setenv("GROUPBOT_MAX_CONCURRENT_RUNS", "")
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GROUPBOT_MAX_CONCURRENT_RUNS", "0")
	if _, err := Load(root); err == nil {
		t.Fatal("invalid concurrency accepted")
	}
	t.Setenv("GROUPBOT_MAX_CONCURRENT_RUNS", "")
	token := filepath.Join(root, "owner.token")
	if err := os.Rename(token, token+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(token+".saved", token); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Fatal("credential symlink accepted")
	}
}
