package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestACPClientMaintainsSessionAndLoadsAfterTransportRestart(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "events.log")
	client := fixtureClient(marker)
	defer client.Close()
	var chunks []string
	first, err := client.Run(context.Background(), Request{SessionKey: "groupbot-session", CWD: t.TempDir(), Prompt: "first"}, func(text string) error {
		chunks = append(chunks, text)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.SessionRef != "acp-session-1" || first.Text != "hello" || first.StopReason != "end_turn" || strings.Join(chunks, "") != "hello" {
		t.Fatalf("first ACP result: %+v chunks=%v", first, chunks)
	}
	second, err := client.Run(context.Background(), Request{SessionKey: "groupbot-session", CWD: t.TempDir(), Prompt: "second"}, nil)
	if err != nil || second.Text != "again" {
		t.Fatalf("continuous ACP result: %+v %v", second, err)
	}
	if err = client.Close(); err != nil {
		t.Fatal(err)
	}

	resumed := fixtureClient(marker)
	defer resumed.Close()
	third, err := resumed.Run(context.Background(), Request{SessionKey: "groupbot-session", CWD: t.TempDir(), Prompt: "resumed"}, nil)
	if err != nil || third.SessionRef != first.SessionRef || third.Text != "resumed" {
		t.Fatalf("loaded ACP result: %+v %v", third, err)
	}
	events := readMarker(t, marker)
	for _, want := range []string{"new", "prompt:first", "prompt:second", "load:acp-session-1", "prompt:resumed"} {
		if !strings.Contains(events, want) {
			t.Fatalf("missing %q in ACP events %q", want, events)
		}
	}
}

func TestACPClientCancelsAndDeniesPermission(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "events.log")
	client := fixtureClient(marker)
	defer client.Close()
	permission, err := client.Run(context.Background(), Request{SessionKey: "permission", CWD: t.TempDir(), Prompt: "permission"}, nil)
	if err != nil || permission.StopReason != "cancelled" {
		t.Fatalf("permission result: %+v %v", permission, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var promptReceived bool
	_, err = client.Run(ctx, Request{SessionKey: "cancel", CWD: t.TempDir(), Prompt: "wait"}, func(text string) error {
		if text != "waiting" {
			return fmt.Errorf("unexpected ACP fixture update: %q", text)
		}
		promptReceived = true
		cancel()
		return nil
	})
	if !promptReceived || err != ErrCancelled {
		t.Fatalf("wait prompt received=%t, cancel error=%v", promptReceived, err)
	}
	if events := readMarker(t, marker); !strings.Contains("\n"+events, "\ncancel\n") {
		t.Fatalf("ACP cancel was not sent: %q", events)
	}
}

func TestACPClientNegotiatesVersionOne(t *testing.T) {
	for _, tc := range []struct {
		name, version string
		wantError     bool
	}{
		{"numeric", `1`, false},
		{"legacy_string", `"1"`, false},
		{"unsupported", `2`, true},
		{"unsupported_string", `"2"`, true},
		{"missing", ``, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GROUPBOT_ACP_FIXTURE_PROTOCOL_VERSION", tc.version)
			marker := filepath.Join(t.TempDir(), "events.log")
			client := fixtureClient(marker)
			defer client.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			result, err := client.Run(ctx, Request{SessionKey: "version", CWD: t.TempDir(), Prompt: "first"}, nil)
			if tc.wantError {
				if !errors.Is(err, ErrProtocol) || readMarker(t, marker) != "" {
					t.Fatalf("unsupported version must fail before session creation, got %v", err)
				}
			} else if err != nil || result.Text != "hello" {
				t.Fatalf("v1 result: %+v, error: %v", result, err)
			}
		})
	}
}

func fixtureClient(marker string) *Client {
	return &Client{
		Command:         os.Args[0],
		Args:            []string{"-test.run=TestACPFixtureProcess", "--"},
		Env:             append(os.Environ(), "GROUPBOT_ACP_FIXTURE=1", "GROUPBOT_ACP_MARKER="+marker),
		SessionRefsPath: marker + ".refs",
	}
}

func readMarker(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestACPFixtureProcess(t *testing.T) {
	if os.Getenv("GROUPBOT_ACP_FIXTURE") != "1" {
		return
	}
	marker := os.Getenv("GROUPBOT_ACP_MARKER")
	appendEvent := func(event string) {
		file, err := os.OpenFile(marker, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err == nil {
			_, _ = fmt.Fprintln(file, event)
			_ = file.Close()
		}
	}
	write := func(value any) {
		data, _ := json.Marshal(value)
		fmt.Println(string(data))
	}
	scanner := bufio.NewScanner(os.Stdin)
	var pendingPromptID json.RawMessage
	for scanner.Scan() {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Error  json.RawMessage `json:"error"`
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil {
			continue
		}
		switch request.Method {
		case "initialize":
			result := map[string]any{"agentCapabilities": map[string]any{"loadSession": true, "promptCapabilities": map[string]any{"text": true}}}
			if version, specified := os.LookupEnv("GROUPBOT_ACP_FIXTURE_PROTOCOL_VERSION"); !specified {
				result["protocolVersion"] = 1
			} else if version != "" {
				result["protocolVersion"] = json.RawMessage(version)
			}
			write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(request.ID), "result": result})
		case "initialized":
		case "session/new":
			appendEvent("new")
			write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(request.ID), "result": map[string]string{"sessionId": "acp-session-1"}})
		case "session/load":
			var params struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(request.Params, &params)
			appendEvent("load:" + params.SessionID)
			write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(request.ID), "result": map[string]any{}})
		case "session/prompt":
			var params struct {
				Prompt []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			}
			_ = json.Unmarshal(request.Params, &params)
			prompt := ""
			if len(params.Prompt) > 0 {
				prompt = params.Prompt[0].Text
			}
			appendEvent("prompt:" + prompt)
			if prompt == "permission" {
				pendingPromptID = append(json.RawMessage(nil), request.ID...)
				write(map[string]any{"jsonrpc": "2.0", "id": 99, "method": "session/request_permission", "params": map[string]any{"sessionId": "acp-session-1", "options": []any{}}})
				continue
			}
			text := map[string]string{"first": "hello", "second": "again", "resumed": "resumed", "wait": "waiting"}[prompt]
			write(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "acp-session-1", "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}}}})
			if prompt == "wait" {
				pendingPromptID = append(json.RawMessage(nil), request.ID...)
				continue
			}
			stop := "end_turn"
			write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(request.ID), "result": map[string]string{"stopReason": stop}})
		case "session/cancel":
			appendEvent("cancel")
			if len(pendingPromptID) > 0 {
				write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(pendingPromptID), "result": map[string]string{"stopReason": "cancelled"}})
				pendingPromptID = nil
			}
		default:
			if len(request.Result) > 0 || len(request.Error) > 0 {
				if len(pendingPromptID) > 0 {
					write(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(pendingPromptID), "result": map[string]string{"stopReason": "cancelled"}})
					pendingPromptID = nil
				}
			}
		}
	}
	os.Exit(0)
}
