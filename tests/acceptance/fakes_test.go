package acceptance

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Programs that the tests need, all played by the test program itself. Real programs start them, so
// what they need to know is in their environment.

const (
	envDir   = "FAKE_DIR"      // the test's folder
	envAgent = "FAKE_AGENT"    // which agent `claude` is
	envGit   = "FAKE_REAL_GIT" // the Git that the fake one passes on to
	// envInterrupt is the Git command during which the fake Git asks for Ctrl-C.
	envInterrupt = "FAKE_INTERRUPT"
)

// ctrlCRequest is the file by which a fake asks its test to press Ctrl-C.
const ctrlCRequest = "press-ctrl-c"

const completionSignal = "<promise>COMPLETE</promise>"

// What a successful agent prints last.
const success = `{"type":"result","subtype":"success","is_error":false,"result":"All done.","permission_denials":[]}`

// agents holds what each fake agent does. The fake `claude` is the same program as the tests, so an
// agent has the same number in both.
var agents []func(*agent)

// fakeAgent is an agent's number, plus 1 so that 0 means none.
type fakeAgent int

// newAgent makes an agent. It has to be called while the program starts, for a package's variable.
func newAgent(work func(*agent)) fakeAgent {
	agents = append(agents, work)
	return fakeAgent(len(agents))
}

func fakeEnvironment(dir string, agent fakeAgent) []string {
	return []string{envDir + "=" + dir, envAgent + "=" + strconv.Itoa(int(agent)), envGit + "=" + suite.git}
}

// actAsFake plays the part that this program was started for and exits, or returns if that's running the tests.
func actAsFake() {
	dir := os.Getenv(envDir)
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "fake-guardian":
			cleanUpWhenSuiteEnds(os.Args[2])
			os.Exit(0)
		case "fake-ctrl-c":
			pid, err := strconv.Atoi(os.Args[2])
			if err == nil {
				err = pressCtrlCInConsoleOf(pid)
			}
			exitIf(err)
			os.Exit(0)
		case "fake-sleep":
			time.Sleep(5 * time.Minute)
			os.Exit(0)
		case "fake-noise":
			for {
				fmt.Println("noise")
				fmt.Fprintln(os.Stderr, "noise")
				time.Sleep(time.Millisecond)
			}
		case "fake-parent":
			// A command that's still working, with a process of its own.
			child := sleeperCommand(dir)
			child.Stdout, child.Stderr = os.Stdout, os.Stderr
			exitIf(startRecorded(dir, child))
			_ = child.Wait()
			os.Exit(0)
		case "fake-detach":
			// Ends at once, so what it starts has no parent left.
			exitIf(startRecorded(dir, startFake(dir, "fake-sleep")))
			os.Exit(0)
		}
	}
	if dir == "" {
		return
	}
	switch name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe"); name {
	case "claude":
		actAsClaude(dir)
	case "git":
		actAsGit(dir)
	case "fake-ssh":
		exitIf(os.WriteFile(filepath.Join(dir, "network"), nil, 0o644))
		os.Exit(1)
	case "ps":
		os.Exit(1)
	case "fake-setup":
		actAsSetup(dir)
	case "lingers":
		exitIf(record(dir, os.Getpid()))
		exitIf(os.WriteFile(filepath.Join(dir, "lingering"), nil, 0o644))
		time.Sleep(5 * time.Minute)
		os.Exit(0)
	default:
		// Never the tests, which would start themselves again and again.
		exitIf(fmt.Errorf("no fake is called %s", name))
	}
}

func exitIf(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "fake %s: %v\n", filepath.Base(os.Args[0]), err)
		os.Exit(125)
	}
}

// startFake is a command for one of this program's other parts.
func startFake(dir string, part string) *exec.Cmd {
	program, err := os.Executable()
	exitIf(err)
	cmd := exec.Command(program, part)
	cmd.Env = append(os.Environ(), envDir+"="+dir)
	return cmd
}

func startRecorded(dir string, cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	return record(dir, cmd.Process.Pid)
}

// askForCtrlC has the test press Ctrl-C, and waits until it has.
func askForCtrlC(dir string) {
	request := filepath.Join(dir, ctrlCRequest)
	exitIf(os.WriteFile(request, nil, 0o644))
	// Often, so that an agent exits right after the press.
	for exists(request) {
		time.Sleep(time.Millisecond)
	}
}

// actAsGit asks for Ctrl-C the first time Bloodkeep runs a certain command after an agent has finished.
// That interrupts this too, as in a terminal. Otherwise, it's the real Git.
func actAsGit(dir string) {
	if len(os.Args) > 1 && os.Args[1] == os.Getenv(envInterrupt) && exists(filepath.Join(dir, "agent", "finished")) &&
		os.Mkdir(filepath.Join(dir, "interrupted"), 0o755) == nil {
		askForCtrlC(dir)
		time.Sleep(5 * time.Second)
	}
	cmd := exec.Command(os.Getenv(envGit), os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); cmd.ProcessState == nil {
		exitIf(err)
	}
	os.Exit(cmd.ProcessState.ExitCode())
}

