package acceptance

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"unsafe"
)

const (
	createNoWindow                 = 0x08000000
	processQueryLimitedInformation = 0x1000
	jobExtendedLimitInformation    = 9
	jobKillOnClose                 = 0x2000
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	attachConsole            = kernel32.NewProc("AttachConsole")
	freeConsole              = kernel32.NewProc("FreeConsole")
	setConsoleCtrlHandler    = kernel32.NewProc("SetConsoleCtrlHandler")
	generateConsoleCtrlEvent = kernel32.NewProc("GenerateConsoleCtrlEvent")
	createJobObject          = kernel32.NewProc("CreateJobObjectW")
	setInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	assignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
)

// jobLimits is JOBOBJECT_EXTENDED_LIMIT_INFORMATION.
type jobLimits struct {
	processTime, jobTime     int64
	flags                    uint32
	minWorkingSet            uintptr
	maxWorkingSet            uintptr
	activeProcesses          uint32
	affinity                 uintptr
	priority, scheduling     uint32
	io                       [6]uint64
	processMemory, jobMemory uintptr
	peakProcess, peakJob     uintptr
}

// endProcessesWithSuite puts this program in a job that Windows ends with it, however that happens. The
// job holds everything the tests start.
func endProcessesWithSuite(string) (release func(), err error) {
	job, _, err := createJobObject.Call(0, 0)
	if job == 0 {
		return nil, fmt.Errorf("CreateJobObject: %w", err)
	}
	limits := jobLimits{flags: jobKillOnClose}
	if ok, _, err := setInformationJobObject.Call(job, jobExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits)); ok == 0 {
		return nil, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	self, err := syscall.GetCurrentProcess()
	if err != nil {
		return nil, err
	}
	if ok, _, err := assignProcessToJobObject.Call(job, uintptr(self)); ok == 0 {
		return nil, fmt.Errorf("AssignProcessToJobObject: %w", err)
	}
	// Whatever started the tests may have turned Ctrl-C off, which the programs they start would inherit.
	_, _, _ = setConsoleCtrlHandler.Call(0, 0)
	return func() {}, nil
}

// ownConsole gives a program a console of its own, without a window. It isn't a new process group,
// because Windows turns Ctrl-C off for those.
func ownConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}

// ownGroup does nothing, because process groups don't matter to how Bloodkeep stops an agent here.
func ownGroup(*exec.Cmd) {}

// sendCtrlC presses Ctrl-C in the console of a process. A program can use only one console, so another one does it.
func sendCtrlC(pid int) error {
	helper := exec.Command(suite.program, "fake-ctrl-c", strconv.Itoa(pid))
	helper.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	if output, err := helper.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, output)
	}
	return nil
}

// pressCtrlCInConsoleOf is what the helper does.
func pressCtrlCInConsoleOf(pid int) error {
	_, _, _ = freeConsole.Call()
	if ok, _, err := attachConsole.Call(uintptr(pid)); ok == 0 {
		return fmt.Errorf("AttachConsole: %w", err)
	}
	// Only the others should react.
	if ok, _, err := setConsoleCtrlHandler.Call(0, 1); ok == 0 {
		return fmt.Errorf("SetConsoleCtrlHandler: %w", err)
	}
	if ok, _, err := generateConsoleCtrlEvent.Call(0, 0); ok == 0 {
		return fmt.Errorf("GenerateConsoleCtrlEvent: %w", err)
	}
	return nil
}

// cleanUpWhenSuiteEnds is never needed, because the job ends everything.
func cleanUpWhenSuiteEnds(string) {}

func kill(pid int) {
	if process, err := os.FindProcess(pid); err == nil {
		_ = process.Kill()
	}
}

// startTime says when a process started, or "" if it isn't running.
func startTime(pid int) string {
	handle, err := syscall.OpenProcess(processQueryLimitedInformation|syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(handle)
	if event, err := syscall.WaitForSingleObject(handle, 0); err != nil || event != syscall.WAIT_TIMEOUT {
		return ""
	}
	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(handle, &created, &exited, &kernel, &user); err != nil {
		return ""
	}
	return strconv.FormatInt(created.Nanoseconds(), 10)
}

// sleeperCommand waits for five minutes.
func sleeperCommand(dir string) *exec.Cmd { return startFake(dir, "fake-sleep") }

// terminate is never needed, because the tests that ask a program to stop are skipped here.
func terminate(*os.Process) error { return fmt.Errorf("Windows can't ask a program to stop") }
