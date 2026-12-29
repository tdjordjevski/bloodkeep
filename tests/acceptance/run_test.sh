# `bloodkeep run`

# What a successful agent prints last.
success='{"type":"result","subtype":"success","is_error":false,"result":"All done.","permission_denials":[]}'

test_run_starts_claude_with_the_prompt() {
  new_project repo
  mkdir sub
  fake_agent <<EOF
cat >"\$agent/prompt"
echo '$success'
EOF
  cd sub
  bloodkeep run
  expect_code 0
  [ "$(cat "$test_dir/agent/prompt")" = "Do the work" ] || fail "wrong prompt"
  [ "$(cat "$test_dir/agent/cwd")" = "$(cd .. && pwd -P)" ] || fail "wrong folder"
  local args
  args=$(tr '\n' ' ' <"$test_dir/agent/args")
  expect_contains "$args" "-p "
  expect_contains "$args" "--permission-mode auto"
  expect_contains "$args" "--output-format stream-json"
  expect_lacks "$args" "--model"
}

test_run_uses_the_configured_model() {
  new_project repo
  echo 'model = "opus"' >>.bloodkeep/config.toml
  fake_agent <<<"echo '$success'"
  bloodkeep run
  expect_code 0
  expect_contains "$(tr '\n' ' ' <"$test_dir/agent/args")" "--model opus"
}

test_run_refuses_a_bad_config() {
  new_project repo
  fake_agent <<<"echo '$success'"
  local config
  for config in 'modle = "opus"' 'model = 5' 'sandbox =' ''; do
    case $config in
      mod*) printf 'sandbox = "none"\n%s\n' "$config" >.bloodkeep/config.toml ;;
      *) echo "$config" >.bloodkeep/config.toml ;;
    esac
    bloodkeep run
    expect_code 2
    expect_contains "$err" config.toml
  done
  echo 'sandbox = "docker"' >.bloodkeep/config.toml
  bloodkeep run
  expect_code 2
  expect_contains "$err" sandbox
  expect_missing "$test_dir/agent/args"
}

test_run_refuses_without_a_config_or_prompt() {
  new_project repo
  fake_agent <<<"echo '$success'"
  echo " " >.bloodkeep/prompt.md
  bloodkeep run
  expect_code 2
  expect_contains "$err" "prompt.md"
  rm .bloodkeep/prompt.md
  bloodkeep run
  expect_code 2
  expect_contains "$err" "prompt.md"
  rm -r .bloodkeep
  bloodkeep run
  expect_code 2
  expect_contains "$err" "bloodkeep init"
  expect_missing "$test_dir/agent/args"
}

test_run_refuses_if_claude_is_missing() {
  new_project repo
  local PATH=/usr/bin:/bin
  bloodkeep run
  expect_code 2
  expect_contains "$err" "can't find \`claude\`"
}

test_run_shows_progress_while_the_agent_works() {
  new_project repo
  fake_agent <<EOF
echo '{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"make test"}}]}}'
until [ -e "\$agent/go" ]; do sleep 0.1; done
echo '$success'
EOF
  "$BLOODKEEP" run >"$test_dir/live" 2>&1 </dev/null &
  wait_for grep -q "Bash: make test" "$test_dir/live"
  touch "$test_dir/agent/go"
  wait $! || fail "exit code $?"
  expect_contains "$(cat "$test_dir/live")" "All done."
}

