# bloodkeep

Bloodkeep runs a coding agent unattended against a Git repo, one task at a time. It's early: only `bloodkeep init` works so far. The plan is in [issue #1](https://github.com/tdjordjevski/bloodkeep/issues/1).

## Use

In a Git repo:

```sh
bloodkeep init
```

This creates `.bloodkeep/` at the top of the repo, with a config file, a starter prompt and a `.gitignore`, then says what to edit and commit. It never changes an existing `.bloodkeep/`.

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
