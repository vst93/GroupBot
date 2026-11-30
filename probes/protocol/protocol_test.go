package protocolprobe

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

type frame struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type worker struct {
	in      io.WriteCloser
	frames  chan frame
	readErr chan error
	exited  chan error
}

func start(t *testing.T) *worker {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "node", "worker.mjs")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w := &worker{in: in, frames: make(chan frame, 8), readErr: make(chan error, 1), exited: make(chan error, 1)}
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		scanner := bufio.NewScanner(out)
		scanner.Buffer(make([]byte, 1024), 64*1024)
		for scanner.Scan() {
			var f frame
			if err := json.Unmarshal(scanner.Bytes(), &f); err != nil {
				w.readErr <- err
				return
			}
			if f.JSONRPC != "2.0" {
				w.readErr <- fmt.Errorf("invalid jsonrpc version")
				return
			}
			select {
			case w.frames <- f:
			case <-ctx.Done():
				return
			}
		}
		if err := scanner.Err(); err != nil {
			w.readErr <- err
		} else {
			w.readErr <- io.EOF
		}
	}()
	go func() { <-readDone; w.exited <- cmd.Wait() }()
	t.Cleanup(func() {
		cancel()
		in.Close()
		select {
		case <-w.exited:
		case <-time.After(5 * time.Second):
			t.Error("worker did not exit")
		}
		if !strings.Contains(stderr.String(), "stderr is not protocol") {
			t.Error("missing stderr fixture")
		}
	})
	return w
}

func (w *worker) send(t *testing.T, value any) {
	t.Helper()
	if err := json.NewEncoder(w.in).Encode(value); err != nil {
		t.Fatal(err)
	}
}
func (w *worker) next(t *testing.T) frame {
	t.Helper()
	select {
	case f := <-w.frames:
		return f
	case err := <-w.readErr:
		t.Fatalf("protocol: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("request timeout")
	}
	return frame{}
}
func request(id int, method string, params any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
}
func hello(t *testing.T, w *worker) {
	t.Helper()
	w.send(t, request(1, "hello", map[string]int{"version": 1}))
	f := w.next(t)
	if string(f.ID) != "1" || !strings.Contains(string(f.Result), `"version":1`) {
		t.Fatalf("bad handshake: %+v", f)
	}
}

func TestBidirectionalAndVersion(t *testing.T) {
	w := start(t)
	hello(t, w)
	w.send(t, request(2, "run", nil))
	call := w.next(t)
	if call.Method != "tool.call" {
		t.Fatalf("expected callback: %+v", call)
	}
	w.send(t, map[string]any{"jsonrpc": "2.0", "id": call.ID, "result": map[string]string{"state": "ready"}})
	result := w.next(t)
	if string(result.ID) != "2" || !strings.Contains(string(result.Result), "ready") {
		t.Fatalf("bad callback reply: %+v", result)
	}
	w.send(t, request(3, "hello", map[string]int{"version": 99}))
	if f := w.next(t); f.Error == nil || f.Error.Code != -32602 {
		t.Fatal("unsupported version accepted")
	}
}

func TestTimeoutCancellationAndRestart(t *testing.T) {
	w := start(t)
	hello(t, w)
	w.send(t, request(2, "wait", nil))
	if f := w.next(t); f.Method != "run.started" {
		t.Fatal("missing run start")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	select {
	case f := <-w.frames:
		t.Fatalf("unexpected completion: %+v", f)
	case <-ctx.Done():
	}
	w.send(t, request(3, "cancel", map[string]int{"id": 2}))
	if f := w.next(t); string(f.ID) != "2" || f.Error == nil || f.Error.Code != -32800 {
		t.Fatalf("run not cancelled: %+v", f)
	}
	if f := w.next(t); string(f.ID) != "3" || f.Error != nil {
		t.Fatal("cancel not acknowledged")
	}
	w.send(t, request(4, "crash", nil))
	select {
	case err := <-w.readErr:
		if err != io.EOF {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("crash not detected")
	}
	// New worker requires a new handshake. No side-effecting run is replayed.
	restarted := start(t)
	hello(t, restarted)
}

func TestOversizedFrameRejected(t *testing.T) {
	w := start(t)
	hello(t, w)
	w.send(t, request(2, "oversize", nil))
	select {
	case err := <-w.readErr:
		if err == nil || !strings.Contains(err.Error(), "token too long") {
			t.Fatalf("expected frame limit error, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("oversized frame not rejected")
	}
}
