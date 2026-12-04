// Package acp contains the small JSON-RPC client port used to qualify
// Agent Client Protocol bridges. It owns transport and protocol semantics only;
// GroupBot authorization and organization tools remain outside this package.
package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	ErrUnavailable        = errors.New("acp unavailable")
	ErrProtocol           = errors.New("acp protocol error")
	ErrPermissionDenied   = errors.New("acp permission denied")
	ErrCancelled          = errors.New("acp cancelled")
	ErrSessionUnavailable = errors.New("acp session unavailable")
)

type Capabilities struct {
	ProtocolVersion string
	LoadSession     bool
	PromptText      bool
	Cancel          bool
	Permission      bool
}

type Request struct {
	SessionKey string
	SessionRef string
	CWD        string
	Prompt     string
}

type Result struct {
	SessionRef string
	Text       string
	StopReason string
}

type PermissionHandler func(context.Context, json.RawMessage) (map[string]any, error)

type Client struct {
	Command           string
	Args              []string
	Env               []string
	SessionRefsPath   string
	PermissionHandler PermissionHandler

	mu       sync.Mutex
	refMu    sync.Mutex
	sessions map[string]*session
	closed   bool
}

type session struct {
	key               string
	cmd               *exec.Cmd
	stdin             io.WriteCloser
	frames            chan frame
	writeMu           sync.Mutex
	nextID            atomic.Int64
	acpID             string
	capabilities      Capabilities
	permissionHandler PermissionHandler
	closeOnce         sync.Once
	runMu             sync.Mutex
}

type frame struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (c *Client) Run(ctx context.Context, request Request, emit func(string) error) (Result, error) {
	if c == nil || c.Command == "" || request.SessionKey == "" || request.CWD == "" || strings.TrimSpace(request.Prompt) == "" {
		return Result{}, ErrUnavailable
	}
	if request.SessionRef == "" {
		request.SessionRef = c.loadSessionRef(request.SessionKey)
	}
	s, err := c.getSession(ctx, request)
	if err != nil {
		return Result{}, err
	}
	if err = c.saveSessionRef(request.SessionKey, s.acpID); err != nil {
		return Result{SessionRef: s.acpID}, err
	}
	result, err := s.prompt(ctx, request.Prompt, emit)
	if err != nil {
		if errors.Is(err, ErrCancelled) || errors.Is(err, io.EOF) {
			// A cancelled or lost prompt has an uncertain protocol state. Do not
			// reuse this transport silently; the caller may explicitly load the
			// returned ACP reference through a new Client instance.
			c.removeSession(request.SessionKey, s)
			s.close()
		}
		return Result{SessionRef: s.acpID}, err
	}
	result.SessionRef = s.acpID
	return result, nil
}

func (c *Client) getSession(ctx context.Context, request Request) (*session, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, ErrUnavailable
	}
	if c.sessions == nil {
		c.sessions = map[string]*session{}
	}
	if existing := c.sessions[request.SessionKey]; existing != nil {
		c.mu.Unlock()
		return existing, nil
	}
	c.mu.Unlock()

	s, err := c.start(ctx, request)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		s.close()
		return nil, ErrUnavailable
	}
	if existing := c.sessions[request.SessionKey]; existing != nil {
		s.close()
		return existing, nil
	}
	c.sessions[request.SessionKey] = s
	return s, nil
}

