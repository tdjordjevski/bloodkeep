# Bloodkeep: project handoff

Context from planning on 2026-12-27 and 28. Facts about Blood and Sandcastle were checked against their repos on those dates, and both change quickly. Recheck anything you depend on.

## What we're building

Bloodkeep runs an AI coding agent unattended against a git repo, one task per iteration. It's a rewrite of [Sandcastle](https://github.com/mattpocock/sandcastle) (TypeScript, MIT).

**Why:** Sandcastle is good, but using it in a project that isn't JavaScript means a `node_modules` directory and an extra install step on top of that project's own build. The problem is the friction and clutter, not having a second language.

## Decided

- The name is Bloodkeep.
- It's one globally installed executable. Projects hold only config.
- Workflows are built in. v1 has only the sequential loop. User-written scripts come later.
- Blood only. This replaces the earlier plan to build it in both Go and Blood and compare them. Acceptance tests stay black-box and language-independent, so a Go port remains possible if Blood becomes too painful.

Decided on 2026-12-28 for v1:

- It's for Tony only, on macOS and native Windows x86-64 (not WSL2). Both must pass the same tests before v1 is done. Build and test locally on each system. GitHub Actions is on hold until Tony has looked at what it costs for a private repo.
- Claude Code is the only agent. Codex comes next.
- The sequential loop is the only workflow.
- There is no sandbox: Claude Code runs with `--permission-mode auto`, and config says `sandbox = "none"` explicitly. Seatbelt comes after v1.
- The agent works in the current checkout by default. On the default branch or a detached HEAD, Bloodkeep stops unless config or a flag lets it continue. A temporary branch and worktree is an option.
- Project files are `.bloodkeep/config.toml` and `.bloodkeep/prompt.md`, both committed. Flags override config. Prompts keep Sandcastle's `{{KEY}}` and `` !`command` `` syntax.
- Worktrees, logs and locks live in `.bloodkeep/`, ignored by a `.gitignore` there.
- The word is "agent", not "familiar". See `GLOSSARY.md`.
- Bloodkeep has no issue-tracker feature. The prompt finds the work, for example with `gh`, and `--arg KEY=value` fills placeholders. `init` writes a starter prompt that uses `gh`.
- A run ends at the iteration limit (default 1) or on `<promise>COMPLETE</promise>`. Both are configurable.
- A run stops on the first agent error, or after 10 minutes without output (configurable). It keeps all commits and files. No automatic retries.
- A run won't start with uncommitted changes unless given `--allow-dirty`. Changes left between iterations only cause a warning.
- Ctrl-C kills the agent and everything it started, and never discards work. A worktree is removed only if it's clean and its commits are on a branch.
- On Windows, prompt commands run in Git Bash, found through the Git installation because plain `bash` can start WSL.
- Blood is pinned to v0.0.25. Upgrades are deliberate and need the full test suite to pass.
- Acceptance tests are Bash scripts that run the real executable against temporary repos and a fake agent. Revisit if they outgrow Bash.
- The first real trial is `rs_rank`, on a feature branch with one small task.
- **Worktree mode:** merge the temporary branch back at the end. If the run started on the default branch or a detached HEAD, keep the branch and print the merge command instead, unless changes there are allowed. On a conflict, abort the merge and keep the branch. Config can list files to copy in and a setup command.
- **Commands:** only `init` and `run`. No `--json` until a script needs it. `init` refuses to overwrite an existing `.bloodkeep/`.
- **Output:** `run` shows short live progress and saves Claude's full output in `.bloodkeep/logs/`.
- **Defaults:** Claude Code's own model unless config names one. Reaching the iteration limit counts as success. Failure and cancellation have different exit codes. One run per checkout, and a crashed run doesn't block the next. The summary lists actions that auto mode blocked.
- **Order:** spec and black-box tests first, then the code.

## Sandcastle behavior to match or change on purpose

Docs: `docs/guide/` in its repo, especially `run.md`, `where-commits-land.md`, `kinds-of-sandbox.md`, `prompts.md`, `loops-tasks-and-timeouts.md`.

- **Branch strategies**
  - `head`: works directly in the current checkout. Default for bind-mount sandboxes, including Docker.
  - `merge-to-head`: temporary branch and worktree, merged at the end. Default for isolated sandboxes.
  - `branch`: a named branch.
- **Failed merge:** abort it, leave the current branch unchanged, keep the temporary branch.
- **Failed run:** delete the temporary branch unless it has commits.
- **Cancelled run:** Sandcastle leaves the worktree on disk. Bloodkeep removes it only if it's clean and its commits are on a branch.
- **Locking:** one run per branch worktree. A second run fails at once, and a dead process doesn't hold the lock.
- **Loop:** `maxIterations` defaults to 1. The loop stops early if the output contains `<promise>COMPLETE</promise>`.
- **Timeouts:** 600 s with no output fails the run. After the completion signal, 60 s with no output ends the iteration successfully.
- **Prompt files:** `{{KEY}}` arguments are filled in on the host first. Then `` !`command` `` expressions run inside the sandbox on every iteration. Argument values are shell-quoted inside commands.
- **Built-in arguments:** `{{SOURCE_BRANCH}}` and `{{TARGET_BRANCH}}`.
- **Templates:** `blank`, `simple-loop`, `sequential-reviewer`, `parallel-planner`, `parallel-planner-with-review`.
- Worktrees hold only tracked files, so `.env` and similar need an explicit copy option.

