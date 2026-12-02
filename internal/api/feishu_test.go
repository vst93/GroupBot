package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"groupbot/internal/storage"
)

func TestFeishuWebhookVerificationBindingAndIdempotentIngress(t *testing.T) {
	f := setupNativeReferences(t)
	ctx := context.Background()
	profile, err := f.store.SaveNativeProfile(ctx, owner, "", 0, storage.NativeProfile{Name: "Feishu profile", BinaryPath: "/usr/bin/pi", CWD: "/work", TrustMode: "personal_trusted_local", MaxRunSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := f.store.CreateNativeAgent(ctx, owner, "Feishu responder", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	group, err := f.store.CreateNativeGroup(ctx, owner, "Feishu group", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	binding, err := f.store.BindFeishuGroup(ctx, owner, group.ID, "chat-p2")
	if err != nil {
		t.Fatal(err)
	}
	if binding.Status != "active" {
		t.Fatalf("binding: %+v", binding)
	}
	if _, err = f.store.RevokeFeishuBinding(ctx, owner, binding.ID, binding.Revision); err != nil {
		t.Fatal(err)
	}
	binding, err = f.store.BindFeishuGroup(ctx, owner, group.ID, "chat-p2")
	if err != nil || binding.Status != "active" || binding.Revision != 3 {
		t.Fatalf("rebind: %+v %v", binding, err)
	}

	server := httptest.NewServer(New(f.service, testToken, Options{NativeDevelopment: true, FeishuVerificationToken: "feishu-secret"}))
	defer server.Close()
	post := func(body any) *http.Response {
		t.Helper()
		data, marshalErr := json.Marshal(body)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		resp, requestErr := server.Client().Post(server.URL+"/api/v1/integrations/feishu/webhook", "application/json", bytes.NewReader(data))
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		return resp
	}
	challenge := post(map[string]any{"type": "url_verification", "token": "feishu-secret", "challenge": "challenge-value"})
	defer challenge.Body.Close()
	if challenge.StatusCode != http.StatusOK {
		t.Fatalf("challenge status=%d", challenge.StatusCode)
	}
	var challengeBody map[string]string
	if err = json.NewDecoder(challenge.Body).Decode(&challengeBody); err != nil || challengeBody["challenge"] != "challenge-value" {
		t.Fatalf("challenge body=%v err=%v", challengeBody, err)
	}
	bad := post(map[string]any{"type": "url_verification", "token": "wrong", "challenge": "no"})
	bad.Body.Close()
	if bad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token status=%d", bad.StatusCode)
	}
	event := map[string]any{"token": "feishu-secret", "header": map[string]string{"event_id": "evt-1"}, "event": map[string]any{"message": map[string]string{"chat_id": "chat-p2", "content": `{"text":"Review the result"}`}}}
	first := post(event)
	defer first.Body.Close()
	if first.StatusCode != http.StatusAccepted {
		t.Fatalf("event status=%d", first.StatusCode)
	}
	var result map[string]any
	if err = json.NewDecoder(first.Body).Decode(&result); err != nil || result["replayed"] != false {
		t.Fatalf("first event=%v err=%v", result, err)
	}
	second := post(event)
	defer second.Body.Close()
	if second.StatusCode != http.StatusAccepted {
		t.Fatalf("replay status=%d", second.StatusCode)
	}
	result = map[string]any{}
	if err = json.NewDecoder(second.Body).Decode(&result); err != nil || result["replayed"] != true {
		t.Fatalf("replay event=%v err=%v", result, err)
	}
	messages, err := f.store.Messages(ctx, owner, group.MainConversationID, 0, 20)
	if err != nil || len(messages) != 1 || messages[0].Content != "[Feishu] Review the result" {
		t.Fatalf("messages=%+v err=%v", messages, err)
	}
}
