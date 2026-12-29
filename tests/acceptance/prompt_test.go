package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Filling in the prompt: placeholders and command expressions

// newPrompt is a project with this prompt, and an agent that saves what it gets.
func newPrompt(t *testing.T, prompt string) *workspace {
	t.Helper()
	w := newProject(t)
	w.setPrompt(prompt)
	w.use(savesThePrompt)
	return w
}

// setPrompt changes the project's prompt and commits it.
func (w *workspace) setPrompt(prompt string) {
	w.t.Helper()
	w.write(".bloodkeep/prompt.md", prompt)
	w.git("commit", "-qam", "Change the prompt")
}

// expectPrompt checks what the first agent got.
func (w *workspace) expectPrompt(want string) {
	w.t.Helper()
	expectEqual(w.t, "the prompt", readAny(w.agentFile("prompt1")), want)
}

func TestPromptFillsPlaceholdersFromArguments(t *testing.T) {
	w := newPrompt(t, "Fix #{{ISSUE}} for {{ WHO }}, then close {{ISSUE}}. Keep {{ this one }} and {{.Go}}.\n")
	w.bloodkeep("run", "--arg", "ISSUE=42", "--arg", "WHO=a = b").expectCode(0)
	w.expectPrompt("Fix #42 for a = b, then close 42. Keep {{ this one }} and {{.Go}}.\n")
}

func TestPromptFillsInTheBranches(t *testing.T) {
	w := newPrompt(t, "From {{SOURCE_BRANCH}} to {{TARGET_BRANCH}}\n")
	w.bloodkeep("run").expectCode(0)
	w.expectPrompt("From work to work\n")
}

func TestPromptRefusesToOverrideTheBranches(t *testing.T) {
	w := newPrompt(t, "On {{SOURCE_BRANCH}}\n")
	w.expectRefused(w.bloodkeep("run", "--arg", "SOURCE_BRANCH=x"), "SOURCE_BRANCH")
	w.expectRefused(w.bloodkeep("run", "--arg", "TARGET_BRANCH=x"), "TARGET_BRANCH")
}

func TestPromptRefusesAPlaceholderWithoutAValue(t *testing.T) {
	w := newPrompt(t, "{{ONE}} {{TWO}} {{THREE}}\n")
	r := w.bloodkeep("run", "--arg", "TWO=2")
	w.expectRefused(r, "{{ONE}}", "{{THREE}}")
	expectLacks(t, r.err, "{{TWO}}")
	w.setPrompt("!`echo {{INSIDE}}`\n")
	w.expectRefused(w.bloodkeep("run"), "{{INSIDE}}")
}

func TestPromptRefusesABranchPlaceholderOnADetachedHead(t *testing.T) {
	w := newPrompt(t, "On {{SOURCE_BRANCH}}\n")
	w.git("checkout", "-q", "--detach")
	w.expectRefused(w.bloodkeep("run", "--allow-default-branch"), "{{SOURCE_BRANCH}}", "detached")
}

func TestPromptRefusesABadArgument(t *testing.T) {
	w := newPrompt(t, "{{KEY}}\n")
	for _, arg := range []string{"KEY", "=value", "A KEY=value", "1KEY=value", ""} {
		w.expectRefused(w.bloodkeep("run", "--arg", arg), "--arg")
	}
	w.expectRefused(w.bloodkeep("run", "--arg", "KEY=1", "--arg", "KEY=2"), "KEY", "more than once")
}

func TestPromptWarnsAboutAnUnusedArgument(t *testing.T) {
	w := newPrompt(t, "{{KEY}}\n")
	r := w.bloodkeep("run", "--arg", "KEY=", "--arg", "OTHER=1")
	r.expectCode(0)
	r.expectErr("warning", "OTHER")
	w.expectPrompt("\n")
}

