package acceptance

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// workspace is one test's own folder, outside any Git repo, and the settings of the programs it starts.
type workspace struct {
	t   *testing.T
	dir string
	// cwd is where commands run.
	cwd string
	// env adds to the suite's environment.
	env []string
	// agent is the fake `claude` to use.
	agent fakeAgent
	runs  int
}

// newWorkspace creates an empty folder for a test, and lets the test run alongside others.
func newWorkspace(t *testing.T) *workspace {
	t.Helper()
	t.Parallel()
	return newWorkspaceNow(t)
}

// newWorkspaceNow is newWorkspace without waiting for the tests that run alone.
func newWorkspaceNow(t *testing.T) *workspace {
	t.Helper()
	name := regexp.MustCompile("[^A-Za-z0-9]+").ReplaceAllString(t.Name(), "-")
	dir := filepath.Join(suite.root, name)
	w := &workspace{t: t, dir: dir, cwd: dir}
	// With -count, the same test runs again.
	w.check(os.RemoveAll(dir))
	w.check(os.MkdirAll(filepath.Join(dir, "bin"), 0o755))
	w.check(os.MkdirAll(filepath.Join(dir, "agent"), 0o755))
	t.Cleanup(func() { killRecorded(dir) })
	return w
}

// newRepo is a workspace with a repo that has one commit, on `main`. Commands run at its top.
func newRepo(t *testing.T) *workspace {
	t.Helper()
	w := newWorkspace(t)
	w.createRepo()
	return w
}

// newProject is a repo that's ready for `bloodkeep run`, on the branch `work`, with "Do the work" as its prompt.
func newProject(t *testing.T) *workspace {
	t.Helper()
	w := newWorkspace(t)
	w.createProject()
	return w
}

func (w *workspace) createRepo() {
	w.t.Helper()
	w.cwd = filepath.Join(w.dir, "repo")
	w.mkdir(".")
	w.git("init", "-q")
	w.write("README.md", "hello\n")
	w.git("add", "README.md")
	w.git("commit", "-q", "-m", "First commit")
}

func (w *workspace) createProject() {
	w.t.Helper()
	w.createRepo()
	w.write(".bloodkeep/config.toml", "sandbox = \"none\"\n")
	w.write(".bloodkeep/prompt.md", "Do the work\n")
	w.write(".bloodkeep/.gitignore", "/logs/\n")
	w.git("add", ".bloodkeep")
	w.git("commit", "-q", "-m", "Set up Bloodkeep")
	w.git("checkout", "-q", "-b", "work")
}

// configure adds a line to the project's config and commits it.
func (w *workspace) configure(line string) {
	w.t.Helper()
	w.append(".bloodkeep/config.toml", line+"\n")
	w.git("commit", "-q", "-m", "Configure Bloodkeep", ".bloodkeep/config.toml")
}

// use makes an agent the one that `claude` starts from now on.
func (w *workspace) use(agent fakeAgent) {
	w.t.Helper()
	w.agent = agent
	w.install("claude")
}

// install puts a fake program first on PATH.
func (w *workspace) install(name string) {
	w.t.Helper()
	path := filepath.Join(w.dir, "bin", executable(name))
	if _, err := os.Stat(path); err == nil {
		return
	}
	w.check(os.Link(suite.program, path))
}

// environment is what this test's programs get.
func (w *workspace) environment() []string {
	path := append([]string{filepath.Join(w.dir, "bin")}, suite.path...)
	env := append([]string{}, suite.env...)
	env = append(env, "PATH="+strings.Join(path, string(os.PathListSeparator)))
	env = append(env, fakeEnvironment(w.dir, w.agent)...)
	return append(env, w.env...)
}

