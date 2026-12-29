package acceptance

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// `bloodkeep run`

var savesThePrompt = newAgent(func(a *agent) {
	prompt, err := io.ReadAll(os.Stdin)
	a.check(err)
	a.save(fmt.Sprintf("prompt%d", a.iteration), string(prompt))
	a.succeed()
})

func TestRunStartsClaudeWithThePrompt(t *testing.T) {
	w := newProject(t)
	w.use(savesThePrompt)
	top := w.cwd
	w.mkdir("sub")
	w.cwd = w.path("sub")
	w.bloodkeep("run").expectCode(0)
	expectEqual(t, "the prompt", readAny(w.agentFile("prompt1")), "Do the work\n")
	got, err := os.Stat(readAny(w.agentFile("cwd")))
	w.check(err)
	want, err := os.Stat(top)
	w.check(err)
	if !os.SameFile(got, want) {
		t.Fatalf("wrong folder: %s", readAny(w.agentFile("cwd")))
	}
	args := readAny(w.agentFile("args"))
	expectContains(t, args+" ", "-p ", "--permission-mode auto", "--output-format stream-json")
	expectLacks(t, args, "--model")
}

func TestRunStartsOneIterationByDefault(t *testing.T) {
	w := newProject(t)
	w.use(succeeds)
	r := w.bloodkeep("run")
	r.expectCode(0)
	w.expectStarts(1)
	r.expectOut("Finished: reached the iteration limit", "Iterations: 1 of 1")
}

func TestRunRepeatsUpToTheIterationLimit(t *testing.T) {
	w := newProject(t)
	w.configure("iteration_limit = 3")
	w.use(savesThePrompt)
	r := w.bloodkeep("run")
	r.expectCode(0)
	w.expectStarts(3)
	r.expectOut("Finished: reached the iteration limit", "Iterations: 3 of 3")
	for n := 1; n <= 3; n++ {
		expectEqual(t, "a prompt", readAny(w.agentFile(fmt.Sprintf("prompt%d", n))), "Do the work\n")
	}
	expectEqual(t, "logs", len(w.logs()), 3)
	for _, log := range w.logs() {
		r.expectOut(".bloodkeep/logs/" + log)
	}
}

func TestRunIterationLimitFlagWinsOverTheConfig(t *testing.T) {
	w := newProject(t)
	w.configure("iteration_limit = 3")
	w.use(succeeds)
	r := w.bloodkeep("run", "--iteration-limit", "2")
	r.expectCode(0)
	w.expectStarts(2)
	r.expectOut("Iterations: 2 of 2")
}

var completesSecond = newAgent(func(a *agent) {
	if a.iteration == 2 {
		a.say("Nothing left.\n" + completionSignal)
		time.Sleep(500 * time.Millisecond)
		a.save("late", "")
	}
	a.succeed()
})

func TestRunEndsAfterTheIterationThatGivesTheCompletionSignal(t *testing.T) {
	w := newProject(t)
	w.use(completesSecond)
	r := w.bloodkeep("run", "--iteration-limit", "5")
	r.expectCode(0)
	w.expectStarts(2)
	if !exists(w.agentFile("late")) {
		t.Fatal("the agent was stopped before it finished")
	}
	r.expectOut("Finished: the agent gave the completion signal", "Iterations: 2 of 5")
	expectLacks(t, r.out, "reached the iteration limit")
}

var givesAnotherSignal = newAgent(func(a *agent) {
	if a.iteration < 2 {
		a.finish(completionSignal)
	} else {
		a.finish("NO TASKS LEFT")
	}
})

func TestRunUsesTheConfiguredCompletionSignal(t *testing.T) {
	w := newProject(t)
	w.configure(`completion_signal = "NO TASKS LEFT"`)
	w.use(givesAnotherSignal)
	r := w.bloodkeep("run", "--iteration-limit", "5")
	r.expectCode(0)
	w.expectStarts(2)
	r.expectOut("completion signal")
}

