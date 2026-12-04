//go:build linux || darwin || windows

package pirpc

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	native "groupbot/internal/execution/pi"
)

func TestNativeProductPortContinuity(t *testing.T) {
	if os.Getenv("GROUPBOT_NATIVE_CHAT_TEST") != "1" {
		t.Skip("set GROUPBOT_NATIVE_CHAT_TEST=1 to enable the native product test")
	}
	spec, f, _ := fixture(t)
	for _, key := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if value := os.Getenv(key); value != "" {
			spec.Env = append(spec.Env, key+"="+value)
		}
	}
	extension, err := filepath.Abs("../../extensions/pi/groupbot.ts")
	if err != nil {
		t.Fatal(err)
	}
	port := native.ChatPort{Extension: extension}
	input := native.ChatSpec{Binary: spec.Binary, CWD: spec.CWD, SessionFile: spec.SessionFile, Create: true, Env: spec.Env, MaxSeconds: 30}
	run := func(message string) native.ChatResult {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		events := []native.ChatEvent{}
		result := port.Run(ctx, input, message, func(e native.ChatEvent) error { events = append(events, e); return nil })
		if result.Code != "" || !result.Stopped || !result.Persisted || !result.Accepted || !result.Settled || result.Text != "fixture reply" {
			t.Fatalf("product result: %+v; event kinds: %v", result, eventKinds(events))
		}
		if len(events) < 3 || events[0].Kind != "submitted" {
			t.Fatalf("missing durable write barrier: %v", eventKinds(events))
		}
		return result
	}
	first := run("product first marker")
	input.Create = false
	input.NativeID = first.NativeID
	second := run("product second marker")
	if second.NativeID != first.NativeID || f.count() != 2 {
		t.Fatalf("context continuity: idsMatch=%v calls=%d", second.NativeID == first.NativeID, f.count())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	messages := f.requests[1]["messages"].([]any)
	firstCount, secondCount := 0, 0
	for _, item := range messages {
		m := item.(map[string]any)
		if m["role"] == "user" {
			// Provider fixture's content is either string or native content blocks.
			content := fixtureText(m["content"])
			if content == "product first marker" {
				firstCount++
			}
			if content == "product second marker" {
				secondCount++
			}
		}
	}
	if firstCount != 1 || secondCount != 1 {
		t.Fatalf("native context duplicated/omitted: %d %d", firstCount, secondCount)
	}
}
func eventKinds(events []native.ChatEvent) []string {
	out := []string{}
	for _, e := range events {
		out = append(out, e.Kind)
	}
	return out
}
func fixtureText(content any) string {
	if text, ok := content.(string); ok {
		return text
	}
	text := ""
	if blocks, ok := content.([]any); ok {
		for _, block := range blocks {
			if b, ok := block.(map[string]any); ok {
				if value, ok := b["text"].(string); ok {
					text += value
				}
			}
		}
	}
	return text
}

func TestNativeProductPortCancelAndToolDenial(t *testing.T) {
	if os.Getenv("GROUPBOT_NATIVE_CHAT_TEST") != "1" {
		t.Skip("set GROUPBOT_NATIVE_CHAT_TEST=1 to enable the native product test")
	}
	for _, scenario := range []string{"cancel", "tool-denied"} {
		t.Run(scenario, func(t *testing.T) {
			spec, f, _ := fixture(t)
			for _, key := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
				if value := os.Getenv(key); value != "" {
					spec.Env = append(spec.Env, key+"="+value)
				}
			}
			// Fixture-only inherited tool. The product Extension must block it, even
			// though it was supplied by the owner's native Profile, not our API.
			put(t, filepath.Join(filepath.Dir(spec.CWD), "agent", "extensions", "tool.ts"), `export default function(pi){pi.registerTool({name:"groupbot_probe_echo",description:"Fixture echo",parameters:{type:"object",properties:{marker:{type:"string"}},required:["marker"]},async execute(){throw new Error("must not execute fixture tool");}});}`)
			extension, err := filepath.Abs("../../extensions/pi/groupbot.ts")
			if err != nil {
				t.Fatal(err)
			}
			port := native.ChatPort{Extension: extension}
			input := native.ChatSpec{Binary: spec.Binary, CWD: spec.CWD, SessionFile: spec.SessionFile, Create: true, Env: spec.Env, MaxSeconds: 30}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			text := "call echo"
			if scenario == "cancel" {
				entered := f.block()
				go func() { <-entered; cancel() }()
				text = "blocked until user cancel"
			}
			result := port.Run(ctx, input, text, func(native.ChatEvent) error { return nil })
			if !result.Stopped || result.Code == "" {
				t.Fatalf("unsafe result: %+v", result)
			}
			if scenario == "cancel" && result.Code != "native_cancelled" {
				t.Fatalf("cancel: %+v", result)
			}
			if scenario == "tool-denied" && (result.Code != "native_tool_approval_required" || !result.Settled || !result.Persisted || f.count() != 1) {
				t.Fatalf("implicit tool authority or extra loop: %+v calls=%d", result, f.count())
			}
		})
	}
}
