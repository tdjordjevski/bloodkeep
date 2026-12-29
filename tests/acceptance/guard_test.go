package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// What stops `bloodkeep run` from starting

var succeeds = newAgent(func(a *agent) { a.succeed() })

// newGuardedProject is a project whose agent succeeds without doing anything.
func newGuardedProject(t *testing.T) *workspace {
	t.Helper()
	w := newProject(t)
	w.use(succeeds)
	return w
}

// expectRefused checks that a run was refused, for reasons that contain these, without ever starting an agent.
func (w *workspace) expectRefused(r result, reasons ...string) {
	w.t.Helper()
	r.expectCode(2)
	r.expectErr(reasons...)
	w.expectNoAgent()
}

func TestGuardRefusesTheDefaultBranchUnlessAFlagAllowsIt(t *testing.T) {
	w := newGuardedProject(t)
	w.git("checkout", "-q", "main")
	w.expectRefused(w.bloodkeep("run"), "`main`", "--allow-default-branch", "allow_default_branch = true")
	w.bloodkeep("run", "--allow-default-branch").expectCode(0)
	w.expectStarts(1)
}

func TestGuardConfigCanAllowTheDefaultBranch(t *testing.T) {
	w := newGuardedProject(t)
	w.git("checkout", "-q", "main")
	w.configure("allow_default_branch = false")
	w.expectRefused(w.bloodkeep("run"), "`main`")
	w.write(".bloodkeep/config.toml", "sandbox = \"none\"\nallow_default_branch = true\n")
	w.git("commit", "-qam", "Allow the default branch")
	w.bloodkeep("run").expectCode(0)
	w.expectStarts(1)
}

func TestGuardRefusesADetachedHeadUnlessAllowed(t *testing.T) {
	w := newGuardedProject(t)
	w.git("checkout", "-q", "--detach")
	w.expectRefused(w.bloodkeep("run"), "detached", "--allow-default-branch")
	w.bloodkeep("run", "--allow-default-branch").expectCode(0)
	w.configure("allow_default_branch = true")
	w.bloodkeep("run").expectCode(0)
	w.expectStarts(2)
}

func TestGuardProtectsMainAndMasterWithoutAnOriginHead(t *testing.T) {
	w := newGuardedProject(t)
	w.git("branch", "master")
	for _, branch := range []string{"main", "master"} {
		w.git("checkout", "-q", branch)
		w.expectRefused(w.bloodkeep("run"), "`"+branch+"`")
	}
}

func TestGuardProtectsOnlyTheBranchOriginHeadNames(t *testing.T) {
	w := newGuardedProject(t)
	// A slash, because the whole name has to count.
	w.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/release/next")
	w.git("checkout", "-q", "-b", "release/next")
	w.expectRefused(w.bloodkeep("run"), "`release/next`")
	w.git("checkout", "-q", "main")
	w.bloodkeep("run").expectCode(0)
	w.git("checkout", "-q", "-b", "next")
	w.bloodkeep("run").expectCode(0)
	w.expectStarts(2)
}

// Where file names ignore case, `git checkout MAIN` ends up on `main` but calls it `MAIN`.
func TestGuardProtectsTheDefaultBranchInAnyLetterCase(t *testing.T) {
	w := newGuardedProject(t)
	w.git("symbolic-ref", "HEAD", "refs/heads/MAIN")
	w.expectRefused(w.bloodkeep("run"), "`MAIN`")
	w.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/Trunk")
	w.git("symbolic-ref", "HEAD", "refs/heads/trunk")
	w.expectRefused(w.bloodkeep("run"), "`trunk`")
}

func TestGuardProtectsTheDefaultBranchBeforeItsFirstCommit(t *testing.T) {
	w := newGuardedProject(t)
	w.remove(".git")
	w.git("init", "-q")
	w.expectRefused(w.bloodkeep("run"), "`main`")
}

func TestGuardNeverUsesTheNetwork(t *testing.T) {
	w := newGuardedProject(t)
	w.git("remote", "add", "origin", "git@example.invalid:someone/repo.git")
	w.install("fake-ssh")
	w.env = append(w.env, "GIT_SSH_COMMAND=fake-ssh")
	used := filepath.Join(w.dir, "network")
	// Checks that the fake would notice.
	if _, err := w.tryGit("fetch", "-q"); err == nil || !exists(used) {
		t.Fatalf("git fetch should have failed in the fake ssh: %v", err)
	}
	w.check(os.Remove(used))
	w.bloodkeep("run").expectCode(0)
	w.git("checkout", "-q", "main")
	w.bloodkeep("run").expectCode(2)
	if exists(used) {
		t.Fatal("the network was used")
	}
}

func TestGuardRefusesUncommittedChangesUnlessAllowed(t *testing.T) {
	t.Parallel()
	for _, change := range []struct {
		name, shown string
		make        func(*workspace)
	}{
		{"changed", "README.md", func(w *workspace) { w.append("README.md", "more\n") }},
		{"staged", "README.md", func(w *workspace) { w.append("README.md", "more\n"); w.git("add", "README.md") }},
		{"deleted", "README.md", func(w *workspace) { w.remove("README.md") }},
		{"new", "new file", func(w *workspace) { w.write("new file", "new\n") }},
		{"new in a folder", "sub/", func(w *workspace) { w.write("sub/deep/file", "new\n") }},
	} {
		t.Run(change.name, func(t *testing.T) {
			w := newGuardedProject(t)
			change.make(w)
			w.expectRefused(w.bloodkeep("run"), "uncommitted changes", "--allow-dirty", change.shown)
			w.bloodkeep("run", "--allow-dirty").expectCode(0)
			w.expectStarts(1)
		})
	}
}

