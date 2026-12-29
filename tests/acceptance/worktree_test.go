package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Worktree mode: a run on a temporary branch in a worktree of its own

// newWorktreeProject is a project whose config turns worktree mode on.
func newWorktreeProject(t *testing.T, agent fakeAgent) *workspace {
	t.Helper()
	w := newProject(t)
	w.configure("worktree = true")
	w.use(agent)
	return w
}

// temporaryBranches are the branches that worktree mode has made and that still exist.
func (w *workspace) temporaryBranches() []string {
	w.t.Helper()
	return strings.Fields(w.git("for-each-ref", "--format=%(refname:short)", "refs/heads/bloodkeep/"))
}

// worktrees are the folders in which worktree mode has worked and that still exist.
func (w *workspace) worktrees() []string {
	w.t.Helper()
	found, err := filepath.Glob(w.path(".bloodkeep/worktrees/*"))
	w.check(err)
	return found
}

// expectNothingLeft checks that no temporary branch or worktree is left, not even in Git's own records.
func (w *workspace) expectNothingLeft() {
	w.t.Helper()
	expectEqual(w.t, "temporary branches", strings.Join(w.temporaryBranches(), " "), "")
	expectEqual(w.t, "worktrees", strings.Join(w.worktrees(), " "), "")
	expectEqual(w.t, "worktrees that Git knows", strings.Count(w.git("worktree", "list", "--porcelain"), "worktree "), 1)
}

// expectNoChanges checks that the checkout has no uncommitted changes.
func (w *workspace) expectNoChanges() {
	w.t.Helper()
	expectEqual(w.t, "changes", w.git("status", "--porcelain", "--", ".", ":!.bloodkeep/worktrees"), "")
}

// expectKeptBranch checks that the temporary branch was kept with this commit, that the summary says how to
// merge it, and that its worktree is gone. Returns its name.
func (w *workspace) expectKeptBranch(r result, commit string) string {
	w.t.Helper()
	branches := w.temporaryBranches()
	if len(branches) != 1 {
		w.t.Fatalf("expected one temporary branch, got %v\n%s%s", branches, r.out, r.err)
	}
	expectContains(w.t, w.git("log", "--format=%s", branches[0]), commit)
	r.expectOut("Kept the temporary branch "+branches[0], "\n  git merge "+branches[0]+"\n")
	expectEqual(w.t, "worktrees", strings.Join(w.worktrees(), " "), "")
	return branches[0]
}

// commitsWhereItWorks commits in every iteration, and saves its prompt, its folder and its branch.
var commitsWhereItWorks = newAgent(func(a *agent) {
	a.savePrompt()
	folder, err := os.Getwd()
	a.check(err)
	a.save(fmt.Sprintf("folder%d", a.iteration), folder)
	a.commit(fmt.Sprintf("work%d", a.iteration), fmt.Sprintf("Commit number %d", a.iteration))
	a.succeed()
})

func TestWorktreeHoldsEveryIterationAndMergesBack(t *testing.T) {
	w := newProject(t)
	w.setPrompt("From {{SOURCE_BRANCH}} to {{TARGET_BRANCH}}, on !`git branch --show-current`\n")
	w.use(commitsWhereItWorks)
	r := w.bloodkeep("run", "--worktree", "--iteration-limit", "2")
	r.expectCode(0)
	w.expectStarts(2)
	first := readAny(w.agentFile("folder1"))
	expectEqual(t, "the second iteration's folder", readAny(w.agentFile("folder2")), first)
	expectEqual(t, "where the worktree was", filepath.ToSlash(filepath.Dir(first)), filepath.ToSlash(w.path(".bloodkeep/worktrees")))
	prompt := readAny(w.agentFile("prompt2"))
	branch := strings.Fields(prompt)[1]
	expectContains(t, branch, "bloodkeep/")
	expectEqual(t, "the prompt", prompt, "From "+branch+" to work, on "+branch+"\n")

	r.expectOut("Merged into `work`", "Commit number 1", "Commit number 2")
	expectEqual(t, "the branch", w.git("branch", "--show-current"), "work")
	expectContains(t, w.git("log", "--format=%s"), "Commit number 2\nCommit number 1\n")
	w.expectExists("work2")
	expectEqual(t, "logs", len(w.logs()), 2)
	w.expectNothingLeft()
	w.expectNoChanges()
}

