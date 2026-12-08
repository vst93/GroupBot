package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"groupbot/internal/storage"
)

// A scoped token must be able to do exactly what its scopes say and nothing
// more, including never reaching a private chat it was not bound to.
func TestScopedTokenEnforcesScopesAndConversationBinding(t *testing.T) {
	f := setup(t, nil)
	status, body := f.request(t, "POST", "/api/v1/agents", map[string]any{"name": "Bound agent", "runtime": "mock"}, "")
	if status != 201 {
		t.Fatalf("agent: %d %s", status, body)
	}
	agent := decodeInto[storage.Agent](t, body)
	status, body = f.request(t, "POST", "/api/v1/conversations", map[string]any{"agent_id": agent.ID, "title": "Allowed"}, "")
	if status != 201 {
		t.Fatalf("conversation: %d %s", status, body)
	}
	allowed := decodeInto[storage.Conversation](t, body)
	status, body = f.request(t, "POST", "/api/v1/conversations", map[string]any{"agent_id": agent.ID, "title": "Private"}, "")
	if status != 201 {
		t.Fatalf("private: %d %s", status, body)
	}
	private := decodeInto[storage.Conversation](t, body)

	// The Owner mints a read-only token bound to one conversation.
	status, body = f.request(t, "POST", "/api/v1/api-tokens", map[string]any{"name": "reader", "scopes": []string{"read"}, "conversation_id": allowed.ID}, "")
	if status != 201 {
		t.Fatalf("mint: %d %s", status, body)
	}
	var minted struct {
		Secret string `json:"secret"`
		Token  struct {
			ID string `json:"id"`
		} `json:"token"`
	}
	if err := json.Unmarshal(body, &minted); err != nil || minted.Secret == "" {
		t.Fatalf("mint response: %s %v", body, err)
	}
	// The secret is not echoed anywhere else: listing tokens never returns it.
	status, body = f.request(t, "GET", "/api/v1/api-tokens", nil, "")
	if status != 200 || strings.Contains(string(body), minted.Secret) {
		t.Fatalf("list leaked the secret: %d %s", status, body)
	}

	call := func(path, method string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		request := httptest.NewRequest(method, f.server.URL+path, nil)
		request.Header.Set("Authorization", "Bearer "+minted.Secret)
		f.server.Config.Handler.ServeHTTP(response, request)
		return response
	}

	// Reading the bound conversation works.
	if got := call("/api/v1/conversations/"+allowed.ID+"/messages", http.MethodGet); got.Code != 200 {
		t.Fatalf("bound read: %d %s", got.Code, got.Body.String())
	}
	// Reading another conversation is forbidden even though "read" is granted.
	if got := call("/api/v1/conversations/"+private.ID+"/messages", http.MethodGet); got.Code != 403 {
		t.Fatalf("private chat reached: %d %s", got.Code, got.Body.String())
	}
	// The list is narrowed to the bound conversation rather than exposing names.
	got := call("/api/v1/conversations", http.MethodGet)
	if got.Code != 200 {
		t.Fatalf("list: %d", got.Code)
	}
	var list struct {
		Items []storage.Conversation `json:"items"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].ID != allowed.ID {
		t.Fatalf("list not narrowed: %+v", list.Items)
	}
	// A read token cannot send: the Run would cost money and write history.
	if got = call("/api/v1/conversations/"+allowed.ID+"/messages", http.MethodPost); got.Code != 403 {
		t.Fatalf("send with read scope: %d", got.Code)
	}
	// Nor can it mint another token, which would be self-escalation.
	if got = call("/api/v1/api-tokens", http.MethodPost); got.Code != 403 {
		t.Fatalf("token minting: %d", got.Code)
	}
	// Nor can it revoke itself out of the Owner's control surface.
	if got = call("/api/v1/api-tokens/"+minted.Token.ID+"/revoke", http.MethodPost); got.Code != 403 {
		t.Fatalf("token revoke: %d", got.Code)
	}

	// Revocation by the Owner takes effect immediately.
	status, body = f.request(t, "GET", "/api/v1/api-tokens", nil, "")
	var tokens struct {
		Items []storage.APIToken `json:"items"`
	}
	if err := json.Unmarshal(body, &tokens); err != nil || len(tokens.Items) != 1 {
		t.Fatalf("tokens: %s %v", body, err)
	}
	status, body = f.request(t, "POST", "/api/v1/api-tokens/"+tokens.Items[0].ID+"/revoke", map[string]any{"expected_revision": tokens.Items[0].Revision}, "")
	if status != 200 {
		t.Fatalf("revoke: %d %s", status, body)
	}
	if got = call("/api/v1/conversations/"+allowed.ID+"/messages", http.MethodGet); got.Code != 401 {
		t.Fatalf("revoked token still works: %d", got.Code)
	}
}

func TestScopedTokenCannotReachUnscopedEndpoints(t *testing.T) {
	f := setup(t, nil)
	status, body := f.request(t, "POST", "/api/v1/api-tokens", map[string]any{"name": "reader", "scopes": []string{"read"}}, "")
	if status != 201 {
		t.Fatalf("mint: %d %s", status, body)
	}
	var minted struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(body, &minted); err != nil {
		t.Fatal(err)
	}
	// An endpoint with no scope entry is denied rather than inheriting access.
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, f.server.URL+"/api/v1/status", nil)
	request.Header.Set("Authorization", "Bearer "+minted.Secret)
	f.server.Config.Handler.ServeHTTP(response, request)
	if response.Code != 403 {
		t.Fatalf("unscoped endpoint: %d %s", response.Code, response.Body.String())
	}
	// The Owner token still works everywhere.
	if status, _ = f.request(t, "GET", "/api/v1/status", nil, ""); status != 200 {
		t.Fatalf("owner status: %d", status)
	}
	// A malformed scope set is refused at mint time.
	if status, _ = f.request(t, "POST", "/api/v1/api-tokens", map[string]any{"name": "bad", "scopes": []string{"root"}}, ""); status != 400 {
		t.Fatalf("unknown scope: %d", status)
	}
}
