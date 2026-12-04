//go:build windows

package pi

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWindowsSupervisorRefusesWithoutStartedJob(t *testing.T) {
	s := newSupervisor(nil)
	if err := s.pin(context.Background()); err == nil {
		t.Fatal("unstarted supervisor was treated as observable")
	}
	if !s.stop() {
		t.Fatal("unstarted supervisor did not stop cleanly")
	}
	s.close()
}

func TestWindowsSupervisorStopsProcessTree(t *testing.T) {
	const roleKey = "GROUPBOT_TEST_WINDOWS_JOB_ROLE"
	const markerKey = "GROUPBOT_TEST_WINDOWS_JOB_MARKER"
	const testName = "-test.run=^TestWindowsSupervisorStopsProcessTree$"
	switch os.Getenv(roleKey) {
	case "parent":
		child := exec.Command(os.Args[0], testName)
		child.Env = append(os.Environ(), roleKey+"=child")
		if err := child.Run(); err != nil {
			t.Fatal(err)
		}
		return
	case "child":
		if err := os.WriteFile(os.Getenv(markerKey), []byte(fmt.Sprintln(os.Getpid())), 0600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Second)
		return
	}

	marker := filepath.Join(t.TempDir(), "child.pid")
	cmd := exec.Command(os.Args[0], testName)
	cmd.Env = append(os.Environ(), roleKey+"=parent", markerKey+"="+marker)
	s := newSupervisor(nil)
	spec := Spec{}
	s.configure(&spec, 30)
	if err := spec.startProcess(cmd); err != nil {
		if cmd.Process != nil {
			_ = cmd.Wait()
		}
		t.Fatal(err)
	}
	defer func() {
		s.close()
		_ = cmd.Wait()
	}()
	if err := s.pin(t.Context()); err != nil {
		t.Fatal(err)
	}

	var pid uint32
	deadline := time.Now().Add(5 * time.Second)
	for pid == 0 && time.Now().Before(deadline) {
		if body, err := os.ReadFile(marker); err == nil && strings.HasSuffix(string(body), "\n") {
			_, _ = fmt.Sscan(string(body), &pid)
		}
		if pid == 0 {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if pid == 0 {
		t.Fatal("descendant did not start")
	}
	// Wait on the same process handle before and after stop to avoid PID reuse.
	child, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(child)
	if state, err := windows.WaitForSingleObject(child, 0); state != uint32(windows.WAIT_TIMEOUT) || err != nil {
		t.Fatalf("descendant was not live before stop: %d %v", state, err)
	}
	if active, err := s.activeProcesses(); active < 2 || err != nil {
		t.Fatalf("job did not account for parent and child: %d %v", active, err)
	}
	if !s.stop() {
		t.Fatal("job did not confirm an empty process tree")
	}
	if state, err := windows.WaitForSingleObject(child, 1000); state != windows.WAIT_OBJECT_0 || err != nil {
		t.Fatalf("descendant survived job stop: %d %v", state, err)
	}
	if err := cmd.Process.WithHandle(func(handle uintptr) {
		state, err := windows.WaitForSingleObject(windows.Handle(handle), 1000)
		if state != windows.WAIT_OBJECT_0 || err != nil {
			t.Errorf("parent survived job stop: %d %v", state, err)
		}
	}); err != nil {
		t.Fatal(err)
	}
}
