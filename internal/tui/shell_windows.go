//go:build windows

package tui

import (
	"os/exec"
	"sync"
	"syscall"
	"unsafe"
)

const (
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose        = 0x2000
	processSetQuota                     = 0x0100
	processTerminate                    = 0x0001
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject       = kernel32.NewProc("TerminateJobObject")
)

type jobObjectBasicLimitInformation struct {
	perProcessUserTimeLimit int64
	perJobUserTimeLimit     int64
	limitFlags              uint32
	minimumWorkingSetSize   uintptr
	maximumWorkingSetSize   uintptr
	activeProcessLimit      uint32
	affinity                uintptr
	priorityClass           uint32
	schedulingClass         uint32
}

type ioCounters struct {
	readOperationCount  uint64
	writeOperationCount uint64
	otherOperationCount uint64
	readTransferCount   uint64
	writeTransferCount  uint64
	otherTransferCount  uint64
}

type jobObjectExtendedLimitInformationStruct struct {
	basicLimitInformation jobObjectBasicLimitInformation
	ioInfo                ioCounters
	processMemoryLimit    uintptr
	jobMemoryLimit        uintptr
	peakProcessMemoryUsed uintptr
	peakJobMemoryUsed     uintptr
}

// shellHandle owns a Windows Job Object configured with KILL_ON_JOB_CLOSE so
// terminating a shell command cleans up all descendant processes as well.
type shellHandle struct {
	mu  sync.Mutex
	job syscall.Handle
}

func setShellProcessGroup(_ *exec.Cmd) {}

func attachShellHandle(cmd *exec.Cmd) *shellHandle {
	h := &shellHandle{}
	if cmd == nil || cmd.Process == nil {
		return h
	}
	job, _, _ := procCreateJobObjectW.Call(0, 0)
	if job == 0 {
		return h
	}
	info := jobObjectExtendedLimitInformationStruct{
		basicLimitInformation: jobObjectBasicLimitInformation{
			limitFlags: jobObjectLimitKillOnJobClose,
		},
	}
	r1, _, _ := procSetInformationJobObject.Call(
		job,
		jobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if r1 == 0 {
		_ = syscall.CloseHandle(syscall.Handle(job))
		return h
	}
	proc, err := syscall.OpenProcess(processSetQuota|processTerminate, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = syscall.CloseHandle(syscall.Handle(job))
		return h
	}
	defer func() { _ = syscall.CloseHandle(proc) }()
	assigned, _, _ := procAssignProcessToJobObject.Call(job, uintptr(proc))
	if assigned == 0 {
		_ = syscall.CloseHandle(syscall.Handle(job))
		return h
	}
	h.job = syscall.Handle(job)
	return h
}

func (h *shellHandle) kill(cmd *exec.Cmd, exited <-chan struct{}) {
	select {
	case <-exited:
		return
	default:
	}
	h.mu.Lock()
	job := h.job
	h.mu.Unlock()
	if job != 0 {
		_, _, _ = procTerminateJobObject.Call(uintptr(job), 1)
		return
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (h *shellHandle) close() {
	h.mu.Lock()
	job := h.job
	h.job = 0
	h.mu.Unlock()
	if job != 0 {
		_ = syscall.CloseHandle(job)
	}
}
