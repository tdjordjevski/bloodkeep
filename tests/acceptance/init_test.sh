# `bloodkeep init`

test_init_creates_the_project_files() {
  new_repo repo
  bloodkeep init
  expect_code 0
  expect_file .bloodkeep/config.toml
  expect_file .bloodkeep/prompt.md
  expect_file .bloodkeep/.gitignore
  expect_contains "$(cat .bloodkeep/config.toml)" 'sandbox = "none"'
}

test_init_works_from_a_subdirectory() {
  new_repo repo
  mkdir sub
  cd sub
  bloodkeep init
  expect_code 0
  expect_missing .bloodkeep
  expect_file ../.bloodkeep/config.toml
}

test_init_says_what_to_edit_and_commit() {
  new_repo repo
  bloodkeep init
  expect_contains "$out" .bloodkeep/config.toml
  expect_contains "$out" .bloodkeep/prompt.md
  expect_contains "$out" "before the first run"
  expect_contains "$out" "git add .bloodkeep"
  expect_contains "$out" "feature branch"
}

test_init_starter_prompt_explains_the_work() {
  new_repo repo
  bloodkeep init
  local prompt
  prompt=$(cat .bloodkeep/prompt.md)
  expect_contains "$prompt" '!`gh issue list'
  expect_contains "$prompt" "only one task"
  expect_contains "$prompt" "<promise>COMPLETE</promise>"
}

test_init_ignores_only_generated_files() {
  new_repo repo
  bloodkeep init
  mkdir -p .bloodkeep/logs .bloodkeep/worktrees/one
  touch .bloodkeep/logs/run.log .bloodkeep/worktrees/one/file .bloodkeep/run.lock
  git add .
  local staged
  staged=$(git diff --cached --name-only)
  [ "$staged" = ".bloodkeep/.gitignore
.bloodkeep/config.toml
.bloodkeep/prompt.md" ] || fail "staged: $staged"
}

test_init_changes_nothing_if_the_folder_exists() {
  new_repo repo
  mkdir .bloodkeep
  echo mine >.bloodkeep/prompt.md
  bloodkeep init
  expect_code 2
  expect_contains "$err" "already exists"
  [ "$(ls -A .bloodkeep)" = prompt.md ] || fail "files were added"
  [ "$(cat .bloodkeep/prompt.md)" = mine ] || fail "the prompt changed"
}

test_init_refuses_outside_a_git_repo() {
  bloodkeep init
  expect_code 2
  expect_contains "$err" "Git repo"
  expect_missing .bloodkeep
}

test_init_leaves_nothing_behind_if_it_fails() {
  # Windows has no umask, so there's no simple way to make writing fail there.
  case $(uname -s) in MINGW* | MSYS*) return 0 ;; esac
  new_repo repo
  # With this umask, the new folder can't be written to.
  code=0
  out=
  err=$( (umask 0300 && "$BLOODKEEP" init) 2>&1 >/dev/null) || code=$?
  expect_code 1
  expect_contains "$err" "config.toml"
  expect_missing .bloodkeep
  bloodkeep init
  expect_code 0
}

test_unknown_commands_are_refused() {
  new_repo repo
  bloodkeep
  expect_code 2
  expect_contains "$err" "Usage: bloodkeep"
  bloodkeep inti
  expect_code 2
  expect_contains "$err" "Usage: bloodkeep"
  bloodkeep init extra
  expect_code 2
  expect_contains "$err" "Usage: bloodkeep"
  expect_missing .bloodkeep
}