func TestWorktreeModeCanBeTurnedOnInTheConfig(t *testing.T) {
	w := newWorktreeProject(t, commitsWhereItWorks)
	w.bloodkeep("run").expectCode(0)
	expectContains(t, readAny(w.agentFile("folder1")), "worktrees")
	w.expectExists("work1")
	w.expectNothingLeft()
}

// commitsWhenTold commits once the test lets it.
var commitsWhenTold = newAgent(func(a *agent) {
	a.save("ready", "")
	a.waitFor("go")
	a.commit("work", "Finish the work")
	a.succeed()
})

// meanwhile runs bloodkeep, and does something in the checkout while the agent works.
func (w *workspace) meanwhile(do func(), args ...string) result {
	w.t.Helper()
	run := w.start(append([]string{"run"}, args...)...)
	w.waitForAgent("ready")
	do()
	w.letGo()
	return run.wait()
}

// followMergeSteps runs the commands that the summary gives for merging.
func (w *workspace) followMergeSteps(r result) {
	w.t.Helper()
	_, steps, _ := strings.Cut(r.out, "To merge it")
	_, steps, _ = strings.Cut(steps, ":\n")
	for _, line := range strings.Split(steps, "\n") {
		if !strings.HasPrefix(line, "  git ") {
			break
		}
		w.git(strings.Fields(line)[1:]...)
	}
}

func TestWorktreeLeavesTheCheckoutFreeAndMergesWithWorkDoneThere(t *testing.T) {
	w := newWorktreeProject(t, commitsWhenTold)
	r := w.meanwhile(func() {
		w.expectMissing("work")
		w.write("mine", "mine\n")
		w.git("add", "mine")
		w.git("commit", "-qm", "Work of my own")
		w.append("README.md", "unfinished\n")
	})
	r.expectCode(0)
	r.expectOut("Merged into `work`")
	expectContains(t, w.git("log", "--format=%s"), "Finish the work", "Work of my own")
	expectEqual(t, "unfinished work", w.read("README.md"), "hello\nunfinished\n")
	w.expectExists("work")
	w.expectNothingLeft()
}

func TestWorktreeKeepsTheBranchOfARunFromTheDefaultBranch(t *testing.T) {
	w := newProject(t)
	w.git("checkout", "-q", "main")
	w.use(commitsWhereItWorks)
	before := w.git("rev-parse", "main")
	r := w.bloodkeep("run", "--worktree")
	r.expectCode(0)
	w.expectKeptBranch(r, "Commit number 1")
	r.expectOut("`main` is the default branch")
	expectLacks(t, r.out, "Merged", "git switch")
	expectEqual(t, "main", w.git("rev-parse", "main"), before)
	w.followMergeSteps(r)
	w.expectExists("work1")
}

func TestWorktreeMergesIntoTheDefaultBranchIfAllowed(t *testing.T) {
	w := newWorktreeProject(t, commitsWhereItWorks)
	w.git("checkout", "-q", "main")
	w.git("merge", "-q", "work")
	w.bloodkeep("run", "--allow-default-branch").expectCode(0)
	w.expectExists("work1")
	w.expectNothingLeft()
	w.configure("allow_default_branch = true")
	w.bloodkeep("run").expectCode(0)
	w.expectExists("work2")
	w.expectNothingLeft()
}

func TestWorktreeKeepsTheBranchOfARunFromADetachedHead(t *testing.T) {
	w := newWorktreeProject(t, commitsWhereItWorks)
	w.git("checkout", "-q", "--detach")
	before := w.git("rev-parse", "HEAD")
	r := w.bloodkeep("run")
	r.expectCode(0)
	w.expectKeptBranch(r, "Commit number 1")
	r.expectOut("detached HEAD")
	expectEqual(t, "HEAD", w.git("rev-parse", "HEAD"), before)
}

// The branch stays, because otherwise the commits would be on none.
func TestWorktreeMergesIntoADetachedHeadIfAllowedAndKeepsTheBranch(t *testing.T) {
	w := newWorktreeProject(t, commitsWhereItWorks)
	w.git("checkout", "-q", "--detach")
	r := w.bloodkeep("run", "--allow-default-branch")
	r.expectCode(0)
	r.expectOut("Merged into the detached HEAD")
	w.expectExists("work1")
	expectEqual(t, "the branch", w.git("branch", "--show-current"), "")
	w.expectKeptBranch(r, "Commit number 1")
}

