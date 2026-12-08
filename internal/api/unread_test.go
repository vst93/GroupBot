package api

import (
	"encoding/json"
	"testing"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestUnreadEndpointReportsAndClearsCounts(t *testing.T) {
	f := setup(t, runtime.Mock{})
	_, conversation := f.conversation(t)
	// An assistant reply is what produces a badge.
	// Use the real send path so the badge is driven by an actual assistant
	// message rather than a hand-inserted row.
	status, body := f.request(t, "POST", "/api/v1/conversations/"+conversation.ID+"/messages", map[string]any{"content": "你好"}, "unread-1")
	if status != 202 {
		t.Fatalf("send: %d %s", status, body)
	}
	var sent struct {
		Run storage.Run `json:"run"`
	}
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	f.wait(t, sent.Run.ID, "completed")
	status, body = f.request(t, "GET", "/api/v1/conversations/unread", nil, "")
	if status != 200 {
		t.Fatalf("unread: %d %s", status, body)
	}
	var counts struct {
		Items []storage.ConversationUnread `json:"items"`
		Total int64                        `json:"total"`
	}
	if err := json.Unmarshal(body, &counts); err != nil {
		t.Fatal(err)
	}
	if counts.Total != 1 || len(counts.Items) != 1 || counts.Items[0].Unread != 1 {
		t.Fatalf("counts: %s", body)
	}
	// Marking read without a body targets the newest message.
	status, body = f.request(t, "POST", "/api/v1/conversations/"+conversation.ID+"/read", nil, "")
	if status != 200 {
		t.Fatalf("mark: %d %s", status, body)
	}
	marked := decodeInto[storage.ConversationUnread](t, body)
	if marked.Unread != 0 {
		t.Fatalf("mark result: %+v", marked)
	}
	status, body = f.request(t, "GET", "/api/v1/conversations/unread", nil, "")
	if status != 200 {
		t.Fatalf("re-read: %d", status)
	}
	if err := json.Unmarshal(body, &counts); err != nil {
		t.Fatal(err)
	}
	if counts.Total != 0 {
		t.Fatalf("badge not cleared: %s", body)
	}
	// An explicit negative sequence below -1 is rejected.
	status, _ = f.request(t, "POST", "/api/v1/conversations/"+conversation.ID+"/read", map[string]any{"through_seq": -5}, "")
	if status != 400 {
		t.Fatalf("invalid seq: %d", status)
	}
	// A missing conversation is a 404, not a silent success.
	status, _ = f.request(t, "POST", "/api/v1/conversations/does-not-exist/read", nil, "")
	if status != 404 {
		t.Fatalf("missing conversation: %d", status)
	}
}
