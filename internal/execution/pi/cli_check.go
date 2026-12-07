//go:build linux || darwin || windows

package pi

import (
	"context"
	"os"
	"path/filepath"
)

// CheckCLI proves that this Profile can actually start native chat: it launches
// Pi with the same supervisor, working directory, agent directory and extension
// set as a real run, then waits for the RPC handshake. It opens no Session,
// sends no prompt and passes no Run credential.
//
// This replaces a `--version` probe, which passed for Profiles that Pi could
// never serve: a spawning extension or stdio MCP server aborts Pi at load time
// under the macOS single-process supervisor, after the version check succeeded.
// Only fixed diagnostic codes leave this function.
func (p ChatPort) CheckCLI(ctx context.Context, spec ChatSpec) string {
	if _, code := cliPaths(spec); code != "" {
		return code
	}
	if !existingPath(p.Extension, false, false) {
		return "native_configuration_unavailable"
	}
	env := spec.Env
	if env == nil {
		env = p.Env
	}
	if env == nil {
		env = os.Environ()
	}
	err := Probe(ctx, Spec{
		Binary:            spec.Binary,
		CWD:               spec.CWD,
		AgentDir:          spec.AgentDir,
		Extension:         p.Extension,
		InheritExtensions: spec.InheritExtensions,
		Env:               env,
	})
	if err == nil {
		return ""
	}
	switch openDiagnosticStage(err) {
	case "probe_paths":
		return "native_configuration_unavailable"
	case "probe_timeout":
		return "native_cli_check_timeout"
	case "probe_start", "probe_supervisor":
		return "native_cli_start_failed"
	default:
		// Pi started but never answered the handshake: the extension set,
		// package install or MCP server aborted startup.
		return "native_cli_startup_failed"
	}
}

// cliPaths validates the Profile references shared by the check and a real run.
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
