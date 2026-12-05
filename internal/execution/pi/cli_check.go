//go:build linux || darwin || windows

package pi

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var versionLine = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$`)

// CheckCLI runs Pi's version command with the chat supervisor. It does not
// open RPC, load the GroupBot extension, or pass a Session or Run credential.
// Only fixed diagnostic codes leave this function.
func (p ChatPort) CheckCLI(ctx context.Context, spec ChatSpec) string {
	cwd, code := cliPaths(spec)
	if code != "" {
		return code
	}
	var err error
	env := spec.Env
	if env == nil {
		env = p.Env
	}
	if env == nil {
		env = os.Environ()
	}
	s := newSupervisor(env)
	defer s.close()
	const seconds = 8
	launch := Spec{CWD: cwd}
	s.configure(&launch, seconds)
	args := []string{"--version"}
	if spec.AgentDir != "" {
		args = append(args, "--agent-dir", spec.AgentDir)
	}
	binary := spec.Binary
	if launch.Launch != nil {
		binary, args = launch.Launch(binary, args)
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return "native_cli_check_timeout"
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir, cmd.Env = cwd, env
	var output versionOutput
	cmd.Stdout, cmd.Stderr = &output, io.Discard
	cmd.WaitDelay = time.Second
	if launch.requestStop != nil {
		cmd.Cancel = func() error { launch.requestStop(); return nil }
	}
	if launch.startProcess == nil {
		err = cmd.Run()
	} else if err = launch.startProcess(cmd); err == nil {
		err = cmd.Wait()
	}
	if err != nil {
		// The supervisor owns an independent deadline on Unix. Stop explicitly
		// too, in case cancellation ended the waiter before the CLI exited.
		s.stop()
		if ctx.Err() != nil {
			return "native_cli_check_timeout"
		}
		return "native_cli_start_failed"
	}
	if output.full || !versionLine.MatchString(strings.TrimSpace(string(output.data[:output.n]))) {
		return "native_cli_version_invalid"
	}
	return ""
}

func cliPaths(spec ChatSpec) (cwd, code string) {
	if !existingPath(spec.Binary, false, true) {
		return "", "native_cli_path_unavailable"
	}
	if !existingPath(spec.CWD, true, false) {
		return "", "native_cwd_unavailable"
	}
	cwd, err := filepath.EvalSymlinks(spec.CWD)
	if err != nil {
		return "", "native_cwd_unavailable"
	}
	if spec.AgentDir != "" && !existingPath(spec.AgentDir, true, false) {
		return "", "native_agent_dir_unavailable"
	}
	return cwd, ""
}

func chatOpenFailure(err error) (code, stage string) {
	stage = openDiagnosticStage(err)
	switch stage {
	case "open_process_start", "open_rpc_state":
		return "native_cli_start_failed", stage
	case "open_supervisor_start":
		return "native_supervision_unavailable", stage
	default:
		return "native_open_failed", stage
	}
}

type versionOutput struct {
	data [256]byte
	n    int
	full bool
}

func (v *versionOutput) Write(p []byte) (int, error) {
	copied := copy(v.data[v.n:], p)
	v.n += copied
	v.full = v.full || copied < len(p)
	return len(p), nil
}