func TestWorktreeKeepsTheBranchIfTheCheckoutHasMovedOn(t *testing.T) {
	t.Parallel()
	for _, start := range []string{"work", "feature/#1", "HEAD"} {
		t.Run(start, func(t *testing.T) {
			w := newWorktreeProject(t, commitsWhenTold)
			if start == "HEAD" {
				w.git("commit", "-q", "--allow-empty", "-m", "Another")
				w.git("checkout", "-q", "--detach")
			} else if start != "work" {
				w.git("checkout", "-q", "-b", start)
			}
			before := w.git("rev-parse", "HEAD")
			r := w.meanwhile(func() { w.git("checkout", "-q", "HEAD~1") }, "--allow-default-branch")
			r.expectCode(0)
			w.expectKeptBranch(r, "Finish the work")
			r.expectOut("the checkout is no longer")
			expectLacks(t, r.out, "Merged")
			w.expectMissing("work")
			switch start {
			case "HEAD":
				r.expectOut("switch to the branch that should have it")
			case "work":
				expectEqual(t, "the starting branch", w.git("rev-parse", start), before)
				w.followMergeSteps(r)
				expectEqual(t, "the branch", w.git("branch", "--show-current"), start)
				w.expectExists("work")
			default:
				r.expectOut("\n  git switch 'feature/#1'\n  git merge ")
			}
		})
	}
}

var changesTheReadme = newAgent(func(a *agent) {
	a.save("ready", "")
	a.waitFor("go")
	a.write("README.md", "theirs\n")
	a.git("commit", "-qam", "Change the readme")
	a.succeed()
})

func TestWorktreeUndoesAConflictedMerge(t *testing.T) {
	w := newWorktreeProject(t, changesTheReadme)
	before := ""
	r := w.meanwhile(func() {
		w.write("README.md", "mine\n")
		w.git("commit", "-qam", "Change it differently")
		before = w.git("rev-parse", "HEAD")
	})
	r.expectCode(1)
	r.expectOut("Failed: couldn't merge", "conflicts:\n  README.md\n")
	w.expectKeptBranch(r, "Change the readme")
	expectEqual(t, "the starting branch", w.git("rev-parse", "work"), before)
	w.expectNoChanges()
	expectEqual(t, "the file", w.read("README.md"), "mine\n")
}

func TestWorktreeNeverMergesOverUnfinishedWork(t *testing.T) {
	w := newWorktreeProject(t, changesTheReadme)
	before := w.git("rev-parse", "HEAD")
	r := w.meanwhile(func() { w.write("README.md", "unfinished\n") })
	r.expectCode(1)
	r.expectOut("Failed: couldn't merge", "README.md")
	w.expectKeptBranch(r, "Change the readme")
	expectEqual(t, "the starting branch", w.git("rev-parse", "work"), before)
	expectEqual(t, "the file", w.read("README.md"), "unfinished\n")
}

func TestWorktreeLeavesAMergeOfTheUsersOwnAlone(t *testing.T) {
	w := newWorktreeProject(t, commitsWhenTold)
	w.git("checkout", "-q", "-b", "other")
	w.write("README.md", "other\n")
	w.git("commit", "-qam", "Change it elsewhere")
	w.git("checkout", "-q", "work")
	r := w.meanwhile(func() {
		w.write("README.md", "mine\n")
		w.git("commit", "-qam", "Change it here")
		if _, err := w.tryGit("merge", "other"); err == nil {
			t.Error("the merge should have conflicted")
		}
		w.write("README.md", "half resolved\n")
	})
	r.expectCode(1)
	w.expectKeptBranch(r, "Finish the work")
	w.git("rev-parse", "--verify", "MERGE_HEAD")
	expectEqual(t, "the file", w.read("README.md"), "half resolved\n")
}

var commitsAndFails = newAgent(func(a *agent) {
	a.commit("work", "Before it broke")
	os.Exit(3)
})

var fails = newAgent(func(a *agent) { os.Exit(3) })

func TestWorktreeOfAFailedRunIsNotMerged(t *testing.T) {
	w := newWorktreeProject(t, commitsAndFails)
	r := w.bloodkeep("run")
	r.expectCode(1)
	r.expectOut("Before it broke", "the run didn't succeed")
	w.expectKeptBranch(r, "Before it broke")
	w.expectMissing("work")
}

func TestWorktreeOfAFailedRunWithoutCommitsIsRemoved(t *testing.T) {
	w := newWorktreeProject(t, fails)
	r := w.bloodkeep("run")
	r.expectCode(1)
	expectLacks(t, r.out, "Kept")
	w.expectNothingLeft()
}

