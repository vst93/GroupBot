package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func claimedArtifactTask(t *testing.T, f *fixture, spec storage.TaskSpec) (storage.Group, storage.Task, storage.Run, func(string, string, map[string]any) json.RawMessage) {
	t.Helper()
	f.service.Close() // Seed an active fixture Run without dispatching to a model.
	ctx := t.Context()
	agent, _ := f.conversation(t)
	group, err := f.store.CreateGroup(ctx, owner, "Document review", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	status, body := f.request(t, "POST", "/api/v1/groups/"+group.ID+"/tasks", map[string]any{"title": spec.Title, "work_type": spec.WorkType, "target": spec.Target, "target_version": spec.TargetVersion, "lane": spec.Lane, "required_check": spec.RequiredCheck, "required_test": spec.RequiredTest}, "")
	if status != 201 {
		t.Fatalf("create task: %d %s", status, body)
	}
	task := decodeInto[storage.Task](t, body)
	_, _, _, err = f.store.SendMessage(ctx, owner, group.MainConversationID, "prepare-document", "Prepare manifest", []string{agent.ID})
	if err != nil {
		t.Fatal(err)
	}
	run, err := f.store.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tool := func(id, name string, args map[string]any) json.RawMessage {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		result := f.store.ExecuteTool(ctx, run.ID, runtime.ToolCall{CallID: id, Name: name, Arguments: raw})
		if result.Error != "" {
			t.Fatal(result.Error)
		}
		return result.Output
	}
	tool("claim", "claim_task", map[string]any{"task_id": task.ID})
	return group, task, run, tool
}

func TestOwnerChecksArtifactJSONBytes(t *testing.T) {
	f := setupNativeReferences(t)
	group, task, run, tool := claimedArtifactTask(t, f, storage.TaskSpec{Title: "Deliver a verified artifact", WorkType: "document", Target: "deliverable", TargetVersion: "1", Lane: "execute"})
	ctx := t.Context()
	put := func(path string, data []byte, authenticated bool, wantStatus int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, "PUT", f.server.URL+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/octet-stream")
		if authenticated {
			req.Header.Set("Authorization", "Bearer "+testToken)
		}
		resp, err := f.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != wantStatus {
			t.Fatalf("PUT want %d, got %d %s, %v", wantStatus, resp.StatusCode, body, err)
		}
		return body
	}
	for _, tc := range []struct {
		name string
		data []byte
		pass bool
	}{{"valid", []byte("{\"document\":42}\n"), true}, {"invalid", []byte(`{"unclosed":`), false}, {"invalid-utf8", []byte{'"', 0xff, '"'}, false}} {
		t.Run(tc.name, func(t *testing.T) {
			hash := fmt.Sprintf("sha256:%x", sha256.Sum256(tc.data))
			a := decodeInto[storage.Artifact](t, tool(tc.name, "register_artifact", map[string]any{"task_id": task.ID, "title": "Manifest", "kind": "document", "summary": "Author reports all tests passed", "content_hash": hash}))
			path := "/api/v1/artifacts/" + a.ID + "/checks/json"
			put(path, tc.data, false, 401)
			put(path, []byte(`{"different":true}`), true, 409)
			put(path, make([]byte, storage.MaxArtifactCheckBytes+1), true, 413)
			if status, _ := f.request(t, "GET", path, nil, ""); status != 404 {
				t.Fatalf("premature receipt: %d", status)
			}
			status, _ := f.request(t, "PUT", path, map[string]bool{"passed": true}, "")
			if status != 415 {
				t.Fatalf("client assertion: %d", status)
			}
			cursor, err := f.store.EventCursor(ctx, owner, group.MainConversationID)
			if err != nil {
				t.Fatal(err)
			}
			c := decodeInto[storage.ArtifactCheck](t, put(path, tc.data, true, 200))
			if c.TaskID != task.ID || c.ArtifactID != a.ID || c.SourceRunID != run.ID || c.Checker != "utf8-json-syntax/v1" || c.ContentHash != hash || c.ByteCount != len(tc.data) || c.CheckedAt == "" || c.Passed != tc.pass {
				t.Fatalf("unexpected receipt %+v", c)
			}
			if again := decodeInto[storage.ArtifactCheck](t, put(path, tc.data, true, 200)); again != c {
				t.Fatal("duplicate changed receipt")
			}
			status, body := f.request(t, "GET", path, nil, "")
			if status != 200 || decodeInto[storage.ArtifactCheck](t, body) != c {
				t.Fatalf("read receipt: %d %s", status, body)
			}
			if _, err := f.store.ArtifactJSONCheck(ctx, "other-owner", a.ID); !errors.Is(err, storage.ErrNotFound) {
				t.Fatalf("foreign read: %v", err)
			}
			if _, err := f.store.CheckArtifactJSON(ctx, "other-owner", a.ID, tc.data); !errors.Is(err, storage.ErrNotFound) {
				t.Fatalf("foreign write: %v", err)
			}
			events, err := f.store.Events(ctx, owner, group.MainConversationID, cursor, 10)
			if err != nil || len(events) != 1 || events[0].Type != "artifact.json_checked" {
				t.Fatalf("unexpected events %+v %v", events, err)
			}
		})
	}
	artifacts, err := f.store.Artifacts(ctx, owner, group.ID)
	if err != nil || len(artifacts) != 3 {
		t.Fatalf("artifacts: %v %v", artifacts, err)
	}
	for _, a := range artifacts {
		if a.Status != "submitted" || a.Revision != 1 {
			t.Fatalf("check modified review: %+v", a)
		}
	}
}