func TestPromptReplacesCommandsWithTheirOutput(t *testing.T) {
	w := newPrompt(t, "Commits:\n!`git log --format=%s -n 1; echo ignored >&2`\nBash: !`[[ -n $BASH_VERSION ]] && printf yes`.\nNothing: !`true`.\n")
	w.bloodkeep("run").expectCode(0)
	w.expectPrompt("Commits:\nChange the prompt\nBash: yes.\nNothing: .\n")
}

func TestPromptRunsCommandsWhereTheAgentWorks(t *testing.T) {
	w := newPrompt(t, "!`cat README.md; ls -d .bloodkeep`\n")
	w.mkdir("sub")
	w.cwd = w.path("sub")
	w.bloodkeep("run").expectCode(0)
	w.expectPrompt("hello\n.bloodkeep\n")
}

var savesThePromptAndCommits = newAgent(func(a *agent) {
	a.savePrompt()
	a.commit(fmt.Sprintf("work%d", a.iteration), "Finish the work")
	a.succeed()
})

func TestPromptRunsCommandsAgainForEveryIteration(t *testing.T) {
	w := newPrompt(t, "!`git log --format=%s -n 1`\n")
	w.use(savesThePromptAndCommits)
	w.bloodkeep("run", "--iteration-limit", "2").expectCode(0)
	expectEqual(t, "the first prompt", readAny(w.agentFile("prompt1")), "Change the prompt\n")
	expectEqual(t, "the second prompt", readAny(w.agentFile("prompt2")), "Finish the work\n")
}

// unsafeValues would each do something else than print themselves if a shell read them.
var unsafeValues = []string{
	"two  words",
	"it's",
	`say "hi"`,
	`'; touch pwned; '`,
	`"; touch pwned; "`,
	"$(touch pwned)",
	"`touch pwned`",
	"!`touch pwned`",
	"; touch pwned #",
	"& touch pwned &",
	"| touch pwned",
	"> pwned",
	"$HOME ${HOME} $'\\x41'",
	`back\slash \\ \`,
	"line one\nline two; touch pwned",
	"* ? [a-z] {a,b} ~ !!",
	`x" {a,b} "{c,d}`,
	`{a,b}' {c,d}`,
	"-n",
	"<!-- {{KEY}} -->",
	"é 日本",
	"",
}

func TestPromptKeepsUnsafeValuesWholeInCommands(t *testing.T) {
	w := newPrompt(t, strings.Join([]string{
		"!`printf '[%s]' {{KEY}} end`",
		"!`printf '[%s]' \"a {{KEY}} b\" end`",
		"!`printf '[%s]' 'a {{KEY}} b' end`",
		"!`printf '[%s]' \"$(printf '%s.' {{KEY}})\" end`",
		"!`printf '[%s]' \"$(printf '%s.' \"{{KEY}}\")\" end`",
		"!`: ${HOME} $'it\\'s' \"it's\" # don't\nprintf '[%s]' {{KEY}} end`",
		"{{KEY}}",
	}, "\n")+"\n")
	for _, value := range unsafeValues {
		// So that every agent is the first.
		w.check(os.RemoveAll(w.agentFile("starts")))
		w.bloodkeep("run", "--arg", "KEY="+value).expectCode(0)
		w.expectPrompt("[" + value + "][end]\n[a " + value + " b][end]\n[a " + value + " b][end]\n[" + value + ".][end]\n[" + value + ".][end]\n[" + value + "][end]\n" + value + "\n")
		w.expectMissing("pwned")
	}
}

func TestPromptLeavesCommandsInCommentsAlone(t *testing.T) {
	prompt := "<!-- Off: !`touch pwned {{MISSING}}`\n!`touch pwned` -->!`echo on`<!-- !`touch pwned`\n"
	w := newPrompt(t, prompt)
	w.bloodkeep("run").expectCode(0)
	w.expectPrompt(strings.Replace(prompt, "!`echo on`", "on", 1))
	w.expectMissing("pwned")
}

