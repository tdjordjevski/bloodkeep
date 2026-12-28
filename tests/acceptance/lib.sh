# Helpers for the acceptance tests. Each test runs in its own empty directory, outside any Git repo.

# Keeps the user's Git settings, and any repo above the temporary directory, out of the tests.
isolate_git() {
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
  printf '[user]\n\tname = Test\n\temail = test@example.invalid\n[init]\n\tdefaultBranch = main\n' >"$1/gitconfig"
  export GIT_CONFIG_GLOBAL="$1/gitconfig" GIT_CONFIG_NOSYSTEM=1
  GIT_CEILING_DIRECTORIES=$(cd "$1" && pwd -P)
  export GIT_CEILING_DIRECTORIES
}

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

expect_file() {
  [ -f "$1" ] || fail "missing file: $1"
}

expect_missing() {
  if [ -e "$1" ] || [ -L "$1" ]; then fail "should not exist: $1"; fi
}
