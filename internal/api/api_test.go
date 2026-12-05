package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"groupbot/internal/runtime"
	"groupbot/internal/service"
	"groupbot/internal/storage"
)

const testToken = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type runtimeFunc func(context.Context, runtime.Request, func(string) error) (runtime.Result, error)

func (f runtimeFunc) Run(ctx context.Context, r runtime.Request, emit func(string) error) (runtime.Result, error) {
	return f(ctx, r, emit)
}

type fixture struct {
	server  *httptest.Server
	service *service.Service
	store   *storage.Store
}

func setup(t *testing.T, worker runtime.Runtime, options ...Options) *fixture {
	t.Helper()
	store, err := storage.Open(filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := service.Start(store, worker, 2, 16384)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(New(s, testToken, options...))
	t.Cleanup(func() { s.Close(); server.Close(); store.Close() })
	return &fixture{server, s, store}
}
func (f *fixture) request(t *testing.T, method, path string, body any, key string) (int, []byte) {
	t.Helper()
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	r, err := http.NewRequest(method, f.server.URL+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("Content-Type", "application/json")
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	resp, err := f.server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	result, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, result
}
func decodeInto[T any](t *testing.T, body []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(body, &value); err != nil {
		t.Fatalf("decode: %v %s", err, body)
	}
	return value
}
func (f *fixture) conversation(t *testing.T) (storage.Agent, storage.Conversation) {
	t.Helper()
	status, body := f.request(t, "POST", "/api/v1/agents", map[string]any{"name": "测试 Agent", "runtime": "mock"}, "")
	if status != 201 {
		t.Fatalf("create agent: %d %s", status, body)
	}
	a := decodeInto[storage.Agent](t, body)
	status, body = f.request(t, "POST", "/api/v1/conversations", map[string]any{"agent_id": a.ID, "title": "私聊"}, "")
	if status != 201 {
		t.Fatalf("create conversation: %d %s", status, body)
	}
	return a, decodeInto[storage.Conversation](t, body)
}
func TestLifecycleArchiveAPIHidesResourcesAndPreservesGraph(t *testing.T) {
	f := setup(t, runtime.Mock{})
	agent, conversation := f.conversation(t)
	status, body := f.request(t, "POST", "/api/v1/groups", map[string]any{"name": "Archive group", "member_ids": []string{agent.ID}}, "")
	if status != http.StatusCreated {
		t.Fatalf("create group: %d %s", status, body)
	}
	group := decodeInto[storage.Group](t, body)
	status, _ = f.request(t, "DELETE", "/api/v1/conversations/"+conversation.ID, nil, "")
	if status != http.StatusNoContent {
		t.Fatalf("archive conversation: %d", status)
	}
	status, _ = f.request(t, "GET", "/api/v1/conversations/"+conversation.ID, nil, "")
	if status != http.StatusNotFound {
		t.Fatalf("archived conversation visible: %d", status)
	}
	status, _ = f.request(t, "DELETE", "/api/v1/groups/"+group.ID, nil, "")
	if status != http.StatusNoContent {
		t.Fatalf("archive group: %d", status)
	}
	status, _ = f.request(t, "GET", "/api/v1/groups/"+group.ID, nil, "")
	if status != http.StatusNotFound {
		t.Fatalf("archived group visible: %d", status)
	}
	status, _ = f.request(t, "DELETE", "/api/v1/agents/"+agent.ID, nil, "")
	if status != http.StatusNoContent {
		t.Fatalf("archive agent: %d", status)
	}
	status, _ = f.request(t, "GET", "/api/v1/agents/"+agent.ID, nil, "")
	if status != http.StatusNotFound {
		t.Fatalf("archived agent visible: %d", status)
	}
}

func (f *fixture) wait(t *testing.T, id, status string) {
	t.Helper()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		signal := f.service.EventSignal()
		r, err := f.store.Run(context.Background(), owner, id)
		if err != nil {
			t.Fatal(err)
		}
		if r.Status == status {
			return
		}
		select {
		case <-signal:
		case <-timer.C:
			t.Fatalf("run remained %s", r.Status)
		}
	}
}
func (f *fixture) streamUntil(t *testing.T, conversation string, cursor int64, kind string) []storage.Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "GET", f.server.URL+"/api/v1/conversations/"+conversation+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("Accept", "text/event-stream")
	if cursor > 0 {
		value, _ := json.Marshal(cursor)
		r.Header.Set("Last-Event-ID", string(value))
	}
	resp, err := f.server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("SSE: %d", resp.StatusCode)
	}
	scanner := bufio.NewScanner(resp.Body)
	items := []storage.Event{}
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		e := decodeInto[storage.Event](t, []byte(strings.TrimPrefix(line, "data: ")))
		if e.Cursor <= cursor {
			t.Fatal("SSE replayed a confirmed event")
		}
		items = append(items, e)
		if e.Type == kind {
			return items
		}
	}
	t.Fatalf("stream ended before %s: %v", kind, scanner.Err())
	return nil
}

