# bloodkeep

Bloodkeep runs a coding agent unattended against a Git repo, one task at a time. It's early: `bloodkeep run` starts the agent once and doesn't loop yet. The plan is in [issue #1](https://github.com/tdjordjevski/bloodkeep/issues/1).

## Set up a project

In a Git repo:

```sh
bloodkeep init
```

This creates `.bloodkeep/` at the top of the repo, with a config file, a starter prompt and a `.gitignore`, then says what to edit and commit. It never changes an existing `.bloodkeep/`.

## Run the agent

```sh
bloodkeep run
```

This starts [Claude Code](https://code.claude.com/docs) once in your current checkout, with `.bloodkeep/prompt.md` as its prompt. You need `claude` on your PATH and logged in. The prompt is sent exactly as written, so the `` !`command` `` lines in the starter prompt aren't filled in yet.

> [!WARNING]
> **Auto mode is not a sandbox.** Claude Code runs with `--permission-mode auto`, where it judges for itself which actions are safe. It works directly on your machine with your access, so a bad decision could change files outside the repo or expose credentials.

While the agent works, you see its messages and actions, a line each. Its full output is saved in `.bloodkeep/logs/`. The run ends with a summary: the result, the commits made and any actions that auto mode blocked.

The run ends when Claude Code exits. If the agent leaves a background command running, Claude Code waits for it, up to its own time limit of about 10 minutes. After that, Bloodkeep stops any processes left in its process group. If the agent fails, its commits and files are kept. Ctrl-C doesn't stop the agent yet ([#8](https://github.com/tdjordjevski/bloodkeep/issues/8)).

### Settings

Settings are in `.bloodkeep/config.toml`. A run won't start if one is unknown or invalid.

| Setting | Default | Meaning |
|---|---|---|
| `sandbox` | Required | Where the agent runs. Only `"none"` is supported: directly on your machine. |
| `model` | Claude Code's default | The model to use, such as `"opus"` |

### Exit codes

| Code | Meaning |
|---|---|
| 0 | The agent succeeded |
| 1 | The agent failed, or something else went wrong |
| 2 | Nothing was started, because the command, the settings or the setup isn't right |

`bloodkeep --help` lists the commands and flags.

## Build

On macOS 15 or later (arm64) you need Clang 16 or later, which comes with the Xcode Command Line Tools, and [Blood](https://blood-lang.org) 0.0.25. With [mise](https://mise.jdx.dev) [activated in your shell](https://mise.jdx.dev/getting-started.html), `mise install` gets the right version of Blood.

```sh
mise install
blood build -o out/bloodkeep
```

## Test

```sh
blood test                             # logic tests, written in Blood
tests/acceptance.sh out/bloodkeep      # acceptance tests, against a built executable
```

The acceptance tests are Bash scripts that run the executable in temporary repos. They accept any executable, so build first or you'll test an old one. Add part of a test's name to run only matching tests, such as `tests/acceptance.sh out/bloodkeep subdirectory`. New tests are functions named `test_*` in `tests/acceptance/*_test.sh`.

Before committing, also run `blood check` and `blood lint`.

## Credits

Bloodkeep is based on [Sandcastle](https://github.com/mattpocock/sandcastle) by Matt Pocock, a TypeScript library for running coding agents. The iteration loop, prompt syntax and completion signal come from there.
