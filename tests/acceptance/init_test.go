package acceptance

import (
	"os"
	"os/exec"
	"testing"
)

func TestInitCreatesTheProjectFiles(t *testing.T) {
	w := newRepo(t)
	w.bloodkeep("init").expectCode(0)
	w.expectExists(".bloodkeep/config.toml")
	w.expectExists(".bloodkeep/prompt.md")
	w.expectExists(".bloodkeep/.gitignore")
	expectContains(t, w.read(".bloodkeep/config.toml"), `sandbox = "none"`)
}

func TestInitWorksFromASubdirectory(t *testing.T) {
	w := newRepo(t)
	w.mkdir("sub")
	w.cwd = w.path("sub")
	w.bloodkeep("init").expectCode(0)
	w.expectMissing(".bloodkeep")
	w.expectExists("../.bloodkeep/config.toml")
}

func TestInitSaysWhatToEditAndCommit(t *testing.T) {
	w := newRepo(t)
	r := w.bloodkeep("init")
	r.expectOut(".bloodkeep/config.toml", ".bloodkeep/prompt.md", "before the first run", "git add .bloodkeep", "feature branch")
}

func TestInitStarterPromptExplainsTheWork(t *testing.T) {
	w := newRepo(t)
	w.bloodkeep("init")
	expectContains(t, w.read(".bloodkeep/prompt.md"), "!`gh issue list", "only one task", "<promise>COMPLETE</promise>")
}

func TestInitIgnoresOnlyGeneratedFiles(t *testing.T) {
	w := newRepo(t)
	w.bloodkeep("init")
	w.write(".bloodkeep/logs/run.log", "")
	w.write(".bloodkeep/worktrees/one/file", "")
	w.write(".bloodkeep/run.lock", "")
	w.git("add", ".")
	expectEqual(t, "staged", w.git("diff", "--cached", "--name-only"),
		".bloodkeep/.gitignore\n.bloodkeep/config.toml\n.bloodkeep/prompt.md")
}

func TestInitChangesNothingIfTheFolderExists(t *testing.T) {
	w := newRepo(t)
	w.write(".bloodkeep/prompt.md", "mine\n")
	r := w.bloodkeep("init")
	r.expectCode(2)
	r.expectErr("already exists")
	files, err := os.ReadDir(w.path(".bloodkeep"))
	w.check(err)
	expectEqual(t, "files", len(files), 1)
	expectEqual(t, "the prompt", w.read(".bloodkeep/prompt.md"), "mine\n")
}

func TestInitRefusesOutsideAGitRepo(t *testing.T) {
	w := newWorkspace(t)
	r := w.bloodkeep("init")
	r.expectCode(2)
	r.expectErr("Git repo")
	w.expectMissing(".bloodkeep")
}

func TestInitLeavesNothingBehindIfItFails(t *testing.T) {
	skipOnWindows(t, "Windows has no umask, so there's no simple way to make writing fail")
	w := newRepo(t)
	// With this umask, the new folder can't be written to. A shell sets it, because it applies to a whole
	// process and other tests share this one.
	r := w.startCommand(exec.Command("/bin/sh", "-c", `umask 0300 && exec "$0" init`, suite.bloodkeep)).wait()
	r.expectCode(1)
	r.expectErr("config.toml")
	w.expectMissing(".bloodkeep")
	w.bloodkeep("init").expectCode(0)
}

func TestUnknownCommandsAreRefused(t *testing.T) {
	w := newRepo(t)
	for _, args := range [][]string{{}, {"inti"}, {"init", "extra"}} {
		r := w.bloodkeep(args...)
		r.expectCode(2)
		r.expectErr("Usage: bloodkeep")
	}
	w.expectMissing(".bloodkeep")
}

func TestHelpListsTheCommands(t *testing.T) {
	w := newWorkspace(t)
	r := w.bloodkeep("--help")
	r.expectCode(0)
	r.expectOut("init", "run", "--help")
	w.bloodkeep("run", "--help").expectCode(0)
	w.bloodkeep("inti", "--help").expectCode(2)
}
