//go:build linux

package pirpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A test-only wrapper. This is process containment, NOT an OS sandbox, a
// production supervisor, or permission to release shared workspace resources.
func supervisedFixture(t *testing.T, seconds int) (Spec, *providerFixture, string) {
	t.Helper()
	if os.Getenv("GROUPBOT_PI_SYSTEMD_PROBE") != "1" {
		t.Skip("requires explicit opt-in and a working user systemd manager")
	}
	spec, f, _ := fixture(t)
	unit := fmt.Sprintf("groupbot-phase0-%d.service", time.Now().UnixNano())
	args := []string{"systemd-run", "--user", "--quiet", "--pipe", "--wait", "--service-type=exec", "--unit=" + unit, "--working-directory=" + spec.CWD, "--property=KillMode=control-group", "--property=TimeoutStopSec=1s", fmt.Sprintf("--property=RuntimeMaxSec=%ds", seconds)}
	for _, value := range spec.Env {
		args = append(args, "--setenv="+value)
	}
	args = append(args, spec.Binary)
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
	}
	launcher := filepath.Join(filepath.Dir(spec.CWD), "supervised-pi")
	put(t, launcher, "#!/bin/sh\nexec "+strings.Join(quoted, " ")+" \"$@\"\n")
	if err := os.Chmod(launcher, 0700); err != nil {
		t.Fatal(err)
	}
	spec.Binary = launcher
	for _, key := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if v := os.Getenv(key); v != "" {
			spec.Env = append(spec.Env, key+"="+v)
		}
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "systemctl", "--user", "stop", unit).Run()
		_ = exec.CommandContext(ctx, "systemctl", "--user", "reset-failed", unit).Run()
	})
	return spec, f, unit
}

// Read only properties of our own transient test unit. Never dump environment,
// command lines, logs, credentials, or unrelated units.
func unitProperties(t *testing.T, unit string) map[string]string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	body, err := exec.CommandContext(ctx, "systemctl", "--user", "show", unit, "--property=MainPID,ControlGroup,InvocationID,ActiveState,SubState,KillMode,RuntimeMaxUSec,Result").Output()
	if err != nil {
		t.Fatal("cannot observe our transient unit")
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			out[key] = value
		}
	}
	return out
}

// Absence, malformed data, permission errors and unobservable state are errors,
// NOT evidence of zero population. The caller must not release resources on err.
func parsePopulation(body []byte) (bool, error) {
	found, populated := false, false
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "populated" {
			continue
		}
		if found || len(fields) != 2 || (fields[1] != "0" && fields[1] != "1") {
			return false, errors.New("cgroup population unknown")
		}
		found, populated = true, fields[1] == "1"
	}
	if !found {
		return false, errors.New("cgroup population unknown")
	}
	return populated, nil
}

func readPopulation(group string) (bool, error) {
	// Only kernel-reported absolute paths below the live cgroup2 mount.
	if group == "/" || !filepath.IsAbs(group) || filepath.Clean(group) != group {
		return false, errors.New("invalid cgroup reference")
	}
	body, err := os.ReadFile(filepath.Join("/sys/fs/cgroup", group, "cgroup.events"))
	if err != nil {
		return false, err
	}
	return parsePopulation(body)
}

func TestCgroupPopulationUnknownIsNotEmpty(t *testing.T) {
	for _, input := range []string{"", "frozen 0\n", "populated -1", "populated", "populated 0 extra", "populated 0\npopulated 1"} {
		if _, err := parsePopulation([]byte(input)); err == nil {
			t.Fatalf("invalid population accepted: %q", input)
		}
	}
	for _, populated := range []bool{false, true} {
		value := 0
		if populated {
			value = 1
		}
		actual, err := parsePopulation([]byte(fmt.Sprintf("populated %d\nfrozen 0\n", value)))
		if err != nil || actual != populated {
			t.Fatal("invalid population interpretation")
		}
	}
	for _, path := range []string{"/", "relative", "/../escape", "/groupbot-phase0-missing-" + strconv.FormatInt(time.Now().UnixNano(), 10)} {
		if _, err := readPopulation(path); err == nil {
			t.Fatal("unobservable population accepted")
		}
	}
}

