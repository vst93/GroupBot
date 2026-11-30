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
func TestRestoreValidationIgnoresEnvironmentAndMachineLocalWorker(t *testing.T) {
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "config.json")
	var value map[string]any
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(body, &value); err != nil {
		t.Fatal(err)
	}
	value["pi_worker"] = filepath.Join(root, "worker-that-is-not-backed-up.js")
	body, _ = json.Marshal(value)
	if err = os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GROUPBOT_MAX_CONCURRENT_RUNS", "invalid")
	t.Setenv("GROUPBOT_PI_WORKER", filepath.Join(root, "also-missing.js"))
	if err = ValidateRestore(root); err != nil {
		t.Fatalf("portable restore validation failed: %v", err)
	}
	t.Setenv("GROUPBOT_MAX_CONCURRENT_RUNS", "")
	t.Setenv("GROUPBOT_PI_WORKER", "")
	if _, err = Load(root); err == nil || !strings.Contains(err.Error(), "pi_worker") {
		t.Fatalf("normal load accepted missing worker: %v", err)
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
