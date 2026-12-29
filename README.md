# bloodkeep

Bloodkeep runs a coding agent unattended against a Git repo, one task at a time. It's early, and some safeguards are still missing. The plan is in [issue #1](https://github.com/tdjordjevski/bloodkeep/issues/1).

## Set up a project

In a Git repo:

```sh
bloodkeep init
```

This creates `.bloodkeep/` at the top of the repo, with a config file, a starter prompt and a `.gitignore`, then says what to edit and commit. It never changes an existing `.bloodkeep/`.

## Run the agent

```sh
bloodkeep run                        # one iteration, unless the config sets another limit
bloodkeep run --iteration-limit 10   # up to 10
bloodkeep run --arg ISSUE=42         # fills in {{ISSUE}} in the prompt
bloodkeep run --worktree             # works in a worktree, so you can keep using your checkout
```

A run is made up of iterations. Each one starts a fresh [Claude Code](https://code.claude.com/docs) in your current checkout, or in [a worktree](#work-in-a-worktree), with `.bloodkeep/prompt.md` as its prompt, to complete one task. You need `claude` on your PATH and logged in. Bloodkeep [fills in the prompt](#write-the-prompt) first.

> [!WARNING]
> **Auto mode is not a sandbox.** Claude Code runs with `--permission-mode auto`, where it judges for itself which actions are safe. It works directly on your machine with your access, so a bad decision could change files outside the repo or expose credentials.

While the agent works, you see its messages and actions, a line each. Its full output is saved in `.bloodkeep/logs/`, one file per iteration. The run ends with a summary: why it ended, the number of iterations, the last agent's closing message, the commits made, any actions that auto mode blocked, and the logs.

### Write the prompt

`.bloodkeep/prompt.md` can take values from the command line and include the output of commands:

```markdown
Work on issue #{{ISSUE}} on the branch {{SOURCE_BRANCH}}.

!`gh issue view {{ISSUE}} --comments`
```

**Placeholders.** `--arg KEY=value` fills in `{{KEY}}`, also written `{{ KEY }}`. Repeat `--arg` for each key. A key is made of letters, digits and underscores, and doesn't start with a digit. If a placeholder has no value, the run doesn't start. If no placeholder uses a value, you get a warning.

`{{SOURCE_BRANCH}}` and `{{TARGET_BRANCH}}` are filled in for you, and `--arg` can't change them. Both are the branch you start the run on, except that `{{SOURCE_BRANCH}}` is the temporary branch in [worktree mode](#work-in-a-worktree). On a detached HEAD, the branch you started on has no value.

**Command expressions.** `` !`command` `` is replaced by what the command prints, without the spaces and line breaks at its end. Commands run in Bash at the top of the repo, or of the worktree in worktree mode, one after another, before every iteration, so each agent sees fresh output. They get no input. On Windows, Bloodkeep uses the Bash that comes with Git.

- **If a command fails**, the run ends with exit code 1 before that iteration's agent starts, and shows the command and its error output. To carry on regardless, end the command with `|| true`.
- **There's no time limit.** Ctrl-C stops a command that hangs.
- **To switch a command off**, put it in an HTML comment: `` <!-- !`command` --> ``. It reaches the agent as written.

**Values in commands** are quoted for you, so spaces, quotes and shell characters in them can't change the command. Outside quotes, `{{KEY}}` becomes one word. Inside `"…"` or `'…'`, the value is escaped to fit. A few places can't be quoted safely, such as here-documents, `$((…))`, `${…}` and `name[…]`, and there the run is refused. If that happens, put the value in a variable first, such as `key={{KEY}}`, and use that. Command syntax in a value is never run, in commands or elsewhere.

> [!WARNING]
> Quoting can't protect a command that runs its arguments as code, such as `eval`, `bash -c "… {{KEY}}"` or `[[ {{KEY}} -eq 1 ]]`. Nor can it if you put the value in a variable and use that in arithmetic. Don't use values you don't trust there.

#### Move a Sandcastle prompt over

The syntax is [Sandcastle's](https://github.com/mattpocock/sandcastle/blob/main/docs/guide/prompts.md), so most prompts work as they are. Copy yours to `.bloodkeep/prompt.md`, then check these:

- **Values** come from `--arg KEY=value` instead of `promptArgs`.
- **Placeholders that `sandcastle init` fills in**, such as `{{LIST_TASKS_COMMAND}}`, have to be replaced by hand if they're still there.
- **Commands run on your machine**, not in a sandbox, in Bash. They run one after another instead of all at once, and without Sandcastle's 30-second limit.
- **Values in commands are always quoted**, even plain ones such as `5`. So `{1..{{N}}}` doesn't expand. Use `seq {{N}}` instead.
- **The completion signal** is the same by default.

### Before a run starts

A run refuses to start if it isn't safe to. It says why and exits with code 2, without starting the agent.

| Refused | To override it |
|---|---|
| You're on the default branch, or HEAD is detached. [Worktree mode](#work-in-a-worktree) can start there. | `--allow-default-branch`, or `allow_default_branch = true` in the config |
| There are uncommitted changes, including new files that aren't ignored | `--allow-dirty` |
| Another run is using the same checkout | No override. Wait for it to end, or stop it. The message gives its process ID. |

- **The default branch** is the one your local `origin/HEAD` names. If that isn't set, both `main` and `master` count as default branches. Upper and lower case count as the same. This never uses the network, so if the default branch has changed on the remote, update your copy with `git remote set-head origin --auto`.
- **Uncommitted changes** never include Bloodkeep's own logs, worktrees and lock, even if they aren't ignored. In worktree mode they're refused too, because the agent works from your last commit and wouldn't see them.
- **The lock** is `bloodkeep.lock` in the checkout's Git directory. The operating system releases it when a run ends, even after a crash, so you never need to delete it. Other checkouts of the repo, such as Git worktrees, have their own. If a run crashes, its agent may still be working, and the lock doesn't protect against that.

### Work in a worktree

With `--worktree`, or `worktree = true` in the config, the whole run happens on a temporary branch in a [Git worktree](https://git-scm.com/docs/git-worktree) of its own, so you can keep working in your checkout. The worktree is in `.bloodkeep/worktrees/`, and its branch is named `bloodkeep/` and the time. It starts from your last commit and has only the files that Git tracks, so ignored ones such as `.env` are missing unless you [have them copied](#prepare-the-worktree). The config, the prompt file and the logs are still those in your checkout.

**A successful run is merged back** into the branch you started on, then the temporary branch and the worktree are removed. The merge happens in your checkout, and your uncommitted changes there stay as they are. Once it has begun, Ctrl-C doesn't stop it.

**The temporary branch is kept**, and nothing is merged, if:

- the run failed or you cancelled it, and the branch has commits
- you started on the default branch or a detached HEAD. `--allow-default-branch` or `allow_default_branch = true` allows merging there. On a detached HEAD, the branch is kept even then, because no other branch has the commits.
- your checkout is no longer on the branch you started on
- the merge fails, because of a conflict or because it would overwrite files in your checkout that aren't committed, even ignored ones. The merge is undone, your branch stays as it was and the run exits with code 1.

Only the temporary branch is merged. If the agent commits to another branch, that stays as it is.

**The worktree is kept** if it has uncommitted changes, or if the agent left commits there that aren't on any branch. Ignored files don't count, and are deleted with it. A temporary branch that a kept worktree is using is kept too, even if it's merged.

#### Prepare the worktree

Two settings in the config make the project work there:

```toml
copy_to_worktree = [".env", "config/local"]
setup_command = "npm ci"
```

**`copy_to_worktree`** lists files and folders to copy from your checkout, relative to the top of the repo. If one doesn't exist or is outside the repo, the run is refused. A link that leads outside the repo counts as outside. Patterns such as `*.env` don't work. List files that Git ignores: any others count as uncommitted changes, so the worktree would be kept.

**`setup_command`** runs in Bash at the top of the worktree, once, after the files are copied and before the first iteration. It gets no input.

- **If it fails**, no agent starts. The run shows the end of what it printed and exits with code 1.
- **There's no time limit.** Ctrl-C stops it and everything it started, with [one exception on macOS](#stop-a-run).
- **When it ends**, any processes left in its process group are stopped, so it can't leave a server running with `&`.
- **If it changes files that Git tracks**, such as a lock file, those are uncommitted changes in the worktree.

Outside worktree mode, neither setting has any effect, and you get a warning.

#### What to do with a kept branch

The summary names the branch and gives the exact commands to merge it. For example:

```sh
git switch my-feature                              # only if you're not there already
git merge bloodkeep/20261229-142530-123-4567       # resolve any conflicts, then commit
git branch -d bloodkeep/20261229-142530-123-4567   # once it's merged
```

To see what's on it first, use `git log -p HEAD..bloodkeep/…`. To throw it away instead, use `git branch -D`. If its worktree was kept too, commit or discard the changes there, then remove it with `git worktree remove PATH` before you delete the branch.

### When a run ends

- **The iteration limit is reached.** It's 1 by default. Set `iteration_limit` in the config, or `--iteration-limit` for one run, which wins over the config.
- **The agent gives the completion signal**, which means no tasks are left. The run ends once that iteration finishes. The signal is `<promise>COMPLETE</promise>` by default, and `completion_signal` changes it. Your prompt has to tell the agent when to give it, as the starter prompt does. It counts anywhere in the agent's own messages, but not in the prompt, tool calls, tool output or a subagent's messages.
- **The agent fails**, or a command in the prompt does. The run ends at once, without a retry.
- **The agent goes silent.** After 10 minutes without any output, it's stopped and the run fails. `idle_timeout_seconds` changes the time, and any output restarts it. A slow command doesn't count as silence, because Claude Code reports about every 30 seconds while one runs. Keep the timeout well above that.
- **You press Ctrl-C.** See [Stop a run](#stop-a-run).

Once the agent has given the completion signal, the idle timeout no longer applies. Instead, 60 seconds without output ends the iteration, with a warning, and the run succeeds.

If an iteration leaves uncommitted changes, you get a warning and the run continues, so the next iteration can finish the work.

An iteration ends when Claude Code exits. If the agent leaves a background command running, Claude Code waits for it, up to its own time limit of about 10 minutes. If it prints nothing in that time, the idle timeout can end it first. After Claude Code exits, Bloodkeep stops any processes left in its process group.

### Stop a run

Press Ctrl-C at any time. Bloodkeep stops the agent and everything it started, prints the summary and exits with code 130. On macOS, Claude Code gets up to 5 seconds to clean up first, and `kill` with the process ID does the same as Ctrl-C.

However a run ends, its commits and uncommitted changes are kept. In worktree mode, [the summary says where](#work-in-a-worktree). Otherwise, if there are uncommitted changes, commit or stash them before the next run, or use `--allow-dirty`.

Two things can keep running on macOS:

- **A macOS built-in program that the agent or a command of yours detached**, such as `nohup tail -f log &`. Once detached, it can't be traced to the run, because macOS hides the details of its own programs. Programs you installed, such as Node, are found and stopped.
- **The agent itself, if you close the terminal window or Bloodkeep crashes.** Press Ctrl-C first.

### Settings

Settings are in `.bloodkeep/config.toml`. A run won't start if one is unknown or invalid.

| Setting | Default | Meaning |
|---|---|---|
| `sandbox` | Required | Where the agent runs. Only `"none"` is supported: directly on your machine. |
| `model` | Claude Code's default | The model to use, such as `"opus"` |
| `iteration_limit` | `1` | The most iterations in one run. `--iteration-limit N` overrides it. |
| `allow_default_branch` | `false` | Whether a run may start on the default branch or a detached HEAD, or be merged there in worktree mode. `--allow-default-branch` allows it for one run. |
| `worktree` | `false` | Whether a run works [in a worktree](#work-in-a-worktree). `--worktree` does it for one run. |
| `copy_to_worktree` | `[]` | Files and folders to [copy into the worktree](#prepare-the-worktree), such as `[".env"]` |
| `setup_command` | None | A Bash command that [prepares the worktree](#prepare-the-worktree) before the first iteration |
| `idle_timeout_seconds` | `600` | How long the agent may go without output before it's stopped and the run fails |
| `completion_signal` | `"<promise>COMPLETE</promise>"` | The text the agent gives to say no tasks are left |

### Exit codes

| Code | Meaning |
|---|---|
| 0 | The run reached the iteration limit or got the completion signal |
| 1 | An agent failed or went silent, a command in the prompt or the setup command failed, a file couldn't be copied, the work couldn't be merged back, or something else went wrong |
| 2 | Nothing was started, because the command, the settings, the prompt's placeholders, a path to copy or something on your machine isn't right, or it wasn't safe to start |
| 130 | You cancelled the run |

`bloodkeep --help` lists the commands, and `bloodkeep run --help` lists the flags.

## Build

You need [Blood](https://blood-lang.org) 0.0.25. With [mise](https://mise.jdx.dev) [activated in your shell](https://mise.jdx.dev/getting-started.html), which is Git Bash on Windows, `mise install` gets the right version.

On macOS 15 or later (arm64) you also need Clang 16 or later, which comes with the Xcode Command Line Tools.

```sh
mise install
blood build -o out/bloodkeep
```

On Windows 10 or 11 (x86-64, with a processor that has AVX2) you also need Git, Clang 16 or later, `lld-link`, and the Visual Studio C++ tools with a Windows SDK. If Visual Studio's own Clang is installed, it includes `lld-link`, but its folder isn't on your PATH by default. For Visual Studio 2026 Community, in Git Bash:

```sh
export PATH="/c/Program Files/Microsoft Visual Studio/18/Community/VC/Tools/Llvm/x64/bin:$PATH"
mise install
blood build -o out/bloodkeep.exe
```

## Test

The commands are the same on macOS and Windows. On Windows, run them in the Git Bash window you built in, or set PATH there again first.

```sh
blood test                                  # logic tests, written in Blood
go test -C tests/acceptance -count=1        # acceptance tests, written in Go, against out/bloodkeep
```

The acceptance tests run a built executable in temporary repos, so build first or you'll test an old one. They need Go 1.27, which `mise install` also gets. Bloodkeep itself doesn't. They take a little over a minute, because one test waits for a fixed time limit and the others run alongside it.

```sh
go test -C tests/acceptance -count=1 -run CtrlC                    # only tests whose names match
go test -C tests/acceptance -count=1 -bloodkeep=path/to/bloodkeep  # another executable, relative to the top of the repo
```

- **`-count=1`** makes Go run them again even if it has a result from before.
- **Skipped tests** are listed at the end with the reason. A few don't apply to Windows. Add `-v` to list every test.
- **The real Claude Code** can't be started. The tests use a fake `claude`, and take the real one off PATH. They don't use your Git settings either.
- **New tests** go in `tests/acceptance/*_test.go`. Start each with `newProject`, `newRepo` or `newWorkspace`, which give it a folder of its own and run it in parallel. What a fake agent does is a Go function, made with `newAgent`.

Before committing, also run `blood check` and `blood lint`.

## Credits

Bloodkeep is based on [Sandcastle](https://github.com/mattpocock/sandcastle) by Matt Pocock, a TypeScript library for running coding agents. The iteration loop, prompt syntax and completion signal come from there.
