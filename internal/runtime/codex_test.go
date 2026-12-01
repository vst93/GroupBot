package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

func fakeCodexBinary(t *testing.T, server string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "codex-fake.mjs")
	body := "#!/usr/bin/env node\n" + server
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

const fakeCodexServer = `
import { createInterface } from "node:readline";
const rl = createInterface({ input: process.stdin });
const send = (v) => process.stdout.write(JSON.stringify(v) + "\n");
let threadId = "thread-test";
let toolResponseId;
rl.on("line", (line) => {
  const m = JSON.parse(line);
  if (m.method === "initialize") send({ id: m.id, result: { userAgent: "fake" } });
  if (m.method === "thread/start") {
    threadId = "thread-test";
    send({ id: m.id, result: {
      thread: { id: threadId },
      activePermissionProfile: { id: ":read-only" },
      sandbox: { type: "readOnly", networkAccess: false },
      runtimeWorkspaceRoots: [m.params.cwd]
    }});
  }
  if (m.method === "turn/start") {
    send({ id: m.id, result: { turn: { id: "turn-test", status: "inProgress" } } });
    toolResponseId = "tool-request";
    send({ id: toolResponseId, method: "item/tool/call", params: {
      threadId, turnId: "turn-test", callId: "call-1", namespace: null,
      tool: "get_group_state", arguments: {}
    }});
  }
  if (m.id === toolResponseId) {
    send({ method: "item/agentMessage/delta", params: {
      threadId, turnId: "turn-test", itemId: "item-1", delta: "Codex response"
    }});
    send({ method: "turn/completed", params: {
      threadId, turn: { id: "turn-test", status: "completed", items: [] }
    }});
  }
});
`

func TestCodexDynamicToolSchemasAreScopedAndTyped(t *testing.T) {
	tools := codexDynamicTools([]string{"get_group_state", "update_task", "create_task", "not_authorized"})
	if len(tools) != 3 || tools[0].Name != "get_group_state" || tools[1].Name != "update_task" || tools[2].Name != "create_task" {
		t.Fatalf("tool allowlist mismatch: %+v", tools)
	}
	if tools[0].InputSchema["additionalProperties"] != false {
		t.Fatalf("tool schema permits unexpected fields: %+v", tools[0].InputSchema)
	}
	properties := tools[1].InputSchema["properties"].(map[string]any)
	action := properties["action"].(map[string]any)
	if action["enum"] == nil || len(tools[1].InputSchema["required"].([]string)) != 2 {
		t.Fatalf("typed action schema missing: %+v", tools[1].InputSchema)
	}
	createProperties := tools[2].InputSchema["properties"].(map[string]any)
	if tools[2].InputSchema["additionalProperties"] != false || len(tools[2].InputSchema["required"].([]string)) != 6 || createProperties["goal_id"].(map[string]any)["type"] != "string" {
		t.Fatalf("create_task schema is not constrained to explicit Goal context: %+v", tools[2].InputSchema)
	}
}

func TestCodexAppServerBridgesGoToolsAndStreamsReply(t *testing.T) {
	binary := fakeCodexBinary(t, fakeCodexServer)
	gotTool := false
	var emitted string
	codex := &Codex{BinaryPath: binary, DataDir: t.TempDir()}
	request := Request{
		Runtime:   "codex",
		RunID:     "run-test",
		SessionID: uuid.NewString(),
		Tools:     []string{"get_group_state"},
		Context:   Context{System: "trusted system", Messages: []Message{{Role: "user", Content: "status"}}},
		HandleTool: func(_ context.Context, call ToolCall) ToolResult {
			if call.Name != "get_group_state" || call.CallID != "call-1" || string(call.Arguments) != "{}" {
				t.Errorf("unexpected tool call: %+v", call)
			}
			gotTool = true
			return ToolResult{Output: json.RawMessage(`{"group_id":"g"}`)}
		},
	}
	model := Model{Runtime: "codex", Provider: "codex-cli", Model: "test-model", TimeoutMS: 3000}
	result, err := codex.Run(context.Background(), request, model, func(text string) error {
		emitted += text
		return nil
	})
	if err != nil || !gotTool || emitted != "Codex response" || result.Text != emitted {
		t.Fatalf("Codex fake run: result=%+v emitted=%q tool=%v err=%v", result, emitted, gotTool, err)
	}
	if result.Usage.Source != "unknown" || result.Usage.NetworkAttempts != nil || result.Usage.CostUSD != nil {
		t.Fatalf("Codex runtime fabricated usage: %+v", result.Usage)
	}
}

