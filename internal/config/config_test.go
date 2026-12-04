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

func TestCodexExecutablePathIsOptionalAndRestorePortable(t *testing.T) {
	t.Setenv("GROUPBOT_CODEX_PATH", "")
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err != nil {
		t.Fatalf("Codex should remain optional: %v", err)
	}
	binary := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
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
	value["codex_path"] = binary
	body, _ = json.Marshal(value)
	if err = os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(root); err != nil || cfg.CodexPath != binary {
		t.Fatalf("executable Codex path rejected: %+v %v", cfg, err)
	}
	if err = ValidateRestore(root); err != nil {
		t.Fatalf("restore required a machine-local Codex executable: %v", err)
	}
	if err = os.Chmod(binary, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(root); err == nil {
		t.Fatal("non-executable Codex path accepted")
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

func TestNativeDevelopmentRejectsLegacyExecutorAndModelOverrides(t *testing.T) {
	t.Setenv("GROUPBOT_PI_WORKER", "")
	t.Setenv("GROUPBOT_CODEX_PATH", "")
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "config.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err = json.Unmarshal(body, &value); err != nil {
		t.Fatal(err)
	}
	value["native_development"] = true
	save := func() {
		body, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	save()
	if cfg, err := Load(root); err != nil || !cfg.NativeDevelopment {
		t.Fatalf("native mode: %+v %v", cfg, err)
	}
	for _, field := range []string{"pi_worker", "codex_path", "acp_path", "models"} {
		if field == "models" {
			value[field] = []any{map[string]any{"id": "platform-model"}}
		} else {
			value[field] = "/not/a/native/profile"
		}
		save()
		if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "cannot enable legacy") {
			t.Fatalf("legacy setting %s accepted: %v", field, err)
		}
		delete(value, field)
	}
	save()
	t.Setenv("GROUPBOT_PI_WORKER", "/unwanted/environment/override")
	if _, err := Load(root); err == nil {
		t.Fatal("legacy environment override accepted")
	}
	if cfg, err := LoadPersisted(root); err != nil || !cfg.NativeDevelopment {
		t.Fatalf("offline config applied environment: %+v %v", cfg, err)
	}
}

func TestNativeExtensionIsExplicitAndOfflineRestoreIsPortable(t *testing.T) {
	t.Setenv("GROUPBOT_PI_WORKER", "")
	t.Setenv("GROUPBOT_CODEX_PATH", "")
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "config.json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err = json.Unmarshal(body, &value); err != nil {
		t.Fatal(err)
	}
	save := func() {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	value["native_extension"] = "/unavailable/groupbot.ts"
	save()
	if _, err = Load(root); err == nil {
		t.Fatal("implicit native mode")
	}
	value["native_development"] = true
	value["native_extension"] = "relative.ts"
	save()
	if _, err = Load(root); err == nil {
		t.Fatal("relative Extension accepted")
	}
	value["native_extension"] = "/unavailable/groupbot.ts"
	save()
	if _, err = Load(root); err == nil {
		t.Fatal("missing Extension accepted for execution")
	}
	if _, err = LoadPersisted(root); err != nil {
		t.Fatalf("offline restore requires host executable: %v", err)
	}
	extension := filepath.Join(root, "groupbot.ts")
	if err = os.WriteFile(extension, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	value["native_extension"] = extension
	save()
	if cfg, err := Load(root); err != nil || cfg.NativeExtension != extension {
		t.Fatalf("explicit Extension: %+v %v", cfg, err)
	}
}

func TestTestReceiptKeyRequiresExplicitModeAndPublicKeySize(t *testing.T) {
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadPersisted(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		dev    bool
		length int
		valid  bool
	}{{false, 32, false}, {true, 31, false}, {true, 64, false}, {true, 32, true}} {
		cfg.NativeDevelopment = tc.dev
		cfg.TestReceiptPublicKey = make([]byte, tc.length)
		b, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, "config.json"), b, 0600); err != nil {
			t.Fatal(err)
		}
		_, err = LoadPersisted(root)
		if (err == nil) != tc.valid {
			t.Fatalf("dev=%t key length %d: %v", tc.dev, tc.length, err)
		}
	}
}
