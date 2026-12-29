//go:build !windows

package acceptance

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// endProcessesWithSuite starts a program that cleans up once this one has ended, however that happens.
// The system doesn't end a program's children with it.
func endProcessesWithSuite(root string) (release func(), err error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	guardian := exec.Command(self, "fake-guardian", root)
	// Out of reach of a Ctrl-C in the terminal.
	ownGroup(guardian)
	alive, err := guardian.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := guardian.Start(); err != nil {
		return nil, err
	}
	return func() {
		_ = alive.Close()
		_ = guardian.Wait()
	}, nil
}

// cleanUpWhenSuiteEnds waits for the test program to end, which closes this one's input.
func cleanUpWhenSuiteEnds(root string) {
	_, _ = io.Copy(io.Discard, os.Stdin)
	cleanUp(root)
}

// kill ends a process and the group it leads, which may have a member that wasn't recorded yet.
func kill(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	_ = syscall.Kill(pid, syscall.SIGKILL)
}

// ownConsole gives a program its own process group, as a terminal does, so that Ctrl-C reaches all of it
// and nothing else.
func ownConsole(cmd *exec.Cmd) { ownGroup(cmd) }

func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// sendCtrlC interrupts a process's whole group, as a terminal does.
func sendCtrlC(pid int) error { return syscall.Kill(-pid, syscall.SIGINT) }

// pressCtrlCInConsoleOf is never needed, because any process can send a signal.
func pressCtrlCInConsoleOf(int) error { return fmt.Errorf("only Windows needs this") }

// startTime says when a process started, or "" if it isn't running.
func startTime(pid int) string {
	// Not from PATH, where a test can put a fake one.
	cmd := exec.Command("/bin/ps", "-o", "stat=", "-o", "lstart=", "-p", strconv.Itoa(pid))
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	output, err := cmd.Output()
	if exit := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exit) {
		// Not "", or a process that's still running would seem to have ended.
		panic(fmt.Sprintf("can't run ps: %v", err))
	}
	state, started, _ := strings.Cut(strings.TrimSpace(string(output)), " ")
	// A zombie has ended.
	if strings.HasPrefix(state, "Z") {
		return ""
	}
	return strings.TrimSpace(started)
}

// sleeperCommand waits for five minutes. It's the system's own program, because macOS hides the
// environment of those: Bloodkeep has to find it without its marker.
func sleeperCommand(string) *exec.Cmd { return exec.Command("/bin/sleep", "300") }

// terminate asks a program to stop.
func terminate(process *os.Process) error { return process.Signal(syscall.SIGTERM) }
