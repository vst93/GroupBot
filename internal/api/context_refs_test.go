package api

import (
	"encoding/json"
	"testing"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestContextRefsAreValidatedAndExposed(t *testing.T) {
	f := setup(t, runtime.Mock{})
	_, conversation := f.conversation(t)
	_, source := f.conversation(t)
	status, body := f.request(t, "POST", "/api/v1/conversations/"+source.ID+"/messages", map[string]any{"content": "另一处结论"}, "ref-source")
	if status != 202 {
		t.Fatalf("source: %d %s", status, body)
	}
	var sourceSent struct {
		Message storage.Message `json:"message"`
		Run     storage.Run     `json:"run"`
	}
	if err := json.Unmarshal(body, &sourceSent); err != nil {
		t.Fatal(err)
	}
	f.wait(t, sourceSent.Run.ID, "completed")

	refs := []map[string]string{{"conversation_id": source.ID, "message_id": sourceSent.Message.ID}}
	status, body = f.request(t, "POST", "/api/v1/conversations/"+conversation.ID+"/messages", map[string]any{"content": "参考另一处", "context_refs": refs}, "ref-ok")
	if status != 202 {
		t.Fatalf("ref send: %d %s", status, body)
	}
	var sent struct {
		Message storage.Message `json:"message"`
	}
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent.Message.ContextRefs) != 1 {
		t.Fatalf("refs not echoed: %+v", sent.Message)
	}
	// The listing carries the reference so the UI can show where it came from.
	status, body = f.request(t, "GET", "/api/v1/conversations/"+conversation.ID+"/messages?after=0&limit=10", nil, "")
	if status != 200 {
		t.Fatalf("list: %d", status)
	}
	var page struct {
		Items []storage.Message `json:"items"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range page.Items {
		if item.ID == sent.Message.ID && len(item.ContextRefs) == 1 && item.ContextRefs[0].ConversationID == source.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("refs missing from listing: %s", body)
	}
	// A reference to a conversation that does not exist is refused rather than
	// silently dropped.
	status, _ = f.request(t, "POST", "/api/v1/conversations/"+conversation.ID+"/messages", map[string]any{"content": "越权", "context_refs": []map[string]string{{"conversation_id": "nope", "message_id": "nope"}}}, "ref-bad")
	if status == 202 || status == 200 {
		t.Fatalf("unknown reference accepted: %d", status)
	}
	// An empty id pair is a malformed request, not an empty reference.
	status, _ = f.request(t, "POST", "/api/v1/conversations/"+conversation.ID+"/messages", map[string]any{"content": "空", "context_refs": []map[string]string{{"conversation_id": "", "message_id": ""}}}, "ref-empty")
	if status == 202 || status == 200 {
		t.Fatalf("empty reference accepted: %d", status)
	}
}
