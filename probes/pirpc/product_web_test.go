//go:build linux || darwin

package pirpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Exercise the embedded Web UI and the platform supervisor in the shipping
// binary. The loopback fixture controls are separate from the product origin.
func TestNativeProductWebBrowser(t *testing.T) {
	if os.Getenv("GROUPBOT_NATIVE_WEB_TEST") != "1" {
		t.Skip("explicit native browser test")
	}
	binary := os.Getenv("GROUPBOT_WEB_SERVER_BINARY")
	if !filepath.IsAbs(binary) {
		t.Fatal("set GROUPBOT_WEB_SERVER_BINARY to the built groupbot executable")
	}
	if os.Getenv("GROUPBOT_PI_RPC_BINARY") == "" {
		t.Fatal("set GROUPBOT_PI_RPC_BINARY for the browser test")
	}
	spec, f, agentDir := fixture(t)
	f.streamDelay = 3 * time.Second
	root := t.TempDir()
	env := append([]string{}, spec.Env...)
	// Mirror launching GroupBot from a terminal with Pi installed and its Profile selected.
	env = append(env, "PATH="+filepath.Dir(spec.Binary)+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, key := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if value := os.Getenv(key); value != "" {
			env = append(env, key+"="+value)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	init := exec.CommandContext(ctx, binary, "init", "--data-dir", root)
	init.Env = env
	if err := init.Run(); err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var config map[string]any
	if err := json.Unmarshal(read("config.json"), &config); err != nil {
		t.Fatal(err)
	}
	if config["native_development"] != true || config["builtin_native_extension"] != true {
		t.Fatal("ordinary groupbot init must enable native chat on this supported host")
	}
	config["listen"] = "127.0.0.1:0"
	b, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "config.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	token := strings.TrimSpace(string(read("owner.token")))
	var server *exec.Cmd
	var address string
	listenerLog := regexp.MustCompile(`\baddress=(127\.0\.0\.1:\d+)\b`)
	start := func() error {
		cmd := exec.CommandContext(ctx, binary, "serve", "--data-dir", root)
		cmd.Dir = spec.CWD
		cmd.Env = append([]string{}, env...)
		if address != "" {
			cmd.Env = append(cmd.Env, "GROUPBOT_LISTEN="+address)
		}
		logs, err := cmd.StderrPipe()
		if err != nil {
			return err
		}
		if err = cmd.Start(); err != nil {
			return err
		}
		server = cmd
		scanner := bufio.NewScanner(logs)
		for scanner.Scan() {
			m := listenerLog.FindStringSubmatch(scanner.Text())
			if len(m) > 0 {
				address = m[1]
				go func() {
					for scanner.Scan() {
					}
				}()
				return nil
			}
		}
		return errors.New("server exited before reporting its listener")
	}
	stop := func() error {
		if server == nil {
			return nil
		}
		_ = server.Process.Signal(os.Interrupt)
		err := server.Wait()
		server = nil
		return err
	}
	defer stop()
	if err = start(); err != nil {
		t.Fatal(err)
	}
	origin := "http://" + address
	controls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
				http.Error(w, "provider did not receive prompt", 504)
				return
			}
		case "/__fixture/restart":
			if err := stop(); err != nil {
				http.Error(w, "stop failed", 500)
				return
			}
			if err := start(); err != nil {
				http.Error(w, "restart failed", 500)
				return
			}
		case "/__fixture/remove-reference":
			var body struct {
				Reference string `json:"reference"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				http.Error(w, "invalid", 400)
				return
			}
			id, err := uuid.Parse(strings.TrimSuffix(body.Reference, ".jsonl"))
			if err != nil || body.Reference != id.String()+".jsonl" {
				http.Error(w, "invalid reference", 400)
				return
			}
			if err = os.Remove(filepath.Join(root, "runtimes", "pi-native", body.Reference)); err != nil {
				http.Error(w, "remove failed", 500)
				return
			}
		default:
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(204)
	}))
	defer controls.Close()
	cmd := exec.CommandContext(ctx, "node", "../../scripts/smoke-native-web.mjs")
	cmd.Env = append(os.Environ(), "GROUPBOT_WEB_BASE="+origin, "GROUPBOT_WEB_FIXTURE_CONTROL="+controls.URL, "GROUPBOT_WEB_FIXTURE_TOKEN="+token, "GROUPBOT_WEB_FIXTURE_BINARY="+spec.Binary, "GROUPBOT_WEB_FIXTURE_CWD="+spec.CWD, "GROUPBOT_WEB_FIXTURE_AGENT_DIR="+agentDir)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("native browser: %v (provider calls=%d)\n%s", err, f.count(), output)
	}
	t.Log(string(output))
	if got := f.count(); got != 7 {
		t.Fatalf("expected exactly seven synthetic provider requests, got %d", got)
	}
}
