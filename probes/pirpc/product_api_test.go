//go:build linux || darwin || windows

package pirpc

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"groupbot/internal/api"
	native "groupbot/internal/execution/pi"
	"groupbot/internal/runtime"
	"groupbot/internal/service"
	"groupbot/internal/storage"
)

func TestNativeProductAPIStreamingAndRestart(t *testing.T) {
	if os.Getenv("GROUPBOT_NATIVE_CHAT_TEST") != "1" {
		t.Skip("set GROUPBOT_NATIVE_CHAT_TEST=1 to enable the native product test")
	}
	spec, f, _ := fixture(t)
	for _, key := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if value := os.Getenv(key); value != "" {
			spec.Env = append(spec.Env, key+"="+value)
		}
	}
	root := t.TempDir()
	dbPath := filepath.Join(root, "data", "groupbot.db")
	extension, err := filepath.Abs("../../extensions/pi/groupbot.ts")
	if err != nil {
		t.Fatal(err)
	}
	const token = "fixture-owner-token"
	var store *storage.Store
	var worker *service.Service
	var server *httptest.Server
	startServer := func() {
		var err error
		store, err = storage.OpenNativeDevelopment(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		worker, err = service.StartNative(store, runtime.Mock{}, 2, 16384, &native.ChatPort{Extension: extension, Env: spec.Env}, filepath.Join(root, "runtimes", "pi-native"))
		if err != nil {
			t.Fatal(err)
		}
		server = httptest.NewServer(api.New(worker, token, api.Options{NativeDevelopment: true}))
	}
	stopServer := func() { worker.Close(); server.Close(); store.Close() }
	startServer()
	defer func() { stopServer() }()
	request := func(method, path string, body any, key string, status int) []byte {
		t.Helper()
		data, _ := json.Marshal(body)
		req, err := http.NewRequest(method, server.URL+"/api/v1"+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err = io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != status {
			t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, data)
		}
		return data
	}
	decode := func(data []byte, value any) {
		t.Helper()
		if err := json.Unmarshal(data, value); err != nil {
			t.Fatal(err)
		}
	}
	var status struct {
		NativeChatReady bool     `json:"native_chat_ready"`
		Runtimes        []string `json:"runtimes"`
	}
	decode(request("GET", "/status", nil, "", 200), &status)
	if !status.NativeChatReady || !strings.Contains(strings.Join(status.Runtimes, ","), "pi-native") {
		t.Fatal("API readiness was not derived from connected native service")
	}
	nativeBlocked := func() bool {
		var result struct {
			Blocked *bool `json:"native_execution_blocked"`
		}
		decode(request("GET", "/status", nil, "", 200), &result)
		if result.Blocked == nil {
			t.Fatal("native execution status missing")
		}
		return *result.Blocked
	}
	var p storage.NativeProfile
	profileBody := map[string]any{"name": "Synthetic native profile", "binary_path": spec.Binary, "cwd": spec.CWD, "trust_mode": "personal_trusted_local", "trust_acknowledged": true, "max_run_seconds": 30}
	if goruntime.GOOS != "windows" {
		// The executable works in its project, but fails in the saved CWD.
		// Never echo the potentially sensitive startup stderr in the response.
		shim := filepath.Join(root, "pi-shim")
		if err := os.WriteFile(shim, []byte(`#!/bin/sh
[ "$1" = "--version" ] || exit 2
if [ -f .pi-installed ]; then
  printf '1.8.0\n'
else
  printf 'private-launcher-detail\n' >&2
  exit 1
fi
`), 0700); err != nil {
			t.Fatal(err)
		}
		profileBody["binary_path"] = shim
		bad := request("POST", "/profiles", profileBody, "", 422)
		if !bytes.Contains(bad, []byte(`"code":"native_cli_start_failed"`)) || bytes.Contains(bad, []byte("private-launcher-detail")) {
			t.Fatalf("unexpected launcher diagnostic: %s", bad)
		}
		items, err := store.NativeProfiles(t.Context(), "owner")
		if err != nil || len(items) != 0 {
			t.Fatalf("failed check persisted a Profile: count=%d, err=%v", len(items), err)
		}
		if err := os.WriteFile(filepath.Join(spec.CWD, ".pi-installed"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		// Passing in exactly the same CWD proves the failed check exercised
		// the wrapper rather than just rejecting its path or file type.
		decode(request("POST", "/profiles", profileBody, "", 201), &p)
		request("DELETE", "/profiles/"+p.ID, nil, "", 204)
		profileBody["binary_path"] = spec.Binary
	}
	decode(request("POST", "/profiles", profileBody, "", 201), &p)
	if f.count() != 0 {
		t.Fatal("Profile registration called the provider")
	}
	var a storage.Agent
	decode(request("POST", "/agents", map[string]any{"name": "Native API assistant", "runtime": "pi-native", "profile_id": p.ID, "profile_generation": 1}, "", 201), &a)
	var conversation storage.Conversation
	decode(request("POST", "/conversations", map[string]any{"agent_id": a.ID, "title": "Native SSE"}, "", 201), &conversation)
	path := "/conversations/" + conversation.ID
	submit := func(key, text string) storage.Run {
		t.Helper()
		var sent struct{ Run storage.Run }
		decode(request("POST", path+"/messages", map[string]string{"content": text}, key, 202), &sent)
		return sent.Run
	}
	settled := func(run storage.Run) storage.Run {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		for {
			signal := worker.EventSignal()
			got, err := store.Run(ctx, "owner", run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != "queued" && got.Status != "running" {
				return got
			}
			select {
			case <-signal:
			case <-ctx.Done():
				t.Fatal("run did not settle")
			}
		}
	}
	entered := f.block()
	first := submit("one", "first API marker")
	select {
	case <-entered:
	case <-time.After(20 * time.Second):
		t.Fatal("native model not called")
	}
	var active storage.Run
	decode(request("GET", "/runs/"+first.ID, nil, "", 200), &active)
	if active.NativeFence != 1 {
		t.Fatal("HTTP did not expose the actual native execution fence")
	}
	stale := active
	stale.NativeFence++
	if err := store.NativeDeliveryAccepted(context.Background(), stale); err == nil {
		t.Fatal("future-generation callback accepted")
	}
	if err := store.Delta(context.Background(), stale, "STALE_FENCE_MARKER"); err == nil {
		t.Fatal("wrong generation streamed into active conversation")
	}
	if nativeBlocked() {
		t.Fatal("the active worker must still allow FIFO submissions")
	}
	queued := submit("queued", "queued API marker")
	if got, err := store.Run(context.Background(), "owner", queued.ID); err != nil || got.Status != "queued" || f.count() != 1 {
		t.Fatalf("concurrent submission bypassed native queue: %+v %v", got, err)
	}
	// Disconnect a genuine authenticated SSE stream. It must not cancel work.
	req, _ := http.NewRequest("GET", server.URL+"/api/v1"+path+"/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		t.Fatal("SSE denied")
	}
	reader := bufio.NewReader(resp.Body)
	if _, err = reader.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	f.unblock()
	if got := settled(first); got.Status != "completed" || got.NativeFence != 1 {
		t.Fatalf("first native run: %+v", got)
	}
	if got := settled(queued); got.Status != "completed" || got.NativeFence != 2 {
		t.Fatalf("queued native run: %+v", got)
	}
	var replay struct {
		Run      storage.Run
		Replayed bool
	}
	decode(request("POST", path+"/messages", map[string]string{"content": "first API marker"}, "one", 200), &replay)
	if !replay.Replayed || replay.Run.ID != first.ID || f.count() != 2 {
		t.Fatal("retry duplicated model work")
	}
	sessions, err := store.NativeSessions(context.Background(), "owner", conversation.ID)
	if err != nil || len(sessions) != 1 || sessions[0].State != "ready" || sessions[0].NativeID == "" {
		t.Fatalf("durable ref: %+v %v", sessions, err)
	}
	before := sessions[0]
	var page struct {
		Items []storage.Event
		Next  int64 `json:"next_cursor"`
	}
	decode(request("GET", path+"/events?after=0", nil, "", 200), &page)
	sawDelta, sawCompleted := false, false
	for _, e := range page.Items {
		if strings.Contains(string(e.Data), "STALE_FENCE_MARKER") {
			t.Fatal("stale callback leaked into SSE replay")
		}
		sawDelta = sawDelta || e.Type == "run.delta"
		sawCompleted = sawCompleted || e.Type == "run.completed"
	}
	if !sawDelta || !sawCompleted {
		t.Fatal("native stream not persisted for reconnect")
	}
	stopServer()
	startServer()
	second := submit("two", "second API marker")
	if got := settled(second); got.Status != "completed" || got.NativeFence != 3 {
		t.Fatalf("resumed native run: %+v", got)
	}
	sessions, err = store.NativeSessions(context.Background(), "owner", conversation.ID)
	if err != nil || sessions[0].NativeID != before.NativeID || sessions[0].Reference != before.Reference {
		t.Fatal("restart rebuilt native context")
	}
	var msgs struct{ Items []storage.Message }
	decode(request("GET", path+"/messages", nil, "", 200), &msgs)
	replies := 0
	for _, m := range msgs.Items {
		if m.Role == "assistant" && m.Content == "fixture reply" {
			replies++
		}
	}
	if len(msgs.Items) != 6 || replies != 3 {
		t.Fatalf("UI business messages: %+v", msgs.Items)
	}
	var usage storage.Usage
	decode(request("GET", "/runs/"+second.ID+"/usage", nil, "", 200), &usage)
	if usage.Source != "unknown" || usage.CostUSD != nil || usage.InputTokens != nil {
		t.Fatal("native normalized usage fabricated actual cost")
	}
	f.mu.Lock()
	messages := f.requests[2]["messages"].([]any)
	initial, _ := json.Marshal(f.requests[0]["messages"])
	initialContainedQueued := strings.Contains(string(initial), "queued API marker")
	firstCount, secondCount, queuedCount := 0, 0, 0
	for _, item := range messages {
		m := item.(map[string]any)
		if m["role"] == "user" {
			text := fixtureText(m["content"])
			if strings.Contains(text, "first API marker") {
				firstCount++
			}
			if strings.Contains(text, "second API marker") {
				secondCount++
			}
			if strings.Contains(text, "queued API marker") {
				queuedCount++
			}
		}
	}
	f.mu.Unlock()
	if initialContainedQueued || firstCount != 1 || secondCount != 1 || queuedCount != 1 || f.count() != 3 {
		t.Fatalf("platform replay: first=%d second=%d requests=%d", firstCount, secondCount, f.count())
	}
	// Missing durable reference must be degraded; no replacement/model call.
	if err = os.Remove(filepath.Join(root, "runtimes", "pi-native", before.Reference)); err != nil {
		t.Fatal(err)
	}
	third := submit("three", "must not replay")
	if got := settled(third); got.Status != "failed" {
		t.Fatalf("missing ref did not fail: %+v", got)
	}
	sessions, _ = store.NativeSessions(context.Background(), "owner", conversation.ID)
	if sessions[0].State != "degraded" || f.count() != 3 {
		t.Fatal("missing native history rebuilt")
	}
	t.Log("actual CLI + synthetic Provider through owner HTTP/SSE: disconnect, FIFO queue, idempotency, cold restart same ref/ID, no replay, usage unknown, missing ref refused")

	// Inject a failure at the final event write in the disposable database.
	// A fresh context must stay queued after the failed worker exits.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TRIGGER fail_native_completion BEFORE INSERT ON events
		WHEN NEW.type='run.completed' BEGIN SELECT RAISE(ABORT,'fixture completion failure'); END;`); err != nil {
		t.Fatal(err)
	}
	createChat := func(title string) string {
		var chat storage.Conversation
		decode(request("POST", "/conversations", map[string]any{"agent_id": a.ID, "title": title}, "", 201), &chat)
		return "/conversations/" + chat.ID
	}
	path = createChat("Faulted settlement")
	faulted := submit("faulted", "settlement failure fixture")
	deadline := time.Now().Add(20 * time.Second)
	for !nativeBlocked() {
		if time.Now().After(deadline) {
			t.Fatal("unsettled ownership was not visible after worker exit")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got, err := store.Run(t.Context(), "owner", faulted.ID); err != nil || got.Status != "running" || f.count() != 4 {
		t.Fatalf("faulted Run or request count changed: %+v, %v, requests=%d", got, err, f.count())
	}
	path = createChat("Deferred settlement")
	pending := submit("pending", "must stay queued")
	// Allow a scheduler tick and check that the second Run never acquired a fence.
	time.Sleep(1100 * time.Millisecond)
	if got, err := store.Run(t.Context(), "owner", pending.ID); err != nil || got.Status != "queued" || got.NativeFence != 0 || f.count() != 4 {
		t.Fatalf("Run crossed the durable claim barrier: %+v, %v, requests=%d", got, err, f.count())
	}
	stopServer()
	startServer()
	if got, err := store.Run(t.Context(), "owner", faulted.ID); err != nil || got.Status != "interrupted" || got.ErrorCode == nil || *got.ErrorCode != "recovery_required" {
		t.Fatalf("restart did not record unknown outcome: %+v, %v", got, err)
	}
	if !nativeBlocked() || f.count() != 4 {
		t.Fatal("restart lost the native execution barrier")
	}
	t.Log("faulted completion left the next Run queued across worker exit and restart with four total fixture requests")
}