var commitsAndHangs = newAgent(func(a *agent) {
	a.commit("work", "Before cancelling")
	a.startSleeper()
	a.save("ready", "")
	a.hang()
})

func TestWorktreeOfACancelledRunIsNotMerged(t *testing.T) {
	w := newWorktreeProject(t, commitsAndHangs)
	run := w.start("run")
	w.waitForAgent("ready")
	run.pressCtrlC()
	r := run.wait()
	r.expectCode(130)
	w.expectStopped(2)
	w.expectKeptBranch(r, "Before cancelling")
	w.expectMissing("work")
}

func TestWorktreeOfACancelledRunWithoutCommitsIsRemoved(t *testing.T) {
	w := newWorktreeProject(t, sleeps)
	run := w.start("run")
	w.waitForAgent("ready")
	run.pressCtrlC()
	run.wait().expectCode(130)
	w.expectNothingLeft()
}

func TestWorktreeIsNotMergedOnCtrlCAfterTheAgentHasFinished(t *testing.T) {
	w := newWorktreeProject(t, leavesADetachedProcess)
	w.install("git")
	w.env = append(w.env, envInterrupt+"=log")
	run := w.start("run")
	run.pressCtrlCWhenAsked()
	r := run.wait()
	r.expectCode(130)
	w.expectKeptBranch(r, "Add one")
	w.expectMissing("one")
}

func TestWorktreeMergeIsNotInterruptedByCtrlC(t *testing.T) {
	w := newWorktreeProject(t, leavesADetachedProcess)
	w.install("git")
	w.env = append(w.env, envInterrupt+"=merge")
	run := w.start("run")
	run.pressCtrlCWhenAsked()
	r := run.wait()
	r.expectCode(0)
	r.expectOut("Merged into `work`")
	w.expectExists("one")
	w.expectNothingLeft()
}

var leavesUnfinishedWork = newAgent(func(a *agent) {
	a.commit("work", "Finish some work")
	a.write("more", "unfinished\n")
	a.succeed()
})

func TestWorktreeWithUncommittedChangesIsKept(t *testing.T) {
	w := newWorktreeProject(t, leavesUnfinishedWork)
	r := w.bloodkeep("run")
	r.expectCode(0)
	w.expectExists("work")
	left := w.worktrees()
	if len(left) != 1 {
		t.Fatalf("expected one worktree, got %v", left)
	}
	branch := w.temporaryBranches()[0]
	r.expectOut("Merged into `work`", "Kept the worktree, because it has uncommitted changes", filepath.Base(left[0]),
		"Kept the temporary branch "+branch, "git merge "+branch)
	expectEqual(t, "unfinished work", readAny(filepath.Join(left[0], "more")), "unfinished\n")

	// What it left doesn't count as an uncommitted change in the checkout.
	w.use(succeeds)
	w.bloodkeep("run").expectCode(0)
}

var commitsOnNoBranch = newAgent(func(a *agent) {
	a.git("checkout", "-q", "--detach")
	a.commit("work", "On no branch")
	a.succeed()
})

func TestWorktreeWithCommitsOnNoBranchIsKept(t *testing.T) {
	w := newWorktreeProject(t, commitsOnNoBranch)
	r := w.bloodkeep("run")
	r.expectCode(0)
	r.expectOut("Kept the worktree, because it has commits that aren't on any branch")
	expectEqual(t, "worktrees", len(w.worktrees()), 1)
}

var renamesTheBranch = newAgent(func(a *agent) {
	a.commit("work", "Finish the work")
	a.git("branch", "-m", "feature")
	a.succeed()
})

func TestWorktreeLeavesABranchThatTheAgentRenamed(t *testing.T) {
	w := newWorktreeProject(t, renamesTheBranch)
	r := w.bloodkeep("run")
	r.expectCode(0)
	r.expectOut("Nothing to merge")
	expectContains(t, w.git("log", "--format=%s", "feature"), "Finish the work")
	w.expectNothingLeft()
}

var removesItsWorktree = newAgent(func(a *agent) {
	a.commit("work", "Finish the work")
	folder, err := os.Getwd()
	a.check(err)
	a.check(os.Chdir(a.dir))
	a.git("-C", filepath.Join(a.dir, "repo"), "worktree", "remove", folder)
	a.succeed()
})

