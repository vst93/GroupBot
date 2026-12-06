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
	before, err := os.ReadFile(filepath.Join(root, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = run([]string{"init", "--data-dir", root}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(root, "config.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("existing configuration was changed")
	}
}
