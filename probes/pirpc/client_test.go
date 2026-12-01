//go:build linux

package pirpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Helper is a protocol fault fixture, never a model-quality test.
func TestRPCChild(t *testing.T) {
	if os.Getenv("GROUPBOT_RPC_CHILD") != "1" {
		return
	}
	session := os.Args[len(os.Args)-1]
	s := bufio.NewScanner(os.Stdin)
	s.Buffer(make([]byte, 4096), MaxFrame)
	for s.Scan() {
		var cmd map[string]any
		if json.Unmarshal(s.Bytes(), &cmd) != nil {
			os.Exit(2)
		}
		kind, _ := cmd["type"].(string)
		switch kind {
		case "broken":
			fmt.Print("not-json\n")
			os.Exit(0)
		case "oversized":
			fmt.Println(strings.Repeat("x", MaxFrame+1))
			os.Exit(0)
		case "hang":
			continue
		case "exit":
			os.Exit(3)
		case "orphan-stdout":
			child := exec.Command("sleep", "20")
			child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			child.Stdout, child.Stderr = os.Stdout, os.Stderr
			if err := child.Start(); err != nil {
				os.Exit(4)
			}
			fmt.Printf("{\"type\":\"fixture_child\",\"pid\":%d}\n", child.Process.Pid)
			os.Exit(3)
		}
		data := map[string]any{}
		if kind == "get_state" {
			data = map[string]any{"sessionFile": session, "sessionId": "fixture"}
		}
		if kind == "prompt" {
			// Completion can precede the command response; consumers must subscribe first.
			fmt.Print("{\"type\":\"agent_end\"}\n{\"type\":\"agent_settled\",\"aborted\":false}\n")
			data["disposition"] = "started"
		}
		fmt.Fprintln(os.Stderr, "stderr fixture is not a protocol record")
		b, _ := json.Marshal(map[string]any{"type": "response", "id": cmd["id"], "command": kind, "success": true, "data": data})
		fmt.Printf("%s\r\n", b)
	}
	os.Exit(0)
}

func helperSpec(t *testing.T) Spec {
	t.Helper()
	root := t.TempDir()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(root, "pi-fixture")
	put(t, launcher, fmt.Sprintf("#!/bin/sh\nexec %q -test.run='^TestRPCChild$' -- \"$@\"\n", binary))
	if err := os.Chmod(launcher, 0700); err != nil {
		t.Fatal(err)
	}
	return Spec{Binary: launcher, CWD: root, SessionFile: filepath.Join(root, "session.jsonl"), Extension: filepath.Join(root, "unused.ts"), Create: true, Env: append(os.Environ(), "GROUPBOT_RPC_CHILD=1")}
}

func TestFastSettledAndConcurrentResponses(t *testing.T) {
	c := start(t, helperSpec(t))
	mark := c.Mark()
	call(t, c, "prompt", map[string]any{"message": "a\u2028b\u2029c"})
	waitType(t, c, mark, "agent_settled")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	results := make(chan error, 20)
	for range 20 {
		go func() { _, err := c.Call(ctx, "get_state", nil); results <- err }()
	}
	for range 20 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
}

func TestProtocolFailureAndNoRetry(t *testing.T) {
	for _, kind := range []string{"broken", "oversized", "exit", "hang"} {
		t.Run(kind, func(t *testing.T) {
			c := start(t, helperSpec(t))
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			if _, err := c.Call(ctx, kind, nil); err == nil {
				t.Fatal("failure accepted")
			}
			if _, err := c.Call(ctx, "prompt", map[string]any{"message": strings.Repeat("x", MaxFrame)}); err == nil {
				t.Fatal("oversized write accepted")
			}
		})
	}
}

func TestReferenceValidation(t *testing.T) {
	for _, kind := range []string{"missing", "corrupt", "torn", "wrong-cwd", "symlink", "exists"} {
		t.Run(kind, func(t *testing.T) {
			spec := helperSpec(t)
			spec.Create = kind == "exists"
			header := fmt.Sprintf(`{"type":"session","version":3,"id":"fixture","cwd":%q}`, spec.CWD)
			switch kind {
			case "corrupt":
				put(t, spec.SessionFile, "broken\n")
			case "torn":
				put(t, spec.SessionFile, header+"\n{\"type\":")
			case "wrong-cwd":
				put(t, spec.SessionFile, `{"type":"session","version":3,"id":"fixture","cwd":"/wrong"}`)
			case "symlink":
				if err := os.Symlink("absent", spec.SessionFile); err != nil {
					t.Fatal(err)
				}
			case "exists":
				put(t, spec.SessionFile, header+"\n")
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			c, err := Open(ctx, spec)
			if err == nil {
				c.Close()
				t.Fatal("invalid ref accepted")
			}
			if kind == "missing" {
				if _, err := os.Stat(spec.SessionFile); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("missing ref silently recreated")
				}
			}
		})
	}
}

func TestChildExitDoesNotWaitForInheritedStdout(t *testing.T) {
	c := start(t, helperSpec(t))
	mark := c.Mark()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := c.Send(ctx, map[string]any{"id": "orphan", "type": "orphan-stdout"}); err != nil {
		t.Fatal(err)
	}
	r := waitType(t, c, mark, "fixture_child")
	var pid int
	if err := json.Unmarshal(r["pid"], &pid); err != nil || pid <= 1 {
		t.Fatal("fixture child missing")
	}
	identity := processStart(pid)
	t.Cleanup(func() {
		if identity != "" && processStart(pid) == identity {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
	})
	started := time.Now()
	_, err := c.Wait(ctx, mark, func(r Record) bool { return r.String("type") == "agent_settled" })
	if err == nil || !strings.Contains(err.Error(), "unknown") || !strings.Contains(err.Error(), "stdout remained open") {
		t.Fatalf("expected unresolved child exit, got %v", err)
	}
	c.Close()
	if time.Since(started) > time.Second {
		t.Fatal("inherited stdout delayed bounded child exit")
	}
	if identity == "" || processStart(pid) != identity {
		t.Fatal("fixture did not keep stdout alive")
	}
	t.Log("direct child reaped despite descendant holding stdout/stderr; bounded drain per pipe, unresolved delivery unknown; surviving descendant explicitly cleaned, not claimed stopped")
}