## What the spike proved

`bloodkeep-spike.zip` holds a Blood program of about 100 lines, a fake agent and `run-tests.sh`. On Linux x86-64, all four scenarios passed with v0.0.23, and with v0.0.25 without code changes:

- normal run with live JSON streaming, then merge
- cancel partway through
- Ctrl-C
- 4 agents with at most 2 at once

No processes or worktrees were left behind. It's a throwaway: reuse the lessons and test scenarios, not the structure.

On 2026-12-28 the same four scenarios also passed on macOS arm64 with v0.0.25.

Separately, one real Claude Code run with `--permission-mode auto` and no sandbox did a small task on macOS: it wrote a file, ran a test, committed and gave the completion signal, with nothing blocked. Its `stream-json` output ends with a `result` event that has a `permission_denials` list.

On 2026-12-28 a separate check in `spikes/windows/` passed every scenario on Windows 10 x86-64 with v0.0.25: live output, heavy error output, a background process holding output open, cancel, Ctrl-C, and a fake `claude.exe` on `PATH`. No processes or worktrees were left behind. Blood also started the real Claude Code there with `--version`. Results are in issue #2.

**Not tested:** any sandbox, Blood driving a real agent through a task, Ctrl-C during parallel runs, merge conflicts, v0.0.26.

### Lessons

1. **Don't wait for end of output to decide the agent is done.** The first version hung because a background process started by the agent still held the output pipe. Finish when the agent process exits, then kill its process group. In Go, `exec.Cmd.Wait` can block for the same reason; see `Cmd.WaitDelay`.
2. **Start each agent in its own process group** and kill the group on cancel.
3. **Containers need their own stop step.** Killing the `docker` client doesn't necessarily stop the container. Name each container and stop it explicitly.
4. **A linked worktree's `.git` is a file pointing to the main repo's git directory.** A container that mounts only the worktree can't commit. Mount the main git directory at a path where that pointer resolves.
5. **Read stderr as well as stdout.** The spike captures stderr but never reads it, so a chatty agent could fill the pipe and stall.
6. **Clean up on every path**, including when worktree creation fails partway.
7. **On Windows, Blood starts only `.exe` and `.com` files.** It refuses `.cmd`, so an npm install of Claude Code won't start directly. A fake agent must be an `.exe` too: `spikes/windows/main.blood` has a small launcher that runs a Bash script.
8. **On Windows, find Bash through Git.** Plain `bash` started WSL on Tony's PC. `git --exec-path` leads to the Git folder that holds `bin\bash.exe`.

## Blood notes

- Repo: https://github.com/anomalyco/blood (default branch `dev`). Skill: `skills/blood/`. Load it before writing Blood. Its install section and syntax notes still name v0.0.23.
- **Version:** pre-alpha, with no compatibility promise before 1.0 and four releases from December 25 to 28. v0.0.26 (December 28) has breaking changes and is untested here. Use v0.0.25. Pin the version and upgrade on purpose with `blood rewrite --to`.
- **Inner loop:** `blood test`. **When finished:** `blood check`, `blood lint`, then `blood build`. `blood test` can skip code no test reaches, possibly including `main()`. The `AGENTS.md` that `blood new` generates says to run `check` and `test` after every edit; prefer the skill's loop.
- Native builds need Clang 16+. Windows support is experimental.
- For releases, set `BLOOD_CPU=generic`. Default x86-64 builds need AVX2.

### APIs that worked

- `std.sys.Process.run(cmd)` for `git` and other short commands
- `std.sys.spawn_io` with `own_group: true` for agents, then `read_stdout_within`, `try_wait`, `abort`, `close_exit`
- `std.sys.Signals.open([.Int, .Term])`, polled with `try_recv`, closed with `defer`
- `std.tasks.for_n_bounded` inside `provide { std.tasks.PoolTasks }`
- `std.json.decode<T>` with `@derive(std.Json)`

The skill barely covers `spawn_io`. Read `std/sys/process/capture.blood` and `std/sys/process/io_tests.blood`.

### Traps

- `std.rt.*` isn't available to user code. Use `std.sys.Clock`.
- A closure type can't name its own failure set.
- `spawn_io` works only with the real process layer, so tests can't fake it. Wrap agent runs in our own service and fake that.
- `pkg/git` is read-only. Call the `git` command for worktrees, commits and merges.
- `blood run file.blood` can't import packages, so user scripts can't import a Bloodkeep library that way. Later options: build scripts in a cached workspace, have them call `bloodkeep --json`, or embed `pkg/lua` (early, no coroutines).

## Next steps

The design is agreed. No Bloodkeep code exists yet.

1. Done: the Windows check passed (#2).
2. The spec is GitHub issue #1. It's split into tickets #2 to #11, with blockers set on GitHub. The steps here are only an overview.
3. Write the first Bash tests and the fake agent. Start from the spike's scenarios for a normal run, cancel and Ctrl-C. Add a failing agent, an idle agent and heavy stderr output. Add a merge conflict with worktree mode.
4. Build `init` and a basic `run` in Blood until those tests pass on macOS.
5. Add worktree mode.
6. Pass the same tests on Windows, then try it on `rs_rank`.
