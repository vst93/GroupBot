package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"groupbot/internal/storage"
)

func TestAttachmentUploadIsBoundedScopedAndBoundToTheSend(t *testing.T) {
	f := setup(t, nil)
	ctx := context.Background()
	status, body := f.request(t, "POST", "/api/v1/agents", map[string]any{"name": "Writer", "runtime": "mock"}, "")
	if status != 201 {
		t.Fatalf("agent: %d %s", status, body)
	}
	agent := decodeInto[storage.Agent](t, body)
	status, body = f.request(t, "POST", "/api/v1/conversations", map[string]any{"agent_id": agent.ID, "title": "Attach"}, "")
	if status != 201 {
		t.Fatalf("conversation: %d %s", status, body)
	}
	conversation := decodeInto[storage.Conversation](t, body)

	upload := func(name, mediaType, content string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, f.server.URL+"/api/v1/conversations/"+conversation.ID+"/attachments", strings.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+testToken)
		req.Header.Set("Content-Type", mediaType)
		req.Header.Set("X-GroupBot-Filename", name)
		resp, err := f.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, data
	}

	status, body = upload("notes.md", "text/markdown", "# 会议记录\n决定：先做附件")
	if status != 201 {
		t.Fatalf("upload: %d %s", status, body)
	}
	item := decodeInto[storage.Attachment](t, body)
	if item.Filename != "notes.md" || item.SHA256 == "" || !item.TextExtracted {
		t.Fatalf("attachment: %+v", item)
	}

	// A disallowed type is refused instead of stored and silently ignored.
	if status, _ = upload("payload.exe", "application/octet-stream", "MZ"); status != 400 {
		t.Fatalf("binary type accepted: %d", status)
	}
	// A missing filename header is a clear 400, not a broken record.
	req, _ := http.NewRequest(http.MethodPost, f.server.URL+"/api/v1/conversations/"+conversation.ID+"/attachments", strings.NewReader("x"))
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Content-Type", "text/plain")
	resp, err := f.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("missing filename: %d", resp.StatusCode)
	}

	// Sending with an unknown attachment id must not create a half-bound message.
	status, _ = f.request(t, "POST", "/api/v1/conversations/"+conversation.ID+"/messages", map[string]any{"content": "with file", "attachments": []string{"does-not-exist"}}, "attach-bad")
	if status == 202 || status == 200 {
		t.Fatalf("unknown attachment accepted: %d", status)
	}

	status, body = f.request(t, "POST", "/api/v1/conversations/"+conversation.ID+"/messages", map[string]any{"content": "with file", "attachments": []string{item.ID}}, "attach-ok")
	if status != 202 {
		t.Fatalf("send: %d %s", status, body)
	}
	var sent struct {
		Message storage.Message `json:"message"`
	}
	if err = json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	status, body = f.request(t, "GET", "/api/v1/messages/"+sent.Message.ID+"/attachments", nil, "")
	if status != 200 {
		t.Fatalf("list: %d %s", status, body)
	}
	var list struct {
		Items []storage.Attachment `json:"items"`
	}
	if err = json.Unmarshal(body, &list); err != nil || len(list.Items) != 1 || list.Items[0].ID != item.ID {
		t.Fatalf("bound attachments: %s %v", body, err)
	}

	// Download forces attachment disposition so an HTML upload cannot run inline.
	req, _ = http.NewRequest(http.MethodGet, f.server.URL+"/api/v1/attachments/"+item.ID, nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	resp, err = f.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	downloaded, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !bytes.Equal(downloaded, []byte("# 会议记录\n决定：先做附件")) {
		t.Fatalf("download: %d %s", resp.StatusCode, downloaded)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("disposition: %q", resp.Header.Get("Content-Disposition"))
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}
	_ = ctx
}