var mentionsTheSignal = newAgent(func(a *agent) {
	a.print(`{"type":"user","message":{"content":"Say <promise>COMPLETE</promise> at the end"}}`)
	a.useBash("echo " + completionSignal)
	a.print(`{"type":"user","message":{"content":[{"type":"tool_result","content":"<promise>COMPLETE</promise>"}]}}`)
	a.print(completionSignal)
	a.warn(completionSignal)
	a.succeed()
})

func TestRunIgnoresTheCompletionSignalOutsideTheAgentsMessages(t *testing.T) {
	w := newProject(t)
	w.write(".bloodkeep/prompt.md", "Say <promise>COMPLETE</promise> at the end\n")
	w.git("commit", "-qam", "Change the prompt")
	w.use(mentionsTheSignal)
	r := w.bloodkeep("run", "--iteration-limit", "2")
	r.expectCode(0)
	w.expectStarts(2)
	r.expectOut("reached the iteration limit")
}

var failsSecond = newAgent(func(a *agent) {
	if a.iteration == 2 {
		a.warn("it broke")
		os.Exit(3)
	}
	a.succeed()
})

func TestRunStopsAtTheFirstAgentError(t *testing.T) {
	w := newProject(t)
	w.use(failsSecond)
	r := w.bloodkeep("run", "--iteration-limit", "5")
	r.expectCode(1)
	w.expectStarts(2)
	r.expectOut("code 3", "Iterations: 2 of 5")
}

// breakages are ways for an agent to make the next one impossible to start.
var breakages = []struct {
	name string
	// notHere is why this doesn't apply to this system, or "".
	notHere string
	do      func(*agent)
}{
	{"claude is deleted", only(!onWindows, "Windows can't delete a running program"), func(a *agent) { a.check(os.Remove(a.program())) }},
	{"claude is not executable", only(!onWindows, "Windows has no executable bit"), func(a *agent) {
		// A new file, because other tests share the program.
		a.check(os.Remove(a.program()))
		a.check(os.WriteFile(a.program(), nil, 0o644))
	}},
	{"claude is renamed", only(onWindows, "deleting it covers this, except on Windows"), func(a *agent) { a.check(os.Rename(a.program(), a.program()+".gone")) }},
	{"the logs are deleted", "", func(a *agent) { a.check(os.RemoveAll(".bloodkeep/logs")) }},
}

// only is the reason not to do something, unless it applies here.
func only(applies bool, reason string) string {
	if applies {
		return ""
	}
	return reason
}

const envBreakage = "FAKE_BREAKAGE"

var breaksTheNextStart = newAgent(func(a *agent) {
	for _, breakage := range breakages {
		if breakage.name == os.Getenv(envBreakage) {
			a.commit("work", "Before: "+breakage.name)
			a.write("work", "unfinished\n")
			breakage.do(a)
			a.succeed()
			return
		}
	}
	a.check(fmt.Errorf("unknown breakage"))
})

func TestRunStillReportsIfTheNextIterationCannotStart(t *testing.T) {
	t.Parallel()
	for _, breakage := range breakages {
		t.Run(breakage.name, func(t *testing.T) {
			if breakage.notHere != "" {
				skip(t, breakage.notHere)
			}
			w := newProject(t)
			w.use(breaksTheNextStart)
			w.env = append(w.env, envBreakage+"="+breakage.name)
			r := w.bloodkeep("run", "--iteration-limit", "3")
			r.expectCode(1)
			r.expectOut("Failed: ", "Iterations: 1 of 3", "All done.", "Before: "+breakage.name)
			_, logs, _ := strings.Cut(r.out, "\nLogs:")
			if strings.Count(logs, ".log\n") != 1 {
				t.Fatalf("listed a log that was never written: %s", r.out)
			}
			r.expectErr("iteration 1 left uncommitted changes")
			expectLacks(t, r.err, "iteration 2")
		})
	}
}

