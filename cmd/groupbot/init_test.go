package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"groupbot/internal/config"
)

const nativeByDefault = runtime.GOOS == "linux" || runtime.GOOS == "darwin"

func TestInitEnablesNativeByDefaultOnLinuxAndDarwinAndPreservesExistingConfig(t *testing.T) {
	root := filepath.Join(t.TempDir(), "fresh")
	if err := run([]string{"init", "--data-dir", root}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadPersisted(root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.NativeDevelopment != nativeByDefault || cfg.BuiltinNativeExtension != nativeByDefault {
		t.Fatalf("fresh CLI defaults on %s: native_development=%t, builtin_native_extension=%t, want both %t", runtime.GOOS, cfg.NativeDevelopment, cfg.BuiltinNativeExtension, nativeByDefault)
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
