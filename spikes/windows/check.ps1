#Requires -Version 5.1
# Checks whether Blood can start, stream, cancel and clean up an agent's processes on Windows.
# See README.md for setup. Run it with:
#   powershell -ExecutionPolicy Bypass -File check.ps1
[CmdletBinding()]
param()

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$here = $PSScriptRoot
$out = Join-Path $here 'out'
$probe = Join-Path $out 'probe.exe'
$linger = Join-Path $out 'probe-linger.exe'
$fakeDir = Join-Path $out 'fake'
$agent = (Join-Path $here 'agent.sh').Replace('\', '/')
$resultsFile = Join-Path $out 'results.txt'
$shellNames = @('bash', 'sh', 'sleep')

$script:log = New-Object System.Collections.Generic.List[string]
$script:failures = 0

function Write-Line([string]$Text, [string]$Color = 'Gray') {
    $script:log.Add($Text)
    Write-Host $Text -ForegroundColor $Color
}

function Write-Pass([string]$Text) { Write-Line "PASS  $Text" 'Green' }
function Write-Note([string]$Text) { Write-Line "NOTE  $Text" 'Yellow' }
function Write-Fail([string]$Text) {
    $script:failures++
    Write-Line "FAIL  $Text" 'Red'
}

function Stop-Check([string]$Text) {
    Write-Fail $Text
    throw 'setup'
}

function Get-Running([string[]]$Names) {
    @(Get-Process -Name $Names -ErrorAction SilentlyContinue)
}

function Find-GitBash {
    # Look beside Git itself: plain "bash" can start WSL instead.
    $dir = [string](& git --exec-path)
    while ($dir) {
        $candidate = Join-Path $dir 'bin\bash.exe'
        if (Test-Path -LiteralPath $candidate) { return $candidate }
        $dir = Split-Path $dir -Parent
    }
    return $null
}

function Send-CtrlC([int]$TargetId) {
    $powershell = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
    $helper = Join-Path $here 'send-ctrl-c.ps1'
    $arguments = '-NoProfile -ExecutionPolicy Bypass -File "' + $helper + '" -TargetId ' + $TargetId
    $helperProcess = Start-Process -FilePath $powershell -ArgumentList $arguments -WindowStyle Hidden -PassThru
    [void]$helperProcess.Handle # keeps ExitCode available after the process ends
    if (-not $helperProcess.WaitForExit(20000)) { return 'the Ctrl-C helper did not finish' }
    if ($helperProcess.ExitCode -ne 0) { return "the Ctrl-C helper failed with code $($helperProcess.ExitCode)" }
    return ''
}

# Runs the probe in its own hidden console and watches for the lingering process.
function Invoke-Probe([string[]]$Arguments, [bool]$PressCtrlC = $false, [int]$TimeoutSeconds = 60) {
    $info = New-Object System.Diagnostics.ProcessStartInfo
    $info.FileName = $probe
    $info.Arguments = (($Arguments | ForEach-Object { '"' + $_ + '"' }) -join ' ')
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $info.RedirectStandardOutput = $true
    $info.RedirectStandardError = $true

    $process = [System.Diagnostics.Process]::Start($info)
    $stdout = $process.StandardOutput.ReadToEndAsync()
    $stderr = $process.StandardError.ReadToEndAsync()
    $watch = [System.Diagnostics.Stopwatch]::StartNew()
    $sawLinger = $false
    $pressed = $false
    $harness = ''
    while (-not $process.HasExited -and $watch.Elapsed.TotalSeconds -lt $TimeoutSeconds) {
        if (@(Get-Running 'probe-linger').Count -gt 0) {
            $sawLinger = $true
            if ($PressCtrlC -and -not $pressed) {
                $pressed = $true
                $harness = Send-CtrlC $process.Id
            }
        }
        Start-Sleep -Milliseconds 100
    }
    $timedOut = -not $process.HasExited
    if ($timedOut) { & taskkill.exe /PID $process.Id /T /F | Out-Null }
    $process.WaitForExit(5000) | Out-Null

    $text = ''
    foreach ($task in @($stdout, $stderr)) {
        if ($task.Wait(5000)) { $text += $task.Result } else { $harness = 'output stayed open after the probe ended' }
    }
    $exitCode = $null
    if (-not $timedOut) { $exitCode = $process.ExitCode }
    return [pscustomobject]@{
        ExitCode  = $exitCode
        TimedOut  = $timedOut
        SawLinger = $sawLinger
        Harness   = $harness
        Lines     = @($text -split "`r?`n" | Where-Object { $_ -ne '' })
    }
}

function Test-Scenario {
    param(
        [string]$Mode,
        [string]$Title,
        [string[]]$Program,
        [string]$Ending,
        [int]$CancelAfter = 0,
        [switch]$PressCtrlC,
        [switch]$Lingers
    )
    $stopped = ($Ending -eq 'cancelled' -or $Ending -eq 'interrupted')
    $before = @(Get-Running $shellNames | ForEach-Object { $_.Id })
    $arguments = @('run', $script:repo, $Mode, [string]$CancelAfter) + $Program + @($Mode)
    $run = Invoke-Probe $arguments $PressCtrlC.IsPresent
    $problems = @()

    if ($run.TimedOut) { $problems += 'it hung and was stopped after 60 seconds' }
    if ($run.Harness) { $problems += $run.Harness }

    $expectedExit = 0
    if ($stopped) { $expectedExit = 130 }
    if (-not $run.TimedOut -and $run.ExitCode -ne $expectedExit) {
        $problems += "exit code was $($run.ExitCode), expected $expectedExit"
    }
    if (-not ($run.Lines | Where-Object { $_ -match "^END \d+ $Ending$" })) {
        $problems += "it did not end with '$Ending'"
    }
    if ($Lingers -and -not $run.SawLinger) {
        $problems += 'the background process never appeared, so this proves nothing'
    }

    if (-not $stopped) {
        $times = @($run.Lines | ForEach-Object { if ($_ -match '^STEP (\d+) \d+$') { [int]$Matches[1] } })
        if ($times.Count -ne 4) {
            $problems += "saw $($times.Count) of 4 steps"
        } elseif (($times[3] - $times[0]) -lt 1000) {
            $problems += 'the steps arrived together instead of live'
        }
    }
    $merged = Test-Path -LiteralPath (Join-Path $script:repo "$Mode.txt")
    if ($merged -eq $stopped) { $problems += "merged was $merged" }

    # Give Windows a moment to finish ending processes before counting what is left.
    $wait = [System.Diagnostics.Stopwatch]::StartNew()
    do {
        $leftLinger = @(Get-Running 'probe-linger')
        $leftShells = @(Get-Running $shellNames | Where-Object { $before -notcontains $_.Id })
        if ($leftLinger.Count -eq 0 -and $leftShells.Count -eq 0) { break }
        Start-Sleep -Milliseconds 200
    } while ($wait.Elapsed.TotalSeconds -lt 3)
    if ($leftLinger.Count -gt 0) {
        $problems += "$($leftLinger.Count) background process(es) left running"
        $leftLinger | Stop-Process -Force -ErrorAction SilentlyContinue
    }
    if ($leftShells.Count -gt 0) {
        $names = ($leftShells | ForEach-Object { "$($_.ProcessName) $($_.Id)" }) -join ', '
        $problems += "new shell process(es) still running: $names (close other Git Bash windows and retry)"
    }

    $worktrees = @(& git -C $script:repo worktree list --porcelain | Where-Object { $_ -like 'worktree *' })
    if ($worktrees.Count -ne 1) { $problems += "$($worktrees.Count - 1) worktree(s) left behind" }

    if ($problems.Count -eq 0) { Write-Pass $Title } else { Write-Fail "$Title`: $($problems -join '; ')" }
    foreach ($line in $run.Lines) { Write-Line "        $line" 'DarkGray' }
}

New-Item -ItemType Directory -Force -Path $out, $fakeDir | Out-Null
$savedPath = $env:PATH
$temp = Join-Path ([System.IO.Path]::GetTempPath()) ('bloodkeep-check-' + [guid]::NewGuid().ToString('N').Substring(0, 8))
Push-Location $here
try {
    Write-Line 'Setup' 'Cyan'
    foreach ($tool in @('blood', 'git')) {
        if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
            Stop-Check "$tool is not on PATH. See README.md, then open a new terminal."
        }
    }
    $bloodVersion = [string](& blood --version)
    Write-Line "      $([Environment]::OSVersion.VersionString), PowerShell $($PSVersionTable.PSVersion), $env:PROCESSOR_ARCHITECTURE"
    Write-Line "      $bloodVersion"
    Write-Line "      $(& git --version)"
    if ($bloodVersion -notmatch '^blood 0\.0\.25\b') { Stop-Check 'This check needs Blood 0.0.25.' }

    $bash = Find-GitBash
    if (-not $bash) { Stop-Check 'Git Bash was not found beside Git.' }
    $kernel = [string](& $bash -c 'uname -s')
    if ($kernel -notmatch '^(MINGW|MSYS)') { Stop-Check "$bash is not Git Bash (it reports '$kernel')." }
    Write-Pass "found Git Bash through Git: $bash"
    $plain = Get-Command bash -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($plain) { Write-Note "plain 'bash' would start $($plain.Source)" } else { Write-Note "plain 'bash' is not on PATH" }

    & blood build -o $probe
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $probe)) { Stop-Check 'blood build failed. See its message above.' }
    Copy-Item -LiteralPath $probe -Destination $linger -Force
    Copy-Item -LiteralPath $probe -Destination (Join-Path $fakeDir 'claude.exe') -Force
    Write-Pass 'built the probe with Blood'

    $script:repo = (Join-Path $temp 'repo').Replace('\', '/')
    New-Item -ItemType Directory -Force -Path $temp | Out-Null
    & git init -q -b main $script:repo
    & git -C $script:repo config user.email 'check@example.com'
    & git -C $script:repo config user.name 'Windows check'
    & git -C $script:repo config core.autocrlf false
    & git -C $script:repo config commit.gpgsign false
    & git -C $script:repo commit -q --allow-empty -m 'Start'
    if ($LASTEXITCODE -ne 0) { Stop-Check 'could not create the test repo.' }

    $env:PROBE_LINGER_EXE = $linger.Replace('\', '/')
    $env:PROBE_AGENT = $agent
    $env:PROBE_BASH = $bash
    $viaBash = @($bash, $agent)

    Write-Line ''
    Write-Line 'Agent started through Git Bash' 'Cyan'
    Test-Scenario -Mode 'normal' -Title 'live output, commit, merge and cleanup' -Program $viaBash -Ending 'output-closed'
    Test-Scenario -Mode 'noisy' -Title 'heavy error output does not stall the agent' -Program $viaBash -Ending 'output-closed'
    Test-Scenario -Mode 'background' -Title 'a background process holding output open does not hang the run' -Program $viaBash -Ending 'exited-with-output-open' -Lingers
    Test-Scenario -Mode 'cancel' -Title 'cancel stops the agent and everything it started' -Program $viaBash -Ending 'cancelled' -CancelAfter 4 -Lingers
    Test-Scenario -Mode 'ctrlc' -Title 'Ctrl-C stops the agent and everything it started' -Program $viaBash -Ending 'interrupted' -PressCtrlC -Lingers

    Write-Line ''
    Write-Line 'Fake agent found on PATH as "claude"' 'Cyan'
    $env:PATH = $fakeDir + ';' + $savedPath
    Test-Scenario -Mode 'fake-normal' -Title 'a fake claude.exe replaces the real one' -Program @('claude', '-p') -Ending 'output-closed'
    Test-Scenario -Mode 'fake-ctrlc' -Title 'Ctrl-C also works through the fake claude.exe' -Program @('claude', '-p') -Ending 'interrupted' -PressCtrlC -Lingers
    $env:PATH = $savedPath

    Write-Line ''
    Write-Line 'Real Claude Code' 'Cyan'
    $claude = @(Get-Command claude -All -ErrorAction SilentlyContinue | Where-Object { $_.CommandType -eq 'Application' } | ForEach-Object { $_.Source })
    if ($claude.Count -eq 0) {
        Write-Note 'claude is not installed, so this part was skipped'
    } elseif (-not ($claude | Where-Object { $_ -like '*.exe' })) {
        Write-Note "claude is not an .exe ($($claude -join ', ')). Blood cannot start it directly."
    } else {
        $version = Invoke-Probe @('version', 'claude')
        if ($version.ExitCode -eq 0) { Write-Pass "Blood can start the real claude: $($version.Lines -join ' ')" }
        else { Write-Fail "Blood could not start the real claude: $($version.Lines -join ' ')" }
    }
} catch {
    if ($_.Exception.Message -ne 'setup') { Write-Fail "the check itself stopped: $($_.Exception.Message) (line $($_.InvocationInfo.ScriptLineNumber))" }
} finally {
    $env:PATH = $savedPath
    Remove-Item Env:PROBE_LINGER_EXE, Env:PROBE_AGENT, Env:PROBE_BASH -ErrorAction SilentlyContinue
    Pop-Location
    if (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp -Recurse -Force -ErrorAction SilentlyContinue }
}

Write-Line ''
if ($script:failures -eq 0) { Write-Line 'RESULT: everything passed' 'Green' }
else { Write-Line "RESULT: $($script:failures) failed" 'Red' }
$script:log | Set-Content -LiteralPath $resultsFile -Encoding UTF8
Write-Host "Saved to $resultsFile"
if ($script:failures -gt 0) { exit 1 }
exit 0