// git runs the real Git and returns its output, without the line break at its end.
func (w *workspace) git(args ...string) string {
	w.t.Helper()
	output, err := w.tryGit(args...)
	if err != nil {
		w.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimRight(output, "\r\n")
}

func (w *workspace) tryGit(args ...string) (string, error) {
	cmd := exec.Command(suite.git, args...)
	cmd.Dir = w.cwd
	cmd.Env = w.environment()
	output, err := cmd.CombinedOutput()
	return string(output), err
}

// result is what a user sees of a finished command.
type result struct {
	t        *testing.T
	code     int
	out, err string
	took     time.Duration
}

// running is a bloodkeep that hasn't been waited for.
type running struct {
	w       *workspace
	cmd     *exec.Cmd
	outPath string
	errPath string
	// done is closed when it has ended, after which `took` is set.
	done chan struct{}
	took time.Duration
}

// The longest any bloodkeep may take, which is well over the minute that one test needs.
const patience = 2 * time.Minute

// bloodkeep runs it and waits for it.
func (w *workspace) bloodkeep(args ...string) result {
	w.t.Helper()
	return w.start(args...).wait()
}

// start runs bloodkeep in the background, in a console of its own.
func (w *workspace) start(args ...string) *running {
	w.t.Helper()
	return w.startCommand(exec.Command(suite.bloodkeep, args...))
}

func (w *workspace) startCommand(cmd *exec.Cmd) *running {
	w.t.Helper()
	w.runs++
	base := filepath.Join(w.dir, "output"+strconv.Itoa(w.runs))
	r := &running{w: w, cmd: cmd, outPath: base + ".out", errPath: base + ".err", done: make(chan struct{})}
	cmd.Dir = w.cwd
	cmd.Env = w.environment()
	ownConsole(cmd)
	// Files, because waiting for a pipe would also wait for anything that has inherited it.
	if cmd.Stdout == nil {
		out, err := os.Create(r.outPath)
		w.check(err)
		defer out.Close()
		cmd.Stdout = out
	}
	errors, err := os.Create(r.errPath)
	w.check(err)
	defer errors.Close()
	cmd.Stderr = errors
	started := time.Now()
	w.check(cmd.Start())
	pid := cmd.Process.Pid
	w.check(record(w.dir, pid))
	go func() {
		_ = cmd.Wait()
		r.took = time.Since(started)
		_ = os.Remove(processFile(w.dir, pid))
		close(r.done)
	}()
	return r
}

// wait waits for it to end.
func (r *running) wait() result {
	t := r.w.t
	t.Helper()
	select {
	case <-r.done:
	case <-time.After(patience):
		t.Fatalf("bloodkeep took more than %v\n%s%s", patience, readAny(r.outPath), readAny(r.errPath))
	}
	return result{t: t, code: r.cmd.ProcessState.ExitCode(), out: readAny(r.outPath), err: readAny(r.errPath), took: r.took}
}

func (r *running) ended() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// pressCtrlC presses it in bloodkeep's console.
func (r *running) pressCtrlC() {
	r.w.t.Helper()
	if err := sendCtrlC(r.cmd.Process.Pid); err != nil {
		// It may have ended just before, as it can in a terminal.
		select {
		case <-r.done:
		case <-time.After(time.Second):
			r.w.t.Fatalf("couldn't press Ctrl-C: %v", err)
		}
	}
}

// pressCtrlCWhenAsked waits for a fake program to ask for it with askForCtrlC.
func (r *running) pressCtrlCWhenAsked() {
	r.w.t.Helper()
	request := filepath.Join(r.w.dir, ctrlCRequest)
	waitFor(r.w.t, "a request to press Ctrl-C", func() bool { return exists(request) || r.ended() })
	if !exists(request) {
		r.w.t.Fatalf("bloodkeep ended before Ctrl-C was pressed\n%s%s", readAny(r.outPath), readAny(r.errPath))
	}
	r.pressCtrlC()
	r.w.check(os.Remove(request))
}

func waitFor(t *testing.T, what string, ready func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !ready(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("gave up waiting for %s", what)
		}
	}
}

// waitForAgent waits until the agent has created a file with this name.
func (w *workspace) waitForAgent(name string) {
	w.t.Helper()
	waitFor(w.t, "the agent's file "+name, func() bool { return exists(w.agentFile(name)) })
}

