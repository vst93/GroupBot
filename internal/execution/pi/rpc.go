//go:build linux || darwin

// Package pi is the thin native CLI transport. It never builds or replays model context.
package pi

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
	"sync"
	"syscall"
	"time"
)

const MaxFrame = 2 * 1024 * 1024
const maxTranscript = 16 * 1024 * 1024

// Spec intentionally has no model, system prompt, history, or compaction fields.
// Env is the complete selected profile environment; nil inherits the caller's.
// Create must be explicit; missing/corrupt existing sessions fail closed.
type Spec struct {
	Binary, CWD, SessionFile, Extension string
	AgentDir                            string
	// Skills are absolute skill paths, passed as repeated --skill arguments.
	Skills     []string
	ExpectedID string
	// Mode selects extension inheritance and the macOS process policy.
	Mode NativeProfileMode
	// NoSession runs an ephemeral startup probe: no Session file is opened.
	NoSession bool
	// Launch wraps argv for an explicitly selected supervisor; nil is direct CLI.
	Launch       func(binary string, args []string) (string, []string)
	startProcess func(*exec.Cmd) error
	requestStop  func()
	Env          []string
	Create       bool
}

type Record map[string]json.RawMessage

type openDiagnostic struct {
	stage string
	err   error
}

func (e *openDiagnostic) Error() string {
	if e.err == nil {
		return e.stage
	}
	return e.stage + ": " + e.err.Error()
}

func (e *openDiagnostic) Unwrap() error { return e.err }

func withOpenDiagnostic(stage string, err error) error {
	return &openDiagnostic{stage: stage, err: err}
}

func openDiagnosticStage(err error) string {
	var diagnostic *openDiagnostic
	if errors.As(err, &diagnostic) && diagnostic.stage != "" {
		return diagnostic.stage
	}
	return "unknown"
}

func (r Record) String(key string) string {
	var s string
	_ = json.Unmarshal(r[key], &s)
	return s
}

func (r Record) Bool(key string) bool {
	var b bool
	_ = json.Unmarshal(r[key], &b)
	return b
}

type Client struct {
	cmd         *exec.Cmd
	requestStop func()
	stdin       io.WriteCloser
	lock        *os.File
	mu          sync.Mutex
	writeMu     sync.Mutex
	records     []Record
	bytes       int
	sequence    int
	err         error
	changed     chan struct{}
	done        chan struct{}
	closeOnce   sync.Once
}