// actAsSetup is a setup command that hangs, with processes of its own like those of an agent.
func actAsSetup(dir string) {
	a := &agent{dir: dir}
	a.check(record(dir, os.Getpid()))
	a.startSleeper()
	a.startCommand()
	a.startDetached()
	a.save("ready", "")
	a.hang()
}

// agent is what a fake agent can do. If anything goes wrong, it exits with 125. It starts in the top folder of the repo.
type agent struct {
	dir string
	// iteration counts from 1, across every run of the test.
	iteration int
}

// actAsClaude saves the arguments and the current folder, then does the agent's work.
func actAsClaude(dir string) {
	a := &agent{dir: dir}
	a.check(record(dir, os.Getpid()))
	number, err := strconv.Atoi(os.Getenv(envAgent))
	a.check(err)
	if number < 1 || number > len(agents) {
		a.check(fmt.Errorf("the test hasn't chosen an agent"))
	}
	cwd, err := os.Getwd()
	a.check(err)
	a.save("args", strings.Join(os.Args[1:], " "))
	a.save("cwd", cwd)
	starts := readAny(a.file("starts")) + "started\n"
	a.save("starts", starts)
	a.iteration = strings.Count(starts, "\n")
	agents[number-1](a)
	os.Exit(0)
}

func (a *agent) check(err error) { exitIf(err) }

// file is where the agent leaves something for the test, which finds it with agentFile.
func (a *agent) file(name string) string { return filepath.Join(a.dir, "agent", name) }

func (a *agent) save(name, content string) {
	a.check(os.WriteFile(a.file(name), []byte(content), 0o644))
}

// waitFor waits up to 30 seconds for a file from the test.
func (a *agent) waitFor(name string) {
	for deadline := time.Now().Add(30 * time.Second); !exists(a.file(name)) && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
}

// savePrompt saves what the agent got as `prompt1`, `prompt2` and so on, after its iteration.
func (a *agent) savePrompt() {
	prompt, err := io.ReadAll(os.Stdin)
	a.check(err)
	a.save(fmt.Sprintf("prompt%d", a.iteration), string(prompt))
}

func (a *agent) print(line string) { fmt.Println(line) }

func (a *agent) warn(line string) { fmt.Fprintln(os.Stderr, line) }

func (a *agent) succeed() { a.print(success) }

// say sends a message of the agent's own.
func (a *agent) say(text string) {
	a.event("assistant", "message", map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}})
}

// useBash reports a tool call.
func (a *agent) useBash(command string) {
	a.event("assistant", "message", map[string]any{"content": []any{
		map[string]any{"type": "tool_use", "name": "Bash", "input": map[string]any{"command": command}},
	}})
}

// finish reports success, and the commands that auto mode blocked.
func (a *agent) finish(message string, blocked ...string) {
	if len(blocked) == 0 {
		a.event("result", "subtype", "success", "is_error", false, "result", message)
		return
	}
	var denials []any
	for _, command := range blocked {
		denials = append(denials, map[string]any{"tool_name": "Bash", "tool_use_id": "t", "tool_input": map[string]any{"command": command}})
	}
	a.event("result", "subtype", "success", "is_error", false, "result", message, "permission_denials", denials)
}

// event prints one, given pairs of a name and a value.
func (a *agent) event(kind string, fields ...any) {
	event := map[string]any{"type": kind}
	for i := 0; i < len(fields); i += 2 {
		event[fields[i].(string)] = fields[i+1]
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetEscapeHTML(false)
	a.check(encoder.Encode(event))
}

func (a *agent) write(name, content string) {
	a.check(os.WriteFile(name, []byte(content), 0o644))
}

func (a *agent) git(args ...string) {
	cmd := exec.Command(os.Getenv(envGit), args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		a.check(fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, output))
	}
}

// commit adds a file, with its name as the content, and commits it.
func (a *agent) commit(name, message string) {
	a.write(name, name+"\n")
	a.git("add", name)
	a.git("commit", "-q", "-m", message)
}

// start starts a process in the agent's group that shares its output, and doesn't wait for it.
func (a *agent) start(cmd *exec.Cmd) {
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	a.check(startRecorded(a.dir, cmd))
}

func (a *agent) startSleeper() { a.start(sleeperCommand(a.dir)) }

// startCommand starts a command with a child, in a group of its own, as Claude Code does. Returns once both run.
func (a *agent) startCommand() {
	before := len(processFiles(a.dir))
	cmd := startFake(a.dir, "fake-parent")
	ownGroup(cmd)
	a.start(cmd)
	for len(processFiles(a.dir)) < before+2 {
		time.Sleep(20 * time.Millisecond)
	}
}

// startDetached leaves a process running that has lost its parent, and whose group doesn't lead back to
// the agent. It isn't the system's own program, because Bloodkeep can't find those on macOS.
func (a *agent) startDetached() {
	cmd := startFake(a.dir, "fake-detach")
	ownGroup(cmd)
	a.check(cmd.Run())
}

// program is the path of the fake `claude` itself.
func (a *agent) program() string { return filepath.Join(a.dir, "bin", executable("claude")) }

// hang does nothing for longer than any test lasts.
func (a *agent) hang() { time.Sleep(5 * time.Minute) }

var onWindows = runtime.GOOS == "windows"