func TestPrivateChatSurvivesStreamDisconnectAndIdempotentRetry(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	f := setup(t, runtimeFunc(func(ctx context.Context, _ runtime.Request, emit func(string) error) (runtime.Result, error) {
		if err := emit("reply-你好"); err != nil {
			return runtime.Result{}, err
		}
		select {
		case <-ctx.Done():
			return runtime.Result{}, ctx.Err()
		case <-release:
			return runtime.Result{Text: "reply-你好", Usage: runtime.Usage{Source: "mock"}}, nil
		}
	}))
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	_, c := f.conversation(t)
	path := "/api/v1/conversations/" + c.ID + "/messages"
	status, body := f.request(t, "POST", path, map[string]string{"content": "你好"}, "message-key")
	if status != 202 {
		t.Fatalf("send: %d %s", status, body)
	}
	type sent struct {
		Message  storage.Message `json:"message"`
		Run      storage.Run     `json:"run"`
		Replayed bool            `json:"replayed"`
	}
	initial := decodeInto[sent](t, body)
	events := f.streamUntil(t, c.ID, 0, "run.delta")
	cursor := events[len(events)-1].Cursor
	// streamUntil closes the HTTP connection. Server execution must continue independently.
	once.Do(func() { close(release) })
	f.wait(t, initial.Run.ID, "completed")
	replayed := f.streamUntil(t, c.ID, cursor, "run.completed")
	if len(replayed) != 2 {
		t.Fatalf("expected final message and completion, got %+v", replayed)
	}
	status, body = f.request(t, "GET", path, nil, "")
	messages := decodeInto[struct {
		Items []storage.Message `json:"items"`
	}](t, body)
	if status != 200 || len(messages.Items) != 2 || messages.Items[1].Content != "reply-你好" {
		t.Fatalf("durable messages: %d %s", status, body)
	}
	status, body = f.request(t, "GET", path+"?before=latest&limit=1", nil, "")
	recent := decodeInto[struct {
		Items []storage.Message `json:"items"`
		Next  int64             `json:"next_cursor"`
	}](t, body)
	if status != 200 || len(recent.Items) != 1 || recent.Items[0].Content != "reply-你好" || recent.Next != 2 {
		t.Fatalf("latest message page: %d %s", status, body)
	}
	status, body = f.request(t, "GET", "/api/v1/conversations/"+c.ID+"/events?after=latest&limit=10", nil, "")
	latestEvents := decodeInto[struct {
		Items []storage.Event `json:"items"`
		Next  int64           `json:"next_cursor"`
	}](t, body)
	if status != 200 || len(latestEvents.Items) != 0 || latestEvents.Next == 0 {
		t.Fatalf("latest event checkpoint: %d %s", status, body)
	}
	status, body = f.request(t, "POST", path, map[string]string{"content": "你好"}, "message-key")
	retry := decodeInto[sent](t, body)
	if status != 200 || !retry.Replayed || retry.Run.ID != initial.Run.ID || retry.Message.ID != initial.Message.ID {
		t.Fatalf("duplicate send: %d %s", status, body)
	}
	if status, _ := f.request(t, "POST", path, map[string]string{"content": "changed"}, "message-key"); status != 409 {
		t.Fatalf("payload conflict status %d", status)
	}
	status, body = f.request(t, "GET", "/api/v1/runs/"+initial.Run.ID+"/usage", nil, "")
	usage := decodeInto[storage.Usage](t, body)
	if status != 200 || usage.Source != "mock" || usage.CostUSD != nil || usage.InputTokens != nil {
		t.Fatalf("usage: %d %s", status, body)
	}
}