// Open locks the canonical reference among GroupBot transports, starts Pi,
// and checks its actual session reference. Native terminals do NOT honor this
// advisory lock; product callers use GroupBot-owned files, never active terminal
// Sessions. The lock name is retained for compatibility with the original probes.
func Open(ctx context.Context, spec Spec) (*Client, error) {
	if !filepath.IsAbs(spec.SessionFile) || !filepath.IsAbs(spec.CWD) || !filepath.IsAbs(spec.Extension) {
		return nil, withOpenDiagnostic("open_paths", errors.New("absolute cwd, session and extension required"))
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(spec.SessionFile))
	if err != nil {
		return nil, withOpenDiagnostic("open_session_parent", err)
	}
	spec.SessionFile = filepath.Join(parent, filepath.Base(spec.SessionFile))
	lock, err := os.OpenFile(spec.SessionFile+".groupbot-probe.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, withOpenDiagnostic("open_session_lock", err)
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, withOpenDiagnostic("open_session_lock_busy", errors.New("session already owned by another harness"))
	}
	var header struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		Version int    `json:"version"`
		CWD     string `json:"cwd"`
	}
	info, statErr := os.Lstat(spec.SessionFile)
	if spec.Create {
		if !errors.Is(statErr, os.ErrNotExist) {
			lock.Close()
			return nil, withOpenDiagnostic("open_session_reference", errors.New("new session requires an absent reference"))
		}
	} else {
		if statErr != nil || !info.Mode().IsRegular() {
			lock.Close()
			return nil, withOpenDiagnostic("open_session_reference", errors.New("session degraded: missing or non-regular reference"))
		}
		f, e := os.Open(spec.SessionFile)
		if e != nil {
			lock.Close()
			return nil, withOpenDiagnostic("open_session_reference", e)
		}
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 4096), MaxFrame)
		valid := scanner.Scan() && json.Unmarshal(scanner.Bytes(), &header) == nil && header.Type == "session" && header.ID != "" && header.Version == 3 && filepath.Clean(header.CWD) == filepath.Clean(spec.CWD)
		// Reject torn or malformed records rather than accepting Pi's tolerant repair.
		for scanner.Scan() {
			var entry Record
			if json.Unmarshal(scanner.Bytes(), &entry) != nil || entry.String("type") == "" {
				valid = false
			}
		}
		valid = valid && scanner.Err() == nil && (spec.ExpectedID == "" || spec.ExpectedID == header.ID)
		f.Close()
		if !valid {
			lock.Close()
			return nil, withOpenDiagnostic("open_session_reference", errors.New("session degraded: invalid format or cwd; no automatic rebuild"))
		}
	}
	args := nativeArgs(spec)
	binary := spec.Binary
	if spec.Launch != nil {
		binary, args = spec.Launch(binary, args)
	}
	cmd := exec.Command(binary, args...)
	cmd.Dir, cmd.Env = spec.CWD, spec.Env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// Diagnostics are deliberately not exposed: native extensions may log secrets.
	cmd.Stderr = io.Discard
	// os/exec copies non-file stderr; a descendant can inherit that pipe too.
	cmd.WaitDelay = 100 * time.Millisecond
	// Own the pipe lifetime: an escaped descendant can inherit stdout after
	// the direct child exits. Never wait for EOF before reaping that child.
	stdout, output, err := os.Pipe()
	if err != nil {
		lock.Close()
		return nil, withOpenDiagnostic("open_io", err)
	}
	cmd.Stdout = output
	stdin, err := cmd.StdinPipe()
	if err != nil {
		output.Close()
		stdout.Close()
		lock.Close()
		return nil, withOpenDiagnostic("open_io", err)
	}
	if spec.startProcess != nil {
		err = spec.startProcess(cmd)
	} else {
		err = cmd.Start()
	}
	if err != nil {
		output.Close()
		stdin.Close()
		stdout.Close()
		lock.Close()
		stage := "open_process_start"
		if spec.startProcess != nil {
			stage = "open_supervisor_start"
		}
		return nil, withOpenDiagnostic(stage, err)
	}
	output.Close()
	c := &Client{cmd: cmd, requestStop: spec.requestStop, stdin: stdin, lock: lock, changed: make(chan struct{}), done: make(chan struct{})}
	readDone := make(chan error, 1)
	go func() { readDone <- c.read(stdout) }()
	go c.reap(stdout, readDone)
	state, err := c.Call(ctx, "get_state", nil)
	if err != nil {
		c.Close()
		return nil, withOpenDiagnostic("open_rpc_state", err)
	}
	var actual struct {
		SessionFile string `json:"sessionFile"`
		SessionID   string `json:"sessionId"`
	}
	if err = json.Unmarshal(state["data"], &actual); err != nil {
		c.Close()
		return nil, withOpenDiagnostic("open_rpc_state", err)
	}
	if !validSessionState(spec.SessionFile, actual.SessionFile, header.ID, actual.SessionID, spec.Create) {
		c.Close()
		return nil, withOpenDiagnostic("open_session_identity", errors.New("session degraded: native reference changed"))
	}
	return c, nil
}

func (c *Client) signal() { close(c.changed); c.changed = make(chan struct{}) }

func (c *Client) read(stdout io.Reader) error {
	scanner := bufio.NewScanner(stdout) // ScanLines splits LF/CRLF, not U+2028/2029.
	scanner.Buffer(make([]byte, 4096), MaxFrame)
	var readErr error
	for scanner.Scan() {
		var r Record
		if json.Unmarshal(scanner.Bytes(), &r) != nil || r.String("type") == "" {
			readErr = errors.New("invalid RPC record")
			break
		}
		c.mu.Lock()
		c.bytes += len(scanner.Bytes())
		if c.bytes > maxTranscript {
			c.mu.Unlock()
			readErr = errors.New("native transcript limit")
			break
		}
		c.records = append(c.records, r)
		c.signal()
		c.mu.Unlock()
	}
	if readErr == nil {
		readErr = scanner.Err()
	}
	if readErr != nil && !errors.Is(readErr, os.ErrClosed) {
		c.Kill()
	}
	return readErr
}

