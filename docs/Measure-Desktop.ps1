param(
    [Parameter(Mandatory)][string]$Build,
    [ValidateRange(1,10)][int]$Runs = 1,
    [switch]$TrayCycle,
    [switch]$CheckRelaunch,
    [ValidateSet('empty','4k','library10k','mock','library10k-mock','native','native-opaque','shell')][string[]]$Scenes = @('empty','4k')
)
$ErrorActionPreference = 'Stop'
$Build = (Resolve-Path -LiteralPath $Build).Path
if ($CheckRelaunch -and !$TrayCycle) { throw '-CheckRelaunch requires -TrayCycle.' }
if (Get-Process MusicForEV -ErrorAction SilentlyContinue) { throw 'Exit MusicForEV before measuring.' }
# MainWindowHandle ignores hidden windows. Verify the actual MusicForEV HWND
# and close only this process's window after sampling.
if (-not ('MfeBenchWindow' -as [type])) {
    Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
public static class MfeBenchWindow {
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern IntPtr FindWindowEx(IntPtr parent, IntPtr after, string cls, string title);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr hwnd, out uint pid);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr hwnd);
    [DllImport("user32.dll")] static extern bool PostMessage(IntPtr hwnd, uint msg, IntPtr w, IntPtr l);
    public static IntPtr Window(int processId, bool app) {
        IntPtr hwnd = IntPtr.Zero;
        while ((hwnd = FindWindowEx(IntPtr.Zero, hwnd, app ? "MyGoApp" : null, app ? null : "MusicForEV")) != IntPtr.Zero) {
            uint pid;
            GetWindowThreadProcessId(hwnd, out pid);
            if (pid == processId) return hwnd;
        }
        return IntPtr.Zero;
    }
    public static bool Matches(int processId, bool visible) {
        IntPtr hwnd = Window(processId, false);
        return hwnd != IntPtr.Zero && IsWindowVisible(hwnd) == visible;
    }
    public static void Close(int processId, bool quit) {
        IntPtr hwnd = Window(processId, quit);
        if (hwnd != IntPtr.Zero) PostMessage(hwnd, quit ? 0x0012u : 0x0010u, IntPtr.Zero, IntPtr.Zero);
    }
    public static long Transition(int processId, bool show) {
        // MyGo beta.13 Windows tray.go: SetID uses FNV-1a with the high bit set.
        // Exercise the app's actual tray click / close handlers, not ShowWindow.
        IntPtr hwnd = Window(processId, show);
        uint id = 2166136261u;
        foreach (char c in "com.musicforev.app.tray") id = unchecked((id ^ c) * 16777619u);
        var clock = System.Diagnostics.Stopwatch.StartNew();
        if (!Matches(processId, !show) || hwnd == IntPtr.Zero || !(show
            ? PostMessage(hwnd, 0x8003, new IntPtr((long)(id | 0x80000000u)), new IntPtr(0x0202))
            : PostMessage(hwnd, 0x0010, IntPtr.Zero, IntPtr.Zero))) throw new Exception("Invalid tray transition");
        while (!Matches(processId, show)) {
            if (clock.ElapsedMilliseconds > 5000) throw new TimeoutException("Tray transition failed: show=" + show);
            System.Threading.Thread.Sleep(1);
        }
        return clock.ElapsedMilliseconds;
    }
}
"@
}
function Test-TrayRelaunch($First, $Dir) {
    $hwnd = [MfeBenchWindow]::Window($First.Id, $false)
    $null = [MfeBenchWindow]::Transition($First.Id, $false)
    $second = Start-Process -FilePath "$Dir/MusicForEV.exe" -WorkingDirectory $Dir -WindowStyle Hidden -PassThru
    try {
        if (!$second.WaitForExit(5000) -or $second.ExitCode -ne 0) { throw 'Second launch did not exit cleanly' }
        # IPC acknowledgement may precede activation on the UI thread.
        $clock = [Diagnostics.Stopwatch]::StartNew()
        while (![MfeBenchWindow]::Matches($First.Id, $true)) {
            if ($First.HasExited -or $clock.ElapsedMilliseconds -gt 5000) { throw 'Original window did not return' }
            Start-Sleep -Milliseconds 20
        }
        if ($hwnd -ne [MfeBenchWindow]::Window($First.Id, $false)) { throw 'Main window was recreated' }
    } finally {
        if (!$second.HasExited) { $second.Kill(); $second.WaitForExit() }
        $second.Dispose()
    }
}
$temp = (Resolve-Path -LiteralPath ([IO.Path]::GetTempPath())).Path
$root = [IO.Path]::GetFullPath((Join-Path $temp ('mfe-bench-' + [guid]::NewGuid())))
New-Item -ItemType Directory -Path $root | Out-Null
$oldDll = $env:MYGO_NATIVE_SQLITECORE
try {
    $env:MYGO_NATIVE_SQLITECORE = Join-Path $Build 'Sqlitecore.dll'
    go build -o "$root/fixture.exe" "$PSScriptRoot/desktop_fixture.go"
    if ($LASTEXITCODE) { throw 'Fixture build failed' }
    $probes = @{'native'='native'; 'native-opaque'='native'; 'shell'='shell'}
    if ($TrayCycle -and ($Scenes | Where-Object { $probes.ContainsKey($_) })) { throw 'Probes have no tray icon' }
    foreach ($probe in ($Scenes | Where-Object { $probes.ContainsKey($_) } | ForEach-Object { $probes[$_] } | Sort-Object -Unique)) {
        $sources = @("$PSScriptRoot/native_baseline.go")
        if ($probe -eq 'shell') { $sources += "$PSScriptRoot/shell_baseline.go" }
        go build -trimpath -tags 'mygo_updates,mygo_nodownload,mygo_noinspector' -ldflags '-s -w -H=windowsgui' -o "$root/$probe.exe" @sources
        if ($LASTEXITCODE) { throw 'Native baseline build failed' }
    }
    foreach ($run in 1..$Runs) {
        foreach ($case in $Scenes) {
            $dir = Join-Path $root "$case-$run"
            $launch = @{}
            if ($probes.ContainsKey($case)) {
                $launch.ArgumentList = $case
                New-Item -ItemType Directory -Path $dir | Out-Null
                Copy-Item -LiteralPath "$root/$($probes[$case]).exe" -Destination "$dir/MusicForEV.exe"
            } else {
                $fixtureArgs = @($dir, $case)
                if ($case -like '*mock') { $fixtureArgs += "$PSScriptRoot/../plugins-example/mock-catalog/index.js" }
                if ($TrayCycle) { $fixtureArgs = @('-tray') + $fixtureArgs }
                & "$root/fixture.exe" @fixtureArgs
                if ($LASTEXITCODE -or !(Test-Path -LiteralPath "$dir/portable.flag" -PathType Leaf) -or !(Test-Path -LiteralPath "$dir/data/musicforev.db" -PathType Leaf)) { throw 'Invalid portable profile' }
                foreach ($name in 'MusicForEV.exe','Sqlitecore.dll','icon.png') {
                    Copy-Item -LiteralPath (Join-Path $Build $name) -Destination $dir
                }
            }
            $p = Start-Process -FilePath "$dir/MusicForEV.exe" -WorkingDirectory $dir -WindowStyle Hidden -PassThru @launch
            try {
                $phases = @('hidden-start')
                if ($TrayCycle) { Start-Sleep -Seconds 3; $phases = @('visible','tray','restored') }
                foreach ($phase in $phases) {
                    $visible = $phase -in 'visible','restored'
                    $p.Refresh()
                    $startCPU = $p.CPU
                    $elapsed = if ($TrayCycle) { [MfeBenchWindow]::Transition($p.Id, $visible) }
                    $count = if ($visible) { 3 } else { 7 }
                    $mid = ($count-1)/2
                    Start-Sleep -Seconds $(if ($visible) { 2 } else { 8 })
                    $samples = foreach ($i in 0..($count-1)) {
                        if ($i) { Start-Sleep -Seconds 1 }
                        $p.Refresh()
                        if ($p.HasExited -or ![MfeBenchWindow]::Matches($p.Id, $visible)) {
                            throw "Unexpected MusicForEV window state: $phase"
                        }
                        [pscustomobject]@{ WS=$p.WorkingSet64; Private=$p.PrivateMemorySize64; CPU=$p.CPU; Handles=$p.HandleCount }
                    }
                    [pscustomobject]@{
                        Run=$run; Scene=$case; Phase=$phase; Transition_ms=$elapsed; WS_MiB=[math]::Round(($samples.WS | Sort-Object)[$mid]/1MB,1)
                        Private_MiB=[math]::Round(($samples.Private | Sort-Object)[$mid]/1MB,1)
                        PeakWS_MiB=[math]::Round($p.PeakWorkingSet64/1MB,1)
                        SettleCPU_ms=[math]::Round(($samples[0].CPU-$startCPU)*1000)
                        CPU_ms=[math]::Round(($samples[-1].CPU-$samples[0].CPU)*1000); Handles=($samples.Handles | Sort-Object)[$mid]
                    }
                }
                if ($CheckRelaunch) { Test-TrayRelaunch $p $dir }
            } finally {
                if (!$p.HasExited) {
                    [MfeBenchWindow]::Close($p.Id, $TrayCycle.IsPresent)
                    if (!$p.WaitForExit(5000)) { $p.Kill(); $p.WaitForExit() }
                }
                $p.Dispose()
            }
        }
    }
} finally {
    $env:MYGO_NATIVE_SQLITECORE = $oldDll
    if ((Resolve-Path -LiteralPath $root).Path -eq $root -and
        (Split-Path $root -Parent) -eq $temp.TrimEnd('\') -and
        !((Get-Item -LiteralPath $root).Attributes -band [IO.FileAttributes]::ReparsePoint) -and
        (Split-Path $root -Leaf) -match '^mfe-bench-[0-9a-f-]{36}$') {
        Remove-Item -LiteralPath $root -Recurse -Force
    }
}