func (c *Client) start(ctx context.Context, request Request) (*session, error) {
	cmd := exec.Command(c.Command, c.Args...)
	cmd.Dir = request.CWD
	if len(c.Env) > 0 {
		cmd.Env = append([]string(nil), c.Env...)
	} else {
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("%w: stdin: %v", ErrUnavailable, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, fmt.Errorf("%w: stdout: %v", ErrUnavailable, err)
	}
	cmd.Stderr = io.Discard
	if err = cmd.Start(); err != nil {
		stdin.Close()
		return nil, fmt.Errorf("%w: start: %v", ErrUnavailable, err)
	}
	s := &session{key: request.SessionKey, cmd: cmd, stdin: stdin, frames: make(chan frame, 32), permissionHandler: c.PermissionHandler}
	go s.readFrames(stdout)
	if err = s.initialize(ctx); err != nil {
		s.close()
		return nil, err
	}
	if request.SessionRef != "" {
		if !s.capabilities.LoadSession {
			s.close()
			return nil, ErrSessionUnavailable
		}
		if _, err = s.request(ctx, "session/load", map[string]any{"sessionId": request.SessionRef, "cwd": request.CWD, "mcpServers": []any{}}, nil); err != nil {
			s.close()
			return nil, err
		}
		s.acpID = request.SessionRef
		return s, nil
	}
	response, err := s.request(ctx, "session/new", map[string]any{"cwd": request.CWD, "mcpServers": []any{}}, nil)
	if err != nil {
		s.close()
		return nil, err
	}
	var created struct {
		SessionID string `json:"sessionId"`
	}
	if json.Unmarshal(response.Result, &created) != nil || created.SessionID == "" {
		s.close()
		return nil, ErrProtocol
	}
	s.acpID = created.SessionID
	return s, nil
}

func (s *session) initialize(ctx context.Context) error {
	response, err := s.request(ctx, "initialize", map[string]any{
		"protocolVersion": 1,
		"clientInfo":      map[string]string{"name": "groupbot", "version": "0.1.0"},
		"clientCapabilities": map[string]any{
			"fs":       map[string]any{"readTextFile": false, "writeTextFile": false},
			"terminal": false,
		},
	}, nil)
	if err != nil {
		return err
	}
	var result struct {
		ProtocolVersion   json.RawMessage `json:"protocolVersion"`
		AgentCapabilities struct {
			LoadSession        bool `json:"loadSession"`
			PromptCapabilities struct {
				Text *bool `json:"text"`
			} `json:"promptCapabilities"`
		} `json:"agentCapabilities"`
	}
	if json.Unmarshal(response.Result, &result) != nil {
		return ErrProtocol
	}
	// ACP v1 sends a number. Also accept the string form used by older bridges.
	switch string(result.ProtocolVersion) {
	case `1`, `"1"`:
	default:
		return ErrProtocol
	}
	textSupported := result.AgentCapabilities.PromptCapabilities.Text == nil || *result.AgentCapabilities.PromptCapabilities.Text
	if !textSupported {
		return ErrProtocol
	}
	s.capabilities = Capabilities{
		ProtocolVersion: "1",
		LoadSession:     result.AgentCapabilities.LoadSession,
		PromptText:      textSupported,
		Cancel:          true,
		Permission:      true,
	}
	if err = s.write(map[string]any{"jsonrpc": "2.0", "method": "initialized", "params": map[string]any{}}); err != nil {
		return err
	}
	return nil
}

func (s *session) prompt(ctx context.Context, text string, emit func(string) error) (Result, error) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	id := s.nextID.Add(1)
	if err := s.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": "session/prompt", "params": map[string]any{
		"sessionId": s.acpID,
		"prompt":    []map[string]string{{"type": "text", "text": text}},
	}}); err != nil {
		return Result{}, err
	}
	var output strings.Builder
	for {
		select {
		case <-ctx.Done():
			_ = s.cancel(context.Background())
			// ACP cancel is a notification. Give the child a bounded flush window
			// before the uncertain transport is closed and discarded.
			timer := time.NewTimer(100 * time.Millisecond)
			select {
			case <-s.frames:
				timer.Stop()
			case <-timer.C:
			}
			return Result{}, ErrCancelled
		case item, ok := <-s.frames:
			if !ok {
				return Result{}, io.EOF
			}
			if item.Method != "" {
				if err := s.handleNotification(item, &output, emit); err != nil {
					return Result{}, err
				}
				continue
			}
			if string(item.ID) != fmt.Sprint(id) {
				continue
			}
			if item.Error != nil {
				return Result{}, fmt.Errorf("%w: %s", ErrProtocol, item.Error.Message)
			}
			var response struct {
				StopReason string `json:"stopReason"`
			}
			if json.Unmarshal(item.Result, &response) != nil {
				return Result{}, ErrProtocol
			}
			return Result{Text: output.String(), StopReason: response.StopReason}, nil
		}
	}
}