func TestPromptRefusesAPlaceholderThatCannotBeQuoted(t *testing.T) {
	w := newPrompt(t, "x\n")
	for _, command := range []string{"echo ${{KEY}}", "cat <<END\n{{KEY}}\nEND", "echo $(({{KEY}} + 1))", `echo "$[{{KEY}}]"`, "x[{{KEY}}]=1"} {
		w.setPrompt("!`" + command + "`\n")
		w.expectRefused(w.bloodkeep("run", "--arg", "KEY=1"), "{{KEY}}", "quotes")
	}
}

func TestPromptStopsTheRunIfACommandFails(t *testing.T) {
	w := newPrompt(t, "!`touch before`!`echo {{KEY}}; echo it broke >&2; exit 7`!`touch after`\n")
	r := w.bloodkeep("run", "--iteration-limit", "3", "--arg", "KEY=some value")
	r.expectCode(1)
	w.expectNoAgent()
	r.expectOut("Failed: ", "echo 'some value'; echo it broke", "code 7", "it broke\n", "Iterations: 0 of 3", "Logs: none")
	w.expectExists("before")
	w.expectMissing("after")
}

func TestPromptStopsTheRunIfACommandFailsLater(t *testing.T) {
	w := newPrompt(t, "!`test ! -e work1 || { echo already there >&2; false; }`\n")
	w.use(savesThePromptAndCommits)
	r := w.bloodkeep("run", "--iteration-limit", "3")
	r.expectCode(1)
	w.expectStarts(1)
	r.expectOut("already there", "code 1", "Iterations: 1 of 3", "Finish the work")
}

func TestPromptShowsBashsOwnErrors(t *testing.T) {
	w := newPrompt(t, "!`echo 'unfinished`\n")
	r := w.bloodkeep("run")
	r.expectCode(1)
	w.expectNoAgent()
	r.expectOut("Failed: ", "echo 'unfinished", "unexpected EOF")
}

func TestPromptCommandsHaveNoInput(t *testing.T) {
	w := newPrompt(t, "[!`cat`]\n")
	w.bloodkeep("run").expectCode(0)
	w.expectPrompt("[]\n")
}

func TestPromptHandlesHeavyOutput(t *testing.T) {
	long := strings.Repeat("x", 300_000)
	w := newPrompt(t, "!`cat big; cat big >&2`\n")
	w.write("big", long)
	w.bloodkeep("run", "--allow-dirty").expectCode(0)
	w.expectPrompt(long + "\n")
}

func TestPromptDoesNotWaitForWhatACommandLeavesRunning(t *testing.T) {
	w := newPrompt(t, "!`lingers & until [ -e ../lingering ]; do sleep 0.05; done; echo done`\n")
	w.install("lingers")
	r := w.bloodkeep("run")
	r.expectCode(0)
	w.expectPrompt("done\n")
	if r.took > 30*time.Second {
		t.Fatalf("took %v", r.took)
	}
	w.expectStopped(2)
}

func TestPromptCtrlCStopsACommand(t *testing.T) {
	w := newPrompt(t, "!`echo waiting; lingers`\n")
	w.install("lingers")
	run := w.start("run")
	waitFor(t, "the command", func() bool { return exists(filepath.Join(w.dir, "lingering")) })
	run.pressCtrlC()
	r := run.wait()
	r.expectCode(130)
	w.expectNoAgent()
	r.expectOut("Cancelled", "Iterations: 0 of 1")
	w.expectStopped(1)
}

// On Windows, plain `bash` can start WSL.
func TestPromptFindsBashThroughGitOnWindows(t *testing.T) {
	if !onWindows {
		skip(t, "Bash comes from PATH, except on Windows")
	}
	w := newPrompt(t, "!`uname -s`\n")
	w.install("bash")
	w.bloodkeep("run").expectCode(0)
	if got := readAny(w.agentFile("prompt1")); !strings.HasPrefix(got, "MINGW") && !strings.HasPrefix(got, "MSYS") {
		t.Fatalf("not Git Bash: %s", got)
	}
}