func TestAuthenticationOriginAndIdentityBoundaries(t *testing.T) {
	f := setup(t, runtime.Mock{})
	resp, err := http.Get(f.server.URL + "/api/v1/agents")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatal("unauthenticated API accepted")
	}
	r, err := http.NewRequest("GET", f.server.URL+"/api/v1/agents", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("Origin", "https://foreign.example")
	resp, err = f.server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatal("foreign origin accepted")
	}
	if status, _ := f.request(t, "POST", "/api/v1/agents", map[string]string{"name": "Imposter", "owner_id": "other"}, ""); status != 400 {
		t.Fatal("client-selected identity accepted")
	}
	if status, _ := f.request(t, "POST", "/api/v1/agents", map[string]string{"name": "Native", "runtime": "pi"}, ""); status != 422 {
		t.Fatal("unimplemented runtime advertised")
	}
	other, err := f.store.CreateAgent(context.Background(), "other", "Private", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if status, _ := f.request(t, "GET", "/api/v1/agents/"+other.ID, nil, ""); status != 404 {
		t.Fatal("other owner agent visible")
	}
	_, c := f.conversation(t)
	if status, _ := f.request(t, "POST", "/api/v1/conversations/"+c.ID+"/messages", map[string]string{"content": "without key"}, ""); status != 400 {
		t.Fatal("missing idempotency key accepted")
	}
	if status, _ := f.request(t, "GET", "/api/v1/conversations/"+c.ID+"/events?after=-1", nil, ""); status != 400 {
		t.Fatal("invalid event cursor accepted")
	}
}

func TestAgentUpdateArchiveAndUnknownResource(t *testing.T) {
	f := setup(t, runtime.Mock{})
	a, c := f.conversation(t)
	status, body := f.request(t, "PATCH", "/api/v1/agents/"+a.ID, map[string]string{"name": "Renamed", "instructions": "Be precise"}, "")
	updated := decodeInto[storage.Agent](t, body)
	if status != 200 || updated.Name != "Renamed" || updated.Instructions != "Be precise" {
		t.Fatalf("agent update: %s", body)
	}
	if status, _ := f.request(t, "DELETE", "/api/v1/agents/"+a.ID, nil, ""); status != 204 {
		t.Fatalf("archive status %d", status)
	}
	if status, _ := f.request(t, "GET", "/api/v1/agents/"+a.ID, nil, ""); status != 404 {
		t.Fatal("archived agent still active")
	}
	if status, _ := f.request(t, "POST", "/api/v1/conversations/"+c.ID+"/messages", map[string]string{"content": "archived"}, "archived"); status != 409 {
		t.Fatal("archived agent received new work")
	}
	if status, _ := f.request(t, "GET", "/api/v1/runs/missing", nil, ""); status != 404 {
		t.Fatal("unknown run not rejected")
	}
}

