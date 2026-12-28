# Windows process check

A throwaway check for [issue #2](https://github.com/tdjordjevski/bloodkeep/issues/2). It finds out whether Blood 0.0.25 can start, stream, cancel and clean up an agent's processes on Windows. It isn't part of Bloodkeep.

It doesn't run a real agent or use any Claude tokens. At most, it runs `claude --version`.

## Set up the PC once

You need 64-bit Windows 10 or 11 on an x86-64 processor with AVX2, which most PCs since about 2013 have.

1. In PowerShell, install Git, LLVM (for Clang and `lld-link`) and the Visual Studio C++ Build Tools with a Windows SDK. The Build Tools are a download of several gigabytes, and Windows will ask for permission.

   ```powershell
   winget install --id Git.Git -e
   winget install --id LLVM.LLVM -e
   winget install --id Microsoft.VisualStudio.2022.BuildTools -e --override "--wait --passive --add Microsoft.VisualStudio.Workload.VCTools --includeRecommended"
   ```

2. Install Blood 0.0.25. It installs for your user only and checks the download's SHA-256. Open `install.ps1` and look it over before running it.

   ```powershell
   Invoke-WebRequest https://raw.githubusercontent.com/anomalyco/blood/v0.0.25/tools/install/install.ps1 -OutFile install.ps1
   powershell -ExecutionPolicy Bypass -File install.ps1 -Version 0.0.25
   ```

3. Open a new PowerShell window and check that `blood --version` says `0.0.25`.

## Run it

Close any Git Bash windows first, so the check can spot leftover shells. Then, from this folder:

```powershell
powershell -ExecutionPolicy Bypass -File check.ps1
```

It takes about a minute after the build and ends with `RESULT`. Everything it prints is also saved in `out\results.txt`.

## Report the result

From this folder, post the results to the issue:

```powershell
gh issue comment 2 --body-file out\results.txt
```

Without `gh`, paste the file into the issue. It includes folder paths, which may contain your Windows username.

## What it checks

| Check | Passes when |
|---|---|
| Live output | Steps arrive as they happen, then the work is committed, merged and cleaned up |
| Heavy error output | About 2 MB of error output doesn't stall the agent |
| Background process | The run finishes even though a process the agent left behind holds its output open |
| Cancel | The agent and everything it started are gone, and nothing is merged |
| Ctrl-C | The same, after a real Ctrl-C event in the program's console |
| Fake `claude.exe` | A stand-in on `PATH` replaces the real one, and Ctrl-C still stops everything |
| Real `claude` | Blood can start it, if it's installed |

Every check also looks for leftover processes and worktrees.

A `NOTE` isn't a failure. One to watch for is `claude is not an .exe`: Blood starts only `.exe` and `.com` files on Windows, so an npm install of Claude Code, which uses `claude.cmd`, wouldn't work with Bloodkeep as designed.