func TestWorktreeRemovedByTheAgentStillLeadsToTheSummary(t *testing.T) {
	w := newWorktreeProject(t, removesItsWorktree)
	r := w.bloodkeep("run", "--iteration-limit", "2")
	r.expectCode(1)
	r.expectOut("Iterations: 1 of 2")
	w.expectKeptBranch(r, "Finish the work")
}

var leavesIgnoredFiles = newAgent(func(a *agent) {
	a.write(".gitignore", "*.tmp\n")
	a.commit("work", "Finish the work")
	a.git("add", ".gitignore")
	a.git("commit", "-qm", "Ignore temporary files")
	a.write("one.tmp", "")
	a.startSleeper()
	a.succeed()
})

func TestWorktreeIsRemovedDespiteIgnoredFilesAndProcesses(t *testing.T) {
	w := newWorktreeProject(t, leavesIgnoredFiles)
	w.bloodkeep("run").expectCode(0)
	w.expectNothingLeft()
}

func TestWorktreeModeSaysIfThereIsNothingToMerge(t *testing.T) {
	w := newWorktreeProject(t, succeeds)
	r := w.bloodkeep("run")
	r.expectCode(0)
	r.expectOut("Nothing to merge")
	expectLacks(t, r.out, "Merged", "Kept")
	w.expectNothingLeft()
}

// installHook has Git run a script after it has filled a new worktree.
func (w *workspace) installHook(script string) {
	w.t.Helper()
	w.write(".git/hooks/post-checkout", "#!/bin/sh\n"+script+"\n")
	w.check(os.Chmod(w.path(".git/hooks/post-checkout"), 0o755))
}

func TestWorktreeThatCannotBeCreatedLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	for name, breakIt := range map[string]func(*workspace){
		"while files are written": func(w *workspace) {
			w.write(".gitattributes", "README.md filter=broken\n")
			w.git("add", ".gitattributes")
			w.git("commit", "-qm", "Use a filter")
			// Git may need this to check for uncommitted changes, depending on when the file was written.
			w.git("config", "filter.broken.clean", "cat")
			w.git("config", "filter.broken.smudge", "false")
			w.git("config", "filter.broken.required", "true")
		},
		"after that":  func(w *workspace) { w.installHook("echo it broke >&2; exit 1") },
		"before that": func(w *workspace) { w.write(".bloodkeep/worktrees", "in the way\n") },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorktreeProject(t, succeeds)
			breakIt(w)
			w.expectRefused(w.bloodkeep("run"), "couldn't create a worktree")
			w.expectNothingLeft()
		})
	}
}

func TestWorktreeCreationCanBeCancelled(t *testing.T) {
	w := newWorktreeProject(t, succeeds)
	w.installHook("echo > \"$FAKE_DIR/agent/ready\"; sleep 60")
	run := w.start("run")
	w.waitForAgent("ready")
	run.pressCtrlC()
	r := run.wait()
	r.expectCode(130)
	r.expectOut("Cancelled", "Iterations: 0 of 1")
	w.expectNoAgent()
	w.expectNothingLeft()
}

func TestWorktreeIsRemovedIfTheAgentCannotStart(t *testing.T) {
	w := newProject(t)
	w.expectRefused(w.bloodkeep("run", "--worktree"), "can't find `claude`")
	w.expectNothingLeft()
}

func TestWorktreeModeRefusesWhatItCannotStartFrom(t *testing.T) {
	w := newWorktreeProject(t, succeeds)
	w.append("README.md", "unfinished\n")
	w.expectRefused(w.bloodkeep("run"), "wouldn't be in the agent's worktree", "--allow-dirty")
	w.remove(".git")
	w.git("init", "-q")
	w.expectRefused(w.bloodkeep("run", "--allow-dirty"), "isn't one yet")
}

func TestWorktreeModeRefusesATargetBranchOnADetachedHead(t *testing.T) {
	w := newPrompt(t, "On {{SOURCE_BRANCH}} for {{TARGET_BRANCH}}\n")
	w.git("checkout", "-q", "--detach")
	r := w.bloodkeep("run", "--worktree")
	w.expectRefused(r, "{{TARGET_BRANCH}}", "detached")
	expectLacks(t, r.err, "{{SOURCE_BRANCH}}")
	w.expectNothingLeft()
}

