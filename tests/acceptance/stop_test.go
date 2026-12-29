package acceptance

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Stopping a run: a silent agent, an agent that lingers after the completion signal, and Ctrl-C.
//
// These tests run alongside many others, so an idle timeout here leaves several seconds of room for a busy machine.

var goesSilent = newAgent(func(a *agent) {
	signal.Ignore(syscall.SIGTERM)
	a.commit("one", "Add one")
	a.write("two", "unfinished\n")
	a.startSleeper()
	a.sleepForever()
})

func TestStopAnAgentThatGoesSilent(t *testing.T) {
	w := newProject(t)
	w.configure("idle_timeout_seconds = 8")
	w.use(goesSilent)
	r := w.bloodkeep("run", "--iteration-limit", "3")
	r.expectCode(1)
	w.expectStarts(1)
	r.expectOut("Failed: Claude Code printed nothing for 8 seconds", "Iterations: 1 of 3", "Add one")
	w.expectStopped(2)
	w.expectWorkKept()

	w.use(succeeds)
	w.bloodkeep("run", "--allow-dirty").expectCode(0)
}

var printsNowAndThen = newAgent(func(a *agent) {
	pause := func() { time.Sleep(5 * time.Second) }
	pause()
	a.print("not an event")
	pause()
	a.warn("a warning")
	pause()
	fmt.Print("no line break")
	pause()
	a.print("")
	a.succeed()
})

func TestStopWaitsWhileThereIsAnyOutput(t *testing.T) {
	w := newProject(t)
	w.configure("idle_timeout_seconds = 8")
	w.use(printsNowAndThen)
	w.bloodkeep("run").expectCode(0)
}

const completionSignal = "<promise>COMPLETE</promise>"

var takesLongToFinish = newAgent(func(a *agent) {
	a.say(completionSignal)
	time.Sleep(8 * time.Second)
	a.succeed()
})

func TestStopIgnoresTheIdleTimeoutAfterTheCompletionSignal(t *testing.T) {
	w := newProject(t)
	w.configure("idle_timeout_seconds = 5")
	w.use(takesLongToFinish)
	r := w.bloodkeep("run", "--iteration-limit", "3")
	r.expectCode(0)
	w.expectStarts(1)
	r.expectOut("the agent gave the completion signal")
	expectLacks(t, r.err, "warning")
}

var lingers = newAgent(func(a *agent) {
	a.say(completionSignal)
	a.startSleeper()
	a.sleepForever()
})

// Takes a minute, because the wait can't be changed. So it starts before the tests that run in
// parallel, and only then lets them begin.
func TestStopAnAgentThatLingersAfterTheCompletionSignal(t *testing.T) {
	w := newWorkspaceNow(t)
	w.createProject()
	w.use(lingers)
	run := w.start("run", "--iteration-limit", "3")
	t.Parallel()
	r := run.wait()
	r.expectCode(0)
	w.expectStarts(1)
	r.expectOut("the agent gave the completion signal")
	r.expectErr("warning: Claude Code went 60 seconds without output after the completion signal")
	if r.took < 59*time.Second || r.took > 75*time.Second {
		t.Fatalf("took %v", r.took)
	}
	w.expectStopped(2)
}

var startsEverything = newAgent(func(a *agent) {
	a.commit("one", "Add one")
	a.write("two", "unfinished\n")
	a.startSleeper()
	a.startCommand()
	a.startDetached()
	a.save("ready", "")
	a.sleepForever()
})

func TestStopOnCtrlCEndsEverythingAndKeepsTheWork(t *testing.T) {
	w := newProject(t)
	w.use(startsEverything)
	run := w.start("run", "--iteration-limit", "3")
	w.waitForAgent("ready")
	run.pressCtrlC()
	r := run.wait()
	r.expectCode(130)
	w.expectStarts(1)
	r.expectOut("Cancelled", "Iterations: 1 of 3", "Add one", w.logs()[0])
	w.expectStopped(5)
	w.expectWorkKept()

	w.use(succeeds)
	w.bloodkeep("run", "--allow-dirty").expectCode(0)
}