func (s *session) handleNotification(item frame, output *strings.Builder, emit func(string) error) error {
	if item.Method == "session/request_permission" {
		// No permission is implicitly granted by this port. A future authorized
		// executor must make an explicit Owner-bound decision before responding.
		decision := map[string]any{"outcome": "cancelled"}
		if s.permissionHandler != nil {
			candidate, err := s.permissionHandler(context.Background(), item.Params)
			if err == nil && candidate != nil {
				decision = candidate
			}
		}
		outcome, _ := decision["outcome"].(string)
		if outcome != "cancelled" && outcome != "selected" {
			return ErrPermissionDenied
		}
		return s.write(map[string]any{"jsonrpc": "2.0", "id": item.ID, "result": decision})
	}
	if item.Method != "session/update" {
		return s.write(map[string]any{"jsonrpc": "2.0", "id": item.ID, "error": map[string]any{"code": -32601, "message": "unsupported ACP server request"}})
	}
	var params struct {
		Update struct {
			SessionUpdate string          `json:"sessionUpdate"`
			Content       json.RawMessage `json:"content"`
		} `json:"update"`
	}
	if json.Unmarshal(item.Params, &params) != nil {
		return ErrProtocol
	}
	if params.Update.SessionUpdate != "agent_message_chunk" {
		return nil
	}
	var content struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(params.Update.Content, &content) != nil || content.Type != "text" || content.Text == "" {
		return ErrProtocol
	}
	if len(output.String())+len(content.Text) > 64*1024 {
		return ErrProtocol
	}
	if emit != nil {
		if err := emit(content.Text); err != nil {
			return err
		}
	}
	output.WriteString(content.Text)
	return nil
}

func (s *session) cancel(ctx context.Context) error {
	if !s.capabilities.Cancel {
		return ErrCancelled
	}
	return s.write(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": s.acpID}})
}

func (s *session) request(ctx context.Context, method string, params any, emit func(string) error) (frame, error) {
	id := s.nextID.Add(1)
	if err := s.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return frame{}, err
	}
	for {
		select {
		case <-ctx.Done():
			return frame{}, ctx.Err()
		case item, ok := <-s.frames:
			if !ok {
				return frame{}, io.EOF
			}
			if item.Method != "" {
				if err := s.handleNotification(item, &strings.Builder{}, emit); err != nil {
					return frame{}, err
				}
				continue
			}
			if string(item.ID) != fmt.Sprint(id) {
				continue
			}
			if item.Error != nil {
				return frame{}, fmt.Errorf("%w: %s", ErrProtocol, item.Error.Message)
			}
			return item, nil
		}
	}
}

func (s *session) write(value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err = s.stdin.Write(append(data, '\n'))
	return err
}

func (s *session) readFrames(stdout io.Reader) {
	defer close(s.frames)
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), 2*1024*1024)
	for scanner.Scan() {
		var item frame
		if json.Unmarshal(scanner.Bytes(), &item) != nil {
			return
		}
		s.frames <- item
	}
}

func (s *session) close() {
	s.closeOnce.Do(func() {
		_ = s.stdin.Close()
		if s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
		_ = s.cmd.Wait()
	})
}

func (c *Client) loadSessionRef(key string) string {
	if c.SessionRefsPath == "" {
		return ""
	}
	c.refMu.Lock()
	defer c.refMu.Unlock()
	data, err := os.ReadFile(c.SessionRefsPath)
	if err != nil {
		return ""
	}
	var refs map[string]string
	if json.Unmarshal(data, &refs) != nil {
		return ""
	}
	return refs[key]
}

func (c *Client) saveSessionRef(key, value string) error {
	if c.SessionRefsPath == "" || key == "" || value == "" {
		return nil
	}
	c.refMu.Lock()
	defer c.refMu.Unlock()
	refs := map[string]string{}
	if data, err := os.ReadFile(c.SessionRefsPath); err == nil {
		_ = json.Unmarshal(data, &refs)
	}
	if refs[key] == value {
		return nil
	}
	refs[key] = value
	data, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(c.SessionRefsPath), 0o700); err != nil {
		return err
	}
	tmp := c.SessionRefsPath + ".tmp"
	if err = os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err = os.Rename(tmp, c.SessionRefsPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (c *Client) removeSession(key string, expected *session) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sessions[key] == expected {
		delete(c.sessions, key)
	}
}

func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	sessions := make([]*session, 0, len(c.sessions))
	for key, item := range c.sessions {
		sessions = append(sessions, item)
		delete(c.sessions, key)
	}
	c.mu.Unlock()
	for _, item := range sessions {
		item.close()
	}
	return nil
}
