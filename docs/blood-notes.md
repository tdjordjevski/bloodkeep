# Blood notes

What we learned about Blood and running agent processes while planning Bloodkeep. Checked against Blood v0.0.25 on 2026-12-28. Blood changes quickly, so recheck anything you depend on.

What to build is in the spec (issue #1) and its tickets. For the language itself, load the skill in `skills/blood/` before writing Blood. Its install section and syntax notes still name v0.0.23.

## Version and workflow

- Use v0.0.25. Blood is pre-alpha, and v0.0.26 has breaking changes and is untested here. Upgrade on purpose with `blood rewrite --to`, then run every test.
- **While working:** `blood test`. **When finished:** `blood check`, `blood lint`, then `blood build`. `blood test` can skip code no test reaches, possibly including `main()`. The `AGENTS.md` that `blood new` generates gives a different loop; prefer this one.
- Building needs Clang 16+. On Windows it also needs `lld-link`, the Visual Studio C++ tools and a Windows SDK.
- Default x86-64 builds need a processor with AVX2. Set `BLOOD_CPU=generic` for a build that must run elsewhere.
- `blood build --emit ir --target windows-x64` on macOS catches Windows compile errors, but doesn't link or run anything.

## Running agent processes

1. **Don't wait for the output to close.** A background process the agent started can hold it open forever. Finish when the agent process exits, then stop its process group.
2. **Start each agent in its own process group**, and stop the group on cancel. On Windows, Blood uses a Job Object for this.
3. **Read stderr as well as stdout**, or a noisy agent can fill the pipe and stall. `read_stdout_within` drains both.
4. **Clean up on every path**, including when creating a worktree fails partway.
5. **On Windows, Blood starts only `.exe` and `.com` files.** It refuses `.cmd`, so an npm install of Claude Code won't start directly. A fake agent must be an `.exe` too, or Blood skips it and starts the real `claude.exe` from later in PATH. The acceptance tests' fakes are the compiled test program itself (`tests/acceptance/fakes_test.go`).
6. **On Windows, find Bash through Git.** Plain `bash` can start WSL. `git --exec-path` leads to the Git folder that holds `bin\bash.exe`.
7. **On Windows, Git Bash's `kill -INT` isn't Ctrl-C.** It can interrupt the agent before Bloodkeep, and Git Bash then reports 130 whatever the exit code was. The Go acceptance tests press the real thing from a small helper process (`tests/acceptance/system_windows_test.go`).

8. **Give Bash a script through its input, not as an argument.** Windows programs and Git Bash read quotes in arguments differently. `src/bash.blood` has a fixed argument that reads the script and runs it with `eval`, which also leaves the script's own commands without input.
9. **Give Git a process group of its own while it changes something.** Otherwise Ctrl-C interrupts it halfway, for example during a merge. `src/command.blood` does this with `spawn_io`, which also shields the command on Windows. `Process.run` doesn't, so use it only for commands that can safely run again.
10. **`git merge` replaces ignored files without asking**, and with `merge.autoStash` it can leave uncommitted changes in conflict but still exit with 0. So check for the first and turn off the second.
11. **`git worktree add` can fail and still leave its branch or folder behind**, for example when a filter or the `post-checkout` hook fails. `git worktree remove` can delete its own record but not the folder, if a program on Windows still has it open or a folder in it is read-only.

`spikes/windows/` has working examples of 1 to 7 except recovering from a failed worktree, plus a fake agent and a launcher for it. It passed on Windows 10 (issue #2).

Claude Code's `stream-json` output reports how it finished in a `result` event. Its `permission_denials` list holds the actions auto mode blocked.

From a real run with Claude Code 2.1.358 on macOS (issue #4):

- **There can be several `result` events.** `claude -p` stays open after its first one while a background command runs, then takes another turn and reports again. It stopped a background `sleep` after 10 minutes.
- **Its background commands run in their own sessions**, outside its process group, so stopping the group misses them. Claude Code stopped its own before a normal exit.

From stopping real runs with Claude Code on macOS (issue #8):

- **SIGKILL leaves every command it was running**, even the one in the foreground. `IoChild.abort` sends SIGKILL.
- **SIGTERM lets it end them**, which took about a second. The exception is a process it detached with `nohup ... &`, whose parent is gone and whose group no longer leads back to the agent.
- **It prints a `tool_progress` event every 30 seconds while a foreground command runs**, even if the command is silent. So a slow command doesn't reach the idle timeout. What it prints while waiting for a background command wasn't checked.
- **An environment variable traces detached processes**, using `ps axeww`. macOS hides the environment of its own programs, such as `tail` and `sleep`, so those can't be found this way.

## APIs that worked

- `std.sys.Process.run(cmd)` for short commands that only read, such as `git status`
- `std.sys.spawn_io` with `own_group: true` for agents, then `read_stdout_within`, `try_wait`, `abort`, `close_exit`
- `std.sys.Signals.open([.Int, .Term])`, polled with `try_recv`, closed with `defer`
- `std.json.decode<T>` with `@derive(std.Json)`

The skill barely covers `spawn_io`. In the Blood repo, read `std/sys/process/capture.blood` and `std/sys/process/io_tests.blood`.

## Traps

- `std.rt.*` isn't available to user code. Use `std.sys.Clock` for time and sleeping.
- A closure type can't name its own failure set.
- `try` wraps only one kind of failure in a `Result`. For a call with several, use `let x: Option<T> = try ...` or catch them.
- `std.sys.Fs.symlink` fails on Windows, and `copy_file` never follows a link. `src/setup.blood` copies with `cp` in Bash instead.
- `spawn_io` works only with the real process layer, so tests can't fake it. Wrap agent runs in our own service and fake that.
- `pkg/git` is read-only. Call the `git` command for worktrees, commits and merges.

## For later

- **Containers:** stopping the `docker` client doesn't always stop the container, so name it and stop it explicitly. A worktree's `.git` is a file that points into the main repo, so mount that Git directory too or commits fail.
- **Parallel agents:** `std.tasks.for_n_bounded` inside `provide { std.tasks.PoolTasks }` worked.
- **User scripts:** `blood run file.blood` can't import packages, so scripts can't import a Bloodkeep library that way.

## Links

- [Blood](https://github.com/anomalyco/blood)
- [Sandcastle](https://github.com/mattpocock/sandcastle), which Bloodkeep is based on. Its behavior is described in `docs/guide/`.
