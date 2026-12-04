//go:build linux || darwin || windows

package pirpc

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	native "groupbot/internal/execution/pi"
)

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func nativeBinary(t *testing.T) string {
	t.Helper()
	binary := os.Getenv("GROUPBOT_PI_RPC_BINARY")
	if binary == "" {
		t.Skip("set GROUPBOT_PI_RPC_BINARY to the installed Pi CLI; fixture integration is opt-in")
	}
	return binary
}

func extensionPath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../extensions/pi/phase0-probe.ts")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type fixtureTool struct {
	Operation string
	Arguments map[string]any
}

type providerFixture struct {
	taskTools       []fixtureTool
	taskIndex       int
	taskStarted     bool
	beforeTaskTool  func(int) error
	mu              sync.Mutex
	requests        []map[string]any
	entered         chan struct{}
	release         chan struct{}
	hold, noUsage   bool
	retries         int
	usageJSON       string // optional synthetic usage, including explicit zero/partial values
	overflows       int
	summaryFailures int
	streamDelay     time.Duration // product browser fixture only
}

func (f *providerFixture) serve(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
	var request map[string]any
	if err != nil || json.Unmarshal(body, &request) != nil || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer fixture-not-a-secret" {
		http.Error(w, "invalid fixture request", 400)
		return
	}
	messages := request["messages"].([]any)
	first, _ := json.Marshal(messages[0])
	summary := strings.Contains(string(first), "context summarization assistant")
	f.mu.Lock()
	f.requests = append(f.requests, request)
	hold, entered, release, noUsage, usageJSON, streamDelay := f.hold, f.entered, f.release, f.noUsage, f.usageJSON, f.streamDelay
	overflow := !summary && f.overflows > 0
	if overflow {
		f.overflows--
	}
	summaryFail := summary && f.summaryFailures > 0
	if summaryFail {
		f.summaryFailures--
	}
	f.hold = false
	retry := f.retries > 0
	if retry {
		f.retries--
	}
	f.mu.Unlock()
	if overflow {
		http.Error(w, `{"error":{"message":"maximum context length exceeded","code":"context_length_exceeded"}}`, 400)
		return
	}
	if summaryFail {
		http.Error(w, `{"error":{"message":"fixture summary rejected","code":"invalid_request_error"}}`, 400)
		return
	}
	if retry {
		http.Error(w, "fixture temporarily overloaded", 503)
		return
	}
	if hold {
		close(entered)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	last := messages[len(messages)-1].(map[string]any)
	delta := map[string]any{"role": "assistant", "content": "fixture reply"}
	reason := "stop"
	lastContent, _ := json.Marshal(last["content"])
	if summary {
		delta["content"] = "fixture native summary marker"
	} else if last["role"] == "user" && strings.Contains(string(lastContent), "call echo") {
		delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "probe-echo", "type": "function", "function": map[string]any{"name": "groupbot_probe_echo", "arguments": `{"marker":"native-tool-marker"}`}}}}
		reason = "tool_calls"
	} else if last["role"] == "user" && strings.Contains(string(lastContent), "invoke group member query") {
		delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "probe-group-query", "type": "function", "function": map[string]any{"name": "groupbot_collaborate", "arguments": `{"operation":"list_members"}`}}}}
		reason = "tool_calls"
	} else if last["role"] == "user" && strings.Contains(string(lastContent), "invoke native memory search") {
		delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "probe-memory-search", "type": "function", "function": map[string]any{"name": "groupbot_memory", "arguments": `{"operation":"memory_search","query":"NATIVE_GROUP_BOOTSTRAP_CANARY"}`}}}}
		reason = "tool_calls"
	}
	f.mu.Lock()
	if last["role"] == "user" && strings.Contains(string(lastContent), "invoke native task sequence") {
		f.taskStarted = true
	}
	var taskTool *fixtureTool
	taskIndex := f.taskIndex
	hook := f.beforeTaskTool
	if f.taskStarted && f.taskIndex < len(f.taskTools) {
		item := f.taskTools[f.taskIndex]
		taskTool = &item
		f.taskIndex++
	}
	f.mu.Unlock()
	if taskTool != nil {
		if hook != nil {
			if err := hook(taskIndex); err != nil {
				http.Error(w, "fixture task hook failed", 500)
				return
			}
		}
		arguments, _ := json.Marshal(map[string]any{"operation": taskTool.Operation, "arguments": taskTool.Arguments})
		delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("native-task-%d", taskIndex), "type": "function", "function": map[string]any{"name": "groupbot_collaborate", "arguments": string(arguments)}}}}
		reason = "tool_calls"
	}
	for index, chunk := range []map[string]any{
		{"id": "fixture", "object": "chat.completion.chunk", "model": "fixture", "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}}},
		{"id": "fixture", "object": "chat.completion.chunk", "model": "fixture", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": reason}}},
	} {
		encoded, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\n", encoded)
		if index == 0 && streamDelay > 0 {
			w.(http.Flusher).Flush()
			select {
			case <-time.After(streamDelay):
			case <-r.Context().Done():
				return
			}
		}
	}
	if !noUsage {
		if usageJSON == "" {
			usageJSON = `{"prompt_tokens":24,"completion_tokens":3,"total_tokens":27,"prompt_tokens_details":{"cached_tokens":8}}`
		}
		fmt.Fprintf(w, "data: {\"id\":\"fixture\",\"object\":\"chat.completion.chunk\",\"choices\":[],\"usage\":%s}\n\n", usageJSON)
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

func (f *providerFixture) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.requests) }
func (f *providerFixture) block() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hold, f.entered, f.release = true, make(chan struct{}), make(chan struct{})
	return f.entered
}
func (f *providerFixture) unblock() { f.mu.Lock(); defer f.mu.Unlock(); close(f.release) }
func (f *providerFixture) await(t *testing.T, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("provider not called")
	}
}

