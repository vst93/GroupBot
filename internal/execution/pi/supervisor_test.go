//go:build linux

package pi

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestSupervisorPinnedExitEvidence(t *testing.T) {
	if os.Getenv("GROUPBOT_NATIVE_CHAT_TEST") != "1" {
		t.Skip("explicit systemd product test opt-in")
	}
	s := newSupervisor(os.Environ())
	defer s.close()
	binary, args := s.launch(t.TempDir(), 10)("/usr/bin/sleep", []string{"30"})
	cmd := exec.Command(binary, args...)
	cmd.Env = s.env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.stop(); _ = cmd.Wait() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		if err := s.pin(ctx); err == nil {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("could not observe service")
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopped := s.stop()
	empty, err := s.empty()
	if !stopped {
		t.Fatalf("held cgroup descriptor after stop: empty=%v err=%v", empty, err)
	}
}