var commitsOnANewBranch = newAgent(func(a *agent) {
	a.git("checkout", "-q", "-b", fmt.Sprintf("task%d", a.iteration), "main")
	a.commit(fmt.Sprintf("file%d", a.iteration), fmt.Sprintf("Commit number %d", a.iteration))
	a.succeed()
})

func TestRunListsCommitsFromEveryBranchUsed(t *testing.T) {
	w := newProject(t)
	w.use(commitsOnANewBranch)
	r := w.bloodkeep("run", "--iteration-limit", "2")
	r.expectCode(0)
	r.expectOut("Commit number 1", "Commit number 2")
}

var finishesTheWorkSecond = newAgent(func(a *agent) {
	if a.iteration == 1 {
		a.write("work", "unfinished\n")
	} else {
		a.commit("work", "Finish the work")
	}
	a.succeed()
})

func TestRunWarnsAboutUncommittedChangesAndContinues(t *testing.T) {
	w := newProject(t)
	w.use(finishesTheWorkSecond)
	r := w.bloodkeep("run", "--iteration-limit", "2")
	r.expectCode(0)
	w.expectStarts(2)
	r.expectErr("iteration 1 left uncommitted changes")
	expectLacks(t, r.err, "iteration 2")
}

var isBlocked = newAgent(func(a *agent) {
	a.commit(fmt.Sprintf("file%d", a.iteration), fmt.Sprintf("Commit number %d", a.iteration))
	a.finish("ok", fmt.Sprintf("blocked %d", a.iteration), "git push")
})

func TestRunSummaryCoversEveryIteration(t *testing.T) {
	w := newProject(t)
	w.use(isBlocked)
	r := w.bloodkeep("run", "--iteration-limit", "2")
	r.expectCode(0)
	r.expectOut("Commit number 1", "Commit number 2", "Bash: blocked 1", "Bash: blocked 2")
	expectEqual(t, "times that git push is listed", strings.Count(r.out, "git push"), 1)
}

func TestRunRefusesABadIterationLimit(t *testing.T) {
	w := newProject(t)
	w.use(succeeds)
	for _, limit := range []string{"0", "-1", "many", ""} {
		w.expectRefused(w.bloodkeep("run", "--iteration-limit", limit), "--iteration-limit")
	}
	w.expectRefused(w.bloodkeep("run", "--iteration-limit"))
	w.append(".bloodkeep/config.toml", "iteration_limit = 0\n")
	w.expectRefused(w.bloodkeep("run"), "iteration_limit")
}

func TestRunUsesTheConfiguredModel(t *testing.T) {
	w := newProject(t)
	w.configure(`model = "opus"`)
	w.use(succeeds)
	w.bloodkeep("run").expectCode(0)
	expectContains(t, readAny(w.agentFile("args")), "--model opus")
}

func TestRunRefusesABadConfig(t *testing.T) {
	w := newProject(t)
	w.use(succeeds)
	for _, config := range []string{"sandbox = \"none\"\nmodle = \"opus\"\n", "model = 5\n", "sandbox =\n", "\n"} {
		w.write(".bloodkeep/config.toml", config)
		w.expectRefused(w.bloodkeep("run"), "config.toml")
	}
	w.write(".bloodkeep/config.toml", "sandbox = \"docker\"\n")
	w.expectRefused(w.bloodkeep("run"), "sandbox")
}

func TestRunRefusesWithoutAConfigOrPrompt(t *testing.T) {
	w := newProject(t)
	w.use(succeeds)
	w.write(".bloodkeep/prompt.md", " \n")
	w.expectRefused(w.bloodkeep("run"), "prompt.md")
	w.remove(".bloodkeep/prompt.md")
	w.expectRefused(w.bloodkeep("run"), "prompt.md")
	w.remove(".bloodkeep")
	w.expectRefused(w.bloodkeep("run"), "bloodkeep init")
}

func TestRunRefusesIfClaudeIsMissing(t *testing.T) {
	w := newProject(t)
	w.expectRefused(w.bloodkeep("run"), "can't find `claude`")
}