func TestNativeModelCatalogAndSelection(t *testing.T) {
	t.Setenv("GROUPBOT_MODEL_API_TEST", "private-test-key")
	catalog := runtime.ModelViews([]runtime.Model{{ID: "local", Name: "Local", Provider: "fixture", Model: "local-model", API: "openai-completions", APIKeyEnv: "GROUPBOT_MODEL_API_TEST"}})
	f := setup(t, runtime.Mock{}, Options{Models: catalog, PiEnabled: true})
	status, body := f.request(t, "GET", "/api/v1/models", nil, "")
	if status != 200 || bytes.Contains(body, []byte("private-test-key")) || bytes.Contains(body, []byte("GROUPBOT_MODEL_API_TEST")) {
		t.Fatalf("unsafe catalog: %d %s", status, body)
	}
	if status, _ := f.request(t, "POST", "/api/v1/agents", map[string]string{"name": "Pi", "runtime": "pi", "model_id": "missing"}, ""); status != 422 {
		t.Fatal("unknown model accepted")
	}
	status, body = f.request(t, "POST", "/api/v1/agents", map[string]string{"name": "Pi", "runtime": "pi", "model_id": "local"}, "")
	agent := decodeInto[storage.Agent](t, body)
	if status != 201 || agent.Runtime != "pi" || agent.ModelID != "local" {
		t.Fatalf("model binding lost: %d %s", status, body)
	}
}

