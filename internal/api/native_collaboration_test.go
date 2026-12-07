package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"groupbot/internal/storage"
)

func TestNativeScopedCredentialCannotBecomeOwnerAPI(t *testing.T) {
	f := setupNativeReferences(t)
	ctx := context.Background()
	profile := map[string]any{"name": "Selected", "binary_path": "/usr/bin/pi", "cwd": "/work", "trust_mode": "personal_trusted_local", "trust_acknowledged": true, "max_run_seconds": 60}
	status, body := f.request(t, "POST", "/api/v1/profiles", profile, "")
	if status != 201 {
		t.Fatalf("profile: %d %s", status, body)
	}
	p := decodeInto[storage.NativeProfile](t, body)
	makeAgent := func(name string) storage.Agent {
		status, body := f.request(t, "POST", "/api/v1/agents", map[string]any{"name": name, "runtime": "pi-native", "profile_id": p.ID, "profile_generation": p.Generation}, "")
		if status != 201 {
			t.Fatalf("agent: %d %s", status, body)
		}
		return decodeInto[storage.Agent](t, body)
	}
	a := makeAgent("Lead")
	b := makeAgent("Reviewer")
	status, body = f.request(t, "POST", "/api/v1/groups", map[string]any{"name": "Scoped", "native": true, "member_ids": []string{a.ID, b.ID}}, "")
	if status != 201 {
		t.Fatalf("group: %d %s", status, body)
	}
	g := decodeInto[storage.Group](t, body)
	if _, err := f.store.CreateMemory(ctx, "owner", storage.MemorySpec{ScopeType: "group", GroupID: g.ID, Kind: "fact", Content: "CAPABILITY_MEMORY_CANARY", Status: "active", Sensitivity: "normal"}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.store.SendMessage(ctx, "owner", g.MainConversationID, "native-capability-test", "query", []string{a.ID}); err != nil {
		t.Fatal(err)
	}
	run, err := f.store.ClaimAvailable(ctx, storage.ClaimLimits{Native: true})
	if err != nil {
		t.Fatal(err)
	}
	capability, revoke, err := f.service.IssueNativeCapability(run)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	call := func(credential, operationID, operation string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, f.server.URL+"/api/v1/native/collaboration", strings.NewReader(`{"operation_id":"`+operationID+`","operation":"`+operation+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+credential)
		req.Header.Set("Content-Type", "application/json")
		resp, err := f.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var result json.RawMessage
		if err = json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, result
	}
	if status, _ = call(testToken, "owner-token", "list_members"); status != 401 {
		t.Fatalf("owner token accepted by scoped endpoint: %d", status)
	}
	memoryRequest := func(credential string) (int, []byte) {
		t.Helper()
		body := `{"operation":"memory_search","operation_id":"memory-search-1","arguments":{"query":"CAPABILITY_MEMORY_CANARY"}}`
		req, err := http.NewRequest(http.MethodPost, f.server.URL+"/api/v1/native/memory", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+credential)
		req.Header.Set("Content-Type", "application/json")
		resp, err := f.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var result json.RawMessage
		if err = json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, result
	}
	if status, _ = memoryRequest(testToken); status != 401 {
		t.Fatalf("owner token accepted by native memory endpoint: %d", status)
	}
	if status, body := memoryRequest(capability); status != 200 || !strings.Contains(string(body), "CAPABILITY_MEMORY_CANARY") {
		t.Fatalf("scoped memory query: %d %s", status, body)
	}
	status, first := call(capability, "query-1", "list_members")
	if status != 200 || !strings.Contains(string(first), a.ID) || !strings.Contains(string(first), b.ID) {
		t.Fatalf("member query: %d %s", status, first)
	}
	status, again := call(capability, "query-1", "list_members")
	if status != 200 || string(first) != string(again) {
		t.Fatalf("idempotent query changed: %d %s", status, again)
	}
	status, refused := call(capability, "query-2", "send_message")
	if status != 200 || !strings.Contains(string(refused), "operation_not_authorized") {
		t.Fatalf("write operation not refused: %d %s", status, refused)
	}
	status, body = f.request(t, "GET", "/api/v1/groups/"+g.ID+"/native-collaboration-audit?after=0&limit=1", nil, "")
	page := decodeInto[struct {
		Items []storage.NativeCollaborationAudit `json:"items"`
		Next  int64                              `json:"next_cursor"`
		More  bool                               `json:"has_more"`
	}](t, body)
	if status != 200 || len(page.Items) != 1 || page.Items[0].Operation != "list_members" || page.Items[0].Outcome != "succeeded" || !page.More || page.Next != page.Items[0].Cursor {
		t.Fatalf("owner audit ledger first page: %d %+v", status, page)
	}
	if strings.Contains(string(body), "response_json") || strings.Contains(string(body), "request_hash") {
		t.Fatalf("audit API exposed internal response/hash fields: %s", body)
	}
	status, body = f.request(t, "GET", "/api/v1/groups/"+g.ID+"/native-collaboration-audit?after="+strconv.FormatInt(page.Next, 10)+"&limit=1", nil, "")
	secondPage := decodeInto[struct {
		Items []storage.NativeCollaborationAudit `json:"items"`
		More  bool                               `json:"has_more"`
	}](t, body)
	if status != 200 || len(secondPage.Items) != 1 || secondPage.Items[0].Operation != "send_message" || secondPage.Items[0].Outcome != "refused" || secondPage.More {
		t.Fatalf("owner audit ledger second page: %d %+v", status, secondPage)
	}
	if status, _ = f.request(t, "GET", "/api/v1/groups/"+g.ID+"/native-collaboration-audit?after=-1", nil, ""); status != 400 {
		t.Fatalf("invalid audit cursor accepted: %d", status)
	}
	if status, _ = f.request(t, "GET", "/api/v1/agents", nil, ""); status != 200 {
		t.Fatalf("fixture owner query: %d", status)
	}
	revoke()
	if status, _ = call(capability, "query-3", "get_group_state"); status != 401 {
		t.Fatalf("revoked credential accepted: %d", status)
	}
}

// The directory must work from a private chat, where no group id exists, and it
// must always describe the capability's own Agent.
func TestNativeDirectoryAnswersFromAPrivateChat(t *testing.T) {
	f := setupNativeReferences(t)
	ctx := context.Background()
	profile := map[string]any{"name": "Selected", "binary_path": "/usr/bin/pi", "cwd": "/work", "trust_mode": "personal_trusted_local", "trust_acknowledged": true, "max_run_seconds": 60}
	status, body := f.request(t, "POST", "/api/v1/profiles", profile, "")
	if status != 201 {
		t.Fatalf("profile: %d %s", status, body)
	}
	p := decodeInto[storage.NativeProfile](t, body)
	makeAgent := func(name string) storage.Agent {
		status, body := f.request(t, "POST", "/api/v1/agents", map[string]any{"name": name, "runtime": "pi-native", "profile_id": p.ID, "profile_generation": p.Generation}, "")
		if status != 201 {
			t.Fatalf("agent: %d %s", status, body)
		}
		return decodeInto[storage.Agent](t, body)
	}
	me := makeAgent("Me")
	peer := makeAgent("Peer")
	status, body = f.request(t, "POST", "/api/v1/groups", map[string]any{"name": "Directory", "native": true, "member_ids": []string{me.ID, peer.ID}, "leader_id": peer.ID}, "")
	if status != 201 {
		t.Fatalf("group: %d %s", status, body)
	}
	group := decodeInto[storage.Group](t, body)
	// A private conversation: the Run carries no GroupID.
	status, body = f.request(t, "POST", "/api/v1/conversations", map[string]any{"agent_id": me.ID, "title": "Private"}, "")
	if status != 201 {
		t.Fatalf("conversation: %d %s", status, body)
	}
	conversation := decodeInto[storage.Conversation](t, body)
	if _, _, _, err := f.store.SendMessage(ctx, "owner", conversation.ID, "private-directory", "who is in my groups", nil); err != nil {
		t.Fatal(err)
	}
	run, err := f.store.ClaimAvailable(ctx, storage.ClaimLimits{Native: true})
	if err != nil {
		t.Fatal(err)
	}
	if run.GroupID != "" {
		t.Fatalf("fixture is not a private run: %q", run.GroupID)
	}
	capability, revoke, err := f.service.IssueNativeCapability(run)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	read := func(credential string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, f.server.URL+"/api/v1/native/directory", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+credential)
		req.Header.Set("Content-Type", "application/json")
		resp, err := f.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out []byte
		buf := make([]byte, 8192)
		for {
			n, readErr := resp.Body.Read(buf)
			out = append(out, buf[:n]...)
			if readErr != nil {
				break
			}
		}
		return resp.StatusCode, out
	}
	if status, _ := read(testToken); status != 401 {
		t.Fatalf("owner token accepted by directory: %d", status)
	}
	status, directory := read(capability)
	if status != 200 {
		t.Fatalf("directory: %d %s", status, directory)
	}
	text := string(directory)
	for _, want := range []string{me.ID, group.ID, "Directory", peer.ID, peer.Name} {
		if !strings.Contains(text, want) {
			t.Fatalf("directory missing %q: %s", want, text)
		}
	}
}
