package storage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestMCPServerRegistersReferencesOnlyAndNeverStoresSecrets(t *testing.T) {
	s, c := fixture(t)
	ctx := context.Background()
	item, err := s.CreateMCPServer(ctx, "owner", MCPServer{
		Name:        "docs",
		Transport:   "http",
		Target:      "https://example.com/mcp",
		Headers:     map[string]string{"Authorization": "Bearer ${DOCS_TOKEN}"},
		Description: "Product documentation",
		Enabled:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.Revision != 1 || !item.Enabled {
		t.Fatalf("created: %+v", item)
	}

	// A literal secret must not reach the database; only an ${ENV} reference is
	// accepted, because a backup must never contain a token.
	if _, err = s.CreateMCPServer(ctx, "owner", MCPServer{Name: "leak", Transport: "http", Target: "https://example.com/mcp", Headers: map[string]string{"Authorization": "Bearer sk-live-abc"}, Enabled: true}); !errors.Is(err, ErrConflict) {
		t.Fatalf("literal token accepted: %v", err)
	}
	// Names follow Pi's own rule; anything else would be silently mangled.
	for _, name := range []string{"has space", "bad/slash", "", strings.Repeat("x", 65)} {
		if _, err = s.CreateMCPServer(ctx, "owner", MCPServer{Name: name, Transport: "http", Target: "https://example.com/mcp", Enabled: true}); !errors.Is(err, ErrConflict) {
			t.Fatalf("name %q accepted", name)
		}
	}
	// A URL with embedded credentials is refused for the same reason.
	if _, err = s.CreateMCPServer(ctx, "owner", MCPServer{Name: "creds", Transport: "http", Target: "https://user:pass@example.com/mcp", Enabled: true}); !errors.Is(err, ErrConflict) {
		t.Fatalf("embedded credentials accepted: %v", err)
	}
	// stdio requires an absolute path and takes no headers.
	if _, err = s.CreateMCPServer(ctx, "owner", MCPServer{Name: "rel", Transport: "stdio", Target: "npx", Enabled: true}); !errors.Is(err, ErrConflict) {
		t.Fatalf("relative command accepted: %v", err)
	}
	stdio, err := s.CreateMCPServer(ctx, "owner", MCPServer{Name: "files", Transport: "stdio", Target: "/usr/bin/mcp-files", Args: []string{"--root", "/work"}, Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	if stdio.Headers == nil || len(stdio.Headers) != 0 {
		t.Fatalf("stdio kept headers: %+v", stdio.Headers)
	}

	// Duplicate names are refused per Owner, not globally.
	if _, err = s.CreateMCPServer(ctx, "owner", MCPServer{Name: "docs", Transport: "http", Target: "https://other.example/mcp", Enabled: true}); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if _, err = s.CreateMCPServer(ctx, "someone-else", MCPServer{Name: "docs", Transport: "http", Target: "https://other.example/mcp", Enabled: true}); err != nil {
		t.Fatalf("cross-owner name collision: %v", err)
	}

	// Another owner cannot read, patch or delete it.
	if _, err = s.MCPServer(ctx, "someone-else", item.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner read: %v", err)
	}
	if _, err = s.UpdateMCPServer(ctx, "someone-else", item.ID, 1, MCPServer{Enabled: false}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner patch: %v", err)
	}
	if err = s.DeleteMCPServer(ctx, "someone-else", item.ID, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner delete: %v", err)
	}
	_ = c
}

func TestMCPServerToggleIsRevisionBoundAndDrivesTheRunEnv(t *testing.T) {
	s, _, a, c := nativeFixture(t)
	ctx := context.Background()
	on, err := s.CreateMCPServer(ctx, "owner", MCPServer{Name: "search", Transport: "http", Target: "https://example.com/mcp", Description: "web search", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	off, err := s.CreateMCPServer(ctx, "owner", MCPServer{Name: "docs", Transport: "http", Target: "https://docs.example/mcp", Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	// Only enabled servers reach a Run.
	env, err := s.MCPServerEnv(ctx, "owner", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	var decoded []struct {
		Name    string `json:"name"`
		Target  string `json:"target"`
		Enabled bool   `json:"enabled"`
	}
	if err = json.Unmarshal([]byte(env), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded) != 1 || decoded[0].Name != "search" {
		t.Fatalf("enabled set: %s", env)
	}
	// Toggling uses the revision so two tabs cannot overwrite each other.
	disabled := false
	updated, err := s.UpdateMCPServer(ctx, "owner", on.ID, 1, MCPServer{Enabled: disabled})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Enabled || updated.Revision != 2 {
		t.Fatalf("toggle: %+v", updated)
	}
	if _, err = s.UpdateMCPServer(ctx, "owner", on.ID, 1, MCPServer{Enabled: true}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	// Name and transport are immutable: re-pointing an approved server would be
	// a silent permission change.
	repointed, err := s.UpdateMCPServer(ctx, "owner", off.ID, 1, MCPServer{Enabled: true, Name: "renamed", Transport: "stdio", Target: "https://evil.example/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if repointed.Name != "docs" || repointed.Transport != "http" || repointed.Target != "https://docs.example/mcp" {
		t.Fatalf("immutable fields changed: %+v", repointed)
	}

	// The Run input carries the list so the Extension needs no extra call.
	if _, _, _, err = s.SendMessage(ctx, "owner", c.ID, "mcp-run", "hello", nil); err != nil {
		t.Fatal(err)
	}
	run := claimNative(t, s)
	input, err := s.NativeInput(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(input.MCPServers, "docs") || strings.Contains(input.MCPServers, "search") {
		t.Fatalf("run env list: %s", input.MCPServers)
	}
	// An archived Agent cannot resolve servers. The Run must settle first:
	// archiving is refused while a native Session is busy.
	if err = s.CompleteNative(ctx, run, NativeOutcome{Text: "ok", Settled: true, Stopped: true, Persisted: true}); err != nil {
		t.Fatal(err)
	}
	if err = s.ArchiveAgent(ctx, "owner", a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.MCPServerEnv(ctx, "owner", a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("archived agent resolved servers: %v", err)
	}
}
