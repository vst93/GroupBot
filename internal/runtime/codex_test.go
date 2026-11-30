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
	tools := codexDynamicTools([]string{"get_group_state", "update_task", "not_authorized"})
	if len(tools) != 2 || tools[0].Name != "get_group_state" || tools[1].Name != "update_task" {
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
