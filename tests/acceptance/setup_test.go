package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Preparing a worktree: files to copy into it, and the setup command

// newSetupProject is a project in worktree mode that ignores `.env` and `*.tmp`, with these lines in its config.
func newSetupProject(t *testing.T, agent fakeAgent, lines ...string) *workspace {
	t.Helper()
	w := newWorktreeProject(t, agent)
	w.write(".gitignore", ".env\n*.tmp\n")
	w.git("add", ".gitignore")
	w.git("commit", "-qm", "Ignore local files")
	w.configure(strings.Join(lines, "\n"))
	return w
}

// savesWhatItFinds saves the files that a test may have put in the worktree.
var savesWhatItFinds = newAgent(func(a *agent) {
	for _, name := range []string{".env", "cache.tmp/deep/entry", "setup.tmp"} {
		a.save(strings.ReplaceAll(name, "/", "-"), readAny(name))
	}
	a.succeed()
})

func TestSetupCopiesFilesAndFoldersBeforeTheCommandRuns(t *testing.T) {
	w := newSetupProject(t, savesWhatItFinds,
		`copy_to_worktree = [".env", "./cache.tmp/", "it's a.tmp"]`,
		`setup_command = "cat .env cache.tmp/deep/entry \"it's a.tmp\" > setup.tmp"`)
	w.write(".env", "SECRET=1\n")
	w.write("cache.tmp/deep/entry", "cached\n")
	w.write("it's a.tmp", "quoted\n")
	r := w.bloodkeep("run")
	r.expectCode(0)
	expectEqual(t, "the copied file", readAny(w.agentFile(".env")), "SECRET=1\n")
	expectEqual(t, "the copied folder", readAny(w.agentFile("cache.tmp-deep-entry")), "cached\n")
	expectEqual(t, "what the setup command saw", readAny(w.agentFile("setup.tmp")), "SECRET=1\ncached\nquoted\n")
	// They're ignored, so they don't keep the worktree.
	w.expectNothingLeft()
	expectEqual(t, "the original", w.read(".env"), "SECRET=1\n")
	w.expectMissing("setup.tmp")
}

var savesModesAndLinks = newAgent(func(a *agent) {
	info, err := os.Stat("tool.tmp/run")
	a.check(err)
	a.save("mode", info.Mode().String())
	target, err := os.Readlink("tool.tmp/link")
	a.check(err)
	a.save("link", target)
	a.save("linked", readAny("linked.tmp"))
	a.succeed()
})

func TestSetupCopiesKeepPermissionsAndLinks(t *testing.T) {
	skipOnWindows(t, "Windows has no executable bit, and making links there needs extra rights")
	w := newSetupProject(t, savesModesAndLinks, `copy_to_worktree = ["tool.tmp", "linked.tmp"]`)
	w.write("tool.tmp/run", "#!/bin/sh\n")
	w.check(os.Chmod(w.path("tool.tmp/run"), 0o700))
	w.check(os.Symlink("run", w.path("tool.tmp/link")))
	w.check(os.Symlink("tool.tmp/run", w.path("linked.tmp")))
	w.bloodkeep("run").expectCode(0)
	expectEqual(t, "the mode", readAny(w.agentFile("mode")), "-rwx------")
	expectEqual(t, "the link in the folder", readAny(w.agentFile("link")), "run")
	expectEqual(t, "the listed link", readAny(w.agentFile("linked")), "#!/bin/sh\n")
	w.expectNothingLeft()
}

func TestSetupCopiesIntoAFolderThatGitTracks(t *testing.T) {
	w := newSetupProject(t, savesWhatItFinds, `copy_to_worktree = ["config"]`,
		`setup_command = "cat config/shared config/local.tmp > setup.tmp"`)
	w.write("config/shared", "tracked\n")
	w.git("add", "config")
	w.git("commit", "-qm", "Add shared settings")
	w.write("config/local.tmp", "mine\n")
	w.bloodkeep("run").expectCode(0)
	expectEqual(t, "what the setup command saw", readAny(w.agentFile("setup.tmp")), "tracked\nmine\n")
	w.expectNothingLeft()
}

// Go's module cache is like this, for example.
func TestSetupCopiesReadOnlyFilesAndFoldersAndStillCleansUp(t *testing.T) {
	skipOnWindows(t, "Windows has no read-only folders")
	w := newSetupProject(t, savesWhatItFinds, `copy_to_worktree = ["cache.tmp", "cache.tmp/key"]`)
	w.write("cache.tmp/deep/entry", "cached\n")
	w.write("cache.tmp/key", "")
	w.check(os.Chmod(w.path("cache.tmp/key"), 0o400))
	w.check(os.Chmod(w.path("cache.tmp/deep"), 0o500))
	// Or the test's own files couldn't be deleted.
	t.Cleanup(func() { _ = os.Chmod(w.path("cache.tmp/deep"), 0o700) })
	w.bloodkeep("run").expectCode(0)
	expectEqual(t, "the copied file", readAny(w.agentFile("cache.tmp-deep-entry")), "cached\n")
	w.expectNothingLeft()
}

