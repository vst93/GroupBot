package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"groupbot/internal/runtime"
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

// A conversation-bound token must not reach another conversation through a read
// path. These three were the gaps: search returned bodies and titles from the
// unbound conversation, and attachment and run reads had no conversation at all
// in their scope entry, so binding was never consulted.
func TestScopedTokenReadPathsRespectConversationBinding(t *testing.T) {
	f := setup(t, runtime.Mock{})
	status, body := f.request(t, "POST", "/api/v1/agents", map[string]any{"name": "Reader", "runtime": "mock"}, "")
	if status != 201 {
		t.Fatalf("agent: %d %s", status, body)
	}
	agent := decodeInto[storage.Agent](t, body)
	status, body = f.request(t, "POST", "/api/v1/conversations", map[string]any{"agent_id": agent.ID, "title": "Allowed"}, "")
	if status != 201 {
		t.Fatalf("allowed: %d %s", status, body)
	}
	allowed := decodeInto[storage.Conversation](t, body)
	status, body = f.request(t, "POST", "/api/v1/conversations", map[string]any{"agent_id": agent.ID, "title": "Private"}, "")
	if status != 201 {
		t.Fatalf("private: %d %s", status, body)
	}
	private := decodeInto[storage.Conversation](t, body)

	// Seed a message in the private conversation, then settle its Run so nothing
	// is left running for the assertions below.
	status, body = f.request(t, "POST", "/api/v1/conversations/"+private.ID+"/messages", map[string]any{"content": "SECRET token plan"}, "scoped-read-seed")
	if status != 202 {
		t.Fatalf("seed: %d %s", status, body)
	}
	var seeded struct {
		Message storage.Message `json:"message"`
		Run     storage.Run     `json:"run"`
	}
	if err := json.Unmarshal(body, &seeded); err != nil {
		t.Fatal(err)
	}
	f.wait(t, seeded.Run.ID, "completed")

	// An attachment in the private conversation, whose bytes must stay unreadable.
	uploadReq, err := http.NewRequest(http.MethodPost, f.server.URL+"/api/v1/conversations/"+private.ID+"/attachments", strings.NewReader("private bytes"))
	if err != nil {
		t.Fatal(err)
	}
	uploadReq.Header.Set("Authorization", "Bearer "+testToken)
	uploadReq.Header.Set("Content-Type", "text/plain")
	uploadReq.Header.Set("X-GroupBot-Filename", "secret.txt")
	uploadResp, err := f.server.Client().Do(uploadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer uploadResp.Body.Close()
	uploadBody, _ := io.ReadAll(uploadResp.Body)
	if uploadResp.StatusCode != 201 {
		t.Fatalf("upload: %d %s", uploadResp.StatusCode, uploadBody)
	}
	attachment := decodeInto[storage.Attachment](t, uploadBody)

	// The token carries send as well as read, so the cancel and retry assertions
	// below fail on the conversation binding rather than on a missing scope.
	status, body = f.request(t, "POST", "/api/v1/api-tokens", map[string]any{"name": "bound reader", "scopes": []string{"read", "send"}, "conversation_id": allowed.ID}, "")
	if status != 201 {
		t.Fatalf("mint: %d %s", status, body)
	}
	var minted struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(body, &minted); err != nil {
		t.Fatal(err)
	}
	call := func(path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, f.server.URL+path, nil)
		request.Header.Set("Authorization", "Bearer "+minted.Secret)
		f.server.Config.Handler.ServeHTTP(recorder, request)
		return recorder
	}

	// Search must not surface the other conversation's message or its title.
	search := call("/api/v1/messages/search?q=SECRET")
	if search.Code == 200 && strings.Contains(search.Body.String(), "SECRET token plan") {
		t.Fatalf("search leaked another conversation: %s", search.Body.String())
	}
	if search.Code == 200 && strings.Contains(search.Body.String(), "Private") {
		t.Fatalf("search leaked a conversation title: %s", search.Body.String())
	}
	// Attachment bytes in the other conversation must not be downloadable.
	if got := call("/api/v1/attachments/" + attachment.ID); got.Code != 403 {
		t.Fatalf("attachment read across binding: %d %s", got.Code, got.Body.String())
	}
	// A Run in the other conversation must not be readable.
	if got := call("/api/v1/runs/" + seeded.Run.ID); got.Code != 403 {
		t.Fatalf("run read across binding: %d %s", got.Code, got.Body.String())
	}
	if got := call("/api/v1/runs/" + seeded.Run.ID + "/usage"); got.Code != 403 {
		t.Fatalf("run usage read across binding: %d", got.Code)
	}
	// A bound token must not reach group-level endpoints at all.
	if got := call("/api/v1/groups"); got.Code != 403 {
		t.Fatalf("bound token reached groups: %d", got.Code)
	}
	// Writes on another conversation's Run are the same boundary: a bound token
	// must not be able to stop or re-queue work it cannot even read.
	post := func(path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, f.server.URL+path, nil)
		request.Header.Set("Authorization", "Bearer "+minted.Secret)
		f.server.Config.Handler.ServeHTTP(recorder, request)
		return recorder
	}
	if got := post("/api/v1/runs/" + seeded.Run.ID + "/cancel"); got.Code != 403 {
		t.Fatalf("cancel across binding: %d %s", got.Code, got.Body.String())
	}
	// The Run must still be completed, not cancelled by the refused call.
	if after, err := f.store.Run(context.Background(), "owner", seeded.Run.ID); err != nil || after.Status != "completed" {
		t.Fatalf("run state changed by refused cancel: %+v %v", after, err)
	}
	if got := post("/api/v1/runs/" + seeded.Run.ID + "/retry"); got.Code != 403 {
		t.Fatalf("retry across binding: %d %s", got.Code, got.Body.String())
	}
	// Its own conversation still works.
	if got := call("/api/v1/conversations/" + allowed.ID + "/messages"); got.Code != 200 {
		t.Fatalf("bound token lost its own conversation: %d %s", got.Code, got.Body.String())
	}
}