func nativeHeartbeat(t *testing.T, c *Client, cwd string, ignoreTerm bool) <-chan error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	command := "echo $$ > child.pid; while true; do echo tick >> heartbeat; sleep 0.03; done"
	if ignoreTerm {
		// A second process group prevents Pi's own bash-group abort from
		// accidentally proving systemd escalation. Still inside the unit cgroup.
		command = "setsid bash -c 'trap \"\" TERM HUP; " + command + "' </dev/null >/dev/null 2>&1 & wait"
	}
	done := make(chan error, 1)
	go func() { _, err := c.Call(ctx, "bash", map[string]any{"command": command}); done <- err }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		body, _ := os.ReadFile(filepath.Join(cwd, "child.pid"))
		pid, err := strconv.Atoi(strings.TrimSpace(string(body)))
		if err == nil && pid > 1 {
			// Bind fallback cleanup to this fixture process incarnation, not a
			// potentially recycled PID. cgroup stop is an independent fallback.
			identity := processStart(pid)
			if identity == "" {
				t.Fatal("fixture shell identity unavailable")
			}
			t.Cleanup(func() {
				if processStart(pid) == identity {
					if pgid, err := syscall.Getpgid(pid); err == nil && pgid == pid {
						_ = syscall.Kill(-pid, syscall.SIGKILL)
					}
				}
			})
			return done
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("native heartbeat shell did not start")
	return done
}

func processStart(pid int) string {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return ""
	}
	i := strings.LastIndexByte(string(stat), ')')
	if i < 0 {
		return ""
	}
	fields := strings.Fields(string(stat[i+1:]))
	if len(fields) < 20 {
		return ""
	}
	return fields[19] // /proc stat field 22: starttime since boot
}

func requireStoppedGroup(t *testing.T, group, cwd string) {
	t.Helper()
	// The known group may be removed after collection. Missing alone is NOT an
	// empty observation; here only accept removal after verifying the fixture's
	// actual shell cannot execute and its heartbeat has stopped.
	populated, err := readPopulation(group)
	if (err != nil && !os.IsNotExist(err)) || (err == nil && populated) {
		t.Fatal("cgroup still populated or unobservable")
	}
	requireStoppedShell(t, cwd)
}

func requireStoppedShell(t *testing.T, cwd string) {
	t.Helper()
	pidBody, err := os.ReadFile(filepath.Join(cwd, "child.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidBody)))
	if err != nil {
		t.Fatal(err)
	}
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err == nil {
		i := strings.LastIndexByte(string(stat), ')')
		if i < 0 || len(stat) <= i+2 || (stat[i+2] != 'Z' && stat[i+2] != 'X') {
			t.Fatal("fixture shell still able to execute")
		}
	} else if !os.IsNotExist(err) {
		t.Fatal("fixture shell status unknown")
	}
	before, err := os.ReadFile(filepath.Join(cwd, "heartbeat"))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	after, err := os.ReadFile(filepath.Join(cwd, "heartbeat"))
	if err != nil || len(before) != len(after) {
		t.Fatal("heartbeat still active")
	}
}

func TestNativeSystemdSupervisorLossAndDeadline(t *testing.T) {
	spec, f, unit := supervisedFixture(t, 6)
	c := start(t, spec)
	done := nativeHeartbeat(t, c, spec.CWD, true)
	properties := unitProperties(t, unit)
	pid, err := strconv.Atoi(properties["MainPID"])
	if err != nil || pid <= 1 || properties["InvocationID"] == "" || properties["KillMode"] != "control-group" || properties["RuntimeMaxUSec"] != "6s" {
		t.Fatal("supervision properties not active")
	}
	group := properties["ControlGroup"]
	if populated, err := readPopulation(group); err != nil || !populated {
		t.Fatal("live group unobservable")
	}
	// Freeze native Pi so a closed pipe cannot cause voluntary shutdown and
	// masquerade as a runtime-deadline pass. Only our fixture MainPID is frozen.
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	// Kill only the transport/waiter, not Pi in its separately managed cgroup.
	c.Kill()
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatal("expected independent Pi MainPID still present")
	}
	if populated, err := readPopulation(group); err != nil || !populated {
		t.Fatal("waiter death incorrectly implied empty group")
	}
	// Transport exit must be bounded separately from native process cleanup.
	select {
	case <-c.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("inherited stdout/stderr hid transport exit")
	}
	if err := <-done; err == nil {
		t.Fatal("interrupted shell claimed success")
	}
	if populated, err := readPopulation(group); err != nil || !populated {
		t.Fatal("expected live group after transport exit")
	}
	// The independent manager deadline, not Client.Close, owns this cleanup.
	deadline := time.Now().Add(10 * time.Second)
	for {
		populated, err := readPopulation(group)
		if os.IsNotExist(err) || (err == nil && !populated) {
			break
		}
		if err != nil || time.Now().After(deadline) {
			t.Fatal("runtime deadline did not stop known group; state unknown")
		}
		time.Sleep(20 * time.Millisecond)
	}
	requireStoppedGroup(t, group, spec.CWD)
	if unitProperties(t, unit)["Result"] != "timeout" {
		t.Fatal("service did not actually hit runtime timeout")
	}
	if f.count() != 0 {
		t.Fatal("supervision probe called a model")
	}
	t.Log("frozen Pi + killed systemd-run waiter leaves cgroup live after bounded RPC exit: no resource release; independently enforced 6s RuntimeMaxSec + 1s stop timeout stops TERM-ignoring shell, systemd Result=timeout; no model request; not an OS sandbox")
}

func TestNativeSystemdExplicitStop(t *testing.T) {
	spec, f, unit := supervisedFixture(t, 30)
	c := start(t, spec)
	done := nativeHeartbeat(t, c, spec.CWD, true)
	group := unitProperties(t, unit)["ControlGroup"]
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "systemctl", "--user", "stop", unit).Run(); err != nil {
		t.Fatal("supervised stop failed; resource remains unknown")
	}
	select {
	case <-c.Done():
	case <-ctx.Done():
		t.Fatal("RPC did not exit after service stop")
	}
	if err := <-done; err == nil {
		t.Fatal("stopped shell falsely completed")
	}
	requireStoppedGroup(t, group, spec.CWD)
	if f.count() != 0 {
		t.Fatal("supervision probe called a model")
	}
	t.Log("explicit systemd stop escalates TERM-ignoring detached shell; verified known cgroup, shell state and stopped heartbeat; no model request; no production resource-release claim")
}

