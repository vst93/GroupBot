//go:build linux

package pirpc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"groupbot/internal/api"
	"groupbot/internal/runtime"
	"groupbot/internal/service"
	"groupbot/internal/storage"
)

func TestNativeProductWebBrowser(t *testing.T) {
	if os.Getenv("GROUPBOT_NATIVE_WEB_TEST") != "1" {
		t.Skip("explicit Chromium + built Web + systemd native product opt-in")
	}
	port, spec, f, _ := productFixture(t)
	f.streamDelay = 3 * time.Second
	root := t.TempDir()
	database := filepath.Join(root, "data.db")
	sessionsDir := filepath.Join(root, "runtimes", "pi-native")
	var store *storage.Store
	var worker *service.Service
	type handlerValue struct{ h http.Handler }
	var handler atomic.Pointer[handlerValue]
	const token = "native-browser-fixture-token"
	start := func() {
		var err error
		store, err = storage.OpenNativeDevelopment(database)
		if err != nil {
			t.Fatal(err)
		}
		port.Env = spec.Env
		worker, err = service.StartNative(store, runtime.Mock{}, 2, 16384, &port, sessionsDir)
		if err != nil {
			t.Fatal(err)
		}
		handler.Store(&handlerValue{api.New(worker, token, api.Options{NativeDevelopment: true})})
	}
	start()
	defer func() { worker.Close(); store.Close() }()
	// These fixture controls exist only in this test HTTP server, never in the
	// product API. They are authenticated and operate only generated resources.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/__fixture/") {
			handler.Load().h.ServeHTTP(w, r)
			return
		}
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "denied", 403)
			return
		}
		switch r.URL.Path {
		case "/__fixture/hold":
			f.block()
		case "/__fixture/release":
			f.unblock()
		case "/__fixture/wait-held":
			f.mu.Lock()
			entered := f.entered
			f.mu.Unlock()
			select {
			case <-entered:
			case <-r.Context().Done():
				return
			case <-time.After(15 * time.Second):
				http.Error(w, "model not held", 504)
				return
			}
		case "/__fixture/restart":
			worker.Close()
			store.Close()
			start()
		case "/__fixture/remove-reference":
			var body struct {
				Conversation string `json:"conversation"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				http.Error(w, "invalid", 400)
				return
			}
			refs, err := store.NativeSessions(r.Context(), "owner", body.Conversation)
			if err != nil || len(refs) != 1 {
				http.Error(w, "reference unavailable", 409)
				return
			}
			if err = os.Remove(filepath.Join(sessionsDir, refs[0].Reference)); err != nil {
				http.Error(w, "remove failed", 500)
				return
			}
		default:
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	script, err := filepath.Abs("../../scripts/smoke-native-web.mjs")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", script)
	cmd.Env = append(os.Environ(), "GROUPBOT_WEB_BASE="+server.URL, "GROUPBOT_WEB_FIXTURE_TOKEN="+token, "GROUPBOT_WEB_FIXTURE_BINARY="+spec.Binary, "GROUPBOT_WEB_FIXTURE_CWD="+spec.CWD, "GROUPBOT_WEB_FIXTURE_AGENT_DIR="+spec.AgentDir)
	output, err := cmd.CombinedOutput()
	if err != nil {
		cs, _ := store.Conversations(context.Background(), "owner")
		for _, c := range cs {
			refs, _ := store.NativeSessions(context.Background(), "owner", c.ID)
			state, _ := store.ConversationRunState(context.Background(), "owner", c.ID)
			for _, ref := range refs {
				t.Logf("failure Session state=%s code=%s", ref.State, ref.ErrorCode)
			}
			for _, run := range state.Runs {
				code := ""
				if run.ErrorCode != nil {
					code = *run.ErrorCode
				}
				t.Logf("failure Run status=%s code=%s", run.Status, code)
			}
		}
		t.Fatalf("native browser: %v\n%s", err, output)
	}
	t.Log(string(output))
	if f.count() < 4 {
		t.Fatalf("browser did not exercise actual CLI: calls=%d", f.count())
	}
}
