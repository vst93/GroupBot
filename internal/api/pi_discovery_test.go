//go:build linux || darwin

package api

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPiDiscoveryUsesServicePATHWithoutLaunchingCLIOrCreatingProfile(t *testing.T) {
	f := setupNativeReferences(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	discover := func() map[string]string {
		t.Helper()
		status, b := f.request(t, "GET", "/api/v1/profiles/discover-pi", nil, "")
		if status != 200 {
			t.Fatalf("status=%d", status)
		}
		return decodeInto[map[string]string](t, b)
	}
	if discover()["binary_path"] != "" {
		t.Fatal("unexpected installation")
	}
	pi := filepath.Join(dir, "pi")
	if err := os.WriteFile(pi, []byte("#!/bin/sh\nexit 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if discover()["binary_path"] != "" {
		t.Fatal("non-executable reported")
	}
	if err := os.Chmod(pi, 0700); err != nil {
		t.Fatal(err)
	}
	got := discover()
	cwd, err := os.Getwd()
	if err != nil || got["binary_path"] != pi || got["cwd"] != cwd || got["launcher"] != "" {
		t.Fatal("wrong default")
	}

	// A shim alone is a candidate, not proof that Pi can run here. An
	// independent PATH entry takes precedence over a known Volta shim.
	shimDir := filepath.Join(t.TempDir(), ".volta", "bin")
	if err := os.MkdirAll(shimDir, 0700); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(shimDir, "pi")
	if err := os.WriteFile(shim, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shimDir)
	if got := discover(); got["binary_path"] != shim || got["launcher"] != "volta" {
		t.Fatalf("shim candidate: %v", got)
	}
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+dir)
	if got := discover(); got["binary_path"] != pi || got["launcher"] != "" {
		t.Fatalf("independent candidate: %v", got)
	}
	items, err := f.store.NativeProfiles(t.Context(), owner)
	if err != nil || len(items) != 0 {
		t.Fatal("discovery changed Profiles")
	}
}
