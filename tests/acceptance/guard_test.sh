# What stops `bloodkeep run` from starting

# A project whose fake agent succeeds without doing anything.
guarded_project() {
  new_project repo
  fake_agent <<<"echo '$success'"
}

# Checks that the run was refused, for a reason that contains $1, without starting the agent.
expect_refused() {
  expect_code 2
  expect_contains "$err" "$1"
  expect_missing "$test_dir/agent/starts"
}

test_guard_refuses_the_default_branch_unless_a_flag_allows_it() {
  guarded_project
  git checkout -q main
  bloodkeep run
  expect_refused "\`main\`"
  expect_contains "$err" "--allow-default-branch"
  expect_contains "$err" "allow_default_branch = true"
  bloodkeep run --allow-default-branch
  expect_code 0
  expect_starts 1
}

test_guard_config_can_allow_the_default_branch() {
  guarded_project
  git checkout -q main
  configure 'allow_default_branch = false'
  bloodkeep run
  expect_refused "\`main\`"
  sed 's/= false/= true/' .bloodkeep/config.toml >changed
  mv changed .bloodkeep/config.toml
  git commit -qam "Allow the default branch"
  bloodkeep run
  expect_code 0
  expect_starts 1
}

test_guard_refuses_a_detached_head_unless_allowed() {
  guarded_project
  git checkout -q --detach
  bloodkeep run
  expect_refused "detached"
  expect_contains "$err" "--allow-default-branch"
  bloodkeep run --allow-default-branch
  expect_code 0
  configure 'allow_default_branch = true'
  bloodkeep run
  expect_code 0
  expect_starts 2
}

test_guard_protects_main_and_master_without_an_origin_head() {
  guarded_project
  git branch master
  local branch
  for branch in main master; do
    git checkout -q "$branch"
    bloodkeep run
    expect_refused "\`$branch\`"
  done
}

test_guard_protects_only_the_branch_origin_head_names() {
  guarded_project
  # A slash, because the whole name has to count.
  git symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/release/next
  git checkout -q -b release/next
  bloodkeep run
  expect_refused "\`release/next\`"
  git checkout -q main
  bloodkeep run
  expect_code 0
  git checkout -q -b next
  bloodkeep run
  expect_code 0
  expect_starts 2
}

# Where file names ignore case, `git checkout MAIN` ends up on `main` but calls it `MAIN`.
test_guard_protects_the_default_branch_in_any_letter_case() {
  guarded_project
  git symbolic-ref HEAD refs/heads/MAIN
  bloodkeep run
  expect_refused "\`MAIN\`"
  git symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/Trunk
  git symbolic-ref HEAD refs/heads/trunk
  bloodkeep run
  expect_refused "\`trunk\`"
}

test_guard_protects_the_default_branch_before_its_first_commit() {
  guarded_project
  rm -rf .git
  git init -q
  bloodkeep run
  expect_refused "\`main\`"
}

test_guard_never_uses_the_network() {
  guarded_project
  git remote add origin git@example.invalid:someone/repo.git
  printf '#!/bin/sh\ntouch "%s"\nexit 1\n' "$test_dir/network" >"$test_dir/bin/fake-ssh"
  chmod +x "$test_dir/bin/fake-ssh"
  export GIT_SSH_COMMAND=fake-ssh
  git fetch -q 2>/dev/null || true
  expect_file "$test_dir/network"
  rm "$test_dir/network"
  bloodkeep run
  expect_code 0
  git checkout -q main
  bloodkeep run
  expect_code 2
  expect_missing "$test_dir/network"
}

test_guard_refuses_uncommitted_changes_unless_allowed() {
  guarded_project
  local change
  for change in 'echo more >>README.md' 'echo more >>README.md; git add README.md' 'rm README.md' 'echo new >"new file"' 'mkdir -p sub/deep; echo new >sub/deep/file'; do
    rm -rf "$test_dir/agent/starts"
    eval "$change"
    bloodkeep run
    expect_refused "uncommitted changes"
    expect_contains "$err" "--allow-dirty"
    case $change in
      *README.md*) expect_contains "$err" README.md ;;
      *"new file"*) expect_contains "$err" "new file" ;;
      *) expect_contains "$err" sub/ ;;
    esac
    bloodkeep run --allow-dirty
    expect_code 0
    expect_starts 1
    git reset -q --hard
    git clean -qfd
  done
}