func TestACPModelCatalogAndRuntimeSelection(t *testing.T) {
	models := runtime.ModelViews([]runtime.Model{{Runtime: "acp", ID: "acp-local", Name: "ACP local", Provider: "bridge", Model: "local"}})
	f := setup(t, runtime.Mock{}, Options{Models: models, ACPEnabled: true})
	status, body := f.request(t, "GET", "/api/v1/status", nil, "")
	if status != 200 || !bytes.Contains(body, []byte(`"acp"`)) {
		t.Fatalf("ACP runtime not advertised: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/agents", map[string]string{"name": "ACP", "runtime": "acp", "model_id": "acp-local"}, "")
	agent := decodeInto[storage.Agent](t, body)
	if status != 201 || agent.Runtime != "acp" || agent.ModelID != "acp-local" {
		t.Fatalf("ACP Agent binding lost: %d %s", status, body)
	}
	fDisabled := setup(t, runtime.Mock{}, Options{Models: models})
	if status, _ = fDisabled.request(t, "POST", "/api/v1/agents", map[string]string{"name": "Disabled ACP", "runtime": "acp", "model_id": "acp-local"}, ""); status != 422 {
		t.Fatal("disabled ACP runtime accepted")
	}
}

func TestCodexModelCatalogAndRuntimeSelection(t *testing.T) {
	models := runtime.ModelViews([]runtime.Model{{Runtime: "codex", ID: "codex-local", Name: "Codex local", Provider: "codex-cli", Model: "gpt-test"}})
	f := setup(t, runtime.Mock{}, Options{Models: models, CodexEnabled: true})
	status, body := f.request(t, "GET", "/api/v1/status", nil, "")
	if status != 200 || !bytes.Contains(body, []byte(`"codex"`)) {
		t.Fatalf("Codex runtime not advertised: %d %s", status, body)
	}
	status, body = f.request(t, "POST", "/api/v1/agents", map[string]string{"name": "Codex", "runtime": "codex", "model_id": "codex-local"}, "")
	agent := decodeInto[storage.Agent](t, body)
	if status != 201 || agent.Runtime != "codex" || agent.ModelID != "codex-local" {
		t.Fatalf("Codex Agent binding lost: %d %s", status, body)
	}
	fDisabled := setup(t, runtime.Mock{}, Options{Models: models})
	if status, _ = fDisabled.request(t, "POST", "/api/v1/agents", map[string]string{"name": "Disabled Codex", "runtime": "codex", "model_id": "codex-local"}, ""); status != 422 {
		t.Fatal("disabled Codex runtime accepted")
	}
}

func TestGroupAPIThreadInboxAndSilentCompletion(t *testing.T) {
	f := setup(t, runtimeFunc(func(context.Context, runtime.Request, func(string) error) (runtime.Result, error) {
		return runtime.Result{Usage: runtime.Usage{Source: "mock"}}, nil
	}))
	a, _ := f.conversation(t)
	status, body := f.request(t, "POST", "/api/v1/groups", map[string]any{"name": "No leader needed", "member_ids": []string{}}, "")
	if status != 201 {
		t.Fatalf("create group %d %s", status, body)
	}
	g := decodeInto[storage.Group](t, body)
	if status, _ = f.request(t, "POST", "/api/v1/conversations/"+g.MainConversationID+"/messages", map[string]string{"content": "empty"}, "empty"); status != 409 {
		t.Fatal("empty group silently swallowed a user request")
	}
	if status, _ = f.request(t, "PUT", "/api/v1/groups/"+g.ID+"/members/"+a.ID, nil, ""); status != 204 {
		t.Fatalf("add member %d", status)
	}
	status, body = f.request(t, "POST", "/api/v1/groups/"+g.ID+"/conversations", map[string]string{"title": "Subtopic"}, "")
	if status != 201 {
		t.Fatalf("thread %d %s", status, body)
	}
	c := decodeInto[storage.Conversation](t, body)
	if c.GroupID != g.ID || c.ParentID != g.MainConversationID {
		t.Fatal("thread scope lost")
	}
	status, body = f.request(t, "POST", "/api/v1/conversations/"+c.ID+"/messages", map[string]any{"content": "You may stay silent", "mentions": []string{a.ID}}, "one")
	if status != 202 {
		t.Fatalf("send %d %s", status, body)
	}
	sent := decodeInto[struct {
		Run  storage.Run   `json:"run"`
		Runs []storage.Run `json:"runs"`
	}](t, body)
	if len(sent.Runs) != 1 || sent.Run.AgentID != a.ID || sent.Run.GroupID != g.ID {
		t.Fatal("group route missing identity")
	}
	f.wait(t, sent.Run.ID, "completed")
	status, body = f.request(t, "GET", "/api/v1/conversations/"+c.ID+"/messages", nil, "")
	messages := decodeInto[struct {
		Items []storage.Message `json:"items"`
	}](t, body)
	if status != 200 || len(messages.Items) != 1 {
		t.Fatalf("silence persisted an empty assistant bubble: %s", body)
	}
	status, body = f.request(t, "GET", "/api/v1/agents/"+a.ID+"/inbox", nil, "")
	inbox := decodeInto[struct {
		Items []storage.InboxItem `json:"items"`
	}](t, body)
	if status != 200 || len(inbox.Items) != 1 || inbox.Items[0].State != "acknowledged" {
		t.Fatalf("ack missing: %s", body)
	}
	if status, _ = f.request(t, "POST", "/api/v1/conversations/"+c.ID+"/messages", map[string]any{"content": "forged", "author_agent_id": a.ID}, "forged"); status != 400 {
		t.Fatal("caller selected sender identity")
	}
	if status, _ = f.request(t, "DELETE", "/api/v1/groups/"+g.ID+"/members/"+a.ID, nil, ""); status != 204 {
		t.Fatalf("remove member %d", status)
	}
}

func TestWorkspaceAndExactTaskOwnerAPI(t *testing.T) {
	f := setup(t, runtime.Mock{})
	status, body := f.request(t, "POST", "/api/v1/agents", map[string]any{"name": "Worker", "runtime": "mock"}, "")
	if status != 201 {
		t.Fatalf("agent: %d %s", status, body)
	}
	agent := decodeInto[storage.Agent](t, body)
	status, body = f.request(t, "POST", "/api/v1/groups", map[string]any{"name": "Work", "member_ids": []string{agent.ID}}, "")
	if status != 201 {
		t.Fatalf("group: %d %s", status, body)
	}
	group := decodeInto[storage.Group](t, body)
	rootPath := t.TempDir()
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/workspaces", map[string]any{"name": "Repository", "path": rootPath}, "")
	if status != 201 {
		t.Fatalf("workspace: %d %s", status, body)
	}
	root := decodeInto[storage.WorkspaceRoot](t, body)
	spec := map[string]any{"title": "Change auth", "work_type": "code-change", "target": "auth", "target_version": "commit-a", "lane": "execute", "workspace_root_id": root.ID, "resource_path": "result.txt"}
	status, body = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/tasks", spec, "")
	if status != 201 {
		t.Fatalf("task: %d %s", status, body)
	}
	task := decodeInto[storage.Task](t, body)
	if task.ConversationID != group.MainConversationID || task.Status != "pending" || len(task.Fingerprint) != 64 {
		t.Fatalf("bad task: %+v", task)
	}
	if status, _ = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/tasks", spec, ""); status != 409 {
		t.Fatalf("duplicate exact task status %d", status)
	}
	status, body = f.request(t, "GET", "/api/v1/groups/"+group.ID+"/tasks", nil, "")
	if status != 200 || !bytes.Contains(body, []byte(task.ID)) || bytes.Contains(body, []byte("owner_id")) {
		t.Fatalf("task list: %d %s", status, body)
	}
	status, body = f.request(t, "GET", "/api/v1/groups/"+group.ID+"/workspaces", nil, "")
	if status != 200 || !bytes.Contains(body, []byte(rootPath)) {
		t.Fatalf("workspace list: %d %s", status, body)
	}
	if status, _ = f.request(t, "POST", "/api/v1/groups/"+group.ID+"/workspaces", map[string]any{"name": "Bad", "path": filepath.Join(rootPath, "missing")}, ""); status != 409 {
		t.Fatalf("missing workspace accepted: %d", status)
	}
}

