package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"groupbot/internal/config"
	native "groupbot/internal/execution/pi"
)

func TestInitEnablesNativeOnSupportedHostsAndPreservesExistingConfig(t *testing.T) {
	root := filepath.Join(t.TempDir(), "fresh")
	if err := run([]string{"init", "--data-dir", root}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadPersisted(root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.NativeDevelopment != native.PlatformSupported || cfg.BuiltinNativeExtension != native.PlatformSupported {
		t.Fatalf("CLI init diverged from desktop %+v", cfg)
	}
	legacy := filepath.Join(t.TempDir(), "existing")
	if err = run([]string{"init", "--legacy", "--data-dir", legacy}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(legacy, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = run([]string{"init", "--data-dir", legacy}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(legacy, "config.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("existing configuration was changed")
	}
	cfg, err = config.LoadPersisted(legacy)
	if err != nil || cfg.NativeDevelopment || cfg.BuiltinNativeExtension {
		t.Fatal("legacy opt-in/preservation failed")
	}
}
