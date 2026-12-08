package api

import (
	"encoding/json"
	"testing"

	"groupbot/internal/storage"
)

func TestMCPServerAPIRejectsSecretsAndKeepsRevisionDiscipline(t *testing.T) {
	f := setup(t, nil)
	status, body := f.request(t, "POST", "/api/v1/mcp-servers", map[string]any{
		"name":        "docs",
		"transport":   "http",
		"target":      "https://example.com/mcp",
		"headers":     map[string]string{"Authorization": "Bearer ${DOCS_TOKEN}"},
		"description": "Product documentation",
	}, "")
	if status != 201 {
		t.Fatalf("create: %d %s", status, body)
	}
	item := decodeInto[storage.MCPServer](t, body)
	if item.Name != "docs" || !item.Enabled || item.Revision != 1 {
		t.Fatalf("created: %+v", item)
	}

	// A literal credential in a header is refused: the database must not become
	// a secret store.
	status, body = f.request(t, "POST", "/api/v1/mcp-servers", map[string]any{
		"name": "leak", "transport": "http", "target": "https://example.com/mcp",
		"headers": map[string]string{"Authorization": "Bearer sk-live-abc"},
	}, "")
	if status != 400 {
		t.Fatalf("literal token accepted: %d %s", status, body)
	}
	// An invalid name is refused rather than mangled into a tool name.
	status, _ = f.request(t, "POST", "/api/v1/mcp-servers", map[string]any{"name": "has space", "transport": "http", "target": "https://example.com/mcp"}, "")
	if status != 400 {
		t.Fatalf("invalid name: %d", status)
	}

	// Toggling requires the revision so two tabs cannot overwrite each other.
	status, body = f.request(t, "PATCH", "/api/v1/mcp-servers/"+item.ID, map[string]any{"enabled": false, "expected_revision": 1}, "")
	if status != 200 {
		t.Fatalf("patch: %d %s", status, body)
	}
	disabled := decodeInto[storage.MCPServer](t, body)
	if disabled.Enabled || disabled.Revision != 2 {
		t.Fatalf("toggle: %+v", disabled)
	}
	status, _ = f.request(t, "PATCH", "/api/v1/mcp-servers/"+item.ID, map[string]any{"enabled": true, "expected_revision": 1}, "")
	if status != 409 {
		t.Fatalf("stale revision: %d", status)
	}
	// A missing revision is a clear 400, not a silent overwrite.
	status, _ = f.request(t, "PATCH", "/api/v1/mcp-servers/"+item.ID, map[string]any{"enabled": true}, "")
	if status != 400 {
		t.Fatalf("missing revision: %d", status)
	}

	// The list is Owner-scoped and does not expose another owner's servers.
	status, body = f.request(t, "GET", "/api/v1/mcp-servers", nil, "")
	if status != 200 {
		t.Fatalf("list: %d %s", status, body)
	}
	var list struct {
		Items []storage.MCPServer `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil || len(list.Items) != 1 {
		t.Fatalf("list: %s %v", body, err)
	}

	status, _ = f.request(t, "DELETE", "/api/v1/mcp-servers/"+item.ID, map[string]any{"expected_revision": 2}, "")
	if status != 204 {
		t.Fatalf("delete: %d", status)
	}
	status, _ = f.request(t, "DELETE", "/api/v1/mcp-servers/"+item.ID, map[string]any{"expected_revision": 2}, "")
	if status != 404 {
		t.Fatalf("double delete: %d", status)
	}
}