// expectCode checks the exit code.
func (r result) expectCode(code int) {
	r.t.Helper()
	if r.code != code {
		r.t.Fatalf("expected exit code %d, got %d\nstdout: %s\nstderr: %s", code, r.code, r.out, r.err)
	}
}

func (r result) expectOut(wanted ...string) {
	r.t.Helper()
	expectContains(r.t, r.out, wanted...)
}

func (r result) expectErr(wanted ...string) {
	r.t.Helper()
	expectContains(r.t, r.err, wanted...)
}

func expectContains(t *testing.T, text string, wanted ...string) {
	t.Helper()
	for _, want := range wanted {
		if !strings.Contains(text, want) {
			t.Fatalf("expected to find: %s\nin: %s", want, text)
		}
	}
}

func expectLacks(t *testing.T, text string, unwanted ...string) {
	t.Helper()
	for _, bad := range unwanted {
		if strings.Contains(text, bad) {
			t.Fatalf("did not expect to find: %s\nin: %s", bad, text)
		}
	}
}

func expectEqual[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: expected %v, got %v", what, want, got)
	}
}

// expectStarts checks how often the fake agent started.
func (w *workspace) expectStarts(count int) {
	w.t.Helper()
	expectEqual(w.t, "agents started", strings.Count(readAny(w.agentFile("starts")), "\n"), count)
}

// path is a file relative to where commands run.
func (w *workspace) path(name string) string { return filepath.Join(w.cwd, filepath.FromSlash(name)) }

// agentFile is a file that the fake agent saves.
func (w *workspace) agentFile(name string) string { return filepath.Join(w.dir, "agent", name) }

func (w *workspace) check(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *workspace) mkdir(name string) {
	w.t.Helper()
	w.check(os.MkdirAll(w.path(name), 0o755))
}

// write creates or replaces a file, and the folders above it.
func (w *workspace) write(name, content string) {
	w.t.Helper()
	w.mkdir(filepath.Dir(name))
	w.check(os.WriteFile(w.path(name), []byte(content), 0o644))
}

func (w *workspace) append(name, content string) {
	w.t.Helper()
	w.write(name, w.read(name)+content)
}

func (w *workspace) read(name string) string {
	w.t.Helper()
	content, err := os.ReadFile(w.path(name))
	w.check(err)
	return string(content)
}

func (w *workspace) remove(name string) {
	w.t.Helper()
	w.expectExists(name)
	w.check(os.RemoveAll(w.path(name)))
}

func (w *workspace) expectExists(name string) {
	w.t.Helper()
	if !exists(w.path(name)) {
		w.t.Fatalf("missing: %s", name)
	}
}

func (w *workspace) expectMissing(name string) {
	w.t.Helper()
	if exists(w.path(name)) {
		w.t.Fatalf("should not exist: %s", name)
	}
}

// expectNoAgent checks that no agent was started.
func (w *workspace) expectNoAgent() {
	w.t.Helper()
	w.expectStarts(0)
}

// logs are the names of the project's log files.
func (w *workspace) logs() []string {
	w.t.Helper()
	files, err := os.ReadDir(w.path(".bloodkeep/logs"))
	w.check(err)
	var names []string
	for _, file := range files {
		names = append(names, file.Name())
	}
	return names
}

// logText is everything in the project's logs.
func (w *workspace) logText() string {
	w.t.Helper()
	var all strings.Builder
	for _, name := range w.logs() {
		all.WriteString(w.read(".bloodkeep/logs/" + name))
	}
	return all.String()
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// readAny is a file's content, or "" if it can't be read.
func readAny(path string) string {
	content, _ := os.ReadFile(path)
	return string(content)
}

// skipOnWindows skips a test that doesn't apply there.
func skipOnWindows(t *testing.T, reason string) {
	t.Helper()
	if onWindows {
		skip(t, reason)
	}
}

// skip skips a test, and has the suite report it even without -v.
func skip(t *testing.T, reason string) {
	t.Helper()
	skipped.Lock()
	skipped.lines = append(skipped.lines, t.Name()+": "+reason)
	skipped.Unlock()
	t.Skip(reason)
}
