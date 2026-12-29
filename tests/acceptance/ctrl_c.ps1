# Runs a program in a console of its own and presses Ctrl-C there whenever $PressFile appears.
# Git Bash can't do this: its `kill -INT` can interrupt the program's children too, and hides the exit code.
#   ctrl_c.ps1 PROGRAM PRESS_FILE OUT_FILE ERR_FILE [ARGUMENT...]
# Deletes $PressFile once it has pressed. Exits with the program's own exit code, 124 if it had to be
# stopped after two minutes, or 125 if Ctrl-C couldn't be sent. The arguments can't contain quotes.
param(
    [Parameter(Mandatory = $true)][string]$Program,
    [Parameter(Mandatory = $true)][string]$PressFile,
    [Parameter(Mandatory = $true)][string]$OutFile,
    [Parameter(Mandatory = $true)][string]$ErrFile,
    [Parameter(ValueFromRemainingArguments = $true)][string[]]$Arguments = @()
)
$ErrorActionPreference = 'Stop'
Add-Type -Namespace Acceptance -Name Console -MemberDefinition @'
[DllImport("kernel32.dll", SetLastError = true)] public static extern bool FreeConsole();
[DllImport("kernel32.dll", SetLastError = true)] public static extern bool AttachConsole(uint processId);
[DllImport("kernel32.dll", SetLastError = true)] public static extern bool SetConsoleCtrlHandler(IntPtr handler, bool add);
[DllImport("kernel32.dll", SetLastError = true)] public static extern bool GenerateConsoleCtrlEvent(uint ctrlEvent, uint groupId);
'@

$info = New-Object System.Diagnostics.ProcessStartInfo
$info.FileName = $Program
$info.Arguments = ($Arguments | ForEach-Object { '"' + $_ + '"' }) -join ' '
$info.WorkingDirectory = (Get-Location).ProviderPath
$info.UseShellExecute = $false
$info.CreateNoWindow = $true # a new console, without a window
$info.RedirectStandardInput = $true
$info.RedirectStandardOutput = $true
$info.RedirectStandardError = $true

$out = [System.IO.File]::Create($OutFile)
$err = [System.IO.File]::Create($ErrFile)
$code = 125
$process = [System.Diagnostics.Process]::Start($info)
try {
    $process.StandardInput.Close()
    $copies = @($process.StandardOutput.BaseStream.CopyToAsync($out), $process.StandardError.BaseStream.CopyToAsync($err))
    $watch = [System.Diagnostics.Stopwatch]::StartNew()
    $attached = $false
    while (-not $process.WaitForExit(50)) {
        if ($watch.Elapsed.TotalSeconds -gt 120) { $code = 124; throw 'the program took more than two minutes' }
        if (-not (Test-Path -LiteralPath $PressFile)) { continue }
        if (-not $attached) {
            [void][Acceptance.Console]::FreeConsole()
            $attached = [Acceptance.Console]::AttachConsole([uint32]$process.Id)
            # Ignore the event here, so that only the program reacts to it.
            if ($attached) { [void][Acceptance.Console]::SetConsoleCtrlHandler([IntPtr]::Zero, $true) }
        }
        $sent = $attached -and [Acceptance.Console]::GenerateConsoleCtrlEvent(0, 0)
        # It may have ended just before the press, as it can in a terminal.
        if (-not $sent -and -not $process.WaitForExit(1000)) { throw "couldn't press Ctrl-C" }
        Remove-Item -LiteralPath $PressFile
    }
    [void][System.Threading.Tasks.Task]::WaitAll($copies, 5000)
    $code = $process.ExitCode
} catch {
    [Console]::Error.WriteLine("ctrl_c.ps1: $_")
} finally {
    if (-not $process.HasExited) { $process.Kill() }
    $out.Close()
    $err.Close()
}
exit $code
