package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"groupbot/internal/runtime"
	"groupbot/internal/service"
	"groupbot/internal/storage"
)

func setupNativeReferences(t *testing.T) *fixture {
	t.Helper()
	store, err := storage.OpenNativeDevelopment(filepath.Join(t.TempDir(), "native.db"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := service.Start(store, runtimeFunc(func(context.Context, runtime.Request, func(string) error) (runtime.Result, error) {
		t.Error("native data reached legacy executor")
		return runtime.Result{}, storage.ErrConflict
	}), 2, 16384)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(New(s, testToken, Options{NativeDevelopment: true}))
	t.Cleanup(func() { s.Close(); server.Close(); store.Close() })
	return &fixture{server, s, store}
}

func TestNativeProfileAPIRequiresExplicitModeAndTrust(t *testing.T) {
	legacy := setup(t, runtime.Mock{})
	if status, body := legacy.request(t, "GET", "/api/v1/profiles", nil, ""); status != 409 || !strings.Contains(string(body), "native_development_required") {
		t.Fatalf("implicit native mode: %d %s", status, body)
	}
	f := setupNativeReferences(t)
	body := map[string]any{"name": "Personal Pi", "binary_path": "/usr/bin/pi", "cwd": "/work", "trust_mode": "personal_trusted_local", "max_run_seconds": 60}
	if status, reply := f.request(t, "POST", "/api/v1/profiles", body, ""); status != 422 || !strings.Contains(string(reply), "native_trust_required") {
		t.Fatalf("implicit trust: %d %s", status, reply)
	}
	body["trust_acknowledged"] = true
	body["trust_mode"] = "isolated"
	if status, _ := f.request(t, "POST", "/api/v1/profiles", body, ""); status != 422 {
		t.Fatal("unenforced isolation accepted")
	}
	body["trust_mode"] = "personal_trusted_local"
	body["api_key"] = "must-not-be-accepted"
	if status, _ := f.request(t, "POST", "/api/v1/profiles", body, ""); status != 400 {
		t.Fatal("credential payload accepted")
	}
	delete(body, "api_key")
	status, reply := f.request(t, "POST", "/api/v1/profiles", body, "")
	if status != 201 {
		t.Fatalf("create profile: %d %s", status, reply)
	}
	p := decodeInto[storage.NativeProfile](t, reply)
	if p.Generation != 1 || p.AgentDir != "" {
		t.Fatalf("profile changed: %+v", p)
	}
	status, reply = f.request(t, "GET", "/api/v1/profiles", nil, "")
	if status != 200 || !strings.Contains(string(reply), `"login_verified":false`) || !strings.Contains(string(reply), `"autonomous":false`) {
		t.Fatalf("false capability claims: %d %s", status, reply)
	}
	if status, reply = f.request(t, "DELETE", "/api/v1/profiles/"+p.ID, nil, ""); status != http.StatusNoContent {
		t.Fatalf("archive Profile: %d %s", status, reply)
	}
	if status, reply = f.request(t, "GET", "/api/v1/profiles", nil, ""); status != http.StatusOK || strings.Contains(string(reply), p.ID) {
		t.Fatalf("archived Profile remained in API list: %d %s", status, reply)
	}
	// Every new endpoint is behind the existing owner/Origin middleware.
	for _, path := range []string{"/api/v1/profiles", "/api/v1/agents/missing/native-profile", "/api/v1/conversations/missing/native-sessions"} {
		resp, err := f.server.Client().Get(f.server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Fatalf("anonymous read %s: %d", path, resp.StatusCode)
		}
	}
	req, err := http.NewRequest("GET", f.server.URL+"/api/v1/profiles", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Origin", "https://foreign.example")
	resp, err := f.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatal("foreign Origin accepted")
	}
}

func TestNativeProfileModelCatalogAndAgentToolBinding(t *testing.T) {
	f := setupNativeReferences(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(`{"providers":{"fixture":{"apiKey":"do-not-return","models":[{"id":"one","name":"Fixture One"},{"id":"two"}]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"defaultProvider":"fixture","defaultModel":"one"}`), 0600); err != nil {
		t.Fatal(err)
	}
	profileBody := map[string]any{"name": "Catalog Profile", "binary_path": "/usr/bin/pi", "cwd": t.TempDir(), "agent_dir": dir, "trust_mode": "personal_trusted_local", "max_run_seconds": 60, "trust_acknowledged": true}
	status, body := f.request(t, "POST", "/api/v1/profiles", profileBody, "")
	if status != 201 {
		t.Fatalf("profile: %d %s", status, body)
	}
	profile := decodeInto[storage.NativeProfile](t, body)
	status, body = f.request(t, "GET", "/api/v1/profiles/"+profile.ID+"/models?generation=1", nil, "")
	if status != 200 || strings.Contains(string(body), "do-not-return") {
		t.Fatalf("catalog response: %d %s", status, body)
	}
	var catalog struct {
		Items []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Provider string `json:"provider"`
		} `json:"items"`
		DefaultModel string `json:"default_model"`
	}
	if err := json.Unmarshal(body, &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Items) != 2 || catalog.Items[0].ID != "fixture/one" || catalog.DefaultModel != "fixture/one" {
		t.Fatalf("unexpected catalog: %+v", catalog)
	}
	status, body = f.request(t, "POST", "/api/v1/agents", map[string]any{
		"name": "Configured native Agent", "tool": "pi-native", "model_id": "fixture/one",
		"personality": "calm and precise", "instructions": "review evidence before answering",
		"profile_id": profile.ID, "profile_generation": profile.Generation,
	}, "")
	if status != 201 {
		t.Fatalf("agent: %d %s", status, body)
	}
	agent := decodeInto[storage.Agent](t, body)
	if agent.Runtime != "pi-native" || agent.ModelID != "fixture/one" || agent.Personality != "calm and precise" || agent.Instructions != "review evidence before answering" {
		t.Fatalf("agent binding: %+v", agent)
	}
	status, _ = f.request(t, "POST", "/api/v1/agents", map[string]any{
		"name": "Unknown native model", "tool": "pi-native", "model_id": "fixture/missing",
		"profile_id": profile.ID, "profile_generation": profile.Generation,
	}, "")
	if status != 422 {
		t.Fatalf("unknown profile model accepted: %d", status)
	}
}

func TestNativeHistoryIsGroupBotProjectionOnly(t *testing.T) {
	f := setup(t, runtime.Mock{})
	agent, err := f.store.CreateAgent(t.Context(), owner, "History native", "", "mock")
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := f.store.CreateConversation(t.Context(), owner, agent.ID, "History")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = f.store.SendMessage(t.Context(), owner, conversation.ID, "history-secret-key", "native transcript secret", nil); err != nil {
		t.Fatal(err)
	}
	if _, err = f.store.Events(t.Context(), owner, conversation.ID, 0, 10); err != nil {
		t.Fatal(err)
	}
	status, body := f.request(t, "GET", "/api/v1/conversations/"+conversation.ID+"/native-history?after=0&limit=10", nil, "")
	if status != 200 || !strings.Contains(string(body), `"source":"groupbot_run_projection"`) || !strings.Contains(string(body), `"native_transcript":"not_available"`) || strings.Contains(string(body), "native transcript secret") {
		t.Fatalf("native history boundary: %d %s", status, body)
	}
	if status, _ = f.request(t, "GET", "/api/v1/conversations/"+conversation.ID+"/native-history?after=-1", nil, ""); status != 400 {
		t.Fatal("negative native history cursor accepted")
	}
}

func TestNativeHistoryWorksForACPConversations(t *testing.T) {
	f := setup(t, runtime.Mock{}, Options{ACPEnabled: true})
	agent, err := f.store.CreateAgent(t.Context(), owner, "ACP history", "", "acp", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	conversation, err := f.store.CreateConversation(t.Context(), owner, agent.ID, "ACP History")
	if err != nil {
		t.Fatal(err)
	}
	status, body := f.request(t, "GET", "/api/v1/conversations/"+conversation.ID+"/native-history", nil, "")
	if status != 200 || !strings.Contains(string(body), `"native_transcript":"not_available"`) {
		t.Fatalf("ACP history projection: %d %s", status, body)
	}
}

func TestGroupAdmissionSeparatesNativePiAndACP(t *testing.T) {
	f := setupNativeReferences(t)
	ctx := t.Context()
	profile, err := f.store.SaveNativeProfile(ctx, owner, "", 0, storage.NativeProfile{
		Name: "Pi Profile", BinaryPath: "/usr/bin/pi", CWD: t.TempDir(), TrustMode: "personal_trusted_local", MaxRunSeconds: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	piAgent, err := f.store.CreateNativeAgent(ctx, owner, "Pi member", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	// Seed an ACP row to test membership independently of runtime configuration.
	acpAgent, err := f.store.CreateAgent(ctx, owner, "ACP member", "", "acp", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name             string
		native           bool
		allowed, refused storage.Agent
	}{
		{"native_group", true, piAgent, acpAgent},
		{"legacy_group", false, acpAgent, piAgent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			groups, err := f.store.Groups(ctx, owner)
			if err != nil {
				t.Fatal(err)
			}
			conversations, err := f.store.Conversations(ctx, owner)
			if err != nil {
				t.Fatal(err)
			}
			status, body := f.request(t, "POST", "/api/v1/groups", map[string]any{
				"name": "Rejected group", "native": tc.native, "member_ids": []string{tc.allowed.ID, tc.refused.ID},
			}, "")
			if status != http.StatusNotFound {
				t.Fatalf("mixed group creation: %d %s", status, body)
			}
			if after, err := f.store.Groups(ctx, owner); err != nil || len(after) != len(groups) {
				t.Fatalf("failed create persisted a group: %+v %v", after, err)
			}
			if after, err := f.store.Conversations(ctx, owner); err != nil || len(after) != len(conversations) {
				t.Fatalf("failed create persisted a conversation: %+v %v", after, err)
			}
			status, body = f.request(t, "POST", "/api/v1/groups", map[string]any{
				"name": "Allowed group", "native": tc.native, "member_ids": []string{tc.allowed.ID},
			}, "")
			if status != http.StatusCreated {
				t.Fatalf("single-runtime group creation: %d %s", status, body)
			}
			group := decodeInto[storage.Group](t, body)
			if group.Native != tc.native {
				t.Fatalf("group mode: got %t, want %t", group.Native, tc.native)
			}
			status, body = f.request(t, "PUT", "/api/v1/groups/"+group.ID+"/members/"+tc.refused.ID, nil, "")
			if status != http.StatusNotFound {
				t.Fatalf("mixed group membership: %d %s", status, body)
			}
			members, err := f.store.Members(ctx, owner, group.ID)
			if err != nil || len(members) != 1 || members[0].AgentID != tc.allowed.ID {
				t.Fatalf("failed add changed membership: %+v %v", members, err)
			}
			events, err := f.store.Events(ctx, owner, group.MainConversationID, 0, 10)
			if err != nil || len(events) != 1 || events[0].Type != "group.created" {
				t.Fatalf("failed add changed group events: %+v %v", events, err)
			}
		})
	}
}

func TestNativeProfileConversationAndVersionAPIWithoutModelExecution(t *testing.T) {
	f := setupNativeReferences(t)
	body := map[string]any{"name": "Selected Profile", "binary_path": "/usr/bin/pi", "cwd": "/work", "trust_mode": "personal_trusted_local", "trust_acknowledged": true, "max_run_seconds": 120}
	status, reply := f.request(t, "POST", "/api/v1/profiles", body, "")
	if status != 201 {
		t.Fatalf("profile: %d %s", status, reply)
	}
	p := decodeInto[storage.NativeProfile](t, reply)
	status, reply = f.request(t, "POST", "/api/v1/agents", map[string]any{"name": "Native Assistant", "runtime": "pi-native", "profile_id": p.ID, "profile_generation": 1}, "")
	if status != 201 {
		t.Fatalf("native Agent: %d %s", status, reply)
	}
	a := decodeInto[storage.Agent](t, reply)
	status, reply = f.request(t, "POST", "/api/v1/conversations", map[string]string{"agent_id": a.ID, "title": "Native private chat"}, "")
	if status != 201 {
		t.Fatalf("conversation: %d %s", status, reply)
	}
	c := decodeInto[storage.Conversation](t, reply)
	status, reply = f.request(t, "GET", "/api/v1/conversations/"+c.ID+"/native-sessions", nil, "")
	ns := decodeInto[struct {
		Items []storage.NativeSession `json:"items"`
	}](t, reply)
	if status != 200 || len(ns.Items) != 1 || ns.Items[0].State != "new" || ns.Items[0].NativeID != "" {
		t.Fatalf("native references: %d %s", status, reply)
	}
	// Honest intermediate capability: no model prompt, no legacy fallback, no
	// user message accepted into a queue that cannot execute yet.
	status, reply = f.request(t, "POST", "/api/v1/conversations/"+c.ID+"/messages", map[string]string{"content": "do not execute"}, "once")
	wantReason := "native_chat_unavailable"
	if goruntime.GOOS != "linux" && goruntime.GOOS != "darwin" {
		wantReason = "native_platform_unsupported"
	}
	if status != 409 || !strings.Contains(string(reply), `"code":"`+wantReason+`"`) {
		t.Fatalf("false chat availability: %d %s", status, reply)
	}
	msgs, err := f.store.Messages(context.Background(), owner, c.ID, 0, 100)
	if err != nil || len(msgs) != 0 {
		t.Fatalf("unavailable message queued: %+v %v", msgs, err)
	}
	status, reply = f.request(t, "GET", "/api/v1/status", nil, "")
	if status != 200 || !strings.Contains(string(reply), `"native_chat_ready":false`) || !strings.Contains(string(reply), `"native_chat_unavailable_reason":"`+wantReason+`"`) {
		t.Fatalf("status: %d %s", status, reply)
	}
	body["cwd"] = "/next-work"
	body["expected_generation"] = 1
	status, reply = f.request(t, "PUT", "/api/v1/profiles/"+p.ID, body, "")
	if status != 201 {
		t.Fatalf("revision: %d %s", status, reply)
	}
	status, reply = f.request(t, "GET", "/api/v1/agents/"+a.ID+"/native-profile", nil, "")
	if status != 200 || decodeInto[storage.NativeBinding](t, reply).ProfileGeneration != 1 {
		t.Fatal("revision silently moved Agent")
	}
	rebind := map[string]any{"profile_id": p.ID, "profile_generation": 2, "expected_generation": 1}
	if status, _ = f.request(t, "PUT", "/api/v1/agents/"+a.ID+"/native-profile", rebind, ""); status != 400 {
		t.Fatal("context reset without confirmation")
	}
	rebind["new_context_acknowledged"] = true
	status, reply = f.request(t, "PUT", "/api/v1/agents/"+a.ID+"/native-profile", rebind, "")
	if status != 200 || decodeInto[storage.NativeBinding](t, reply).Generation != 2 {
		t.Fatalf("explicit bind: %d %s", status, reply)
	}
	if status, _ = f.request(t, "PUT", "/api/v1/agents/"+a.ID+"/native-profile", rebind, ""); status != 409 {
		t.Fatal("stale bind accepted")
	}
	events := f.streamUntil(t, c.ID, 0, "native.profile_changed")
	if len(events) != 1 {
		t.Fatalf("unexpected model activity: %+v", events)
	}
}
