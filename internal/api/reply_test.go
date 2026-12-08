package api

import (
	"encoding/json"
	"testing"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestReplyToIsPersistedAndCrossConversationIsRefused(t *testing.T) {
	f := setup(t, runtime.Mock{})
	_, conversation := f.conversation(t)
	status, body := f.request(t, "POST", "/api/v1/conversations/"+conversation.ID+"/messages", map[string]any{"content": "原始问题"}, "reply-origin")
	if status != 202 {
		t.Fatalf("origin: %d %s", status, body)
	}
	var first struct {
		Message storage.Message `json:"message"`
		Run     storage.Run     `json:"run"`
	}
	if err := json.Unmarshal(body, &first); err != nil {
		t.Fatal(err)
	}
	f.wait(t, first.Run.ID, "completed")

	status, body = f.request(t, "POST", "/api/v1/conversations/"+conversation.ID+"/messages", map[string]any{"content": "回答", "reply_to": first.Message.ID}, "reply-ok")
	if status != 202 {
		t.Fatalf("reply: %d %s", status, body)
	}
	var second struct {
		Message storage.Message `json:"message"`
	}
	if err := json.Unmarshal(body, &second); err != nil {
		t.Fatal(err)
	}
	if second.Message.ReplyToID != first.Message.ID {
		t.Fatalf("reply target not persisted: %+v", second.Message)
	}
	// The quote is visible when the message is listed.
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
		if item.ID == second.Message.ID && item.ReplyToID == first.Message.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("reply_to missing from listing: %s", body)
	}
	// Quoting a message from another conversation is refused.
	_, other := f.conversation(t)
	status, _ = f.request(t, "POST", "/api/v1/conversations/"+other.ID+"/messages", map[string]any{"content": "跨会话", "reply_to": first.Message.ID}, "reply-cross")
	if status == 202 || status == 200 {
		t.Fatalf("cross-conversation quote accepted: %d", status)
	}
	// A quote that does not exist is refused.
	status, _ = f.request(t, "POST", "/api/v1/conversations/"+conversation.ID+"/messages", map[string]any{"content": "引用不存在", "reply_to": "nope"}, "reply-missing")
	if status == 202 || status == 200 {
		t.Fatalf("missing quote accepted: %d", status)
	}
}
