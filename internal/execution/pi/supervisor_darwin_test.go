package pi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == GuardCommand {
		if err := RunGuard(os.Args[2:]); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// A shell builtin writes its own PID. The sleep is an exec in that PID, so
// the parent can independently verify that the observed process has exited.
func TestDarwinGuardReapsOnDeadlineOrControlClose(t *testing.T) {
	for _, mode := range []string{"deadline", "control-close"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			pidFile := filepath.Join(dir, "pid")
			s := newSupervisor(nil)
			defer s.close()
			spec := Spec{}
			s.configure(&spec, 5)
			cmd := exec.Command("/bin/sh", "-c", `echo $$ > "$1"; exec /bin/sleep 30`, "sh", pidFile)
			if err := spec.startProcess(cmd); err != nil {
				t.Fatal(err)
			}
			defer func() { s.requestStop(); _ = cmd.Wait() }()
			if err := s.pin(t.Context()); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(2 * time.Second)
			pid := 0
			for time.Now().Before(deadline) {
				data, err := os.ReadFile(pidFile)
				if err == nil {
					_, _ = fmt.Sscan(string(data), &pid)
					if pid > 1 {
						break
					}
				}
				time.Sleep(10 * time.Millisecond)
			}
			if pid <= 1 {
				t.Fatal("fixture did not start")
			}
			if mode == "deadline" {
				var b [1]byte
				if err := s.receipt.SetReadDeadline(time.Now().Add(7 * time.Second)); err != nil {
					t.Fatal(err)
				}
				if _, err := io.ReadFull(s.receipt, b[:]); err != nil || b[0] != 'S' {
					t.Fatal("deadline did not produce reap receipt", err)
				}
			} else if !s.stop() {
				t.Fatal("controller closure did not stop child")
			}
			if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
				t.Fatalf("pid still present after reap: %v", err)
			}
		})
	}
}

func TestDarwinGuardPreventsChildProcess(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "child")
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node required for Pi subprocess fixture")
	}
	// spawnSync uses libuv's native process creation path on this host.
	spec := Spec{Mode: NativeProfileMode{DenyChildProcesses: true}}
	s := newSupervisor(nil)
	defer s.close()
	s.configure(&spec, 10)
	cmd := exec.Command(node, "-e", `const r=require('node:child_process').spawnSync('/usr/bin/touch',[process.argv[1]],{detached:true}); if (!r.error || r.error.code!=='EPERM') process.exit(7);`, marker)
	if err := spec.startProcess(cmd); err != nil {
		t.Fatal(err)
	}
	if err := s.pin(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if !s.stop() {
		t.Fatal("missing stop receipt")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("fixture spawned a child")
	}
}