// The knowledge scope was advertised in the catalogue and in the UI but no route
// accepted it, so a knowledge-only token could do nothing at all.
func TestKnowledgeScopeReadsGovernanceAndCannotWriteIt(t *testing.T) {
	// Governance tables come from the native development migration line, so the
	// fixture must open a database that actually has them.
	f := setupNativeReferences(t)
	status, body := f.request(t, "POST", "/api/v1/groups", map[string]any{"name": "Knowledge group"}, "")
	if status != 201 {
		t.Fatalf("group: %d %s", status, body)
	}
	group := decodeInto[storage.Group](t, body)

	// Governance state must exist before it can be read; the charter is created
	// as the Owner, then read back with the knowledge token.
	status, body = f.request(t, "PATCH", "/api/v1/groups/"+group.ID+"/charter", map[string]any{"expected_revision": 0, "decision_rules": []string{"先做搜索"}, "quality_requirements": []string{}, "budget_policy": "", "boundaries": []string{}, "updated_by": "owner"}, "")
	if status != 200 && status != 201 {
		t.Fatalf("seed charter: %d %s", status, body)
	}

	status, body = f.request(t, "POST", "/api/v1/api-tokens", map[string]any{"name": "reader", "scopes": []string{"knowledge"}}, "")
	if status != 201 {
		t.Fatalf("mint: %d %s", status, body)
	}
	var minted struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(body, &minted); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, payload any) *httptest.ResponseRecorder {
		var reader io.Reader
		if payload != nil {
			encoded, _ := json.Marshal(payload)
			reader = strings.NewReader(string(encoded))
		}
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(method, f.server.URL+path, reader)
		request.Header.Set("Authorization", "Bearer "+minted.Secret)
		request.Header.Set("Content-Type", "application/json")
		f.server.Config.Handler.ServeHTTP(recorder, request)
		return recorder
	}

	// Every governance read the UI offers must work with the knowledge scope.
	for _, path := range []string{
		"/api/v1/groups/" + group.ID + "/charter",
		"/api/v1/groups/" + group.ID + "/blackboard",
		"/api/v1/groups/" + group.ID + "/proposals",
		"/api/v1/groups/" + group.ID + "/capabilities",
		"/api/v1/groups/" + group.ID + "/reflections",
		"/api/v1/groups/" + group.ID + "/checkpoint",
	} {
		if got := call(http.MethodGet, path, nil); got.Code != 200 {
			t.Fatalf("knowledge scope denied %s: %d %s", path, got.Code, got.Body.String())
		}
	}
	// The same scope must not be able to change governance state.
	if got := call(http.MethodPatch, "/api/v1/groups/"+group.ID+"/charter", map[string]any{"charter": "x"}); got.Code != 403 {
		t.Fatalf("knowledge scope wrote a charter: %d", got.Code)
	}
	if got := call(http.MethodPost, "/api/v1/groups/"+group.ID+"/blackboard", map[string]any{"content": "x"}); got.Code != 403 {
		t.Fatalf("knowledge scope wrote a blackboard: %d", got.Code)
	}
	// And it must not reach unrelated management endpoints.
	if got := call(http.MethodGet, "/api/v1/agents", nil); got.Code != 403 {
		t.Fatalf("knowledge scope reached agents: %d", got.Code)
	}
}

