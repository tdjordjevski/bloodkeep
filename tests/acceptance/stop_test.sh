# Stopping a run: a silent agent, an agent that lingers after the completion signal, and Ctrl-C

# A message in which the agent gives the completion signal.
signal='{"type":"assistant","message":{"content":[{"type":"text","text":"<promise>COMPLETE</promise>"}]}}'

test_stop_an_agent_that_goes_silent() {
  new_project repo
  configure 'idle_timeout_seconds = 1'
  fake_agent <<'EOF'
trap '' TERM
echo $$ >"$agent/pids"
echo one >one && git add one && git commit -qm "Add one"
echo unfinished >two
sleep 300 &
echo $! >>"$agent/pids"
wait
EOF
  bloodkeep run --iteration-limit 3
  expect_code 1
  expect_starts 1
  expect_contains "$out" "Failed: Claude Code printed nothing for 1 second"
  expect_contains "$out" "Iterations: 1 of 3"
  expect_contains "$out" "Add one"
  expect_stopped $(cat "$test_dir/agent/pids")
  [ "$(git log -1 --format=%s)" = "Add one" ] || fail "the commit is gone"
  expect_file two

  fake_agent <<<"echo '$success'"
  bloodkeep run --allow-dirty
  expect_code 0
}

test_stop_waits_while_there_is_any_output() {
  new_project repo
  configure 'idle_timeout_seconds = 2'
  fake_agent <<EOF
sleep 1.2; echo "not an event"
sleep 1.2; echo "a warning" >&2
sleep 1.2; printf 'no line break'
sleep 1.2; echo
echo '$success'
EOF
  bloodkeep run
  expect_code 0
}

test_stop_ignores_the_idle_timeout_after_the_completion_signal() {
  new_project repo
  configure 'idle_timeout_seconds = 1'
  fake_agent <<EOF
echo '$signal'
sleep 3
echo '$success'
EOF
  bloodkeep run --iteration-limit 3
  expect_code 0
  expect_starts 1
  expect_contains "$out" "the agent gave the completion signal"
  expect_lacks "$err" "warning"
}

# Takes a minute, because the wait can't be changed.
test_stop_an_agent_that_lingers_after_the_completion_signal() {
  new_project repo
  fake_agent <<EOF
echo \$\$ >"\$agent/pids"
echo '$signal'
sleep 300 &
echo \$! >>"\$agent/pids"
wait
EOF
  local start=$SECONDS
  bloodkeep run --iteration-limit 3
  local took=$((SECONDS - start))
  expect_code 0
  expect_starts 1
  expect_contains "$out" "the agent gave the completion signal"
  expect_contains "$err" "warning: Claude Code went 60 seconds without output after the completion signal"
  if [ $took -lt 59 ] || [ $took -gt 75 ]; then fail "took $took seconds"; fi
  expect_stopped $(cat "$test_dir/agent/pids")
}

test_stop_on_ctrl_c_ends_everything_and_keeps_the_work() {
  new_project repo
  local sleeper
  sleeper=$(sleeper)
  # Claude Code gives each command its own process group. A detached one has also lost its parent.
  fake_agent <<EOF
echo \$\$ >"\$agent/pids"
echo one >one && git add one && git commit -qm "Add one"
echo unfinished >two
sleep 300 &
echo \$! >>"\$agent/pids"
set -m
(sleep 300 & echo \$! >>"\$agent/pids"; wait) &
echo \$! >>"\$agent/pids"
("$sleeper" 300 >/dev/null 2>&1 & echo \$! >>"\$agent/pids") &
wait \$!
touch "\$agent/ready"
wait
EOF
  start_bloodkeep run --iteration-limit 3
  wait_for [ -e "$test_dir/agent/ready" ]
  press_ctrl_c
  stopped
  expect_code 130
  expect_starts 1
  expect_contains "$out" "Cancelled"
  expect_contains "$out" "Iterations: 1 of 3"
  expect_contains "$out" "Add one"
  expect_contains "$out" "$(ls .bloodkeep/logs)"
  [ "$(wc -l <"$test_dir/agent/pids")" -eq 5 ] || fail "the agent didn't start everything"
  expect_stopped $(cat "$test_dir/agent/pids")
  [ "$(git log -1 --format=%s)" = "Add one" ] || fail "the commit is gone"
  expect_file two

  fake_agent <<<"echo '$success'"
  bloodkeep run --allow-dirty
  expect_code 0
}

test_stop_on_ctrl_c_lets_the_agent_clean_up() {
  # Windows has no way to ask, so everything ends at once there.
  if on_windows; then return; fi
  new_project repo
  fake_agent <<'EOF'
trap 'echo "cleaning up"; touch "$agent/clean"; exit 143' TERM
touch "$agent/ready"
while :; do sleep 0.1; done
EOF
  start_bloodkeep run
  wait_for [ -e "$test_dir/agent/ready" ]
  press_ctrl_c
  stopped
  expect_code 130
  expect_file "$test_dir/agent/clean"
  expect_contains "$(cat .bloodkeep/logs/*.log)" "cleaning up"
}