test_run_logs_the_full_output() {
  new_project repo
  fake_agent <<EOF
echo '{"type":"system","subtype":"init"}'
echo "a warning" >&2
echo '$success'
printf 'no line break'
EOF
  bloodkeep run
  expect_code 0
  local log
  log=$(cat .bloodkeep/logs/*.log)
  expect_contains "$log" '{"type":"system","subtype":"init"}'
  expect_contains "$log" "a warning"
  expect_contains "$log" "$success"
  expect_contains "$log" "no line break"
  expect_contains "$out" "$(ls .bloodkeep/logs)"
  bloodkeep run
  [ "$(ls .bloodkeep/logs | wc -l)" -eq 2 ] || fail "each run should have its own log"
}

test_run_summary_shows_the_result_commits_and_blocked_actions() {
  new_project repo
  fake_agent <<'EOF'
echo one >one && git add one && git commit -qm "Add one"
echo two >two && git add two && git commit -qm "Add two"
echo '{"type":"result","subtype":"success","is_error":false,"result":"Added both.","permission_denials":[{"tool_name":"Bash","tool_use_id":"t","tool_input":{"command":"git push"}}]}'
EOF
  bloodkeep run
  expect_code 0
  expect_contains "$out" "Added both."
  expect_contains "$out" "$(git log -1 --format=%h HEAD~1) Add one
  $(git log -1 --format=%h) Add two"
  expect_lacks "$out" "Set up Bloodkeep"
  expect_contains "$out" "Bash: git push"
}

# Claude Code reports again if a background command ends after its first result.
test_run_keeps_blocked_actions_from_every_result() {
  new_project repo
  fake_agent <<'EOF'
echo '{"type":"result","subtype":"success","is_error":false,"result":"First.","permission_denials":[{"tool_name":"Bash","tool_use_id":"a","tool_input":{"command":"git push"}}]}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"Second.","permission_denials":[{"tool_name":"Bash","tool_use_id":"b","tool_input":{"command":"npm publish"}}]}'
echo '{"type":"result","subtype":"success","is_error":false,"result":"Third.","permission_denials":[{"tool_name":"Bash","tool_use_id":"b","tool_input":{"command":"npm publish"}}]}'
EOF
  bloodkeep run
  expect_code 0
  expect_contains "$out" "Third."
  expect_contains "$out" "Bash: git push"
  [ "$(grep -c "npm publish" <<<"$out")" -eq 1 ] || fail "listed twice: $out"
}

test_run_lists_the_first_commits_of_a_repo() {
  new_project repo
  rm -rf .git
  git init -q
  fake_agent <<EOF
git add . && git commit -qm "Very first"
echo '$success'
EOF
  bloodkeep run
  expect_code 0
  expect_contains "$out" "Very first"
}

test_run_fails_with_the_agent_and_keeps_its_work() {
  new_project repo
  fake_agent <<'EOF'
echo one >one && git add one && git commit -qm "Add one"
echo unfinished >two
echo "it broke" >&2
exit 3
EOF
  bloodkeep run
  expect_code 1
  expect_contains "$out" "code 3"
  expect_contains "$out" "it broke"
  expect_contains "$out" "Add one"
  [ "$(git log -1 --format=%s)" = "Add one" ] || fail "the commit is gone"
  expect_file two
}

test_run_fails_if_the_result_is_an_error() {
  new_project repo
  fake_agent <<'EOF'
echo '{"type":"result","subtype":"success","is_error":true,"result":"Not logged in"}'
EOF
  bloodkeep run
  expect_code 1
  expect_contains "$out" "Not logged in"
}

test_run_fails_if_there_is_no_result() {
  new_project repo
  fake_agent <<<"echo hello"
  bloodkeep run
  expect_code 1
  expect_contains "$out" "without a result"
}

test_run_stops_what_the_agent_leaves_behind() {
  new_project repo
  fake_agent <<EOF
sleep 300 &
echo \$! >"\$agent/quiet"
(while :; do echo noise; echo noise >&2; done) &
echo \$! >"\$agent/noisy"
echo '$success'
EOF
  local start=$SECONDS
  bloodkeep run
  expect_code 0
  [ $((SECONDS - start)) -lt 10 ] || fail "took $((SECONDS - start)) seconds"
  local pid
  for pid in $(cat "$test_dir/agent/quiet" "$test_dir/agent/noisy"); do
    if kill -0 "$pid" 2>/dev/null; then
      kill -9 "$pid"
      fail "still running: $pid"
    fi
  done
}

test_run_stops_the_agent_if_nobody_reads_the_progress() {
  new_project repo
  fake_agent <<'EOF'
trap '' PIPE
echo $$ >"$agent/pid"
sleep 0.5
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"hello"}]}}'
sleep 5
echo finished >"$agent/finished"
EOF
  "$BLOODKEEP" run 2>/dev/null </dev/null | head -1 >/dev/null
  if kill -0 "$(cat "$test_dir/agent/pid")" 2>/dev/null; then fail "the agent is still running"; fi
  expect_missing "$test_dir/agent/finished"
}

test_run_waits_for_an_agent_that_closes_its_output() {
  new_project repo
  fake_agent <<EOF
echo '$success'
exec >&- 2>&-
sleep 1
echo late >late
EOF
  bloodkeep run
  expect_code 0
  expect_file late
}

test_run_survives_heavy_error_output() {
  new_project repo
  fake_agent <<EOF
head -c 5000000 /dev/zero | tr '\\0' x >&2
echo '$success'
EOF
  bloodkeep run
  expect_code 0
  [ "$(cat .bloodkeep/logs/*.log | wc -c)" -gt 5000000 ] || fail "the log is incomplete"
}

test_run_sends_a_long_prompt() {
  new_project repo
  head -c 500000 /dev/zero | tr '\0' x >.bloodkeep/prompt.md
  fake_agent <<EOF
wc -c >"\$agent/size"
echo '$success'
EOF
  bloodkeep run
  expect_code 0
  [ "$(cat "$test_dir/agent/size")" -eq 500000 ] || fail "the prompt was cut short"
  # An agent that never reads it mustn't stall the run.
  fake_agent <<<"echo '$success'"
  bloodkeep run
  expect_code 0
}

test_help_lists_the_commands() {
  bloodkeep --help
  expect_code 0
  expect_contains "$out" "init"
  expect_contains "$out" "run"
  expect_contains "$out" "--help"
  bloodkeep run --help
  expect_code 0
  bloodkeep inti --help
  expect_code 2
}
