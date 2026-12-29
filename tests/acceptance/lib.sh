# Helpers for the acceptance tests. Each test runs in its own empty directory, outside any Git repo.

# Keeps the user's Git settings, and any repo above the temporary directory, out of the tests.
isolate_git() {
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
  printf '[user]\n\tname = Test\n\temail = test@example.invalid\n[init]\n\tdefaultBranch = main\n' >"$1/gitconfig"
  export GIT_CONFIG_GLOBAL="$1/gitconfig" GIT_CONFIG_NOSYSTEM=1
  GIT_CEILING_DIRECTORIES=$(cd "$1" && pwd -P)
  export GIT_CEILING_DIRECTORIES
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
# The script gets the prompt as its input. It's a Bash script itself, so this doesn't work on Windows yet.
fake_agent() {
  mkdir -p "$test_dir/agent" "$test_dir/bin"
  # A new file, because an agent that's still running may be reading the old one.
  rm -f "$test_dir/bin/claude"
  {
    echo '#!/usr/bin/env bash'
    printf 'agent=%q\n' "$test_dir/agent"
    echo 'printf "%s\n" "$@" >"$agent/args"'
    echo 'pwd -P >"$agent/cwd"'
    echo 'echo started >>"$agent/starts"'
    cat
  } >"$test_dir/bin/claude"
  chmod +x "$test_dir/bin/claude"
  PATH="$test_dir/bin:$PATH"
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