var cleansUp = newAgent(func(a *agent) {
	asked := make(chan os.Signal, 1)
	signal.Notify(asked, syscall.SIGTERM)
	a.save("ready", "")
	<-asked
	a.print("cleaning up")
	a.save("clean", "")
	os.Exit(143)
})

func TestStopOnCtrlCLetsTheAgentCleanUp(t *testing.T) {
	skipOnWindows(t, "Windows has no way to ask a program to stop, so everything ends at once")
	w := newProject(t)
	w.use(cleansUp)
	run := w.start("run")
	w.waitForAgent("ready")
	run.pressCtrlC()
	run.wait().expectCode(130)
	if !exists(w.agentFile("clean")) {
		t.Fatal("the agent didn't get to clean up")
	}
	expectContains(t, w.logText(), "cleaning up")
}

var ignoresSignals = newAgent(func(a *agent) {
	signal.Ignore(syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	a.startSleeper()
	a.save("ready", "")
	for {
		a.print("noise")
		time.Sleep(100 * time.Millisecond)
	}
})

func TestStopOnCtrlCEndsAnAgentThatIgnoresIt(t *testing.T) {
	w := newProject(t)
	w.use(ignoresSignals)
	run := w.start("run")
	w.waitForAgent("ready")
	pressed := time.Now()
	run.pressCtrlC()
	time.Sleep(time.Second)
	// Pressing it again mustn't cut the clean-up short.
	run.pressCtrlC()
	r := run.wait()
	r.expectCode(130)
	if took := time.Since(pressed); took > 15*time.Second {
		t.Fatalf("took %v", took)
	}
	r.expectOut("Cancelled")
	w.expectStopped(2)
}

var sleeps = newAgent(func(a *agent) {
	a.startSleeper()
	a.save("ready", "")
	a.sleepForever()
})

func TestStopOnARequestToTerminate(t *testing.T) {
	skipOnWindows(t, "Windows has no equivalent of SIGTERM")
	w := newProject(t)
	w.use(sleeps)
	run := w.start("run")
	w.waitForAgent("ready")
	w.check(terminate(run.cmd.Process))
	r := run.wait()
	r.expectCode(130)
	r.expectOut("Cancelled")
	w.expectStopped(2)
}

var isInterruptedAtTheEnd = newAgent(func(a *agent) {
	a.succeed()
	// Waits for the press, or the next iteration could start before it.
	askForCtrlC(a.dir)
})

func TestStopOnCtrlCAsTheAgentExits(t *testing.T) {
	w := newProject(t)
	w.use(isInterruptedAtTheEnd)
	run := w.start("run", "--iteration-limit", "3")
	run.pressCtrlCWhenAsked()
	r := run.wait()
	r.expectCode(130)
	w.expectStarts(1)
	r.expectOut("Cancelled", "Iterations: 1 of 3")
}

var leavesADetachedProcess = newAgent(func(a *agent) {
	a.commit("one", "Add one")
	a.startDetached()
	a.succeed()
	a.save("finished", "")
})

func TestStopOnCtrlCAfterAnAgentHasFinished(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"status", "rev-parse", "log"} {
		for _, limit := range []string{"1", "3"} {
			t.Run(command+" with limit "+limit, func(t *testing.T) {
				w := newProject(t)
				w.use(leavesADetachedProcess)
				w.install("git")
				w.env = append(w.env, envInterrupt+"="+command)
				run := w.start("run", "--iteration-limit", limit)
				run.pressCtrlCWhenAsked()
				r := run.wait()
				if !exists(filepath.Join(w.dir, "interrupted")) {
					t.Fatalf("never interrupted git %s", command)
				}
				r.expectCode(130)
				w.expectStarts(1)
				r.expectOut("Cancelled", "Add one")
				w.expectStopped(2)
			})
		}
	}
}

func TestStopWarnsIfItCannotLookForLeftoverProcesses(t *testing.T) {
	skipOnWindows(t, "Bloodkeep doesn't need to look for processes on Windows")
	w := newProject(t)
	w.configure("idle_timeout_seconds = 1")
	w.use(sleeps)
	w.install("ps")
	r := w.bloodkeep("run")
	r.expectCode(1)
	r.expectErr("warning: couldn't check for processes")
}
