package pi

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// A dedicated waiter owns one process. The control pipe also closes on server
// death. Only the waiter's explicit reap receipt releases a Session.
type supervisor struct {
	control *os.File
	receipt *os.File
	// denyFork applies the seatbelt single-process policy. It is opt-in because
	// it also blocks the Pi launcher shim: a Volta, nvm, Homebrew or wrapper
	// entry resolves its own path by forking, so Pi dies before the handshake.
	denyFork bool
}

func newSupervisor(_ []string) *supervisor { return &supervisor{} }

func (s *supervisor) configure(spec *Spec, seconds int) {
	s.denyFork = spec.Mode.DenyChildProcesses
	spec.startProcess = func(cmd *exec.Cmd) error {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		control, stop, err := os.Pipe()
		if err != nil {
			return err
		}
		defer control.Close()
		status, report, err := os.Pipe()
		if err != nil {
			stop.Close()
			return err
		}
		defer report.Close()
		policy := "1"
		if !s.denyFork {
			policy = "0"
		}
		cmd.Path = self
		cmd.Args = append([]string{self, GuardCommand, strconv.Itoa(seconds), policy}, cmd.Args...)
		cmd.ExtraFiles = []*os.File{control, report}
		if err = cmd.Start(); err != nil {
			status.Close()
			stop.Close()
			return err
		}
		s.control, s.receipt = stop, status
		return nil
	}
	spec.requestStop = s.requestStop
}

func (s *supervisor) requestStop() {
	if s.control != nil {
		_ = s.control.Close()
	}
}
func (s *supervisor) pin(ctx context.Context) error {
	if s.receipt == nil {
		return errors.New("missing supervisor receipt")
	}
	if err := s.receipt.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		return err
	}
	var b [1]byte
	if _, err := io.ReadFull(s.receipt, b[:]); err != nil || b[0] != 'R' {
		return errors.New("supervisor did not start Pi")
	}
	return ctx.Err()
}
func (s *supervisor) stop() bool {
	if s.control == nil {
		return true
	}
	s.requestStop()
	if err := s.receipt.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return false
	}
	// An early RPC failure can precede pin. Consume the optional ready byte.
	var b [1]byte
	for range 2 {
		if _, err := io.ReadFull(s.receipt, b[:]); err != nil {
			return false
		}
		if b[0] == 'S' {
			return true
		}
		if b[0] != 'R' {
			return false
		}
	}
	return false
}
func (s *supervisor) close() {
	s.requestStop()
	if s.receipt != nil {
		_ = s.receipt.Close()
	}
}

// seatbeltPolicy returns the sandbox profile for one supervised run. The strict
// variant denies child processes; the permissive one keeps the default allow
// rule so a launcher shim can resolve itself.
func seatbeltPolicy(denyFork bool) string {
	if denyFork {
		return "(version 1)(allow default)(deny process-fork)"
	}
	return "(version 1)(allow default)"
}

// GuardCommand is internal to the local executable and its test harness.
const GuardCommand = "internal-macos-pi-waiter"

func RunGuard(args []string) error {
	// args: <seconds> <denyFork 0|1> <absolute pi path> [pi args...]
	if len(args) < 3 || !filepath.IsAbs(args[2]) {
		return errors.New("invalid native guard arguments")
	}
	seconds, err := strconv.Atoi(args[0])
	if err != nil || seconds < 5 || seconds > 3600 {
		return errors.New("invalid native deadline")
	}
	denyFork, err := strconv.ParseBool(args[1])
	if err != nil {
		return errors.New("invalid native process policy")
	}
	control := os.NewFile(3, "groupbot-control")
	report := os.NewFile(4, "groupbot-receipt")
	if control == nil || report == nil {
		return errors.New("native guard pipes required")
	}
	defer control.Close()
	defer report.Close()
	for _, f := range []*os.File{control, report} {
		info, err := f.Stat()
		if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
			return errors.New("invalid native guard pipe")
		}
		syscall.CloseOnExec(int(f.Fd()))
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(seconds)*time.Second)
	defer cancel()
	go func() {
		var b [1]byte
		_, _ = control.Read(b[:])
		cancel()
	}()
	cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", append([]string{"-p", seatbeltPolicy(denyFork)}, args[2:]...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err = cmd.Start(); err != nil {
		_, _ = report.Write([]byte{'S'})
		return err
	}
	if _, err = report.Write([]byte{'R'}); err != nil {
		cancel()
	}
	err = cmd.Wait()
	if cmd.ProcessState != nil {
		_, _ = report.Write([]byte{'S'})
	}
	return err
}
