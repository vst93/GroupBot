package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"groupbot/internal/runtime"
	"groupbot/internal/storage"
)

func TestMixedPiCodexGroupUsesIndependentRuntimeAndMemberIdentity(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "mixed.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Errorf("unexpected provider auth")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"fixture\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Pi group reply\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"id\":\"fixture\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":2,\"completion_tokens\":3}}\n\ndata: [DONE]\n\n")
	}))
	defer provider.Close()
	t.Setenv("GROUPBOT_MODEL_MIXED_FIXTURE", "fixture-key")
	codexScript := `#!/usr/bin/env node
import { createInterface } from "node:readline";
const rl = createInterface({ input: process.stdin });
const send = x => process.stdout.write(JSON.stringify(x) + "\n");
rl.on("line", line => {
 const q = JSON.parse(line);
 if (q.method === "initialize") send({id:q.id,result:{userAgent:"fixture"}});
 if (q.method === "thread/start") send({id:q.id,result:{thread:{id:"fixture-thread"},activePermissionProfile:{id:":read-only"},sandbox:{type:"readOnly",networkAccess:false},runtimeWorkspaceRoots:[q.params.cwd]}});
 if (q.method === "turn/start") {
  send({id:q.id,result:{turn:{id:"fixture-turn",status:"inProgress"}}});
  send({method:"item/agentMessage/delta",params:{threadId:"fixture-thread",turnId:"fixture-turn",itemId:"reply",delta:"Codex group reply"}});
  send({method:"turn/completed",params:{threadId:"fixture-thread",turn:{id:"fixture-turn",status:"completed",items:[]}}});
 }
});
`
	codexPath := filepath.Join(t.TempDir(), "codex.mjs")
	if err = os.WriteFile(codexPath, []byte(codexScript), 0o700); err != nil {
		t.Fatal(err)
	}
	pi, err := store.CreateAgent(context.Background(), "owner", "Pi member", "", "pi", "pi-model")
	if err != nil {
		t.Fatal(err)
	}
	codex, err := store.CreateAgent(context.Background(), "owner", "Codex member", "", "codex", "codex-model")
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.CreateGroup(context.Background(), "owner", "Mixed group", []string{pi.ID, codex.ID})
	if err != nil {
		t.Fatal(err)
	}
	workerPath, err := filepath.Abs("../../workers/pi/dist/worker.js")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(workerPath); err != nil {
		t.Fatal("build Pi worker first: ", err)
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	models := []runtime.Model{
		{Runtime: "pi", ID: "pi-model", Name: "Pi fixture", Provider: "fixture", Model: "pi-local", API: "openai-completions", BaseURL: provider.URL + "/v1", APIKeyEnv: "GROUPBOT_MODEL_MIXED_FIXTURE", MaxRequestsPerRun: 1, ContextWindow: 16384, MaxOutputTokens: 512, TimeoutMS: 10000},
		{Runtime: "codex", ID: "codex-model", Name: "Codex fixture", Provider: "codex-cli", Model: "codex-local", MaxRequestsPerRun: 1, ContextWindow: 16384, MaxOutputTokens: 512, TimeoutMS: 5000},
	}
	router := &runtime.Router{Models: models, Pi: &runtime.Pi{NodePath: nodePath, WorkerPath: workerPath, DataDir: filepath.Join(t.TempDir(), "pi")}, Codex: &runtime.Codex{BinaryPath: codexPath, DataDir: filepath.Join(t.TempDir(), "codex")}}
	svc, err := Start(store, router, 2, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	_, runs, _, err := store.SendMessage(context.Background(), "owner", group.MainConversationID, "mixed-request", "Review this result", []string{pi.ID, codex.ID})
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs: %+v %v", runs, err)
	}
	seen := map[string]string{}
	sessions := map[string]bool{}
	for _, r := range runs {
		seen[r.AgentID] = r.Runtime + "/" + r.ModelID
		if sessions[r.SessionID] {
			t.Fatalf("mixed-runtime members shared a session: %+v", runs)
		}
		sessions[r.SessionID] = true
	}
	if seen[pi.ID] != "pi/pi-model" || seen[codex.ID] != "codex/codex-model" {
		t.Fatalf("runtime binding: %+v", seen)
	}
	svc.Changed()
	for _, r := range runs {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			current, e := store.Run(context.Background(), "owner", r.ID)
			if e != nil {
				t.Fatal(e)
			}
			if current.Status == "completed" {
				break
			}
			if current.Status == "failed" || current.Status == "interrupted" {
				var code string
				if current.ErrorCode != nil {
					code = *current.ErrorCode
				}
				t.Fatalf("%s run terminal %s: %s", r.Runtime, current.Status, code)
			}
			time.Sleep(10 * time.Millisecond)
		}
		current, e := store.Run(context.Background(), "owner", r.ID)
		if e != nil || current.Status != "completed" {
			t.Fatalf("%s incomplete: %+v %v", r.Runtime, current, e)
		}
	}
	messages, err := store.Messages(context.Background(), "owner", group.MainConversationID, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	replies := map[string]string{}
	for _, m := range messages {
		if m.AuthorAgentID != "" {
			replies[m.AuthorAgentID] = m.Content
		}
	}
	if replies[pi.ID] != "Pi group reply" || replies[codex.ID] != "Codex group reply" {
		t.Fatalf("replies attributed wrong: %+v (messages=%s)", replies, mustJSON(messages))
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestPiHandsOffToCodexMemberAcrossGroupBoundary(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(filepath.Join(t.TempDir(), "handoff.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var codexAgentID string
	var providerCalls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callNumber := providerCalls.Add(1)
		var request struct {
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode Pi request: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(v any) { b, _ := json.Marshal(v); fmt.Fprintf(w, "data: %s\n\n", b) }
		if callNumber == 1 {
			found := false
			for _, tool := range request.Tools {
				if tool.Function.Name == "send_message" {
					found = true
				}
			}
			if !found {
				t.Error("Pi did not receive send_message capability")
			}
			args, _ := json.Marshal(map[string]string{"agent_id": codexAgentID, "content": "Please independently review this result", "key": "pi-to-codex-review"})
			send(map[string]any{"id": "handoff", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "handoff-1", "type": "function", "function": map[string]string{"name": "send_message", "arguments": string(args)}}}}, "finish_reason": "tool_calls"}}, "usage": map[string]int{"prompt_tokens": 20, "completion_tokens": 8}})
		} else {
			send(map[string]any{"id": "final", "choices": []any{map[string]any{"index": 0, "delta": map[string]string{"content": "Pi delegated successfully"}, "finish_reason": nil}}})
			send(map[string]any{"id": "final", "choices": []any{map[string]any{"index": 0, "delta": map[string]string{}, "finish_reason": "stop"}}, "usage": map[string]int{"prompt_tokens": 30, "completion_tokens": 5}})
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer provider.Close()
	t.Setenv("GROUPBOT_MODEL_HANDOFF", "local-handoff-key")
	codexScript := `#!/usr/bin/env node
import { createInterface } from "node:readline";
const rl=createInterface({input:process.stdin}); const send=x=>process.stdout.write(JSON.stringify(x)+"\n");
rl.on("line",line=>{const m=JSON.parse(line);if(m.method==="initialize")send({id:m.id,result:{userAgent:"fixture"}});if(m.method==="thread/start")send({id:m.id,result:{thread:{id:"review-thread"},activePermissionProfile:{id:":read-only"},sandbox:{type:"readOnly",networkAccess:false},runtimeWorkspaceRoots:[m.params.cwd]}});if(m.method==="turn/start"){send({id:m.id,result:{turn:{id:"review-turn",status:"inProgress"}}});send({method:"item/agentMessage/delta",params:{threadId:"review-thread",turnId:"review-turn",itemId:"review",delta:"Codex independent review"}});send({method:"turn/completed",params:{threadId:"review-thread",turn:{id:"review-turn",status:"completed",items:[]}}});}});
`
	codexPath := filepath.Join(t.TempDir(), "codex.mjs")
	if err = os.WriteFile(codexPath, []byte(codexScript), 0o700); err != nil {
		t.Fatal(err)
	}
	piAgent, err := store.CreateAgent(ctx, "owner", "Pi planner", "", "pi", "pi-handoff")
	if err != nil {
		t.Fatal(err)
	}
	codexAgent, err := store.CreateAgent(ctx, "owner", "Codex reviewer", "", "codex", "codex-handoff")
	if err != nil {
		t.Fatal(err)
	}
	codexAgentID = codexAgent.ID
	group, err := store.CreateGroup(ctx, "owner", "Handoff group", []string{piAgent.ID, codexAgent.ID})
	if err != nil {
		t.Fatal(err)
	}
	workerPath, err := filepath.Abs("../../workers/pi/dist/worker.js")
	if err != nil {
		t.Fatal(err)
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	models := []runtime.Model{
		{Runtime: "pi", ID: "pi-handoff", Name: "Pi local fixture", Provider: "fixture", Model: "pi", API: "openai-completions", BaseURL: provider.URL + "/v1", APIKeyEnv: "GROUPBOT_MODEL_HANDOFF", MaxRequestsPerRun: 2, ContextWindow: 16384, MaxOutputTokens: 512, TimeoutMS: 10000},
		{Runtime: "codex", ID: "codex-handoff", Name: "Codex fake peer", Provider: "codex-cli", Model: "codex", MaxRequestsPerRun: 1, ContextWindow: 16384, MaxOutputTokens: 512, TimeoutMS: 5000},
	}
	router := &runtime.Router{Models: models, Pi: &runtime.Pi{NodePath: nodePath, WorkerPath: workerPath, DataDir: filepath.Join(t.TempDir(), "pi")}, Codex: &runtime.Codex{BinaryPath: codexPath, DataDir: filepath.Join(t.TempDir(), "codex")}}
	svc, err := Start(store, router, 2, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	_, runs, _, err := store.SendMessage(ctx, "owner", group.MainConversationID, "user-review-request", "Please review this work", []string{piAgent.ID})
	if err != nil || len(runs) != 1 {
		t.Fatalf("initial Pi run: %+v %v", runs, err)
	}
	svc.Changed()
	runDeadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(runDeadline) {
		current, runErr := store.Run(ctx, "owner", runs[0].ID)
		if runErr != nil {
			t.Fatal(runErr)
		}
		if current.Status == "completed" {
			break
		}
		if current.Status == "failed" || current.Status == "interrupted" {
			t.Fatalf("Pi handoff parent Run ended %s: %+v", current.Status, current.ErrorCode)
		}
		time.Sleep(10 * time.Millisecond)
	}
	parent, err := store.Run(ctx, "owner", runs[0].ID)
	if err != nil || parent.Status != "completed" {
		t.Fatalf("Pi handoff parent did not complete: %+v %v", parent, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var messages []storage.Message
	for time.Now().Before(deadline) {
		messages, err = store.Messages(ctx, "owner", group.MainConversationID, 0, 20)
		if err != nil {
			t.Fatal(err)
		}
		piHandoff, codexReply, piReply := false, false, false
		for _, message := range messages {
			piHandoff = piHandoff || message.AuthorAgentID == piAgent.ID && message.Content == "Please independently review this result"
			codexReply = codexReply || message.AuthorAgentID == codexAgent.ID && message.Content == "Codex independent review"
			piReply = piReply || message.AuthorAgentID == piAgent.ID && message.Content == "Pi delegated successfully"
		}
		if piHandoff && codexReply && piReply {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := map[string]bool{}
	for _, message := range messages {
		if message.AuthorAgentID != "" {
			got[message.AuthorAgentID+"/"+message.Content] = true
		}
	}
	if !got[piAgent.ID+"/Please independently review this result"] || !got[codexAgent.ID+"/Codex independent review"] || !got[piAgent.ID+"/Pi delegated successfully"] {
		t.Fatalf("cross-runtime handoff incomplete: %+v", messages)
	}
	if providerCalls.Load() != 2 {
		t.Fatalf("Pi request budget expected exactly two local provider calls, got %d", providerCalls.Load())
	}
}
