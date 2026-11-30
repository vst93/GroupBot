package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func native(t *testing.T, endpoint string) (*Pi, Model, Request) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("native integration requires Node.js")
	}
	worker, err := filepath.Abs("../../workers/pi/dist/worker.js")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(worker); err != nil {
		t.Fatal("run npm ci --ignore-scripts && npm run build:worker before Go integration tests")
	}
	model := Model{ID: "local", Name: "Local HTTP fixture", Provider: "groupbot-local", Model: "local", API: "openai-completions", BaseURL: endpoint, APIKeyEnv: "GROUPBOT_MODEL_TEST", TimeoutMS: 10000}
	if err := model.Validate(); err != nil {
		t.Fatal(err)
	}
	request := Request{RunID: uuid.NewString(), SessionID: uuid.NewString(), Runtime: "pi", ModelID: model.ID, Context: Context{System: "Private assistant", Messages: []Message{{Role: "user", Content: "hello", SourceID: uuid.NewString()}}}}
	return &Pi{NodePath: node, WorkerPath: worker, DataDir: t.TempDir()}, model, request
}
func TestPiBridgeAuthenticatesAndRecordsProviderUsage(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer dedicated-test-key" {
			t.Error("provider did not receive explicit credential")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if _, ok := body["tools"]; ok {
			t.Error("native tools unexpectedly exposed")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"id\":\"reply\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Bridge reply\"},\"finish_reason\":null}]}\n\n")
		fmt.Fprint(w, "data: {\"id\":\"reply\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":19,\"completion_tokens\":3}}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	p, m, r := native(t, server.URL+"/v1")
	var deltas strings.Builder
	result, err := p.Run(context.Background(), r, m, "dedicated-test-key", func(text string) error { deltas.WriteString(text); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "Bridge reply" || deltas.String() != result.Text || result.Receipt == nil || result.Receipt.Restored {
		t.Fatalf("invalid result: %+v", result)
	}
	if result.Usage.InputTokens == nil || *result.Usage.InputTokens != 19 || result.Usage.CostUSD != nil || result.Usage.CachedInputTokens != nil {
		t.Fatalf("usage fabricated or lost: %+v", result.Usage)
	}
	replay, err := p.Run(context.Background(), r, m, "dedicated-test-key", func(string) error { return nil })
	if err != nil || !replay.Receipt.Replayed || calls.Load() != 1 {
		t.Fatalf("replay reissued HTTP: %+v %v", replay, err)
	}
}
func TestPiBridgeCancellationAbortsHTTP(t *testing.T) {
	entered := make(chan struct{})
	disconnected := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		close(entered)
		<-r.Context().Done()
		close(disconnected)
	}))
	defer server.Close()
	p, m, r := native(t, server.URL+"/v1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := p.Run(ctx, r, m, "dedicated-test-key", func(string) error { return nil })
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("provider never called")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled execution succeeded")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("worker did not stop")
	}
	select {
	case <-disconnected:
	case <-time.After(time.Second):
		t.Fatal("provider connection remained open")
	}
}
func TestPiBridgeRefusesRedirectWithoutRetryOrSecretPropagation(t *testing.T) {
	var forwarded, calls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1) }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); http.Redirect(w, r, target.URL, 307) }))
	defer server.Close()
	p, m, r := native(t, server.URL+"/v1")
	_, err := p.Run(context.Background(), r, m, "dedicated-test-key", func(string) error { return nil })
	if err == nil || strings.Contains(err.Error(), "dedicated-test-key") || forwarded.Load() != 0 || calls.Load() != 1 {
		t.Fatalf("unsafe redirect/retry: %v %d %d", err, forwarded.Load(), calls.Load())
	}
}
func TestPiBridgeBindsGoToolCallbackAndRejectsProtocolForgery(t *testing.T) {
	p, m, request := native(t, "http://127.0.0.1:1/v1")
	m.MaxRequestsPerRun = 2
	request.Tools = []string{"search_messages"}
	called := 0
	request.HandleTool = func(_ context.Context, call ToolCall) ToolResult {
		called++
		if call.CallID != "provider-call" || call.Name != "search_messages" || string(call.Arguments) != `{"query":"scope"}` {
			t.Fatalf("invalid callback: %+v", call)
		}
		return ToolResult{Output: json.RawMessage(`{"items":[]}`)}
	}
	script := filepath.Join(t.TempDir(), "tool-worker.mjs")
	code := `import{createInterface}from'node:readline';const send=v=>process.stdout.write(JSON.stringify(v)+'\n');let run;createInterface({input:process.stdin}).on('line',line=>{const r=JSON.parse(line);if(r.method==='initialize')send({jsonrpc:'2.0',id:1,result:{version:2,max_frame_bytes:2097152,tools:false,go_tools:true}});else if(r.method==='run'){run=r.params;send({jsonrpc:'2.0',id:100,method:'tool_call',params:{run_id:run.run_id,call_id:'provider-call',name:'search_messages',arguments:{query:'scope'}}})}else if(r.id===100){if(r.result.output.items.length!==0)process.exit(3);send({jsonrpc:'2.0',id:2,result:{text:'done',usage:{source:'unknown',provider:'p',model:'m',api:'openai-completions',network_attempts:0,cost_usd:null},receipt:{run_id:run.run_id,session_id:run.session_id,context_hash:run.context_hash,native_file:'state.jsonl',restored:false,replayed:false}}})}});`
	if err := os.WriteFile(script, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	p.WorkerPath = script
	result, err := p.Run(context.Background(), request, m, "secret", func(string) error { return nil })
	if err != nil || result.Text != "done" || called != 1 {
		t.Fatalf("callback failed: %+v %v calls=%d", result, err, called)
	}

	request.RunID = uuid.NewString()
	called = 0
	code = strings.Replace(code, "name:'search_messages'", "name:'send_message'", 1)
	if err = os.WriteFile(script, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = p.Run(context.Background(), request, m, "secret", func(string) error { return nil })
	var failure *Failure
	if !errors.As(err, &failure) || failure.Code != "worker_protocol_error" || !failure.Uncertain || called != 0 {
		t.Fatalf("forged callback accepted: %v calls=%d", err, called)
	}
}

func TestPiBridgeKillsUnresponsiveWorkerAndReportsUncertainOutcome(t *testing.T) {
	p, m, r := native(t, "http://127.0.0.1:1/v1")
	script := filepath.Join(t.TempDir(), "stuck.mjs")
	code := `import{createInterface}from'node:readline';process.on('SIGTERM',()=>{});setInterval(()=>{},1000);createInterface({input:process.stdin}).on('line',line=>{const r=JSON.parse(line);if(r.method==='initialize')process.stdout.write(JSON.stringify({jsonrpc:'2.0',id:1,result:{version:2,max_frame_bytes:2097152,tools:false,go_tools:true}})+'\n')});`
	if err := os.WriteFile(script, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	p.WorkerPath = script
	m.TimeoutMS = 200
	start := time.Now()
	_, err := p.Run(context.Background(), r, m, "dedicated-test-key", func(string) error { return nil })
	var failure *Failure
	if !errors.As(err, &failure) || !failure.Uncertain || failure.Code != "worker_lost" || time.Since(start) > 4*time.Second {
		t.Fatalf("hard-stop failure: %v", err)
	}
}
func TestCodexModelConfigurationUsesCliAuthWithoutProviderSecrets(t *testing.T) {
	model := Model{Runtime: "codex", ID: "codex-one", Name: "Codex", Provider: "codex-cli", Model: "gpt-test"}
	if err := model.Validate(); err != nil {
		t.Fatalf("valid Codex model rejected: %v", err)
	}
	if model.APIKeyEnv != "" || model.BaseURL != "" || model.API != "" {
		t.Fatalf("Codex config unexpectedly contains provider credentials: %+v", model)
	}
	model.APIKeyEnv = "GROUPBOT_MODEL_TEST"
	if err := model.Validate(); err == nil {
		t.Fatal("Codex model accepted duplicate provider credential config")
	}
}

func TestModelConfigurationRejectsUnsafeEndpointAndAmbientCredential(t *testing.T) {
	_, valid, _ := native(t, "http://127.0.0.1:1/v1")
	for _, endpoint := range []string{"http://outside.example/v1", "https://name:secret@example.com/v1", "https://example.com/v1?key=secret", "https://example.com/v1#secret"} {
		m := valid
		m.BaseURL = endpoint
		if m.Validate() == nil {
			t.Fatalf("accepted endpoint %s", endpoint)
		}
	}
	m := valid
	m.APIKeyEnv = "AWS_SECRET_ACCESS_KEY"
	if m.Validate() == nil {
		t.Fatal("ambient credential accepted")
	}
}

func TestPiBridgeRejectsIncompatibleAndMalformedWorkerFrames(t *testing.T) {
	cases := []struct {
		name, action, code string
		uncertain          bool
	}{
		{"version", `send({jsonrpc:'2.0',id:1,result:{version:3,max_frame_bytes:2097152,tools:false,go_tools:true}})`, "worker_protocol_error", false},
		{"wrong run", `send({jsonrpc:'2.0',method:'delta',params:{run_id:'other',text:'not authorized'}})`, "worker_protocol_error", true},
		{"oversized", `process.stdout.write('x'.repeat(2097153)+'\n')`, "worker_lost", true},
		{"crash", `process.exit(17)`, "worker_lost", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, m, r := native(t, "http://127.0.0.1:1/v1")
			code := `import{createInterface}from'node:readline';const send=v=>process.stdout.write(JSON.stringify(v)+'\n');createInterface({input:process.stdin}).on('line',line=>{const r=JSON.parse(line);if(r.method==='initialize'){`
			if tc.name == "version" {
				code += tc.action
			} else {
				code += `send({jsonrpc:'2.0',id:1,result:{version:2,max_frame_bytes:2097152,tools:false,go_tools:true}})`
			}
			code += `}else{` + tc.action + `}});`
			script := filepath.Join(t.TempDir(), "fault.mjs")
			if err := os.WriteFile(script, []byte(code), 0600); err != nil {
				t.Fatal(err)
			}
			p.WorkerPath = script
			emitted := false
			_, err := p.Run(context.Background(), r, m, "dedicated-test-key", func(string) error { emitted = true; return nil })
			var failure *Failure
			if !errors.As(err, &failure) || failure.Code != tc.code || failure.Uncertain != tc.uncertain || emitted {
				t.Fatalf("unsafe protocol handling: %v, emitted=%v", err, emitted)
			}
		})
	}
}
