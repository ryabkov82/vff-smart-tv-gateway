//go:build windows

package core

import (
	"os/exec"
	"syscall"
	"unsafe"
)

type jobHandle syscall.Handle

func configureCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00000200} // CREATE_NEW_PROCESS_GROUP
}

func attachJob(cmd *exec.Cmd) (jobHandle, error) {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	createJob := kernel32.NewProc("CreateJobObjectW")
	setInfo := kernel32.NewProc("SetInformationJobObject")
	assign := kernel32.NewProc("AssignProcessToJobObject")
	openProc := kernel32.NewProc("OpenProcess")

	h, _, err := createJob.Call(0, 0)
	if h == 0 {
		return 0, err
	}
	info := jobExtendedLimitInfo{}
	info.BasicLimitInformation.LimitFlags = 0x00002000 // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	ret, _, err := setInfo.Call(h, 9, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	if ret == 0 {
		syscall.CloseHandle(syscall.Handle(h))
		return 0, err
	}
	const processAllAccess = 0x1F0FFF
	ph, _, err := openProc.Call(processAllAccess, 0, uintptr(cmd.Process.Pid))
	if ph == 0 {
		syscall.CloseHandle(syscall.Handle(h))
		return 0, err
	}
	defer syscall.CloseHandle(syscall.Handle(ph))
	ret, _, err = assign.Call(h, ph)
	if ret == 0 {
		syscall.CloseHandle(syscall.Handle(h))
		return 0, err
	}
	return jobHandle(h), nil
}

func closeJob(h jobHandle) {
	if h != 0 {
		syscall.CloseHandle(syscall.Handle(h))
	}
}

type jobBasicLimitInfo struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobExtendedLimitInfo struct {
	BasicLimitInformation jobBasicLimitInfo
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}
