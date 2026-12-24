//go:build windows

package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"syscall"
	"unsafe"
)

const (
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose        = 0x2000
	createSuspended                     = 0x00000004
	createUnicodeEnvironment            = 0x00000400
	handleFlagInherit                   = 0x00000001
	startfUseStdHandles                 = 0x00000100
)

var (
	kernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject       = kernel32.NewProc("TerminateJobObject")
	procResumeThread             = kernel32.NewProc("ResumeThread")
	procSetHandleInformation     = kernel32.NewProc("SetHandleInformation")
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

func createKillOnCloseJob() (syscall.Handle, error) {
	job, _, err := procCreateJobObjectW.Call(0, 0)
	if job == 0 {
		return 0, fmt.Errorf("CreateJobObjectW: %w", err)
	}
	info := jobObjectExtendedLimitInformationStruct{
		basicLimitInformation: jobObjectBasicLimitInformation{
			limitFlags: jobObjectLimitKillOnJobClose,
		},
	}
	r1, _, err := procSetInformationJobObject.Call(
		job,
		jobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info),
	)
	if r1 == 0 {
		_ = syscall.CloseHandle(syscall.Handle(job))
		return 0, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	return syscall.Handle(job), nil
}

// execShellProcess creates a Job Object BEFORE spawning cmd.exe suspended,
// assigns the suspended process to the job, and only then resumes execution.
// This eliminates the race where fast child processes could escape the job.
func execShellProcess(runCtx context.Context, cwd, command string, buf *shellBuffer) (int, error) {
	job, err := createKillOnCloseJob()
	if err != nil {
		return -1, err
	}
	defer func() { _ = syscall.CloseHandle(job) }()

	// Create an inheritable stdout/stderr pipe; mark the parent's read end
	// non-inheritable so read reaches EOF once the process tree exits.
	var readH, writeH syscall.Handle
	sa := syscall.SecurityAttributes{
		Length:        uint32(unsafe.Sizeof(syscall.SecurityAttributes{})),
		InheritHandle: 1,
	}
	if err := syscall.CreatePipe(&readH, &writeH, &sa, 0); err != nil {
		return -1, err
	}
	if r1, _, callErr := procSetHandleInformation.Call(uintptr(readH), handleFlagInherit, 0); r1 == 0 {
		_ = syscall.CloseHandle(readH)
		_ = syscall.CloseHandle(writeH)
		return -1, fmt.Errorf("SetHandleInformation: %w", callErr)
	}

	cmdLine, err := syscall.UTF16PtrFromString("cmd.exe /C " + command)
	if err != nil {
		_ = syscall.CloseHandle(readH)
		_ = syscall.CloseHandle(writeH)
		return -1, err
	}
	var cwdPtr *uint16
	if cwd != "" {
		cwdPtr, err = syscall.UTF16PtrFromString(cwd)
		if err != nil {
			_ = syscall.CloseHandle(readH)
			_ = syscall.CloseHandle(writeH)
			return -1, err
		}
	}

	si := syscall.StartupInfo{
		Cb:        uint32(unsafe.Sizeof(syscall.StartupInfo{})),
		Flags:     startfUseStdHandles,
		StdOutput: writeH,
		StdErr:    writeH,
	}
	var pi syscall.ProcessInformation
	if err := syscall.CreateProcess(
		nil,
		cmdLine,
		nil,
		nil,
		true,
		createSuspended|createUnicodeEnvironment,
		nil,
		cwdPtr,
		&si,
		&pi,
	); err != nil {
		_ = syscall.CloseHandle(readH)
		_ = syscall.CloseHandle(writeH)
		return -1, err
	}

	// Parent no longer needs the write end of the pipe.
	_ = syscall.CloseHandle(writeH)

	// Assign the suspended process to the Job Object BEFORE resuming it.
	if r1, _, callErr := procAssignProcessToJobObject.Call(uintptr(job), uintptr(pi.Process)); r1 == 0 {
		_ = syscall.TerminateProcess(pi.Process, 1)
		_ = syscall.CloseHandle(pi.Thread)
		_ = syscall.CloseHandle(pi.Process)
		_ = syscall.CloseHandle(readH)
		return -1, fmt.Errorf("AssignProcessToJobObject: %w", callErr)
	}

	// Resume execution only after job assignment succeeded.
	if r1, _, callErr := procResumeThread.Call(uintptr(pi.Thread)); r1 == ^uintptr(0) {
		_, _, _ = procTerminateJobObject.Call(uintptr(job), 1)
		_ = syscall.CloseHandle(pi.Thread)
		_ = syscall.CloseHandle(pi.Process)
		_ = syscall.CloseHandle(readH)
		return -1, fmt.Errorf("ResumeThread: %w", callErr)
	}
	_ = syscall.CloseHandle(pi.Thread)
	defer func() { _ = syscall.CloseHandle(pi.Process) }()

	// Drain pipe output into the bounded buffer.
	readFile := os.NewFile(uintptr(readH), "coffin-shell-stdout")
	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		defer func() { _ = readFile.Close() }()
		_, _ = io.Copy(buf, readFile)
	}()

	waitDone := make(chan struct{})
	go func() {
		select {
		case <-runCtx.Done():
			_, _, _ = procTerminateJobObject.Call(uintptr(job), 1)
		case <-waitDone:
		}
	}()

	event, waitErr := syscall.WaitForSingleObject(pi.Process, syscall.INFINITE)
	close(waitDone)

	// Ensure any surviving descendants are terminated before returning.
	_, _, _ = procTerminateJobObject.Call(uintptr(job), 1)
	<-drainDone

	if waitErr != nil {
		return -1, fmt.Errorf("WaitForSingleObject: %w", waitErr)
	}
	if event != syscall.WAIT_OBJECT_0 {
		return -1, fmt.Errorf("WaitForSingleObject returned unexpected state %d", event)
	}

	var exitCode uint32
	if err := syscall.GetExitCodeProcess(pi.Process, &exitCode); err != nil {
		return -1, fmt.Errorf("GetExitCodeProcess: %w", err)
	}
	return int(exitCode), nil
}
