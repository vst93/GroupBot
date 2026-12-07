package pi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// probeTimeout bounds a startup probe, including first-run package installation.
const probeTimeout = 20 * time.Second

// Probe starts Pi exactly as a chat would, minus the Session, and waits for one
// RPC response. It proves the CLI, the working directory, the agent directory
// and the extension set all survive startup under the active supervisor.
//
// A `--version` check is not sufficient: on macOS the supervisor denies child
// processes, so a Profile extension, package install or stdio MCP server that
// spawns during load aborts Pi after the version check passed and before the
// first RPC command is answered. Only fixed stage codes leave this function.
func Probe(ctx context.Context, spec Spec) error {
	if !existingPath(spec.Binary, false, true) {
		return withOpenDiagnostic("probe_paths", errors.New("Pi CLI is missing or not executable"))
	}
	if !existingPath(spec.CWD, true, false) {
		return withOpenDiagnostic("probe_paths", errors.New("working directory is missing"))
	}
	if !existingPath(spec.Extension, false, false) {
		return withOpenDiagnostic("probe_paths", errors.New("product extension is missing"))
	}
	if spec.AgentDir != "" && !existingPath(spec.AgentDir, true, false) {
		return withOpenDiagnostic("probe_paths", errors.New("agent directory is missing"))
	}
	cwd, err := filepath.EvalSymlinks(spec.CWD)
	if err != nil {
		return withOpenDiagnostic("probe_paths", err)
	}
	spec.CWD, spec.NoSession = cwd, true
	// Startup can legitimately include package installation on a first run, so
	// the probe budget is larger than a steady-state start. The supervisor owns
	// an independent deadline; the caller's context is the reporting boundary.
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	s := newSupervisor(spec.Env)
	defer s.close()
	s.configure(&spec, int(probeTimeout/time.Second))
	return handshake(ctx, spec)
}

// handshake runs the supervised Spec and waits for the first RPC response.
// Probe owns path validation; a caller must not reach this without it.
func handshake(ctx context.Context, spec Spec) error {
	args := nativeArgs(spec)
	binary := spec.Binary
	if spec.Launch != nil {
		binary, args = spec.Launch(binary, args)
	}
	cmd := exec.Command(binary, args...)
	cmd.Dir, cmd.Env = spec.CWD, spec.Env
	// Diagnostics are deliberately withheld: native extensions may log secrets.
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 100 * time.Millisecond
	stdout, output, err := os.Pipe()
	if err != nil {
		return withOpenDiagnostic("probe_io", err)
	}
	defer stdout.Close()
	cmd.Stdout = output
	stdin, err := cmd.StdinPipe()
	if err != nil {
		output.Close()
		return withOpenDiagnostic("probe_io", err)
	}
	defer stdin.Close()
	if spec.startProcess != nil {
		err = spec.startProcess(cmd)
	} else {
		err = cmd.Start()
	}
	if err != nil {
		output.Close()
		stage := "probe_start"
		if spec.startProcess != nil {
			stage = "probe_supervisor"
		}
		return withOpenDiagnostic(stage, err)
	}
	output.Close()
	waitDone := make(chan struct{})
	go func() { defer close(waitDone); _ = cmd.Wait() }()
	defer func() {
		// Closing stdin is the portable stop signal; a supervisor also owns its
		// own deadline. Kill the group so a CLI that ignores EOF cannot outlive
		// the probe.
		_ = stdin.Close()
		if spec.requestStop != nil {
			spec.requestStop()
		}
		select {
		case <-waitDone:
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
		}
		<-waitDone
	}()
	// One bounded read: either Pi answers the handshake or it exited early.
	answered := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 4096), MaxFrame)
		for scanner.Scan() {
			var r Record
			if json.Unmarshal(scanner.Bytes(), &r) != nil {
				answered <- errors.New("invalid RPC record")
				return
			}
			if r.String("type") != "response" || r.String("id") != "probe-start" {
				continue
			}
			if !r.Bool("success") {
				answered <- errors.New("RPC handshake rejected")
				return
			}
			answered <- nil
			return
		}
		answered <- errors.New("Pi exited before answering the handshake")
	}()
	if _, err = io.WriteString(stdin, `{"id":"probe-start","type":"get_state"}`+"\n"); err != nil {
		return withOpenDiagnostic("probe_io", err)
	}
	select {
	case err = <-answered:
		if err != nil {
			return withOpenDiagnostic("probe_rpc", err)
		}
		return nil
	case <-ctx.Done():
		return withOpenDiagnostic("probe_timeout", ctx.Err())
	}
}
