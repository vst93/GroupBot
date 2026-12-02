//go:build windows

package pi

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// supervisor uses a Windows Job Object so the native Pi process and descendants
// share a lifetime. It is process containment for trusted local chat, not an
// OS sandbox or an authorization boundary.
type supervisor struct {
	job windows.Handle
}

func newSupervisor(_ []string) *supervisor { return &supervisor{} }

func (s *supervisor) configure(spec *Spec, _ int) {
	spec.startProcess = func(cmd *exec.Cmd) error {
		job, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			return err
		}
		limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err = windows.SetInformationJobObject(
			job,
			windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&limits)),
			uint32(unsafe.Sizeof(limits)),
		); err != nil {
			_ = windows.CloseHandle(job)
			return err
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED}
		if err = cmd.Start(); err != nil {
			_ = windows.CloseHandle(job)
			return err
		}
		var assignErr error
		if err = cmd.Process.WithHandle(func(handle uintptr) {
			assignErr = windows.AssignProcessToJobObject(job, windows.Handle(handle))
		}); err != nil {
			assignErr = err
		}
		if assignErr != nil {
			_ = cmd.Process.Kill()
			_ = windows.CloseHandle(job)
			return assignErr
		}
		if err = resumeProcess(cmd.Process.Pid); err != nil {
			_ = windows.TerminateJobObject(job, 1)
			_ = windows.CloseHandle(job)
			return err
		}
		s.job = job
		return nil
	}
}

func resumeProcess(pid int) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	if err = windows.Thread32First(snapshot, &entry); err != nil {
		return err
	}
	for {
		if entry.OwnerProcessID == uint32(pid) {
			thread, openErr := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
			if openErr == nil {
				_, resumeErr := windows.ResumeThread(thread)
				_ = windows.CloseHandle(thread)
				if resumeErr == nil {
					return nil
				}
			}
		}
		if err = windows.Thread32Next(snapshot, &entry); err != nil {
			return err
		}
	}
}

func (s *supervisor) activeProcesses() (uint32, error) {
	if s.job == 0 {
		return 0, errors.New("native Windows job was not created")
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if err := windows.QueryInformationJobObject(
		s.job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
		nil,
	); err != nil {
		return 0, err
	}
	// The extended information structure does not expose ActiveProcesses;
	// query the basic accounting record below for the live count.
	var accounting struct {
		TotalUserTime             int64
		TotalKernelTime           int64
		ThisPeriodTotalUserTime   int64
		ThisPeriodTotalKernelTime int64
		TotalPageFaultCount       uint32
		TotalProcesses            uint32
		ActiveProcesses           uint32
		TotalTerminatedProcesses  uint32
	}
	if err := windows.QueryInformationJobObject(
		s.job,
		windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&accounting)),
		uint32(unsafe.Sizeof(accounting)),
		nil,
	); err != nil {
		return 0, err
	}
	return accounting.ActiveProcesses, nil
}

func (s *supervisor) pin(_ context.Context) error {
	active, err := s.activeProcesses()
	if err != nil {
		return errors.New("native Windows job is unobservable")
	}
	if active == 0 {
		return errors.New("native Windows job has no live process")
	}
	return nil
}

func (s *supervisor) stop() bool {
	if s.job == 0 {
		return true
	}
	_ = windows.TerminateJobObject(s.job, 1)
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		active, err := s.activeProcesses()
		if err == nil && active == 0 {
			return true
		}
		select {
		case <-deadline.C:
			return false
		case <-ticker.C:
		}
	}
}

func (s *supervisor) close() {
	if s.job != 0 {
		_ = windows.CloseHandle(s.job)
		s.job = 0
	}
}
