// Package acceptance runs a built bloodkeep executable in temporary Git repos with a fake agent, and
// checks only what a user could observe.
//
// The test program is also every fake program that the tests need: it's linked into a test's own
// folder as `claude`, for example, and acts as that when it's started by that name. See fakes_test.go.
package acceptance

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var bloodkeepFlag = flag.String("bloodkeep", "out/bloodkeep", "the executable to test, relative to the top of the repo")

// What every test shares. It's set before the first one starts, and doesn't change.
var suite struct {
	bloodkeep string
	// program is a copy of this test program, for the fakes.
	program string
	// root holds every test's folder.
	root string
	// path is PATH without the folders that contain a `claude`.
	path []string
	git  string
	env  []string
}

var skipped struct {
	sync.Mutex
	lines []string
}

func TestMain(m *testing.M) {
	actAsFake()
	os.Exit(runSuite(m))
}

func runSuite(m *testing.M) int {
	flag.Parse()
	root, err := os.MkdirTemp("", "bloodkeep-tests")
	if err != nil {
		return refuse(err)
	}
	// Git compares real paths, and macOS's temporary folder is behind a symbolic link.
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return refuse(err)
	}
	suite.root = root
	defer cleanUp(root)
	release, err := endProcessesWithSuite(root)
	if err != nil {
		return refuse(err)
	}
	defer release()
	if err := prepare(); err != nil {
		return refuse(err)
	}
	code := m.Run()
	// Without -v, Go doesn't mention these.
	if !testing.Verbose() {
		for _, line := range skipped.lines {
			fmt.Println("SKIP  " + line)
		}
	}
	return code
}

func refuse(err error) int {
	fmt.Fprintln(os.Stderr, "acceptance tests:", err)
	return 2
}

func prepare() error {
	var err error
	if suite.bloodkeep, err = findBloodkeep(*bloodkeepFlag); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	// Windows can't delete any link to a running program, so the fakes don't link to this one.
	suite.program = filepath.Join(suite.root, executable("fake"))
	if err := copyFile(self, suite.program); err != nil {
		return err
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.IsAbs(dir) && !hasAny(dir, "claude", "claude.exe", "claude.com") {
			suite.path = append(suite.path, dir)
			if suite.git == "" && hasAny(dir, executable("git")) {
				suite.git = filepath.Join(dir, executable("git"))
			}
		}
	}
	if suite.git == "" {
		return fmt.Errorf("can't find `git` on PATH, outside the folders that contain `claude`")
	}
	config := filepath.Join(suite.root, "gitconfig")
	if err := os.WriteFile(config, []byte("[user]\n\tname = Test\n\temail = test@example.invalid\n[init]\n\tdefaultBranch = main\n"), 0o644); err != nil {
		return err
	}
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "GIT_") {
			suite.env = append(suite.env, entry)
		}
	}
	suite.env = append(suite.env,
		"GIT_CONFIG_GLOBAL="+config,
		"GIT_CONFIG_NOSYSTEM=1",
		// Git looks for the user's ignore and attributes files here. The tests' folder has none.
		"XDG_CONFIG_HOME="+suite.root,
		"GIT_CEILING_DIRECTORIES="+suite.root,
		"GIT_TERMINAL_PROMPT=0",
	)
	return nil
}

func findBloodkeep(path string) (string, error) {
	if !filepath.IsAbs(path) {
		// Go runs tests in their package's folder.
		path = filepath.Join("..", "..", path)
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for _, candidate := range []string{path, executable(path)} {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("no executable at %s. Build it first, or name another with -bloodkeep=PATH", path)
}

// executable adds the ending that programs have on this system.
func executable(name string) string {
	if onWindows {
		return name + ".exe"
	}
	return name
}

func hasAny(dir string, names ...string) bool {
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func copyFile(from, to string) error {
	content, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, content, 0o755)
}

// cleanUp ends whatever the tests left running, then deletes their files.
func cleanUp(root string) {
	folders, _ := filepath.Glob(filepath.Join(root, "*", "processes"))
	for _, folder := range folders {
		killRecorded(filepath.Dir(folder))
	}
	// Windows can keep a program's file in use for a moment after it ends.
	for range 50 {
		if os.RemoveAll(root) == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	fmt.Fprintln(os.Stderr, "acceptance tests: couldn't delete", root)
}