var worksUntilToldToStop = newAgent(func(a *agent) {
	a.useBash("make test")
	a.waitFor("go")
	a.succeed()
})

func TestRunShowsProgressWhileTheAgentWorks(t *testing.T) {
	w := newProject(t)
	w.use(worksUntilToldToStop)
	run := w.start("run")
	waitFor(t, "progress", func() bool { return strings.Contains(readAny(run.outPath), "Bash: make test") })
	expectEqual(t, "the run had ended", run.ended(), false)
	w.letGo()
	r := run.wait()
	r.expectCode(0)
	r.expectOut("All done.")
}

var printsManyThings = newAgent(func(a *agent) {
	a.print(`{"type":"system","subtype":"init"}`)
	a.warn("a warning")
	a.succeed()
	fmt.Print("no line break")
})

func TestRunLogsTheFullOutput(t *testing.T) {
	w := newProject(t)
	w.use(printsManyThings)
	r := w.bloodkeep("run")
	r.expectCode(0)
	expectContains(t, w.logText(), `{"type":"system","subtype":"init"}`, "a warning", success, "no line break")
	expectEqual(t, "logs", len(w.logs()), 1)
	r.expectOut(w.logs()[0])
	w.bloodkeep("run").expectCode(0)
	expectEqual(t, "logs after a second run", len(w.logs()), 2)
}

var addsBoth = newAgent(func(a *agent) {
	a.commit("one", "Add one")
	a.commit("two", "Add two")
	a.finish("Added both.", "git push")
})

func TestRunSummaryShowsTheResultCommitsAndBlockedActions(t *testing.T) {
	w := newProject(t)
	w.use(addsBoth)
	r := w.bloodkeep("run")
	r.expectCode(0)
	one, two := w.git("log", "-1", "--format=%h", "HEAD~1"), w.git("log", "-1", "--format=%h")
	r.expectOut("Added both.", one+" Add one\n  "+two+" Add two", "Bash: git push")
	expectLacks(t, r.out, "Set up Bloodkeep")
}

var reportsThreeTimes = newAgent(func(a *agent) {
	a.finish("First.", "git push")
	a.finish("Second.", "npm publish")
	a.finish("Third.", "npm publish")
})

// Claude Code reports again if a background command ends after its first result.
func TestRunKeepsBlockedActionsFromEveryResult(t *testing.T) {
	w := newProject(t)
	w.use(reportsThreeTimes)
	r := w.bloodkeep("run")
	r.expectCode(0)
	r.expectOut("Third.", "Bash: git push")
	expectEqual(t, "times that npm publish is listed", strings.Count(r.out, "npm publish"), 1)
}

var commitsEverything = newAgent(func(a *agent) {
	a.git("add", ".")
	a.git("commit", "-qm", "Very first")
	a.succeed()
})

func TestRunListsTheFirstCommitsOfARepo(t *testing.T) {
	w := newProject(t)
	w.remove(".git")
	w.git("init", "-q")
	w.git("checkout", "-q", "-b", "work")
	w.use(commitsEverything)
	r := w.bloodkeep("run", "--allow-dirty")
	r.expectCode(0)
	r.expectOut("Very first")
}

var breaksPartway = newAgent(func(a *agent) {
	a.commit("one", "Add one")
	a.write("two", "unfinished\n")
	a.warn("it broke")
	os.Exit(3)
})

func TestRunFailsWithTheAgentAndKeepsItsWork(t *testing.T) {
	w := newProject(t)
	w.use(breaksPartway)
	r := w.bloodkeep("run")
	r.expectCode(1)
	r.expectOut("code 3", "it broke", "Add one")
	w.expectWorkKept()
}

// expectWorkKept checks that an agent's commit "Add one" and unfinished file `two` are still there.
func (w *workspace) expectWorkKept() {
	w.t.Helper()
	expectEqual(w.t, "the last commit", w.git("log", "-1", "--format=%s"), "Add one")
	w.expectExists("two")
}

var isNotLoggedIn = newAgent(func(a *agent) {
	a.print(`{"type":"result","subtype":"success","is_error":true,"result":"Not logged in"}`)
})