func TestCodexRejectsUnappliedReadOnlyPolicyBeforeTurn(t *testing.T) {
	server := `
import { createInterface } from "node:readline";
const rl = createInterface({ input: process.stdin });
const send = (v) => process.stdout.write(JSON.stringify(v) + "\n");
rl.on("line", (line) => {
  const m = JSON.parse(line);
  if (m.method === "initialize") send({ id: m.id, result: {} });
  if (m.method === "thread/start") send({ id: m.id, result: {
    thread: { id: "thread-test" },
    activePermissionProfile: { id: ":workspace" },
    sandbox: { type: "workspaceWrite", networkAccess: true },
    runtimeWorkspaceRoots: [m.params.cwd]
  }});
  if (m.method === "turn/start") process.exit(7);
});
`
	codex := &Codex{BinaryPath: fakeCodexBinary(t, server), DataDir: t.TempDir()}
	_, err := codex.Run(context.Background(), Request{Runtime: "codex", RunID: "run", SessionID: uuid.NewString()}, Model{Runtime: "codex", Model: "test", TimeoutMS: 3000}, func(string) error { return nil })
	var failure *Failure
	if !errors.As(err, &failure) || failure.Code != "codex_policy_unavailable" || failure.Uncertain {
		t.Fatalf("unsafe thread policy accepted: %v", err)
	}
}

func TestCodexCancellationIsUncertainAfterTurnStart(t *testing.T) {
	server := `
import { createInterface } from "node:readline";
const rl = createInterface({ input: process.stdin });
const send = (v) => process.stdout.write(JSON.stringify(v) + "\n");
rl.on("line", (line) => {
  const m = JSON.parse(line);
  if (m.method === "initialize") send({ id: m.id, result: {} });
  if (m.method === "thread/start") send({ id: m.id, result: {
    thread: { id: "thread-test" },
    activePermissionProfile: { id: ":read-only" },
    sandbox: { type: "readOnly", networkAccess: false },
    runtimeWorkspaceRoots: [m.params.cwd]
  }});
  if (m.method === "turn/start") send({ id: m.id, result: { turn: { id: "turn-test" } } });
});
`
	codex := &Codex{BinaryPath: fakeCodexBinary(t, server), DataDir: t.TempDir()}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := codex.Run(ctx, Request{Runtime: "codex", RunID: "run", SessionID: uuid.NewString()}, Model{Runtime: "codex", Model: "test", TimeoutMS: 2000}, func(string) error { return nil })
	var failure *Failure
	if !errors.As(err, &failure) || failure.Code != "cancelled" || !failure.Uncertain {
		t.Fatalf("cancellation result should require review: %v", err)
	}
}

