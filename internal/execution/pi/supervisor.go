//go:build linux

package pi

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
)

// supervisor is process containment for trusted local chat, NOT an OS sandbox.
// A transient service owns the deadline even if GroupBot or its RPC waiter dies.
// We pin the kernel cgroup.events inode before any prompt and never equate a
// missing path/unit or waiter exit with evidence of resource release.
type supervisor struct {
	attempted bool
	unit      string
	env       []string
	events    *os.File
}

func newSupervisor(env []string) *supervisor {
	return &supervisor{unit: "groupbot-native-" + uuid.NewString() + ".service", env: env}
}

func (s *supervisor) configure(spec *Spec, seconds int) {
	spec.Launch = s.launch(spec.CWD, seconds)
}

func (s *supervisor) launch(cwd string, seconds int) func(string, []string) (string, []string) {
	return func(binary string, args []string) (string, []string) {
		s.attempted = true
		command := []string{"--user", "--quiet", "--pipe", "--wait", "--service-type=exec", "--unit=" + s.unit, "--working-directory=" + cwd, "--property=KillMode=control-group", "--property=TimeoutStopSec=2s", "--property=RuntimeMaxSec=" + strconv.Itoa(seconds) + "s"}
		// Values (possibly credentials) are inherited by systemd-run from its own
		// environment; never put them in argv, logs, database or diagnostics.
		for _, item := range s.env {
			key, _, ok := strings.Cut(item, "=")
			if ok {
				command = append(command, "--setenv="+key)
			}
		}
		command = append(command, "--", binary)
		command = append(command, args...)
		return "systemd-run", command
	}
}

func (s *supervisor) pin(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "systemctl", "--user", "show", s.unit, "--property=ControlGroup,KillMode,ActiveState")
	cmd.Env = s.env
	body, err := cmd.Output()
	if err != nil {
		return errors.New("native supervisor unobservable")
	}
	props := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok {
			props[k] = v
		}
	}
	group := props["ControlGroup"]
	if props["KillMode"] != "control-group" || props["ActiveState"] != "active" || !filepath.IsAbs(group) || filepath.Clean(group) != group || group == "/" {
		return errors.New("native supervisor identity unavailable")
	}
	f, err := os.Open(filepath.Join("/sys/fs/cgroup", group, "cgroup.events"))
	if err != nil {
		return errors.New("native cgroup unobservable")
	}
	s.events = f
	empty, err := s.empty()
	if err != nil || empty {
		return errors.New("native cgroup is not observably live")
	}
	return nil
}

func (s *supervisor) empty() (bool, error) {
	if s.events == nil {
		return false, errors.New("native cgroup was not pinned")
	}
	if _, err := s.events.Seek(0, 0); err != nil {
		if errors.Is(err, syscall.ENODEV) {
			return true, nil
		}
		return false, err
	}
	body, err := io.ReadAll(io.LimitReader(s.events, 4096))
	// This is a held descriptor for the previously live kernel cgroup, NOT a
	// pathname lookup. kernfs returns ENODEV after its cgroup was removed; Linux
	// refuses removal while it has resident processes. Escapes by trusted code
	// into another cgroup are outside this containment boundary.
	if errors.Is(err, syscall.ENODEV) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	found, value := false, false
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "populated" {
			continue
		}
		if found || len(fields) != 2 || (fields[1] != "0" && fields[1] != "1") {
			return false, errors.New("invalid cgroup population")
		}
		found, value = true, fields[1] == "0"
	}
	if !found {
		return false, errors.New("missing cgroup population")
	}
	return value, nil
}

func (s *supervisor) stop() bool {
	if !s.attempted {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemctl", "--user", "stop", s.unit)
	cmd.Env = s.env
	_ = cmd.Run() // Success/absence alone is NOT the resource-release condition.
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		empty, err := s.empty()
		if err == nil && empty {
			return true
		}
		if err != nil {
			return false
		}
		select {
		case <-deadline.C:
			return false
		case <-ticker.C:
		}
	}
}
func (s *supervisor) close() {
	if s.events != nil {
		_ = s.events.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemctl", "--user", "reset-failed", s.unit)
	cmd.Env = s.env
	_ = cmd.Run()
}