func (c *Client) reap(stdout *os.File, readDone <-chan error) {
	waitErr := c.cmd.Wait()
	var readErr error
	select {
	case readErr = <-readDone:
	case <-time.After(100 * time.Millisecond):
		// Permit buffered final records to drain, but don't trust inherited
		// stdout as a process-liveness signal. Remaining delivery is unknown.
		_ = stdout.Close()
		readErr = errors.Join(errors.New("stdout remained open after child exit"), <-readDone)
	}
	_ = stdout.Close()
	c.mu.Lock()
	c.err = errors.Join(errors.New("RPC process exited; unresolved delivery is unknown"), readErr, waitErr)
	c.signal()
	c.mu.Unlock()
	close(c.done)
}

// Mark must precede submission, so an immediate event cannot be missed.
func (c *Client) Mark() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.records)
}

func (c *Client) Records() []Record {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Record(nil), c.records...)
}

func (c *Client) Wait(ctx context.Context, after int, matches func(Record) bool) (Record, error) {
	for {
		c.mu.Lock()
		for after < len(c.records) {
			r := c.records[after]
			after++
			if matches(r) {
				c.mu.Unlock()
				return r, nil
			}
		}
		err, changed := c.err, c.changed
		c.mu.Unlock()
		if err != nil {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		}
	}
}

// Send does not retry. A timeout/partial write cannot prove non-delivery.
func (c *Client) Send(ctx context.Context, value map[string]any) error {
	body, err := json.Marshal(value)
	if err != nil || len(body)+1 > MaxFrame {
		return errors.New("invalid or oversized RPC command")
	}
	result := make(chan error, 1)
	go func() {
		c.writeMu.Lock()
		defer c.writeMu.Unlock()
		if ctx.Err() != nil {
			result <- ctx.Err()
			return
		}
		_, err := c.stdin.Write(append(body, '\n'))
		result <- err
	}()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		// Closing the pipe unblocks a writer if the child stopped reading.
		_ = c.stdin.Close()
		return ctx.Err()
	}
}

func (c *Client) Call(ctx context.Context, kind string, fields map[string]any) (Record, error) {
	c.mu.Lock()
	c.sequence++
	id := fmt.Sprintf("probe-%d", c.sequence)
	c.mu.Unlock()
	value := map[string]any{"id": id, "type": kind}
	for k, v := range fields {
		if k != "id" && k != "type" {
			value[k] = v
		}
	}
	mark := c.Mark()
	if err := c.Send(ctx, value); err != nil {
		return nil, err
	}
	r, err := c.Wait(ctx, mark, func(r Record) bool { return r.String("type") == "response" && r.String("id") == id })
	if err == nil && (r.String("command") != kind || !r.Bool("success")) {
		err = fmt.Errorf("RPC %s rejected (raw error withheld)", kind)
	}
	return r, err
}

// Cancel clears pending messages first: Pi abort alone can continue queued work.
func (c *Client) Cancel(ctx context.Context) error {
	if _, err := c.Call(ctx, "clear_queue", nil); err != nil {
		return err
	}
	_, err := c.Call(ctx, "abort", nil)
	return err
}

func (c *Client) Kill() {
	if c.requestStop != nil {
		c.requestStop()
		return
	}
	_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
}

func (c *Client) Close() {
	c.closeOnce.Do(func() {
		_ = c.stdin.Close()
		if c.requestStop != nil {
			c.requestStop()
			select {
			case <-c.done:
			case <-time.After(3 * time.Second):
				_ = c.cmd.Process.Kill()
				<-c.done
			}
			_ = c.lock.Close()
			return
		}
		_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-c.done:
		case <-time.After(2 * time.Second):
		}
		// Best effort for this process group only. Not proof detached children
		// stopped, nor authorization to release shared resources.
		c.Kill()
		<-c.done
		_ = c.lock.Close()
	})
}

// Done means only the direct transport child exited, not its descendant cgroup.
func (c *Client) Done() <-chan struct{} { return c.done }

// Next consumes an ordered record without exposing transport internals.
func (c *Client) Next(ctx context.Context, cursor *int) (Record, error) {
	r, err := c.Wait(ctx, *cursor, func(Record) bool { return true })
	if err == nil {
		*cursor++
	}
	return r, err
}