// A bound token must not be able to create state outside its conversation. The
// collection write POST /conversations carries no conversation in its path, so
// the binding cannot be checked against it; it is refused rather than guessed.
// A probe across every conversation-shaped route found this escape, which the
// earlier tests missed because they only exercised routes with an id.
func TestBoundTokenCannotCreateOutsideItsBinding(t *testing.T) {
	f := setup(t, nil)
	status, body := f.request(t, "POST", "/api/v1/agents", map[string]any{"name": "Probe", "runtime": "mock"}, "")
	if status != 201 {
		t.Fatalf("agent: %d %s", status, body)
	}
	agent := decodeInto[storage.Agent](t, body)
	status, body = f.request(t, "POST", "/api/v1/conversations", map[string]any{"agent_id": agent.ID, "title": "Bound"}, "")
	if status != 201 {
		t.Fatalf("conversation: %d %s", status, body)
	}
	bound := decodeInto[storage.Conversation](t, body)

	status, body = f.request(t, "POST", "/api/v1/api-tokens", map[string]any{"name": "bound writer", "scopes": []string{"read", "send", "manage"}, "conversation_id": bound.ID}, "")
	if status != 201 {
		t.Fatalf("mint: %d %s", status, body)
	}
	var minted struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(body, &minted); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, payload any) int {
		var reader io.Reader
		if payload != nil {
			encoded, _ := json.Marshal(payload)
			reader = strings.NewReader(string(encoded))
		}
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(method, f.server.URL+path, reader)
		request.Header.Set("Authorization", "Bearer "+minted.Secret)
		request.Header.Set("Content-Type", "application/json")
		f.server.Config.Handler.ServeHTTP(recorder, request)
		return recorder.Code
	}
	// Creating a conversation would place state outside the binding.
	if got := call(http.MethodPost, "/api/v1/conversations", map[string]any{"agent_id": agent.ID, "title": "Escaped"}); got != 403 {
		t.Fatalf("bound token created a conversation: %d", got)
	}
	// No stray conversation may exist afterwards.
	status, body = f.request(t, "GET", "/api/v1/conversations", nil, "")
	if status != 200 {
		t.Fatalf("list: %d", status)
	}
	var page struct {
		Items []storage.Conversation `json:"items"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.Title == "Escaped" {
			t.Fatalf("refused create still produced a conversation: %+v", item)
		}
	}
	// Its own conversation remains usable, so the refusal is targeted.
	if got := call(http.MethodPost, "/api/v1/conversations/"+bound.ID+"/read", map[string]any{}); got != 200 {
		t.Fatalf("bound token lost its own conversation: %d", got)
	}
}
