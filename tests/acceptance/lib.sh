# Helpers for the acceptance tests. Each test runs in its own empty directory, outside any Git repo.

# Keeps the user's Git settings, and any repo above the temporary directory, out of the tests.
isolate_git() {
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
  printf '[user]\n\tname = Test\n\temail = test@example.invalid\n[init]\n\tdefaultBranch = main\n' >"$1/gitconfig"
  export GIT_CONFIG_GLOBAL="$1/gitconfig" GIT_CONFIG_NOSYSTEM=1
  GIT_CEILING_DIRECTORIES=$(cd "$1" && pwd -P)
  export GIT_CEILING_DIRECTORIES
}

on_windows() {
  case $(uname -s) in MINGW* | MSYS*) ;; *) return 1 ;; esac
}

# Takes every folder with a `claude` in it off PATH, so that no test can start the real one.
hide_real_claude() {
  local dir kept= IFS=:
  set -f
  for dir in $PATH; do
    # An empty entry means the current folder.
    [ -n "$dir" ] || continue
    if [ -e "$dir/claude" ] || [ -e "$dir/claude.exe" ] || [ -e "$dir/claude.com" ]; then continue; fi
    kept=$kept${kept:+:}$dir
  done
  set +f
  PATH=$kept
  hash -r
  if command -v claude >/dev/null; then
    echo "the tests could start the real Claude Code: $(command -v claude)" >&2
    return 1
  fi
  if ! command -v git >/dev/null; then
    echo "can't find \`git\` outside the folders that contain \`claude\`" >&2
    return 1
  fi
}

# On Windows, builds the program that stands in for `claude.exe`, in folder $1. $2 is the folder of these tests.
build_fake_agent() {
  on_windows || return 0
  FAKE_CLAUDE=$1/claude-launcher.exe
  if ! (cd "$2/fake_agent" && blood build -o "$(cygpath -m "$FAKE_CLAUDE")") >"$1/build.log" 2>&1; then
    cat "$1/build.log" >&2
    echo "can't build the fake agent" >&2
    return 1
  fi
  FAKE_AGENT_BASH=$(cygpath -m "$BASH")
  export FAKE_AGENT_BASH
}

# What a successful agent prints last.
success='{"type":"result","subtype":"success","is_error":false,"result":"All done.","permission_denials":[]}'

fail() {
  echo "$*"
  exit 1
}

# Creates a repo with one commit in ./NAME and enters it.
new_repo() {
  git init -q "$1"
  cd "$1"
  echo hello >README.md
  git add README.md
  git commit -q -m "First commit"
}

# Puts a fake `claude` first on PATH, which runs the Bash script given as input. Before that, it
# saves its arguments in $test_dir/agent/args, a line each, and its folder in $test_dir/agent/cwd,
# and adds a line to $test_dir/agent/starts.
# The script gets the prompt as its input. On Windows, a small program called `claude.exe` starts it.
fake_agent() {
  mkdir -p "$test_dir/agent" "$test_dir/bin"
  local script=$test_dir/bin/claude
  # Git Bash can take `claude` to mean `claude.exe`, so the script needs a name of its own there.
  if on_windows; then script=$(mktemp "$test_dir/bin/script.XXXXXX"); fi
  # A new file, because an agent that's still running may be reading the old one.
  rm -f "$script"
  {
    echo '#!/usr/bin/env bash'
    printf 'agent=%q\n' "$test_dir/agent"
    echo 'printf "%s\n" "$@" >"$agent/args"'
    echo 'pwd -P >"$agent/cwd"'
    echo 'echo started >>"$agent/starts"'
    cat
  } >"$script"
  chmod +x "$script"
  if on_windows; then
    FAKE_AGENT_SCRIPT=$(cygpath -m "$script")
    export FAKE_AGENT_SCRIPT
    # It's the same program every time, and can't be replaced while an agent is running.
    [ -e "$test_dir/bin/claude.exe" ] || cp "$FAKE_CLAUDE" "$test_dir/bin/claude.exe"
  fi
  PATH="$test_dir/bin:$PATH"
}

# The process ID that the system, and so Bloodkeep, uses for Bash's process $1. Git Bash has its own.
system_pid() {
  if on_windows; then cat "/proc/$1/winpid"; else echo "$1"; fi
}