func TestCodexCancellationKillsDescendantProcessGroup(t *testing.T) {
	dir := t.TempDir()
	heartbeat := filepath.Join(dir, "child-heartbeat")
	ready := filepath.Join(dir, "child-ready")
	heartbeatJSON, _ := json.Marshal(heartbeat)
	readyJSON, _ := json.Marshal(ready)
	server := `
import { createInterface } from "node:readline";
import { spawn } from "node:child_process";
import { writeFileSync } from "node:fs";
const rl = createInterface({ input: process.stdin });
const send = (v) => process.stdout.write(JSON.stringify(v) + "\n");
rl.on("line", (line) => {
  const m = JSON.parse(line);
  if (m.method === "initialize") send({ id:m.id, result:{} });
  if (m.method === "thread/start") send({ id:m.id, result:{
    thread:{id:"thread-child-test"},
    activePermissionProfile:{id:":read-only"},
    sandbox:{type:"readOnly",networkAccess:false},
    runtimeWorkspaceRoots:[m.params.cwd]
  }});
  if (m.method === "turn/start") {
    send({ id:m.id, result:{turn:{id:"turn-child-test",status:"inProgress"}} });
    const child = ` + "`process.on('SIGTERM',()=>{});const fs=require('node:fs');setInterval(()=>fs.appendFileSync(" + string(heartbeatJSON) + ",'x'),10);`" + `;
    spawn(process.execPath, ["-e", child], { stdio:"ignore" });
    writeFileSync(` + string(readyJSON) + `, "ready");
  }
});
`
	codex := &Codex{BinaryPath: fakeCodexBinary(t, server), DataDir: t.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() {
		_, err := codex.Run(ctx, Request{Runtime: "codex", RunID: "run", SessionID: uuid.NewString()}, Model{Runtime: "codex", Model: "test", TimeoutMS: 10000}, func(string) error { return nil })
		finished <- err
	}()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(ready); err != nil {
		cancel()
		t.Fatal("fake App Server did not start descendant")
	}
	for time.Now().Before(deadline) {
		if info, statErr := os.Stat(heartbeat); statErr == nil && info.Size() > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if info, statErr := os.Stat(heartbeat); statErr != nil || info.Size() == 0 {
		cancel()
		t.Fatalf("child did not start heartbeat: %v", statErr)
	}
	cancel()
	select {
	case err := <-finished:
		var failure *Failure
		if !errors.As(err, &failure) || failure.Code != "cancelled" || !failure.Uncertain {
			t.Fatalf("expected uncertain cancellation: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Codex cancellation did not finish")
	}
	time.Sleep(100 * time.Millisecond)
	before, err := os.ReadFile(heartbeat)
	if err != nil {
		t.Fatalf("child never wrote heartbeat: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	after, err := os.ReadFile(heartbeat)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("Codex descendant remained active after cancellation: heartbeat %d -> %d", len(before), len(after))
	}
}

func TestCodexRejectsForeignThreadTurnEvents(t *testing.T) {
	server := `
import { createInterface } from "node:readline";
const rl = createInterface({ input: process.stdin });
const send = v => process.stdout.write(JSON.stringify(v) + "\n");
rl.on("line", line => {
  const m = JSON.parse(line);
  if (m.method === "initialize") send({id:m.id,result:{}});
  if (m.method === "thread/start") send({id:m.id,result:{thread:{id:"authorized-thread"},activePermissionProfile:{id:":read-only"},sandbox:{type:"readOnly",networkAccess:false},runtimeWorkspaceRoots:[m.params.cwd]}});
  if (m.method === "turn/start") {
    send({id:m.id,result:{turn:{id:"authorized-turn",status:"inProgress"}}});
    send({method:"item/agentMessage/delta",params:{threadId:"foreign-thread",turnId:"authorized-turn",itemId:"foreign-item",delta:"must not publish"}});
  }
});
`
	codex := &Codex{BinaryPath: fakeCodexBinary(t, server), DataDir: t.TempDir()}
	var published string
	result, err := codex.Run(context.Background(), Request{Runtime: "codex", RunID: "run", SessionID: uuid.NewString()}, Model{Runtime: "codex", Model: "test", TimeoutMS: 3000}, func(text string) error { published += text; return nil })
	var failure *Failure
	if !errors.As(err, &failure) || failure.Code != "codex_protocol_error" || !failure.Uncertain {
		t.Fatalf("foreign thread event was not uncertain protocol failure: result=%+v err=%v", result, err)
	}
	if published != "" || result.Text != "" {
		t.Fatalf("foreign thread content escaped into output: published=%q result=%+v", published, result)
	}
}

func TestCodexCreateTaskCapabilityCallsGoHandlerWithBoundArguments(t *testing.T) {
	server := `
import { createInterface } from "node:readline";
const rl=createInterface({input:process.stdin});
const send=v=>process.stdout.write(JSON.stringify(v)+"\n");
let thread="task-thread"; let responseID="task-tool-request";
rl.on("line",line=>{
 const m=JSON.parse(line);
 if(m.method==="initialize")send({id:m.id,result:{userAgent:"fixture"}});
 if(m.method==="thread/start"){
  const advertised=m.params.dynamicTools??[];
  if(!advertised.some(tool=>tool.name==="create_task")) throw new Error("create_task was not registered");
  send({id:m.id,result:{thread:{id:thread},activePermissionProfile:{id:":read-only"},sandbox:{type:"readOnly",networkAccess:false},runtimeWorkspaceRoots:[m.params.cwd]}});
 }
 if(m.method==="turn/start"){
  send({id:m.id,result:{turn:{id:"task-turn",status:"inProgress"}}});
  send({id:responseID,method:"item/tool/call",params:{threadId:thread,turnId:"task-turn",callId:"create-task-call",tool:"create_task",arguments:{goal_id:"goal-bound-by-go",title:"Add test",work_type:"test",target:"scheduler",target_version:"current",lane:"execute"}}});
 }
 if(m.id===responseID){send({method:"item/agentMessage/delta",params:{threadId:thread,turnId:"task-turn",itemId:"reply",delta:"task proposed"}});send({method:"turn/completed",params:{threadId:thread,turn:{id:"task-turn",status:"completed",items:[]}}});}
});
`
	codex := &Codex{BinaryPath: fakeCodexBinary(t, server), DataDir: t.TempDir()}
	called := false
	request := Request{Runtime: "codex", RunID: "bound-run", SessionID: uuid.NewString(), Tools: []string{"create_task"}, Context: Context{Messages: []Message{{Role: "user", Content: "decompose this goal"}}}, HandleTool: func(_ context.Context, call ToolCall) ToolResult {
		called = true
		var args map[string]any
		if err := json.Unmarshal(call.Arguments, &args); err != nil {
			t.Error(err)
		}
		if call.Name != "create_task" || call.CallID != "create-task-call" || args["goal_id"] != "goal-bound-by-go" || args["owner_id"] != nil {
			t.Errorf("unexpected or identity-injected call: %+v args=%+v", call, args)
		}
		return ToolResult{Output: json.RawMessage(`{"id":"task-1","status":"pending"}`)}
	}}
	result, err := codex.Run(context.Background(), request, Model{Runtime: "codex", Provider: "codex-cli", Model: "fixture", TimeoutMS: 3000}, func(string) error { return nil })
	if err != nil || !called || result.Text != "task proposed" {
		t.Fatalf("create_task callback was not delivered: result=%+v called=%v err=%v", result, called, err)
	}
}
