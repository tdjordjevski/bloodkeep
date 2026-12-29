# Blood notes

What we learned about Blood, Windows and Claude Code while building Bloodkeep that you can't tell from the code. If the code or a comment there can explain something, put it there instead.

Checked against Blood v0.0.25. Blood changes quickly, so recheck anything you depend on. For the language itself, load the skill in `skills/blood/`.

## Version and workflow

- Use v0.0.25. Blood is pre-alpha, and v0.0.26 has breaking changes and is untested here. To upgrade on purpose, follow `blood guide upgrading`, then run every test. Some changes have to be made by hand.
- **While working:** `blood test`. **When finished:** `blood check`, `blood lint`, then `blood build`. `blood test` can skip code no test reaches, possibly including `main()`.
- Default x86-64 builds need a processor with AVX2. Set `BLOOD_CPU=generic` for a build that must run elsewhere.
- `blood build --emit ir --target windows-x64` on macOS catches Windows compile errors, but doesn't link or run anything.

## Blood

- **The skill barely covers `spawn_io`.** Use `blood show --docs std.sys.spawn_io std.sys.IoChild`, or read `std/sys/process/capture.blood` and `std/sys/process/io_tests.blood` in the [Blood repo](https://github.com/anomalyco/blood).
- **Tests can't fake `spawn_io`.** It works only with the real process layer, which is why agent runs are behind our own `Agent` service. We've asked for a way to fake it in [anomalyco/blood#11585](https://github.com/anomalyco/blood/issues/11585).
- **`try` wraps only one kind of failure in a `Result`.** For a call with several, use `let x: Option<T> = try ...` or catch them.
- **`std.rt.*` isn't available to user code.** Use `std.sys.Clock` for time and sleeping.
- **`std.sys.Fs.symlink` fails on Windows**, and `copy_file` fails if the source is a link.
- **`pkg/git` is read-only**, so it can't replace the `git` command for worktrees, commits and merges.

## Windows

- **Blood starts only `.exe` and `.com` files.** It refuses `.cmd`, so an npm install of Claude Code won't start directly. A fake agent must be an `.exe` too, or Blood skips it and starts the real `claude.exe` from later in PATH.
- **Git Bash's `kill -INT` isn't Ctrl-C.** It can interrupt the agent before Bloodkeep, and Git Bash then reports 130 whatever the exit code was. That's why the acceptance tests press the real thing.

## Claude Code

Seen in real runs with Claude Code 2.1.358 on macOS (issues #4 and #8):

- **There can be several `result` events.** `claude -p` stays open after its first one while a background command runs, then takes another turn and reports again. It stopped a background `sleep` after 10 minutes.
- **Its background commands run in their own sessions**, outside its process group, so stopping the group misses them. Claude Code stopped its own before a normal exit.
- **SIGKILL leaves every command it was running**, even the one in the foreground. `IoChild.abort` sends SIGKILL.
- **SIGTERM lets it end them**, which took about a second. The exception is a process it detached with `nohup ... &`, whose parent is gone and whose group no longer leads back to the agent.
- **It prints a `tool_progress` event every 30 seconds while a foreground command runs**, even if the command is silent. What it prints while waiting for a background command wasn't checked.
- **macOS hides the environment of its own programs**, such as `tail` and `sleep`, from `ps`. So the marker that Bloodkeep puts in the environment can't find those once they're detached.

## For later

- **Containers:** stopping the `docker` client doesn't always stop the container, so name it and stop it explicitly. A worktree's `.git` is a file that points into the main repo, so mount that Git directory too or commits fail.
- **Parallel agents:** `std.tasks.for_n_bounded` inside `provide { std.tasks.PoolTasks }` worked.
- **User scripts:** `blood run file.blood` can't import packages, so scripts can't import a Bloodkeep library that way.