# A repo that's ready for `bloodkeep run`, on the branch `work` with "Do the work" as its prompt.
new_project() {
  new_repo "$1"
  mkdir .bloodkeep
  echo 'sandbox = "none"' >.bloodkeep/config.toml
  echo "Do the work" >.bloodkeep/prompt.md
  echo /logs/ >.bloodkeep/.gitignore
  git add .bloodkeep
  git commit -q -m "Set up Bloodkeep"
  git checkout -q -b work
}

# Adds a line to the project's config and commits it.
configure() {
  echo "$1" >>.bloodkeep/config.toml
  git commit -q -m "Configure Bloodkeep" .bloodkeep/config.toml
}

# Waits up to ten seconds for a command to succeed.
wait_for() {
  local tries=0
  until "$@"; do
    tries=$((tries + 1))
    [ $tries -lt 100 ] || fail "gave up waiting for: $*"
    sleep 0.1
  done
}

# Runs bloodkeep, leaving its exit code in $code, its output in $out and its error output in $err.
bloodkeep() {
  local dir
  dir=$(mktemp -d "${TMPDIR:-/tmp}/bloodkeep-out.XXXXXX")
  code=0
  "$BLOODKEEP" "$@" >"$dir/out" 2>"$dir/err" </dev/null || code=$?
  out=$(cat "$dir/out")
  err=$(cat "$dir/err")
  rm -rf "$dir"
}

expect_code() {
  [ "$code" -eq "$1" ] || fail "expected exit code $1, got $code
stdout: $out
stderr: $err"
}

expect_contains() {
  case $1 in *"$2"*) ;; *) fail "expected to find: $2
in: $1" ;; esac
}

expect_lacks() {
  case $1 in *"$2"*) fail "did not expect to find: $2
in: $1" ;; esac
}

# Starts bloodkeep in the background with its process ID in $running. `stopped` waits for it.
# On Windows, $running is a script that runs bloodkeep and can press Ctrl-C in its console.
start_bloodkeep() {
  if on_windows; then
    powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$(cygpath -w "$here/acceptance/ctrl_c.ps1")" \
      "$(cygpath -w "$BLOODKEEP")" "$(cygpath -w "$test_dir/press")" \
      "$(cygpath -w "$test_dir/out")" "$(cygpath -w "$test_dir/err")" "$@" </dev/null &
    running=$!
    return
  fi
  # Its own process group, as in a terminal, so that `press_ctrl_c` can reach all of it.
  set -m
  "$BLOODKEEP" "$@" >"$test_dir/out" 2>"$test_dir/err" </dev/null &
  running=$!
  set +m
}

# Interrupts what `start_bloodkeep` started. A terminal interrupts the whole foreground group.
press_ctrl_c() {
  if on_windows; then touch "$test_dir/press"; else kill -INT -- "-$running"; fi
}

# Waits for what `start_bloodkeep` started, leaving the same as `bloodkeep` does.
stopped() {
  code=0
  wait "$running" || code=$?
  out=$(cat "$test_dir/out")
  err=$(cat "$test_dir/err")
}

# Prints the path of a program that waits for five minutes. macOS hides the environment of its own
# `sleep`, so Bloodkeep can't recognize that once it's detached. It can recognize this.
sleeper() {
  if on_windows; then command -v sleep; return; fi
  echo '#include <unistd.h>
int main(void) { sleep(300); return 0; }' | cc -x c -o "$test_dir/sleeper" - || return 1
  echo "$test_dir/sleeper"
}

# Checks that the processes with these IDs have ended, and ends any that haven't.
expect_stopped() {
  local pid left=
  for pid in "$@"; do
    if kill -0 "$pid" 2>/dev/null; then
      kill -9 "$pid"
      left="$left $pid"
    fi
  done
  [ -z "$left" ] || fail "still running:$left"
}

# Checks how often the fake agent started.
expect_starts() {
  local starts
  starts=$(wc -l <"$test_dir/agent/starts")
  [ "$starts" -eq "$1" ] || fail "expected $1 iterations, got $starts"
}

expect_file() {
  [ -f "$1" ] || fail "missing file: $1"
}

expect_missing() {
  if [ -e "$1" ] || [ -L "$1" ]; then fail "should not exist: $1"; fi
}
