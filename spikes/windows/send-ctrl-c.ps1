# Sends Ctrl-C to another program's console, as if someone had pressed it there.
# Runs in its own process, because a process can be attached to only one console.
param([Parameter(Mandatory = $true)][int]$TargetId)
$ErrorActionPreference = 'Stop'
Add-Type -Namespace Probe -Name Console -MemberDefinition @'
[DllImport("kernel32.dll", SetLastError = true)] public static extern bool FreeConsole();
[DllImport("kernel32.dll", SetLastError = true)] public static extern bool AttachConsole(uint processId);
[DllImport("kernel32.dll", SetLastError = true)] public static extern bool SetConsoleCtrlHandler(IntPtr handler, bool add);
[DllImport("kernel32.dll", SetLastError = true)] public static extern bool GenerateConsoleCtrlEvent(uint ctrlEvent, uint groupId);
'@
[void][Probe.Console]::FreeConsole()
if (-not [Probe.Console]::AttachConsole([uint32]$TargetId)) { exit 10 }
# Ignore the event here, so only the target reacts to it.
[void][Probe.Console]::SetConsoleCtrlHandler([IntPtr]::Zero, $true)
if (-not [Probe.Console]::GenerateConsoleCtrlEvent(0, 0)) { exit 11 }
exit 0
