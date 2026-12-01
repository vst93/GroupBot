//go:build linux

package pirpc

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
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

func call(t *testing.T, c *Client, kind string, fields map[string]any) Record {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r, err := c.Call(ctx, kind, fields)
	if err != nil {
		t.Fatalf("%s: %v", kind, err)
	}
	return r
}

func waitType(t *testing.T, c *Client, mark int, kind string) Record {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r, err := c.Wait(ctx, mark, func(r Record) bool { return r.String("type") == kind })
	if err != nil {
		t.Fatalf("waiting %s: %v", kind, err)
	}
	return r
}

func start(t *testing.T, spec Spec) *Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := Open(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

// Verify the command was loaded before submitting it. Unknown slash commands
// could otherwise fall through to the user's model, even in a metadata probe.
func inventory(t *testing.T, c *Client) map[string]any {
	t.Helper()
	commands := call(t, c, "get_commands", nil)
	var data struct {
		Commands []struct {
			Name string `json:"name"`
		} `json:"commands"`
	}
	if err := json.Unmarshal(commands["data"], &data); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, cmd := range data.Commands {
		if cmd.Name == "groupbot-probe-inventory" {
			found = true
		}
	}
	if !found {
		t.Fatal("diagnostic extension did not load; refusing model fallback")
	}
	mark := c.Mark()
	r := call(t, c, "prompt", map[string]any{"message": "/groupbot-probe-inventory"})
	if !strings.Contains(string(r["data"]), `"handled"`) {
		t.Fatal("inventory unexpectedly started model work")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	note, err := c.Wait(ctx, mark, func(r Record) bool {
		return r.String("method") == "notify" && strings.Contains(r.String("message"), `"probe":"inventory"`)
	})
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(note.String("message")), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

type providerFixture struct {
	mu              sync.Mutex
	requests        []map[string]any
	entered         chan struct{}
	release         chan struct{}
	hold, noUsage   bool
	retries         int
	usageJSON       string // optional synthetic usage, including explicit zero/partial values
	overflows       int
	summaryFailures int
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
	hold, entered, release, noUsage, usageJSON := f.hold, f.entered, f.release, f.noUsage, f.usageJSON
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
	}
	for _, chunk := range []map[string]any{
		{"id": "fixture", "object": "chat.completion.chunk", "model": "fixture", "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}}},
		{"id": "fixture", "object": "chat.completion.chunk", "model": "fixture", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": reason}}},
	} {
		encoded, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\n", encoded)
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
	return Spec{Binary: binary, CWD: cwd, SessionFile: filepath.Join(root, "session.jsonl"), Extension: extensionPath(t), Env: env, Create: true}, f, agent
}

func prompt(t *testing.T, c *Client, text string) {
	t.Helper()
	mark := c.Mark()
	r := call(t, c, "prompt", map[string]any{"message": text})
	if !strings.Contains(string(r["data"]), `"started"`) {
		t.Fatal("not started")
	}
	waitType(t, c, mark, "agent_settled")
}

func TestNativeContinuityInheritanceAndTools(t *testing.T) {
	spec, f, agent := fixture(t)
	before, _ := os.ReadFile(filepath.Join(agent, "settings.json"))
	c := start(t, spec)
	inv := inventory(t, c)
	if inv["provider"] != "groupbot-fixture" || inv["model"] != "fixture" || inv["skillCount"].(float64) < 1 || inv["contextFileCount"].(float64) < 1 || inv["packageCommandCount"].(float64) < 1 {
		t.Fatalf("resource inheritance failed: %v", inv)
	}
	if f.count() != 0 {
		t.Fatal("inventory triggered a model")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := Open(ctx, spec); err == nil {
		t.Fatal("duplicate writer allowed")
	}
	prompt(t, c, "first native marker\u2028kept\u2029intact")
	prompt(t, c, "second task")
	prompt(t, c, "call echo")
	toolSeen := false
	for _, r := range c.Records() {
		if r.String("type") == "tool_execution_end" && r.String("toolName") == "groupbot_probe_echo" && !r.Bool("isError") {
			toolSeen = true
		}
	}
	if !toolSeen || f.count() != 4 {
		t.Fatalf("tool loop: seen=%v requests=%d", toolSeen, f.count())
	}
	state := call(t, c, "get_state", nil)
	c.Close()
	spec.Create = false
	resumed := start(t, spec)
	if f.count() != 4 {
		t.Fatal("opening session replayed work")
	}
	state2 := call(t, resumed, "get_state", nil)
	var a, b map[string]any
	_ = json.Unmarshal(state["data"], &a)
	_ = json.Unmarshal(state2["data"], &b)
	if a["sessionId"] != b["sessionId"] || a["messageCount"] != b["messageCount"] {
		t.Fatal("session identity/history changed")
	}
	prompt(t, resumed, "third task after restart")
	f.mu.Lock()
	last, _ := json.Marshal(f.requests[len(f.requests)-1]["messages"])
	f.mu.Unlock()
	if strings.Count(string(last), "first native marker") != 1 || strings.Count(string(last), "second task") != 1 || !strings.Contains(string(last), "native-context-canary") || !strings.Contains(string(last), "native-tool-marker") {
		t.Fatal("native context lost or duplicated")
	}
	after, _ := os.ReadFile(filepath.Join(agent, "settings.json"))
	if string(before) != string(after) {
		t.Fatal("settings modified")
	}
	stats := call(t, resumed, "get_session_stats", nil)
	var usage struct {
		Tokens map[string]int `json:"tokens"`
	}
	if err := json.Unmarshal(stats["data"], &usage); err != nil {
		t.Fatal(err)
	}
	if usage.Tokens["output"] != 15 || usage.Tokens["cacheRead"] != 40 {
		t.Fatalf("unexpected fixture usage: %v", usage.Tokens)
	}
	t.Logf("real Pi CLI; synthetic provider: requests=%d; same native ID/file; tool transcript restored; normalized tokens=%v; actual cost UNKNOWN", f.count(), usage.Tokens)
}

func TestNativeQueueRetryCancelAndCrash(t *testing.T) {
	spec, f, _ := fixture(t)
	c := start(t, spec)
	entered := f.block()
	mark := c.Mark()
	call(t, c, "prompt", map[string]any{"message": "held response"})
	f.await(t, entered)
	for _, r := range c.Records()[mark:] {
		if r.String("type") == "agent_settled" {
			t.Fatal("ACK incorrectly treated as completion")
		}
	}
	call(t, c, "steer", map[string]any{"message": "urgent marker"})
	call(t, c, "follow_up", map[string]any{"message": "queued marker"})
	f.unblock()
	waitType(t, c, mark, "agent_settled")
	if f.count() != 3 {
		t.Fatalf("expected three native requests; got %d", f.count())
	}
	f.mu.Lock()
	f.retries = 1
	f.mu.Unlock()
	mark = c.Mark()
	prompt(t, c, "retry experiment")
	seenRetry, ends := false, 0
	for _, r := range c.Records()[mark:] {
		if r.String("type") == "auto_retry_start" {
			seenRetry = true
		}
		if r.String("type") == "agent_end" {
			ends++
		}
	}
	if !seenRetry || ends < 2 {
		t.Fatalf("native retry lifecycle: retry=%v agent_end=%d", seenRetry, ends)
	}
	entered = f.block()
	mark = c.Mark()
	call(t, c, "prompt", map[string]any{"message": "cancel experiment"})
	f.await(t, entered)
	call(t, c, "follow_up", map[string]any{"message": "must not execute"})
	before := f.count()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	settled := waitType(t, c, mark, "agent_settled")
	if !settled.Bool("aborted") || f.count() != before {
		t.Fatal("cancel continued queued work")
	}
	entered = f.block()
	mark = c.Mark()
	call(t, c, "prompt", map[string]any{"message": "unknown delivery marker"})
	f.await(t, entered)
	before = f.count()
	c.Kill()
	if _, err := c.Wait(ctx, mark, func(r Record) bool { return r.String("type") == "agent_settled" }); err == nil {
		t.Fatal("crash falsely settled")
	}
	c.Close()
	spec.Create = false
	resumed := start(t, spec)
	messages := call(t, resumed, "get_messages", nil)
	if !strings.Contains(string(messages["data"]), "unknown delivery marker") {
		t.Fatal("interrupted input missing")
	}
	time.Sleep(200 * time.Millisecond)
	if f.count() != before {
		t.Fatal("unknown delivery automatically replayed")
	}
	t.Logf("ACK before settlement; steer/follow-up drained; retry agent_end=%d before final settlement; cancel clears queue; SIGKILL reopen causes zero replay", ends)
}

func TestNativeApprovalAndParallelConfiguration(t *testing.T) {
	spec, f, agent := fixture(t)
	before := configHashes(t, agent)
	c := start(t, spec)
	other := spec
	other.SessionFile = filepath.Join(filepath.Dir(spec.SessionFile), "parallel.jsonl")
	other.CWD = filepath.Join(filepath.Dir(spec.CWD), "other-workspace")
	put(t, filepath.Join(other.CWD, "AGENTS.md"), "parallel-isolation-marker")
	c2 := start(t, other)
	inventory(t, c)
	inventory(t, c2)
	for _, answer := range []string{"deny", "allow", "timeout"} {
		mark := c.Mark()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		done := make(chan error, 1)
		go func() {
			_, err := c.Call(ctx, "prompt", map[string]any{"message": "/groupbot-probe-confirm"})
			done <- err
		}()
		r, err := c.Wait(ctx, mark, func(r Record) bool { return r.String("method") == "confirm" })
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if answer != "timeout" {
			if err := c.Send(ctx, map[string]any{"type": "extension_ui_response", "id": r.String("id"), "confirmed": answer == "allow"}); err != nil {
				cancel()
				t.Fatal(err)
			}
		}
		if err := <-done; err != nil {
			cancel()
			t.Fatal(err)
		}
		note, err := c.Wait(ctx, mark, func(r Record) bool {
			return r.String("method") == "notify" && strings.Contains(r.String("message"), `"probe":"confirm"`)
		})
		cancel()
		if err != nil || strings.Contains(note.String("message"), `"confirmed":true`) != (answer == "allow") {
			t.Fatalf("approval transport %s failed", answer)
		}
	}
	entered := f.block()
	mark := c.Mark()
	call(t, c, "prompt", map[string]any{"message": "private group one"})
	f.await(t, entered)
	prompt(t, c2, "private group two")
	messages := call(t, c2, "get_messages", nil)
	if strings.Contains(string(messages["data"]), "private group one") {
		t.Fatal("cross-session leak")
	}
	f.unblock()
	waitType(t, c, mark, "agent_settled")
	c.Close()
	c2.Close()
	after := configHashes(t, agent)
	if before != after {
		t.Fatal("parallel startup changed configuration")
	}
	t.Log("two real Pi processes progress independently; auth/settings/models byte-identical; approve/deny/timeout transport only (not A21 authorization)")
}

func configHashes(t *testing.T, agent string) [3][32]byte {
	t.Helper()
	var out [3][32]byte
	for i, name := range []string{"settings.json", "models.json", "auth.json"} {
		b, err := os.ReadFile(filepath.Join(agent, name))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		out[i] = sha256.Sum256(b)
	}
	return out
}

func TestNativeMissingUsageIsNotMeasuredZero(t *testing.T) {
	spec, f, _ := fixture(t)
	f.noUsage = true
	c := start(t, spec)
	prompt(t, c, "missing usage fixture")
	stats := call(t, c, "get_session_stats", nil)
	var usage struct {
		Tokens map[string]int `json:"tokens"`
	}
	if err := json.Unmarshal(stats["data"], &usage); err != nil {
		t.Fatal(err)
	}
	t.Logf("provider omitted usage; native normalized counters=%v; accounting must remain UNKNOWN, not zero; no cost claim", usage.Tokens)
}

func TestPersonalProfileMetadataOnly(t *testing.T) {
	if os.Getenv("GROUPBOT_PI_PERSONAL_PROBE") != "1" {
		t.Skip("personal profile probe requires explicit opt-in; no model prompts")
	}
	binary := nativeBinary(t)
	agent := os.Getenv("PI_CODING_AGENT_DIR")
	if agent == "" {
		home, _ := os.UserHomeDir()
		agent = filepath.Join(home, ".pi/agent")
	}
	before := configHashes(t, agent)
	cwd, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "PI_OFFLINE=1")
	spec := Spec{Binary: binary, CWD: cwd, SessionFile: filepath.Join(t.TempDir(), "personal-probe.jsonl"), Extension: extensionPath(t), Env: env, Create: true}
	c := start(t, spec)
	inv := inventory(t, c)
	for _, r := range c.Records() {
		if r.String("type") == "agent_start" {
			t.Fatal("metadata probe started model work")
		}
	}
	c.Close()
	if before != configHashes(t, agent) {
		t.Fatal("personal settings/models/auth changed")
	}
	// No prompt, credential values, resource paths, command/tool names or hashes in public evidence.
	t.Logf("personal metadata ONLY: provider=%v model=%v skills=%v contextFiles=%v packages=%v extensionCommands=%v packageCommands=%v cacheWarming=%v autoCompaction=%v autoRetry=%v; config unchanged; login usability NOT verified", inv["provider"], inv["model"], inv["skillCount"], inv["contextFileCount"], inv["packageCount"], inv["extensionCommandCount"], inv["packageCommandCount"], inv["cacheWarming"], inv["autoCompaction"], inv["autoRetry"])
}

// Pi's native bash launches detached process groups. This negative experiment
// deliberately proves why killing only the Pi process group is NOT a sandbox.
func TestNativeDetachedShellCrashBoundary(t *testing.T) {
	spec, f, _ := fixture(t)
	c := start(t, spec)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pidPath := filepath.Join(spec.CWD, "child.pid")
	beatPath := filepath.Join(spec.CWD, "heartbeat")
	command := "echo $$ > child.pid; while true; do echo tick >> heartbeat; sleep 0.03; done"
	done := make(chan error, 1)
	go func() { _, err := c.Call(ctx, "bash", map[string]any{"command": command}); done <- err }()
	var pid int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		b, _ := os.ReadFile(pidPath)
		if _, err := fmt.Sscanf(string(b), "%d", &pid); err == nil && pid > 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pid <= 1 {
		t.Fatal("native shell did not start")
	}
	defer syscall.Kill(-pid, syscall.SIGKILL) // Always clean our fixture orphan.
	c.Kill()
	c.Close()
	if err := <-done; err == nil {
		t.Fatal("crashed command falsely completed")
	}
	before, _ := os.ReadFile(beatPath)
	time.Sleep(150 * time.Millisecond)
	after, _ := os.ReadFile(beatPath)
	if len(after) > len(before) {
		t.Log("CAPABILITY FAILURE A19/A22: native detached bash survived Pi SIGKILL and harness group kill; resource remains UNKNOWN; require cgroup/container supervision before Autonomous")
	} else {
		t.Log("native detached bash stopped in this sample; OS-boundary acceptance still requires explicit isolation tests")
	}
	if f.count() != 0 {
		t.Fatal("shell crash probe called a model")
	}
}

func TestNativeSystemdCgroupCrashCleanup(t *testing.T) {
	if os.Getenv("GROUPBOT_PI_SYSTEMD_PROBE") != "1" {
		t.Skip("requires explicit opt-in and a working user systemd manager")
	}
	spec, f, _ := fixture(t)
	unit := fmt.Sprintf("groupbot-phase0-%d", time.Now().UnixNano())
	// A transient user service, not a global config edit. Killing its MainPID
	// makes systemd kill all remaining members, including detached shell groups.
	args := []string{"systemd-run", "--user", "--quiet", "--pipe", "--wait", "--collect", "--service-type=exec", "--unit=" + unit, "--working-directory=" + spec.CWD, "--property=KillMode=control-group", "--property=TimeoutStopSec=2s", "--property=RuntimeMaxSec=30s"}
	for _, value := range spec.Env {
		args = append(args, "--setenv="+value)
	}
	args = append(args, spec.Binary)
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
	}
	launcher := filepath.Join(filepath.Dir(spec.CWD), "supervised-pi")
	put(t, launcher, "#!/bin/sh\nexec "+strings.Join(quoted, " ")+" \"$@\"\n")
	if err := os.Chmod(launcher, 0700); err != nil {
		t.Fatal(err)
	}
	spec.Binary = launcher
	// Connecting to the user manager needs the caller's XDG_RUNTIME_DIR/bus.
	for _, key := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if v := os.Getenv(key); v != "" {
			spec.Env = append(spec.Env, key+"="+v)
		}
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "systemctl", "--user", "stop", unit).Run()
	})
	c := start(t, spec)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := c.Call(ctx, "bash", map[string]any{"command": "echo $$ > child.pid; while true; do echo tick >> heartbeat; sleep 0.03; done"})
		done <- err
	}()
	var child int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		b, _ := os.ReadFile(filepath.Join(spec.CWD, "child.pid"))
		if _, err := fmt.Sscanf(string(b), "%d", &child); err == nil && child > 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if child <= 1 {
		t.Fatal("supervised shell did not start")
	}
	defer syscall.Kill(-child, syscall.SIGKILL)
	pidBytes, err := exec.CommandContext(ctx, "systemctl", "--user", "show", unit, "--property=MainPID", "--value").Output()
	var pid int
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Sscanf(string(pidBytes), "%d", &pid); err != nil || pid <= 1 {
		t.Fatal("invalid service MainPID")
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.done:
	case <-ctx.Done():
		t.Fatal("supervised service did not exit")
	}
	if err := <-done; err == nil {
		t.Fatal("crashed shell falsely completed")
	}
	before, _ := os.ReadFile(filepath.Join(spec.CWD, "heartbeat"))
	time.Sleep(150 * time.Millisecond)
	after, _ := os.ReadFile(filepath.Join(spec.CWD, "heartbeat"))
	if len(after) != len(before) {
		t.Fatal("cgroup failed to stop detached shell")
	}
	if f.count() != 0 {
		t.Fatal("crash test called model")
	}
	t.Log("transient user systemd service: SIGKILL native Pi MainPID -> detached shell heartbeat stops; no config changes; not filesystem/network isolation or production integration")
}