func TestMemoryCRUDRevisionAuditAndMarkdownAPI(t *testing.T) {
	f := setup(t, runtimeFunc(func(_ context.Context, _ runtime.Request, _ func(string) error) (runtime.Result, error) {
		return runtime.Result{}, nil
	}))
	status, body := f.request(t, "POST", "/api/v1/memories", map[string]any{
		"scope_type": "global", "kind": "decision", "content": "# policy\nowner-only export", "status": "active", "tags": []string{"policy"},
	}, "")
	if status != 201 {
		t.Fatalf("create memory: %d %s", status, body)
	}
	memory := decodeInto[storage.Memory](t, body)
	status, body = f.request(t, "GET", "/api/v1/memories?scope_type=global&limit=10", nil, "")
	if status != 200 || !bytes.Contains(body, []byte(memory.ID)) {
		t.Fatalf("list memory: %d %s", status, body)
	}
	status, body = f.request(t, "PATCH", "/api/v1/memories/"+memory.ID, map[string]any{"expected_revision": 1, "content": "revised policy"}, "")
	if status != 200 || decodeInto[storage.Memory](t, body).Revision != 2 {
		t.Fatalf("update memory: %d %s", status, body)
	}
	if status, _ = f.request(t, "PATCH", "/api/v1/memories/"+memory.ID, map[string]any{"expected_revision": 1, "content": "stale"}, ""); status != 409 {
		t.Fatalf("stale update status %d", status)
	}
	status, body = f.request(t, "GET", "/api/v1/memories/"+memory.ID+"/audit?limit=10", nil, "")
	if status != 200 || !bytes.Contains(body, []byte(`"action":"created"`)) || !bytes.Contains(body, []byte(`"action":"updated"`)) {
		t.Fatalf("memory audit: %d %s", status, body)
	}
	status, body = f.request(t, "GET", "/api/v1/memories/export?scope_type=global", nil, "")
	if status != 200 || !bytes.Contains(body, []byte("> revised policy")) {
		t.Fatalf("memory export: %d %s", status, body)
	}
	req, err := http.NewRequest("DELETE", f.server.URL+"/api/v1/memories/"+memory.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("If-Match", `"2"`)
	resp, err := f.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete memory: %d", resp.StatusCode)
	}
	if status, _ = f.request(t, "GET", "/api/v1/memories/"+memory.ID, nil, ""); status != 404 {
		t.Fatalf("deleted memory readable: %d", status)
	}
	status, body = f.request(t, "GET", "/api/v1/memories/"+memory.ID+"/audit?limit=10", nil, "")
	if status != 200 || !bytes.Contains(body, []byte(`"action":"deleted"`)) || !bytes.Contains(body, []byte(`"from_revision":2`)) {
		t.Fatalf("deletion audit was not retained: %d %s", status, body)
	}
}