var commitsAnIgnoredFile = newAgent(func(a *agent) {
	a.write("secret.tmp", "theirs\n")
	a.check(os.MkdirAll("cache.tmp", 0o755))
	a.write("cache.tmp/entry", "theirs\n")
	a.git("add", "-f", "secret.tmp", "cache.tmp")
	a.git("commit", "-qm", "Commit ignored files")
	a.succeed()
})

// Git itself would replace ignored files without a word.
func TestWorktreeNeverMergesOverIgnoredFiles(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"secret.tmp", "cache.tmp"} {
		t.Run(name, func(t *testing.T) {
			w := newWorktreeProject(t, commitsAnIgnoredFile)
			w.write(".gitignore", "*.tmp\n")
			w.git("add", ".gitignore")
			w.git("commit", "-qm", "Ignore temporary files")
			w.write(name, "mine\n")
			r := w.bloodkeep("run")
			r.expectCode(1)
			r.expectOut("Failed: couldn't merge", "\n  "+name)
			w.expectKeptBranch(r, "Commit ignored files")
			expectEqual(t, "the file", w.read(name), "mine\n")
		})
	}
}

func TestWorktreeNeverStashesUnfinishedWork(t *testing.T) {
	w := newWorktreeProject(t, changesTheReadme)
	w.git("config", "merge.autoStash", "true")
	r := w.meanwhile(func() { w.write("README.md", "unfinished\n") })
	r.expectCode(1)
	w.expectKeptBranch(r, "Change the readme")
	expectEqual(t, "the file", w.read("README.md"), "unfinished\n")
	expectEqual(t, "stashes", w.git("stash", "list"), "")
}

var leavesCommitsBehind = newAgent(func(a *agent) {
	a.git("checkout", "-q", "--detach")
	a.commit("work", "On no branch")
	a.git("checkout", "-q", "-")
	a.commit("other", "On the branch")
	a.succeed()
})

func TestWorktreeWhereCommitsWereLeftBehindIsKept(t *testing.T) {
	w := newWorktreeProject(t, leavesCommitsBehind)
	r := w.bloodkeep("run")
	r.expectCode(0)
	r.expectOut("Kept the worktree, because it has commits that aren't on any branch")
	expectEqual(t, "worktrees", len(w.worktrees()), 1)
}

var amendsItsCommit = newAgent(func(a *agent) {
	a.commit("work", "First try")
	a.git("commit", "-q", "--amend", "-m", "Second try")
	a.git("checkout", "-q", "--detach")
	a.git("checkout", "-q", "-")
	a.succeed()
})

func TestWorktreeIsRemovedAfterACommitWasReplaced(t *testing.T) {
	w := newWorktreeProject(t, amendsItsCommit)
	w.bloodkeep("run").expectCode(0)
	expectContains(t, w.git("log", "--format=%s"), "Second try")
	w.expectNothingLeft()
}

func TestWorktreeIsNotMergedOnCtrlCRightBeforeTheMerge(t *testing.T) {
	w := newWorktreeProject(t, leavesADetachedProcess)
	w.install("git")
	// Deciding whether to merge is the first thing that needs this.
	w.env = append(w.env, envInterrupt+"=rev-list")
	run := w.start("run")
	run.pressCtrlCWhenAsked()
	r := run.wait()
	r.expectCode(130)
	r.expectOut("Cancelled")
	w.expectKeptBranch(r, "Add one")
	w.expectMissing("one")
}

func TestWorktreeInUseByAnotherProgram(t *testing.T) {
	t.Parallel()
	if !onWindows {
		skip(t, "only Windows keeps a file from being deleted while it's open")
	}
	for _, closes := range []bool{true, false} {
		t.Run(fmt.Sprintf("closes %v", closes), func(t *testing.T) {
			w := newWorktreeProject(t, commitsWhenTold)
			r := w.meanwhile(func() {
				dir := w.worktrees()[0]
				file, err := os.Open(filepath.Join(dir, "README.md"))
				w.check(err)
				if !closes {
					t.Cleanup(func() { file.Close() })
					return
				}
				go func() {
					// Git deletes this too, before it gives up.
					for exists(filepath.Join(dir, ".git")) {
						time.Sleep(10 * time.Millisecond)
					}
					time.Sleep(500 * time.Millisecond)
					file.Close()
				}()
			})
			r.expectCode(0)
			r.expectOut("Merged into `work`")
			if closes {
				w.expectNothingLeft()
			} else {
				r.expectOut("Kept the worktree, because another program is using it", filepath.Base(w.worktrees()[0]))
			}
		})
	}
}