func TestRunFailsIfTheResultIsAnError(t *testing.T) {
	w := newProject(t)
	w.use(isNotLoggedIn)
	r := w.bloodkeep("run")
	r.expectCode(1)
	r.expectOut("Not logged in")
}

var saysHello = newAgent(func(a *agent) { a.print("hello") })

func TestRunFailsIfThereIsNoResult(t *testing.T) {
	w := newProject(t)
	w.use(saysHello)
	r := w.bloodkeep("run")
	r.expectCode(1)
	r.expectOut("without a result")
}

var leavesProcesses = newAgent(func(a *agent) {
	a.startSleeper()
	a.start(startFake(a.dir, "fake-noise"))
	a.succeed()
})

func TestRunStopsWhatTheAgentLeavesBehind(t *testing.T) {
	w := newProject(t)
	w.use(leavesProcesses)
	r := w.bloodkeep("run")
	r.expectCode(0)
	if r.took > 30*time.Second {
		t.Fatalf("took %v", r.took)
	}
	w.expectStopped(3)
}

var speaksLater = newAgent(func(a *agent) {
	signal.Ignore(syscall.SIGPIPE)
	time.Sleep(500 * time.Millisecond)
	a.say("hello")
	time.Sleep(5 * time.Second)
	a.save("late", "")
})

func TestRunStopsTheAgentIfNobodyReadsTheProgress(t *testing.T) {
	w := newProject(t)
	w.use(speaksLater)
	reader, writer, err := os.Pipe()
	w.check(err)
	cmd := exec.Command(suite.bloodkeep, "run")
	cmd.Stdout = writer
	run := w.startCommand(cmd)
	w.check(writer.Close())
	_, err = bufio.NewReader(reader).ReadString('\n')
	w.check(err)
	w.check(reader.Close())
	run.wait()
	w.expectStopped(1)
	if exists(w.agentFile("late")) {
		t.Fatal("the agent wasn't stopped")
	}
}

var closesItsOutput = newAgent(func(a *agent) {
	a.succeed()
	a.check(os.Stdout.Close())
	a.check(os.Stderr.Close())
	time.Sleep(time.Second)
	a.write("late", "late\n")
})

func TestRunWaitsForAnAgentThatClosesItsOutput(t *testing.T) {
	w := newProject(t)
	w.use(closesItsOutput)
	w.bloodkeep("run").expectCode(0)
	w.expectExists("late")
}

var isNoisy = newAgent(func(a *agent) {
	_, err := os.Stderr.WriteString(strings.Repeat("x", 5_000_000))
	a.check(err)
	a.succeed()
})

func TestRunSurvivesHeavyErrorOutput(t *testing.T) {
	w := newProject(t)
	w.use(isNoisy)
	w.bloodkeep("run").expectCode(0)
	if size := len(w.logText()); size <= 5_000_000 {
		t.Fatalf("the log is incomplete: %d bytes", size)
	}
}

func TestRunSendsALongPrompt(t *testing.T) {
	w := newProject(t)
	prompt := strings.Repeat("x", 500_000)
	w.write(".bloodkeep/prompt.md", prompt)
	w.git("commit", "-qam", "Change the prompt")
	w.use(savesThePrompt)
	w.bloodkeep("run").expectCode(0)
	if got := readAny(w.agentFile("prompt1")); got != prompt {
		t.Fatalf("the prompt was changed: %d bytes", len(got))
	}
	// An agent that never reads it mustn't stall the run.
	w.use(succeeds)
	w.bloodkeep("run").expectCode(0)
}

// Checks the tests themselves.
func TestHarnessHidesTheRealClaude(t *testing.T) {
	for _, dir := range suite.path {
		if found, _ := filepath.Glob(filepath.Join(dir, "claude")); len(found) > 0 || hasAny(dir, "claude.exe", "claude.com") {
			t.Fatalf("the tests could start the real Claude Code, in %s", dir)
		}
	}
}
