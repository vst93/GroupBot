//go:build linux

package pirpc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	native "groupbot/internal/execution/pi"
)

func productFixture(t *testing.T) (native.ChatPort, native.ChatSpec, *providerFixture, string) {
	t.Helper()
	if os.Getenv("GROUPBOT_NATIVE_CHAT_TEST") != "1" {
		t.Skip("explicit native product test opt-in requires systemd user manager")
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

func TestNativeProductFailureBoundaries(t *testing.T) {
	for _, scenario := range []string{"durable-submit-failed", "durable-ack-failed", "extension-missing", "extension-wrong-session", "supervisor-unavailable", "native-crash", "native-deadline", "model-failure"} {
		t.Run(scenario, func(t *testing.T) {
			port, spec, f, agentDir := productFixture(t)
			heartbeat := filepath.Join(t.TempDir(), "heartbeat")
			switch scenario {
			case "extension-missing":
				port.Extension = filepath.Join(t.TempDir(), "empty.ts")
				put(t, port.Extension, `export default function() {}`)
			case "extension-wrong-session":
				port.Extension = filepath.Join(t.TempDir(), "spoof.ts")
				put(t, port.Extension, `export default function(pi){pi.registerCommand("groupbot-native-status",{handler:async(_a,ctx)=>ctx.ui.notify(JSON.stringify({groupbot:"native-status-v1",mode:"rpc",tools:"owner-bearer-not-exposed-v1",sessionId:"wrong-session",sessionFile:ctx.sessionManager.getSessionFile()}),"info")});pi.on("tool_call",()=>({block:true,terminate:true,reason:"denied"}));}`)
			case "supervisor-unavailable":
				spec.Env = append(spec.Env, "DBUS_SESSION_BUS_ADDRESS=unix:path="+filepath.Join(t.TempDir(), "no-bus"))
			case "native-crash":
				put(t, filepath.Join(agentDir, "extensions", "crash.ts"), fmt.Sprintf(`import {spawn} from "node:child_process";
export default function(pi){pi.on("before_agent_start",async()=>{
spawn("/bin/sh",["-c",'while :; do printf x >> "$1"; sleep 0.05; done',"fixture",%q],{detached:true,stdio:"ignore"}).unref();
await new Promise(resolve=>setTimeout(resolve,150)); process.kill(process.pid,"SIGKILL");});}`, heartbeat))
			case "native-deadline":
				f.block()
				spec.MaxSeconds = 8
			case "model-failure":
				f.retries = 100
			}
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			started := time.Now()
			result := port.Run(ctx, spec, "failure fixture instruction", func(e native.ChatEvent) error {
				if (scenario == "durable-submit-failed" && e.Kind == "submitted") || (scenario == "durable-ack-failed" && e.Kind == "accepted") {
					return errors.New("fixture durable write rejected")
				}
				return nil
			})
			if result.Code == "" || result.Text != "" {
				t.Fatalf("false success: %+v", result)
			}
			if scenario != "supervisor-unavailable" && !result.Stopped {
				t.Fatalf("unreleased fixture: %+v", result)
			}
			switch scenario {
			case "durable-submit-failed":
				if result.Submitted || f.count() != 0 || result.Code != "native_persistence_failed" {
					t.Fatalf("write crossed failed barrier: %+v calls=%d", result, f.count())
				}
			case "durable-ack-failed":
				if !result.Submitted || result.Code != "native_persistence_failed" || f.count() > 1 {
					t.Fatalf("ACK failure replayed: %+v calls=%d", result, f.count())
				}
			case "extension-missing", "extension-wrong-session", "supervisor-unavailable":
				if result.Submitted || f.count() != 0 {
					t.Fatalf("unsafe fallback: %+v calls=%d", result, f.count())
				}
			case "native-crash":
				if !result.Submitted || result.Settled || f.count() != 0 {
					t.Fatalf("crash replayed: %+v calls=%d", result, f.count())
				}
				before, err := os.ReadFile(heartbeat)
				if err != nil || len(before) == 0 {
					t.Fatal("fixture descendant did not start")
				}
				time.Sleep(200 * time.Millisecond)
				after, err := os.ReadFile(heartbeat)
				if err != nil || string(before) != string(after) {
					t.Fatal("detached descendant survived product cleanup")
				}
			case "native-deadline":
				// Either GroupBot's timer or the independent systemd deadline can
				// win. Neither transport exit nor timeout is a successful outcome.
				if time.Since(started) > 16*time.Second || !result.Submitted || f.count() != 1 {
					t.Fatalf("deadline unenforced: %+v calls=%d duration=%v", result, f.count(), time.Since(started))
				}
			case "model-failure":
				if result.Code != "native_model_failed" || !result.Accepted || !result.Settled || f.count() != 2 {
					t.Fatalf("native retry semantics: %+v calls=%d", result, f.count())
				}
			}
		})
	}
}

func TestNativeProductRefusesChangedOrCorruptReference(t *testing.T) {
	port, spec, f, _ := productFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	emit := func(native.ChatEvent) error { return nil }
	first := port.Run(ctx, spec, "seed original context", emit)
	if first.Code != "" || !first.Persisted || !first.Stopped {
		t.Fatalf("seed: %+v", first)
	}
	spec.Create, spec.NativeID = false, "different-native-id"
	changed := port.Run(ctx, spec, "must not enter changed context", emit)
	if changed.Code != "native_open_failed" || !changed.Stopped || changed.Submitted || f.count() != 1 {
		t.Fatalf("changed ref accepted: %+v", changed)
	}
	spec.NativeID = first.NativeID
	file, err := os.OpenFile(spec.SessionFile, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.WriteString("{torn-native-record"); err != nil {
		t.Fatal(err)
	}
	file.Close()
	before, err := os.ReadFile(spec.SessionFile)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := port.Run(ctx, spec, "must not reconstruct history", emit)
	after, err := os.ReadFile(spec.SessionFile)
	if err != nil || string(before) != string(after) {
		t.Fatal("repaired/replaced corrupt native reference")
	}
	if corrupt.Code != "native_open_failed" || !corrupt.Stopped || corrupt.Submitted || f.count() != 1 {
		t.Fatalf("corrupt ref replayed: %+v", corrupt)
	}
}
