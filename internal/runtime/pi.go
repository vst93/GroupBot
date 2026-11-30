package runtime

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/google/uuid"
)

const MaxFrameBytes = 2 * 1024 * 1024

type Router struct {
	Models []Model
	Pi     *Pi
	Mock   Mock
}

func (r *Router) Run(ctx context.Context, request Request, emit func(string) error) (Result, error) {
	if request.Runtime == "mock" {
		return r.Mock.Run(ctx, request, emit)
	}
	if request.Runtime != "pi" || r.Pi == nil {
		return Result{}, &Failure{Code: "runtime_unavailable"}
	}
	for _, m := range r.Models {
		if m.ID == request.ModelID {
			key := os.Getenv(m.APIKeyEnv)
			if key == "" || len(key) > 4096 {
				return Result{}, &Failure{Code: "model_credentials_missing"}
			}
			return r.Pi.Run(ctx, request, m, key, emit)
		}
	}
	return Result{}, &Failure{Code: "model_unavailable"}
}

type Pi struct{ NodePath, WorkerPath, DataDir string }
type wireModel struct {
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	API             string `json:"api"`
	BaseURL         string `json:"base_url"`
	APIKey          string `json:"api_key"`
	ContextWindow   int    `json:"context_window"`
	MaxOutputTokens int    `json:"max_output_tokens"`
	TimeoutMS       int    `json:"timeout_ms"`
}
type frame struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Method  string          `json:"method"`
	Result  json.RawMessage `json:"result"`
	Params  struct {
		RunID string `json:"run_id"`
		Text  string `json:"text"`
	} `json:"params"`
	Error *struct {
		Code  string `json:"code"`
		Usage Usage  `json:"usage"`
	} `json:"error"`
}

// One process per Run gives cancellation/failure isolation. Native snapshots live per Session.
// This is not an OS sandbox: the worker intentionally exposes no file/shell tools.
func (p *Pi) Run(parent context.Context, request Request, model Model, key string, emit func(string) error) (Result, error) {
	unknown := Result{Usage: Usage{Source: "unknown", Provider: model.Provider, Model: model.Model, API: model.API}}
	fail := func(code string, uncertain bool) (Result, error) {
		return unknown, &Failure{Code: code, Uncertain: uncertain}
	}
	if value, err := uuid.Parse(request.SessionID); err != nil || value.String() != request.SessionID {
		return fail("invalid_request", false)
	}
	root := filepath.Join(p.DataDir, request.SessionID)
	if err := os.MkdirAll(root, 0700); err != nil {
		return fail("worker_start_failed", false)
	}
	body, err := json.Marshal(request.Context)
	if err != nil {
		return fail("invalid_request", false)
	}
	digest := sha256.Sum256(body)
	request.ContextHash = hex.EncodeToString(digest[:])
	ctx, cancel := context.WithTimeout(parent, time.Duration(model.TimeoutMS)*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.NodePath, p.WorkerPath)
	cmd.Dir = root
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}
	cmd.Stderr = io.Discard
	// OS signaling cannot block behind a full stdin pipe. The worker translates SIGTERM
	// into SDK abort; CommandContext kills it after the grace period if it does not exit.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 2 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fail("worker_start_failed", false)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fail("worker_start_failed", false)
	}
	if err = cmd.Start(); err != nil {
		return fail("worker_start_failed", false)
	}
	frames := make(chan frame, 8)
	readDone := make(chan struct{})
	stopRead := make(chan struct{})
	go func() {
		defer close(readDone)
		defer close(frames)
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 4096), MaxFrameBytes)
		for scanner.Scan() {
			var value frame
			if json.Unmarshal(scanner.Bytes(), &value) != nil || value.JSONRPC != "2.0" {
				return
			}
			select {
			case frames <- value:
			case <-stopRead:
				return
			}
		}
	}()
	defer func() { close(stopRead); _ = stdin.Close(); _ = cmd.Process.Kill(); <-readDone; _ = cmd.Wait() }()
	write := func(value any) error {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		if len(data)+1 > MaxFrameBytes {
			return errors.New("frame limit")
		}
		_, err = stdin.Write(append(data, '\n'))
		return err
	}
	if err = write(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"version": 1}}); err != nil {
		return fail("worker_start_failed", false)
	}
	greeting, ok := <-frames
	var capabilities struct {
		Version       int  `json:"version"`
		MaxFrameBytes int  `json:"max_frame_bytes"`
		Tools         bool `json:"tools"`
	}
	if !ok || greeting.ID != 1 || greeting.Error != nil || json.Unmarshal(greeting.Result, &capabilities) != nil || capabilities.Version != 1 || capabilities.MaxFrameBytes != MaxFrameBytes || capabilities.Tools {
		return fail("worker_protocol_error", false)
	}
	params := struct {
		Request
		Model wireModel `json:"model"`
	}{request, wireModel{model.Provider, model.Model, model.API, model.BaseURL, key, model.ContextWindow, model.MaxOutputTokens, model.TimeoutMS}}
	if err = write(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "run", "params": params}); err != nil {
		return fail("worker_lost", true)
	}
	totalBytes := 0
	for f := range frames {
		if f.Method == "delta" {
			totalBytes += len(f.Params.Text)
			if f.Params.RunID != request.RunID || totalBytes > 64*1024 {
				return fail("worker_protocol_error", true)
			}
			if err = emit(f.Params.Text); err != nil {
				return unknown, err
			}
			continue
		}
		if f.ID != 2 || f.Method != "" {
			return fail("worker_protocol_error", true)
		}
		if f.Error != nil {
			unknown.Usage = f.Error.Usage
			if !validUsage(unknown.Usage) {
				return fail("worker_protocol_error", true)
			}
			code := "worker_error"
			switch f.Error.Code {
			case "invalid_request", "invalid_endpoint", "invalid_limits", "batch_conflict", "native_state_invalid", "unexpected_endpoint", "request_budget_exceeded", "cancelled", "output_limit_not_enforced", "model_context_budget_exceeded", "output_limit_exceeded", "provider_request_failed", "worker_error":
				code = f.Error.Code
			}
			return fail(code, false)
		}
		var result Result
		if json.Unmarshal(f.Result, &result) != nil || result.Receipt == nil {
			return fail("worker_protocol_error", true)
		}
		receipt := result.Receipt
		if receipt.RunID != request.RunID || receipt.SessionID != request.SessionID || receipt.ContextHash != request.ContextHash || receipt.NativeFile == "" || filepath.Base(receipt.NativeFile) != receipt.NativeFile || len(result.Text) > 64*1024 || !validUsage(result.Usage) {
			return fail("worker_protocol_error", true)
		}
		return result, nil
	}
	return fail("worker_lost", true)
}
func validUsage(u Usage) bool {
	if u.Source != "unknown" && u.Source != "provider-stream" {
		return false
	}
	if u.NetworkAttempts == nil || *u.NetworkAttempts < 0 || *u.NetworkAttempts > 1 || u.CostUSD != nil {
		return false
	}
	for _, v := range []*int64{u.InputTokens, u.OutputTokens, u.CachedInputTokens, u.CacheWriteTokens} {
		if v != nil && (*v < 0 || *v > 1000000000000) {
			return false
		}
	}
	return true
}