func TestGuardFindsNewFilesEvenIfGitStatusHidesThem(t *testing.T) {
	w := newGuardedProject(t)
	w.git("config", "status.showUntrackedFiles", "no")
	w.write("new", "new\n")
	w.mkdir("sub")
	w.cwd = w.path("sub")
	w.expectRefused(w.bloodkeep("run"), "uncommitted changes")
}

func TestGuardShortensALongListOfChanges(t *testing.T) {
	w := newGuardedProject(t)
	for n := 100; n <= 150; n++ {
		w.write(fmt.Sprintf("new%d", n), "")
	}
	r := w.bloodkeep("run")
	w.expectRefused(r, "new100", "41 more")
	expectLacks(t, r.err, "new150")
}

func TestGuardAcceptsIgnoredFiles(t *testing.T) {
	w := newGuardedProject(t)
	w.write(".gitignore", "*.tmp\n")
	w.git("add", ".gitignore")
	w.git("commit", "-qm", "Ignore temporary files")
	w.write("one.tmp", "")
	w.bloodkeep("run").expectCode(0)
}

func TestGuardEachOverrideAllowsOnlyItsOwnCheck(t *testing.T) {
	w := newGuardedProject(t)
	w.git("checkout", "-q", "main")
	w.write("new", "new\n")
	w.expectRefused(w.bloodkeep("run", "--allow-dirty"), "default branch")
	w.expectRefused(w.bloodkeep("run", "--allow-default-branch"), "uncommitted changes")
	w.bloodkeep("run", "--allow-dirty", "--allow-default-branch").expectCode(0)
}

func TestGuardNeverCountsBloodkeepsOwnFilesAsChanges(t *testing.T) {
	w := newGuardedProject(t)
	// Without this, Git sees the logs.
	w.git("rm", "-q", ".bloodkeep/.gitignore")
	w.git("commit", "-qm", "Stop ignoring Bloodkeep's files")
	r := w.bloodkeep("run")
	r.expectCode(0)
	expectLacks(t, r.err, "uncommitted changes")
	w.bloodkeep("run").expectCode(0)
	w.expectStarts(2)
	w.write(".bloodkeep/notes", "new\n")
	r = w.bloodkeep("run")
	r.expectCode(2)
	r.expectErr(".bloodkeep/notes")
	expectLacks(t, r.err, ".bloodkeep/logs")
}

// waits works until the test says go.
var waits = newAgent(func(a *agent) {
	a.save("ready", "")
	a.waitFor("go")
	a.succeed()
})

// startWaitingRun starts a run whose agent works until letGo.
func (w *workspace) startWaitingRun() *running {
	w.t.Helper()
	w.use(waits)
	first := w.start("run")
	w.waitForAgent("ready")
	return first
}

func (w *workspace) letGo() {
	w.t.Helper()
	w.check(os.WriteFile(w.agentFile("go"), nil, 0o644))
}

func TestGuardRefusesASecondRunAndIdentifiesTheFirst(t *testing.T) {
	w := newProject(t)
	first := w.startWaitingRun()
	holder := fmt.Sprintf("process %d,", first.cmd.Process.Pid)
	// An agent may clean up like this, which mustn't release the lock.
	w.git("clean", "-qfdx")
	// The first run is the reason to report, not what its agent has changed so far.
	w.write("work", "unfinished\n")
	w.mkdir("sub")
	top := w.cwd
	w.cwd = w.path("sub")
	for _, args := range [][]string{{"run", "--allow-dirty", "--allow-default-branch"}, {"run"}} {
		r := w.bloodkeep(args...)
		r.expectCode(2)
		r.expectErr(holder)
	}
	w.expectStarts(1)
	w.letGo()
	first.wait().expectCode(0)
	w.cwd = top
	w.remove("work")
	w.bloodkeep("run").expectCode(0)
	w.expectStarts(2)
}

func TestGuardIgnoresTheLockOfACrashedRun(t *testing.T) {
	w := newProject(t)
	first := w.startWaitingRun()
	w.check(first.cmd.Process.Kill())
	first.wait()
	// Even its agent, which is still running, doesn't hold the lock. On Windows, the agent ends with the run.
	if !onWindows && len(stillRunning(w.dir)) != 1 {
		t.Fatal("the agent should have outlived the run")
	}
	w.expectExists(".git/bloodkeep.lock")
	w.use(succeeds)
	r := w.bloodkeep("run")
	w.letGo()
	r.expectCode(0)
}

func TestGuardAllowsRunsInTwoCheckoutsAtOnce(t *testing.T) {
	w := newProject(t)
	w.git("worktree", "add", "-q", "-b", "other", "../other")
	first := w.startWaitingRun()
	w.cwd = filepath.Join(w.dir, "other")
	w.use(succeeds)
	r := w.bloodkeep("run")
	stillWaiting := !first.ended()
	w.letGo()
	r.expectCode(0)
	expectEqual(t, "the first run was still going", stillWaiting, true)
	first.wait().expectCode(0)
}