func TestNativeAbortDoesNotCancelDirectRPCBash(t *testing.T) {
	spec, f, _ := fixture(t)
	c := start(t, spec)
	done := nativeHeartbeat(t, c, spec.CWD, false)
	// Agent abort and direct RPC bash have independent cancellation domains.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(spec.CWD, "heartbeat"))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	after, err := os.ReadFile(filepath.Join(spec.CWD, "heartbeat"))
	if err != nil || len(after) <= len(before) {
		t.Fatal("expected direct RPC bash to outlive agent abort; re-audit native semantics")
	}
	select {
	case <-done:
		t.Fatal("agent abort ended direct RPC bash unexpectedly")
	default:
	}
	call(t, c, "abort_bash", nil)
	if err := <-done; err != nil {
		t.Fatal("native bash cancelled result missing")
	}
	cancelled := false
	for _, r := range c.Records() {
		if r.String("type") == "response" && r.String("command") == "bash" {
			var result Record
			if json.Unmarshal(r["data"], &result) == nil && result.Bool("cancelled") {
				cancelled = true
			}
		}
	}
	if !cancelled {
		t.Fatal("bash result did not confirm cancellation")
	}
	requireStoppedShell(t, spec.CWD)
	if f.count() != 0 {
		t.Fatal("abort probe called model")
	}
	t.Log("CAPABILITY BOUNDARY: clear_queue+abort leaves direct RPC bash heartbeat running; abort_bash plus command result and actual shell check required; agent idle is not all-processes idle")
}

func TestNativeUnavailableSupervisorFailsClosed(t *testing.T) {
	spec, f, _ := supervisedFixture(t, 30)
	// Only this launcher gets an inaccessible bus. Never stop/change the user's
	// manager; a failed supervisor must not fall back to an unsupervised Pi.
	filtered := spec.Env[:0]
	for _, entry := range spec.Env {
		if !strings.HasPrefix(entry, "DBUS_SESSION_BUS_ADDRESS=") && !strings.HasPrefix(entry, "XDG_RUNTIME_DIR=") {
			filtered = append(filtered, entry)
		}
	}
	spec.Env = append(filtered, "XDG_RUNTIME_DIR="+filepath.Dir(spec.SessionFile), "DBUS_SESSION_BUS_ADDRESS=unix:path="+filepath.Join(filepath.Dir(spec.SessionFile), "missing-bus"))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := Open(ctx, spec)
	if err == nil {
		c.Close()
		t.Fatal("unavailable supervisor accepted")
	}
	if _, err := os.Stat(spec.SessionFile); !os.IsNotExist(err) || f.count() != 0 {
		t.Fatal("failed supervisor launched native work")
	}
	t.Log("missing private test bus rejects supervised startup; no fallback, native session or model request; actual user manager unchanged")
}
