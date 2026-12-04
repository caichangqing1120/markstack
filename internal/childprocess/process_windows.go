package childprocess

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

var (
	processKernel32     = syscall.NewLazyDLL("kernel32.dll")
	createJobObject     = processKernel32.NewProc("CreateJobObjectW")
	setJobInformation   = processKernel32.NewProc("SetInformationJobObject")
	assignProcessToJob  = processKernel32.NewProc("AssignProcessToJobObject")
	threadFirst         = processKernel32.NewProc("Thread32First")
	threadNext          = processKernel32.NewProc("Thread32Next")
	openProcessThread   = processKernel32.NewProc("OpenThread")
	resumeProcessThread = processKernel32.NewProc("ResumeThread")
)

type basicJobLimits struct {
	processTime, jobTime                 int64
	flags                                uint32
	minimumWorkingSet, maximumWorkingSet uintptr
	activeProcessLimit                   uint32
	affinity                             uintptr
	priorityClass, schedulingClass       uint32
}

type extendedJobLimits struct {
	basic  basicJobLimits
	io     [6]uint64
	memory [4]uintptr
}

type processThreadEntry struct {
	size, usage, threadID, ownerPID uint32
	basePriority, deltaPriority     int32
	flags                           uint32
}

func Start(command *exec.Cmd) (func(), error) {
	const (
		createSuspended  = 0x00000004
		createNoWindow   = 0x08000000
		killOnJobClose   = 0x00002000
		jobExtendedLimit = 9
		setProcessQuota  = 0x0100
		terminateProcess = 0x0001
		synchronize      = 0x00100000
	)
	job, _, err := createJobObject.Call(0, 0)
	if job == 0 {
		return nil, err
	}
	closeJob := func() { syscall.CloseHandle(syscall.Handle(job)) }
	limits := extendedJobLimits{basic: basicJobLimits{flags: killOnJobClose}}
	if ok, _, err := setJobInformation.Call(job, jobExtendedLimit, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits)); ok == 0 {
		closeJob()
		return nil, err
	}
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createSuspended | createNoWindow, HideWindow: true}
	if err := command.Start(); err != nil {
		closeJob()
		return nil, err
	}
	pid := uint32(command.Process.Pid)
	process, openErr := syscall.OpenProcess(setProcessQuota|terminateProcess|synchronize, false, pid)
	var setupErr error
	if openErr != nil {
		setupErr = openErr
	} else {
		ok, _, assignErr := assignProcessToJob.Call(job, uintptr(process))
		if ok == 0 {
			setupErr = assignErr
		} else {
			setupErr = resumeSuspendedProcess(pid)
		}
	}
	if setupErr != nil {
		closeJob()
		if openErr == nil {
			syscall.CloseHandle(process)
		}
		command.Process.Kill()
		command.Wait()
		return nil, setupErr
	}
	return func() {
		defer syscall.CloseHandle(process)
		if err := syscall.CloseHandle(syscall.Handle(job)); err != nil {
			if event, err := syscall.WaitForSingleObject(process, 0); err == nil && event == syscall.WAIT_TIMEOUT {
				fallbackTerminateWindows(command, pid)
			}
		}
	}, nil
}

func fallbackTerminateWindows(command *exec.Cmd, pid uint32) {
	root := os.Getenv("SystemRoot")
	if filepath.IsAbs(root) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		kill := exec.CommandContext(ctx, filepath.Join(root, "System32", "taskkill.exe"), "/T", "/F", "/PID", strconv.FormatUint(uint64(pid), 10))
		kill.Env = command.Env
		kill.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000, HideWindow: true}
		if kill.Run() == nil {
			return
		}
	}
	command.Process.Kill()
}

func resumeSuspendedProcess(pid uint32) error {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(snapshot)
	entry := processThreadEntry{size: uint32(unsafe.Sizeof(processThreadEntry{}))}
	for ok, _, _ := threadFirst.Call(uintptr(snapshot), uintptr(unsafe.Pointer(&entry))); ok != 0; ok, _, _ = threadNext.Call(uintptr(snapshot), uintptr(unsafe.Pointer(&entry))) {
		if entry.ownerPID != pid {
			continue
		}
		const threadSuspendResume = 0x0002
		thread, _, openErr := openProcessThread.Call(threadSuspendResume, 0, uintptr(entry.threadID))
		if thread == 0 {
			return openErr
		}
		result, _, resumeErr := resumeProcessThread.Call(thread)
		syscall.CloseHandle(syscall.Handle(thread))
		if uint32(result) == ^uint32(0) {
			return resumeErr
		}
		return nil
	}
	return errors.New("could not find the child process startup thread")
}