test_stop_on_ctrl_c_ends_an_agent_that_ignores_it() {
  new_project repo
  fake_agent <<'EOF'
trap '' INT TERM HUP
echo $$ >"$agent/pids"
sleep 300 &
echo $! >>"$agent/pids"
touch "$agent/ready"
while :; do echo noise; sleep 0.1; done
EOF
  start_bloodkeep run
  wait_for [ -e "$test_dir/agent/ready" ]
  local start=$SECONDS
  press_ctrl_c
  sleep 1
  # Pressing it again mustn't cut the clean-up short.
  press_ctrl_c
  stopped
  expect_code 130
  [ $((SECONDS - start)) -lt 15 ] || fail "took $((SECONDS - start)) seconds"
  expect_contains "$out" "Cancelled"
  expect_stopped $(cat "$test_dir/agent/pids")
}

test_stop_on_a_request_to_terminate() {
  # Windows ends the program outright.
  if on_windows; then return; fi
  new_project repo
  fake_agent <<'EOF'
echo $$ >"$agent/pids"
touch "$agent/ready"
sleep 300
EOF
  start_bloodkeep run
  wait_for [ -e "$test_dir/agent/ready" ]
  kill -TERM "$running"
  stopped
  expect_code 130
  expect_contains "$out" "Cancelled"
  expect_stopped $(cat "$test_dir/agent/pids")
}

test_stop_on_ctrl_c_as_the_agent_exits() {
  new_project repo
  local press='kill -INT "$(cat "$agent/bloodkeep")"'
  # Waits for the press there, or the next iteration could start before it.
  if on_windows; then press="touch '$test_dir/press'; while [ -e '$test_dir/press' ]; do sleep 0.1; done"; fi
  fake_agent <<EOF
until [ -s "\$agent/bloodkeep" ]; do sleep 0.1; done
echo '$success'
$press
EOF
  start_bloodkeep run --iteration-limit 3
  echo "$running" >"$test_dir/agent/bloodkeep"
  stopped
  expect_code 130
  expect_starts 1
  expect_contains "$out" "Cancelled"
  expect_contains "$out" "Iterations: 1 of 3"
}

# Puts a `git` first on PATH that presses Ctrl-C the first time Bloodkeep runs `git $1` after an agent
# has started. That interrupts Git too, as in a terminal.
interrupt_during_git() {
  local real
  real=$(command -v git)
  cat >"$test_dir/bin/git" <<EOF
#!/usr/bin/env bash
if [ "\$1" = "$1" ] && [ -e "$test_dir/agent/finished" ] && mkdir "$test_dir/interrupted" 2>/dev/null; then
  kill -INT -- "-\$(cat "$test_dir/agent/bloodkeep")"
  sleep 5
fi
exec "$real" "\$@"
EOF
  chmod +x "$test_dir/bin/git"
  hash -r
}

test_stop_on_ctrl_c_after_an_agent_has_finished() {
  # Blood can't start a script on Windows, so this can't replace Git there.
  if on_windows; then return; fi
  local sleeper command limit
  sleeper=$(sleeper)
  for command in status rev-parse log; do
    for limit in 1 3; do
      rm -rf "$test_dir/agent" "$test_dir/bin" "$test_dir/interrupted" "$test_dir/repo"
      hash -r
      cd "$test_dir"
      new_project repo
      fake_agent <<EOF
until [ -s "\$agent/bloodkeep" ]; do sleep 0.1; done
echo one >one && git add one && git commit -qm "Add one"
("$sleeper" >/dev/null 2>&1 & echo \$! >"\$agent/pids")
echo '$success'
touch "\$agent/finished"
EOF
      # The detached process is out of reach once its group's gone, so it needs a group of its own.
      sed -i.bak 's/^("/set -m; ("/' "$test_dir/bin/claude"
      interrupt_during_git "$command"
      start_bloodkeep run --iteration-limit $limit
      echo "$running" >"$test_dir/agent/bloodkeep"
      stopped
      [ -e "$test_dir/interrupted" ] || fail "never interrupted git $command"
      expect_code 130
      expect_starts 1
      expect_contains "$out" "Cancelled"
      expect_contains "$out" "Add one"
      expect_stopped $(cat "$test_dir/agent/pids")
    done
  done
}

test_stop_warns_if_it_cannot_look_for_leftover_processes() {
  # Windows doesn't need to look for them.
  if on_windows; then return; fi
  new_project repo
  configure 'idle_timeout_seconds = 1'
  fake_agent <<<"sleep 300"
  printf '#!/bin/sh\nexit 1\n' >"$test_dir/bin/ps"
  chmod +x "$test_dir/bin/ps"
  bloodkeep run
  expect_code 1
  expect_contains "$err" "warning: couldn't check for processes"
}
