//go:build linux || darwin || windows

package pirpc

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"groupbot/internal/api"
	"groupbot/internal/runtime"
	"groupbot/internal/service"
	"groupbot/internal/storage"
)

func TestNativeProductGroupPauseReleasesResources(t *testing.T) {
	port, spec, provider, _ := productFixture(t)
	port.Env = spec.Env
	root := t.TempDir()
	dbPath := filepath.Join(root, "data", "groupbot.db")
	store, err := storage.OpenNativeDevelopment(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const owner = "owner"
	ctx, cancel := context.WithTimeout(t.Context(), 55*time.Second)
	defer cancel()
	profile, err := store.SaveNativeProfile(ctx, owner, "", 0, storage.NativeProfile{
		Name: "Shared Pi Profile", BinaryPath: spec.Binary, CWD: spec.CWD, AgentDir: spec.AgentDir,
		TrustMode: "personal_trusted_local", MaxRunSeconds: 40,
	})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := store.CreateNativeAgent(ctx, owner, "Shared Pi member", "", profile.ID, profile.Generation)
	if err != nil {
		t.Fatal(err)
	}
	createGroup := func(name string) storage.Group {
		t.Helper()
		group, err := store.CreateNativeGroup(ctx, owner, name, []string{agent.ID})
		if err != nil {
			t.Fatal(err)
		}
		return group
	}
	first := createGroup("Paused project")
	second := createGroup("Waiting project")

	worker, err := service.StartNative(store, runtime.Mock{}, 2, 16384, &port, filepath.Join(root, "runtimes", "pi-native"))
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Close()
	const token = "fixture-group-pause-owner"
	server := httptest.NewServer(api.New(worker, token, api.Options{NativeDevelopment: true}))
	defer server.Close()
	request := func(method, path, key string, payload any, status int, result any) {
		t.Helper()
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, method, server.URL+"/api/v1"+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", key)
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != status {
			t.Fatalf("%s %s returned %d, want %d", method, path, resp.StatusCode, status)
		}
		if result != nil {
			if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
				t.Fatal(err)
			}
		}
	}
	messagesPath := func(group storage.Group) string { return "/conversations/" + group.MainConversationID + "/messages" }
	submit := func(group storage.Group, key, content string) storage.Run {
		t.Helper()
		var sent struct{ Run storage.Run }
		request("POST", messagesPath(group), key, map[string]string{"content": content}, http.StatusAccepted, &sent)
		if sent.Run.ID == "" {
			t.Fatal("missing Run")
		}
		return sent.Run
	}
	run := func(id string) storage.Run {
		t.Helper()
		got, err := store.Run(ctx, owner, id)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	// Observe durable claims directly while admitting work through the normal service.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assertClaim := func(run storage.Run, want string) (acquiredAt, releasedAt time.Time) {
		t.Helper()
		var state, created string
		var released sql.NullString
		err := db.QueryRowContext(ctx, "SELECT state,created_at,released_at FROM native_execution_resources WHERE run_id=? AND resource_kind='global'", run.ID).Scan(&state, &created, &released)
		if err != nil || state != want || released.Valid != (want == "released") {
			t.Fatalf("global claim state=%s hasReleaseTime=%t, want %s: %v", state, released.Valid, want, err)
		}
		acquiredAt, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			t.Fatal(err)
		}
		if released.Valid {
			releasedAt, err = time.Parse(time.RFC3339Nano, released.String)
			if err != nil {
				t.Fatal(err)
			}
		}
		return acquiredAt, releasedAt
	}

	entered := provider.block()
	defer provider.unblock()
	active := submit(first, "active", "first project active marker")
	provider.await(t, entered)
	assertClaim(active, "open")
	queued := submit(first, "queued", "first project queued marker")
	waiting := submit(second, "waiting", "second project marker")
	for _, id := range []string{queued.ID, waiting.ID} {
		if got := run(id); got.Status != "queued" || got.NativeFence != 0 {
			t.Fatalf("Run acquired execution before pause: status=%s fence=%d", got.Status, got.NativeFence)
		}
	}
	if provider.count() != 1 {
		t.Fatalf("unexpected Provider requests before pause: %d", provider.count())
	}

	path := "/groups/" + first.ID + "/control"
	var control storage.GroupControl
	request("GET", path, "", nil, http.StatusOK, &control)
	revision := control.Revision
	request("PATCH", path, "", map[string]any{"state": "paused", "reason": "fixture pause", "expected_revision": revision}, http.StatusOK, &control)
	if control.ExecutionState != "paused" || control.Revision != revision+1 {
		t.Fatalf("pause did not persist: %+v", control)
	}
	_, releasedAt := assertClaim(active, "released")
	request("POST", messagesPath(first), "after-pause", map[string]string{"content": "post-pause marker"}, http.StatusConflict, nil)
	for _, id := range []string{active.ID, queued.ID} {
		if got := run(id); got.Status != "cancelled" {
			t.Fatalf("paused group Run status: %s", got.Status)
		}
	}

	for {
		wake := worker.EventSignal()
		got := run(waiting.ID)
		if got.Status == "completed" {
			break
		}
		if got.Status != "queued" && got.Status != "running" {
			t.Fatalf("waiting group Run status: %s", got.Status)
		}
		select {
		case <-wake:
		case <-ctx.Done():
			t.Fatal("waiting group did not complete after pause")
		}
	}
	acquiredAt, _ := assertClaim(waiting, "released")
	if acquiredAt.Before(releasedAt) {
		t.Fatal("waiting group acquired the global claim before the paused group released it")
	}
	deliveries, err := store.NativeMessageDeliveries(ctx, owner, first.MainConversationID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	attempts := map[string]int{}
	for _, delivery := range deliveries {
		attempts[delivery.MessageID] = delivery.Attempt
	}
	queuedAttempts, found := attempts[queued.MessageID]
	if len(attempts) != 2 || attempts[active.MessageID] != 1 || !found || queuedAttempts != 0 {
		t.Fatalf("unexpected paused group delivery attempts: active=%d queued=%d found=%t messages=%d", attempts[active.MessageID], queuedAttempts, found, len(attempts))
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if len(provider.requests) != 2 {
		t.Fatalf("unexpected Provider request count after pause: %d", len(provider.requests))
	}
	messages, err := json.Marshal(provider.requests[1]["messages"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(messages), "second project marker") || strings.Contains(string(messages), "first project") {
		t.Fatal("waiting group received the wrong context")
	}
	t.Log("Owner pause cancelled two Runs and rejected new work. The global claim was released after supervisor cleanup. The waiting group completed with its own context. The loopback Provider received two requests.")
}
