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
	if err != nil || got["binary_path"] != pi || got["cwd"] != cwd {
		t.Fatal("wrong default")
	}
	items, err := f.store.NativeProfiles(t.Context(), owner)
	if err != nil || len(items) != 0 {
		t.Fatal("discovery changed Profiles")
	}
}
