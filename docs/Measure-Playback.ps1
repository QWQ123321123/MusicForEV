param(
    [Parameter(Mandatory)][string]$Build,
    [ValidateSet('empty','library10k')][string]$Scene = 'empty',
    [ValidateRange(1,10)][int]$Runs = 1,
    [ValidateSet(100,200,400)][int]$Switches = 100,
    [switch]$Collect,
    [switch]$Handles,
    [switch]$Resume,
    [switch]$ObserveIdle
)
$ErrorActionPreference = 'Stop'
$Build = (Resolve-Path -LiteralPath $Build).Path
if (Get-Process MusicForEV -ErrorAction SilentlyContinue) { throw 'Exit MusicForEV before measuring.' }
$temp = (Resolve-Path -LiteralPath ([IO.Path]::GetTempPath())).Path
$root = Join-Path $temp ('mfe-play-' + [guid]::NewGuid())
New-Item -ItemType Directory -Path $root | Out-Null
$oldDll, $oldCgo = $env:MYGO_NATIVE_SQLITECORE, $env:CGO_ENABLED
Push-Location (Join-Path $PSScriptRoot '..')
try {
    $env:CGO_ENABLED = '0'
    $env:MYGO_NATIVE_SQLITECORE = (Resolve-Path -LiteralPath (Join-Path $Build 'Sqlitecore.dll')).Path
    # Instrument only the temporary binary. Count completed DSP close operations
    # inside closeOnce, not attempts to close a player or finalizer callbacks.
    $main = Get-Content -Raw -Encoding utf8 -LiteralPath main.go
    $dsp = Get-Content -Raw -Encoding utf8 -LiteralPath internal/player/dsp.go
    $probe = Get-Content -Raw -Encoding utf8 -LiteralPath docs/playback_probe.go
    function Insert-Probe([string]$source, [string]$anchor, [string]$replacement) {
        if ($source.IndexOf($anchor) -lt 0 -or $source.IndexOf($anchor) -ne $source.LastIndexOf($anchor)) {
            throw "Expected exactly one probe anchor: $anchor"
        }
        $source.Replace($anchor, $replacement)
    }
    $main = Insert-Probe $main 'tray, err = mygo.NewTray' "go playbackProbe(audHost, paths)`n`t`ttray, err = mygo.NewTray"
    $dsp = Insert-Probe $dsp 'const softClipKnee' "var ProbeOpened, ProbeClosed atomic.Int64`n`nconst softClipKnee"
    $dsp = Insert-Probe $dsp 'd.SetGainDB(initialGainDB)' "ProbeOpened.Add(1)`n`td.SetGainDB(initialGainDB)"
    $dsp = Insert-Probe $dsp 'd.closeOnce.Do(func() {' "d.closeOnce.Do(func() {`n`t`tdefer ProbeClosed.Add(1)"
    $utf8 = [Text.UTF8Encoding]::new($false)
    [IO.File]::WriteAllText("$root/main.go", $main, $utf8)
    [IO.File]::WriteAllText("$root/dsp.go", $dsp, $utf8)
    [IO.File]::WriteAllText("$root/probe.go", $probe.Replace('//go:build ignore',''), $utf8)
    $replace = @{}
    $replace[(Resolve-Path main.go).Path] = "$root/main.go"
    $replace[(Resolve-Path internal/player/dsp.go).Path] = "$root/dsp.go"
    $replace[(Join-Path $PWD.Path 'playback_probe_windows.go')] = "$root/probe.go"
    [IO.File]::WriteAllText("$root/overlay.json", (@{Replace=$replace} | ConvertTo-Json), $utf8)
    go build -overlay "$root/overlay.json" -trimpath -tags 'mygo_updates,mygo_nodownload,mygo_noinspector' -ldflags '-s -w -H=windowsgui' -o "$root/probe.exe" .
    if ($LASTEXITCODE) { throw 'Playback probe build failed' }
    go build -o "$root/fixture.exe" ./docs/desktop_fixture.go
    if ($LASTEXITCODE) { throw 'Fixture build failed' }
    $mode = if ($Collect) { 'gc' } else { 'natural' }
    $detail = if ($Handles) { 'types' } else { 'total' }
    $stopMode = if ($Resume) { 'resume' } else { 'stop' }
    $idleMode = if ($ObserveIdle) { 'observe' } else { 'exit' }
    $expectedSamples = 3 + $Switches/10 + [int]$Resume.IsPresent + [int]$ObserveIdle.IsPresent
    foreach ($run in 1..$Runs) {
        $dir = Join-Path $root "$Scene-$run"
        & "$root/fixture.exe" $dir $Scene
        if ($LASTEXITCODE -or !(Test-Path -LiteralPath "$dir/portable.flag" -PathType Leaf) -or !(Test-Path -LiteralPath "$dir/data/musicforev.db" -PathType Leaf)) { throw 'Invalid portable profile' }
        Copy-Item -LiteralPath "$root/probe.exe" -Destination "$dir/MusicForEV.exe"
        Copy-Item -LiteralPath (Join-Path $Build 'icon.png'),$env:MYGO_NATIVE_SQLITECORE -Destination $dir
        $log = "$dir/data/playback.csv"
        $p = Start-Process -FilePath "$dir/MusicForEV.exe" -ArgumentList $mode,$Switches,$detail,$stopMode,$idleMode -WorkingDirectory $dir -WindowStyle Hidden -PassThru -RedirectStandardError "$dir/stderr.txt"
        try {
            $deadline = [datetime]::UtcNow.AddSeconds(120 + $Switches)
            $seen = 0
            while (!$p.WaitForExit(40)) {
                if ([datetime]::UtcNow -gt $deadline) { throw 'Probe timed out' }
                if (!(Test-Path -LiteralPath $log)) { continue }
                $rows = @(Import-Csv -LiteralPath $log | Where-Object { $_.rate -ne $null })
                if ($rows.Count -eq $seen) { continue }
                $p.Refresh()
                if ($rows.Count -ne $seen + 1 -or $p.HasExited) { throw 'Missed a sample' }
                $rows[$seen] | Select-Object @{N='run';E={$run}},phase,
                    @{N='wsMiB';E={[math]::Round($p.WorkingSet64/1MB,2)}},
                    @{N='privateMiB';E={[math]::Round($p.PrivateMemorySize64/1MB,2)}},
                    heapMiB,liveMiB,totalAllocMiB,goThreads,gc,forcedGC,@{N='handles';E={$p.HandleCount}},@{N='threads';E={$p.Threads.Count}},goroutines,opened,closed,rate,types
                $seen++
            }
            if ($p.ExitCode -ne 0 -or $seen -ne $expectedSamples -or (Get-Content -Tail 1 -LiteralPath $log) -ne 'PASS') {
                Get-Content -Tail 6 -LiteralPath "$dir/stderr.txt" -ErrorAction SilentlyContinue | Write-Warning
                Get-Content -Tail 1 -LiteralPath $log -ErrorAction SilentlyContinue | Write-Warning
                throw "Playback probe failed (exit=$($p.ExitCode), samples=$seen)"
            }
            if ($Collect) {
                foreach ($phase in 'playing','stopped') {
                    if ($phase -eq 'playing') {
                        go tool pprof -top -nodecount=18 -alloc_space "$dir/data/$phase.pprof" | Out-Host
                        if ($LASTEXITCODE) { throw 'Could not read allocation profile' }
                    }
                    Write-Host "${phase}:"
                    go tool pprof -top -nodecount=12 -inuse_space "$dir/data/$phase.pprof" | Out-Host
                    if ($LASTEXITCODE) { throw 'Could not read heap profile' }
                }
            }
        } finally {
            if (!$p.HasExited) { $p.Kill(); $p.WaitForExit() }
            $p.Dispose()
        }
    }
} finally {
    Pop-Location
    $env:MYGO_NATIVE_SQLITECORE, $env:CGO_ENABLED = $oldDll, $oldCgo
    if ((Resolve-Path -LiteralPath $root).Path -eq $root -and
        (Split-Path $root -Parent) -eq $temp.TrimEnd('\') -and
        !((Get-Item -LiteralPath $root).Attributes -band [IO.FileAttributes]::ReparsePoint) -and
        (Split-Path $root -Leaf) -match '^mfe-play-[0-9a-f-]{36}$') {
        Remove-Item -LiteralPath $root -Recurse -Force
    }
}