test_guard_finds_new_files_even_if_git_status_hides_them() {
  guarded_project
  git config status.showUntrackedFiles no
  echo new >new
  mkdir sub
  cd sub
  bloodkeep run
  expect_refused "uncommitted changes"
}

test_guard_shortens_a_long_list_of_changes() {
  guarded_project
  touch new{100..150}
  bloodkeep run
  expect_refused "new100"
  expect_lacks "$err" new150
  expect_contains "$err" "41 more"
}

test_guard_accepts_ignored_files() {
  guarded_project
  echo '*.tmp' >.gitignore
  git add .gitignore
  git commit -qm "Ignore temporary files"
  touch one.tmp
  bloodkeep run
  expect_code 0
}

test_guard_each_override_allows_only_its_own_check() {
  guarded_project
  git checkout -q main
  echo new >new
  bloodkeep run --allow-dirty
  expect_refused "default branch"
  bloodkeep run --allow-default-branch
  expect_refused "uncommitted changes"
  bloodkeep run --allow-dirty --allow-default-branch
  expect_code 0
}

test_guard_never_counts_bloodkeeps_own_files_as_changes() {
  guarded_project
  # Without this, Git sees the logs.
  git rm -q .bloodkeep/.gitignore
  git commit -qm "Stop ignoring Bloodkeep's files"
  bloodkeep run
  expect_code 0
  expect_lacks "$err" "uncommitted changes"
  bloodkeep run
  expect_code 0
  expect_starts 2
  echo new >.bloodkeep/notes
  bloodkeep run
  expect_code 2
  expect_contains "$err" .bloodkeep/notes
  expect_lacks "$err" .bloodkeep/logs
}

# Starts a run in the background, whose agent works until $test_dir/agent/go exists, or for 30 seconds.
# Leaves its process ID in $first.
start_waiting_run() {
  fake_agent <<EOF
echo \$\$ >"\$agent/pid"
for _ in {1..300}; do [ ! -e "\$agent/go" ] || break; sleep 0.1; done
echo '$success'
EOF
  "$BLOODKEEP" run >"$test_dir/first" 2>&1 </dev/null &
  first=$!
  wait_for test -s "$test_dir/agent/pid"
}

test_guard_refuses_a_second_run_and_identifies_the_first() {
  new_project repo
  mkdir sub
  start_waiting_run
  local pid
  pid=$(system_pid "$first")
  # An agent may clean up like this, which mustn't release the lock.
  git clean -qfdx
  mkdir -p sub
  # The first run is the reason to report, not what its agent has changed so far.
  echo unfinished >work
  cd sub
  bloodkeep run --allow-dirty --allow-default-branch
  expect_code 2
  expect_contains "$err" "process $pid,"
  bloodkeep run
  expect_code 2
  expect_contains "$err" "process $pid,"
  expect_starts 1
  touch "$test_dir/agent/go"
  wait "$first" || fail "the first run failed: $(cat "$test_dir/first")"
  rm ../work
  bloodkeep run
  expect_code 0
  expect_starts 2
}

test_guard_ignores_the_lock_of_a_crashed_run() {
  new_project repo
  start_waiting_run
  kill -9 "$first"
  wait "$first" 2>/dev/null || true
  # Even its agent, which is still running, doesn't hold the lock. On Windows, the agent ends with the run.
  on_windows || kill -0 "$(cat "$test_dir/agent/pid")" || fail "the agent should have outlived the run"
  expect_file .git/bloodkeep.lock
  fake_agent <<<"echo '$success'"
  bloodkeep run
  touch "$test_dir/agent/go"
  expect_code 0
}

test_guard_allows_runs_in_two_checkouts_at_once() {
  new_project repo
  git worktree add -q -b other ../other
  start_waiting_run
  cd ../other
  fake_agent <<<"echo '$success'"
  bloodkeep run
  touch "$test_dir/agent/go"
  expect_code 0
  wait "$first" || fail "the first run failed: $(cat "$test_dir/first")"
}