func TestSetupRefusesPathsItCannotCopy(t *testing.T) {
	t.Parallel()
	outside := "/etc/hosts"
	if onWindows {
		outside = "C:/Windows/win.ini"
	}
	for path, reason := range map[string]string{
		"missing":              "doesn't exist",
		"../secret":            "outside the repo",
		"sub/../../secret":     "outside the repo",
		outside:                "relative to the top of the repo",
		".":                    "whole repo",
		".git":                 "Git's own",
		".bloodkeep":           "worktrees",
		".bloodkeep/worktrees": "worktrees",
	} {
		t.Run(path, func(t *testing.T) {
			w := newSetupProject(t, succeeds, `copy_to_worktree = [".env", "`+path+`"]`)
			w.write(".env", "SECRET=1\n")
			w.mkdir("sub")
			w.mkdir(".bloodkeep/worktrees")
			w.check(os.WriteFile(filepath.Join(w.dir, "secret"), nil, 0o644))
			w.expectRefused(w.bloodkeep("run"), "`"+path+"`", reason)
			w.expectNothingLeft()
		})
	}
}

func TestSetupRefusesALinkThatLeadsOutsideTheRepo(t *testing.T) {
	skipOnWindows(t, "making links there needs extra rights")
	w := newSetupProject(t, succeeds, `copy_to_worktree = ["out.tmp/secret"]`)
	w.check(os.WriteFile(filepath.Join(w.dir, "secret"), nil, 0o644))
	w.check(os.Symlink(w.dir, w.path("out.tmp")))
	w.expectRefused(w.bloodkeep("run"), "`out.tmp/secret`", "outside the repo")
	w.expectNothingLeft()
}

func TestSetupRunsOnceInBashBeforeTheFirstIteration(t *testing.T) {
	w := newSetupProject(t, savesWhatItFinds, `setup_command = "[[ -n $BASH_VERSION ]] && git branch --show-current >> setup.tmp"`)
	r := w.bloodkeep("run", "--iteration-limit", "2")
	r.expectCode(0)
	w.expectStarts(2)
	saw := readAny(w.agentFile("setup.tmp"))
	expectContains(t, saw, "bloodkeep/")
	expectEqual(t, "times it ran", strings.Count(saw, "\n"), 1)
	r.expectOut("Running the setup command")
	w.expectNothingLeft()
}

func TestSetupThatFailsEndsTheRun(t *testing.T) {
	w := newSetupProject(t, succeeds, `setup_command = "echo to output; echo to errors >&2; exit 3"`)
	r := w.bloodkeep("run", "--iteration-limit", "2")
	r.expectCode(1)
	r.expectOut("Failed: the setup command exited with code 3", "\nto output\n", "\nto errors\n", "Iterations: 0 of 2")
	w.expectNoAgent()
	w.expectNothingLeft()
}

func TestSetupErrorIsNotLostAmongWarnings(t *testing.T) {
	w := newSetupProject(t, succeeds, `setup_command = "echo the reason; printf '%05000d' 0 >&2; exit 1"`)
	r := w.bloodkeep("run")
	r.expectCode(1)
	r.expectOut("\nthe reason\n")
}

func TestSetupCommitsAreInTheSummary(t *testing.T) {
	w := newSetupProject(t, succeeds, `setup_command = "git commit -q --allow-empty -m 'Set up'"`)
	r := w.bloodkeep("run")
	r.expectCode(0)
	r.expectOut("Set up", "Merged into `work`")
	expectLacks(t, r.out, "Commits: none")
}

// It may be worth a look, and cleaning up never discards changes.
func TestSetupThatChangesTrackedFilesAndFailsKeepsTheWorktree(t *testing.T) {
	w := newSetupProject(t, succeeds, `setup_command = "echo changed >> README.md; exit 1"`)
	r := w.bloodkeep("run")
	r.expectCode(1)
	r.expectOut("Kept the worktree, because it has uncommitted changes")
	w.expectNoAgent()
	expectEqual(t, "the checkout's file", w.read("README.md"), "hello\n")
}

func TestSetupIsStoppedOnCtrlCWithEverythingItStarted(t *testing.T) {
	w := newSetupProject(t, succeeds, `setup_command = "fake-setup"`)
	w.install("fake-setup")
	run := w.start("run")
	w.waitForAgent("ready")
	run.pressCtrlC()
	r := run.wait()
	r.expectCode(130)
	r.expectOut("Cancelled", "Iterations: 0 of 1")
	w.expectNoAgent()
	w.expectStopped(5)
	w.expectNothingLeft()
}

func TestSetupHasNoEffectOutsideWorktreeMode(t *testing.T) {
	w := newProject(t)
	w.use(succeeds)
	w.configure("copy_to_worktree = [\"missing\"]\nsetup_command = \"touch ran; exit 1\"")
	r := w.bloodkeep("run")
	r.expectCode(0)
	r.expectErr("warning", "`copy_to_worktree` and `setup_command`", "no effect", "worktree mode")
	w.expectMissing("ran")
}
