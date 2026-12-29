package acceptance

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// The processes that a test starts are recorded in its `processes` folder: a file for each, named after its
// ID, containing when it started. That tells it from a later process with the same ID, which Windows
// reuses quickly.

// record adds a process that has just started.
func record(dir string, pid int) error {
	folder := filepath.Join(dir, "processes")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, strconv.Itoa(pid)), []byte(startTime(pid)), 0o644)
}

// stillRunning returns the recorded processes that haven't ended.
func stillRunning(dir string) []int {
	var pids []int
	files, _ := filepath.Glob(filepath.Join(dir, "processes", "*"))
	for _, file := range files {
		pid, err := strconv.Atoi(filepath.Base(file))
		if err != nil {
			continue
		}
		started, err := os.ReadFile(file)
		if err == nil && len(started) > 0 && startTime(pid) == string(started) {
			pids = append(pids, pid)
		}
	}
	return pids
}

func killRecorded(dir string) {
	// Twice, in case one of them was just starting another.
	for range 2 {
		for _, pid := range stillRunning(dir) {
			if process, err := os.FindProcess(pid); err == nil {
				_ = process.Kill()
			}
		}
	}
}

// expectStopped checks that the agents started `count` processes, themselves included, and that all have ended.
func (w *workspace) expectStopped(count int) {
	w.t.Helper()
	files, _ := filepath.Glob(filepath.Join(w.dir, "processes", "*"))
	// Bloodkeep's own are taken off the list as they end.
	if len(files) != count {
		w.t.Fatalf("expected the agent to start %d processes, got %d", count, len(files))
	}
	// Ending a process takes the system a moment.
	var left []int
	for range 20 {
		if left = stillRunning(w.dir); len(left) == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	w.t.Fatalf("still running: %v", left)
}

// Checks the checker: otherwise, every test that uses it could pass by mistake.
func TestHarnessNoticesARunningProcess(t *testing.T) {
	w := newWorkspace(t)
	sleeper := startFake(w.dir, "fake-sleep")
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	if err := record(w.dir, sleeper.Process.Pid); err != nil {
		t.Fatal(err)
	}
	if got := stillRunning(w.dir); len(got) != 1 || got[0] != sleeper.Process.Pid {
		t.Fatalf("expected %d to be running, got %v", sleeper.Process.Pid, got)
	}
	killRecorded(w.dir)
	_ = sleeper.Wait()
	w.expectStopped(1)
}