func fixture(t *testing.T) (Spec, *providerFixture, string) {
	t.Helper()
	binary := nativeBinary(t)
	f := &providerFixture{}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	root := t.TempDir()
	agent, cwd := filepath.Join(root, "agent"), filepath.Join(root, "workspace")
	settings := `{"defaultProvider":"groupbot-fixture","defaultModel":"fixture","cacheWarming":"off","retry":{"enabled":true,"maxRetries":1,"baseDelayMs":20,"maxAgentDelayMs":20,"provider":{"maxRetries":0}},"packages":["./package"],"defaultProjectTrust":"never"}`
	put(t, filepath.Join(agent, "settings.json"), settings)
	put(t, filepath.Join(agent, "models.json"), fmt.Sprintf(`{"providers":{"groupbot-fixture":{"baseUrl":%q,"api":"openai-completions","authHeader":true,"models":[{"id":"fixture","contextWindow":128000,"maxTokens":64}]}}}`, server.URL+"/v1"))
	put(t, filepath.Join(agent, "auth.json"), `{"groupbot-fixture":{"type":"api_key","key":"fixture-not-a-secret"}}`)
	put(t, filepath.Join(agent, "skills/canary/SKILL.md"), "---\nname: canary\ndescription: Phase 0 fixture skill\n---\nNo operations.\n")
	put(t, filepath.Join(agent, "extensions/canary.ts"), `export default function(pi) { pi.registerCommand("fixture-user", {handler: async(_a,ctx)=>ctx.ui.notify("fixture-user")}); }`)
	put(t, filepath.Join(agent, "package/package.json"), `{"name":"fixture-package","pi":{"extensions":["./index.ts"]}}`)
	put(t, filepath.Join(agent, "package/index.ts"), `export default function(pi) { pi.registerCommand("fixture-package", {handler: async(_a,ctx)=>ctx.ui.notify("fixture-package")}); }`)
	put(t, filepath.Join(cwd, "AGENTS.md"), "Fixture instruction marker: native-context-canary.\n")
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "LANG=C.UTF-8", "PI_CODING_AGENT_DIR=" + agent, "PI_OFFLINE=1"}
	if runtime.GOOS == "windows" {
		env = append(env, "USERPROFILE="+root, "APPDATA="+root, "LOCALAPPDATA="+root, "TEMP="+root, "TMP="+root)
	}
	return Spec{Binary: binary, CWD: cwd, SessionFile: filepath.Join(root, "session.jsonl"), Extension: extensionPath(t), Env: env, Create: true}, f, agent
}

func productFixture(t *testing.T) (native.ChatPort, native.ChatSpec, *providerFixture, string) {
	t.Helper()
	if os.Getenv("GROUPBOT_NATIVE_CHAT_TEST") != "1" {
		t.Skip("set GROUPBOT_NATIVE_CHAT_TEST=1 to enable the native product test")
	}
	spec, f, agentDir := fixture(t)
	for _, key := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if value := os.Getenv(key); value != "" {
			spec.Env = append(spec.Env, key+"="+value)
		}
	}
	extension, err := filepath.Abs("../../extensions/pi/groupbot.ts")
	if err != nil {
		t.Fatal(err)
	}
	// Deliberately override a different environment-selected Profile. The chosen
	// existing agent-dir reference, not platform model configuration, must win.
	for i, item := range spec.Env {
		if strings.HasPrefix(item, "PI_CODING_AGENT_DIR=") {
			spec.Env[i] = "PI_CODING_AGENT_DIR=" + filepath.Join(t.TempDir(), "not-selected")
		}
	}
	return native.ChatPort{Extension: extension}, native.ChatSpec{Binary: spec.Binary, CWD: spec.CWD, AgentDir: agentDir, SessionFile: spec.SessionFile, Create: true, Env: spec.Env, MaxSeconds: 30}, f, agentDir
}
