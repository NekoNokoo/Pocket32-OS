param([Parameter(Mandatory=$true)][string]$Installer)

$ErrorActionPreference = 'Stop'
$SmokeID = [guid]::NewGuid().ToString('N')
$TempDir = [IO.Path]::GetTempPath()
$InstallDir = Join-Path $TempDir ('Pocket32 installer ' + $SmokeID)
$Programs = [Environment]::GetFolderPath([Environment+SpecialFolder]::Programs)
$Startup = [Environment]::GetFolderPath([Environment+SpecialFolder]::Startup)
$StartupLink = Join-Path $Startup 'Pocket32 Bridge.lnk'
# DisableProgramGroupPage makes the installer ignore /GROUP.
$ProgramGroup = Join-Path $Programs 'Pocket32'
$UninstallKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\{D3E09ED2-1D5F-4E4B-BD2E-E8A18134549B}_is1'
if ((Test-Path -LiteralPath $UninstallKey) -or (Test-Path -LiteralPath $ProgramGroup) -or
    (Test-Path -LiteralPath $StartupLink)) {
    throw 'A Pocket32 installation or its shortcuts already exist'
}
$StartLink = Join-Path $ProgramGroup 'Pocket32.lnk'
$Launcher = Join-Path $InstallDir 'Pocket32.exe'
$SimulatorLink = Join-Path $ProgramGroup 'Pocket Simulator.url'
$InstallLog = Join-Path $TempDir "$SmokeID-pocket32-setup.log"
$UninstallFlags = '/VERYSILENT /SUPPRESSMSGBOXES /NORESTART'

function Install-Pocket32([string]$TaskFlags) {
    $Flags = "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /DIR=`"$InstallDir`" /LOG=`"$InstallLog`" $TaskFlags"
    $Setup = Start-Process -FilePath $Installer -ArgumentList $Flags -PassThru -Wait
    if ($Setup.ExitCode -ne 0) {
        Get-Content -LiteralPath $InstallLog -Tail 15 -ErrorAction SilentlyContinue
        throw "Pocket32 setup exited with code $($Setup.ExitCode)"
    }
}

Install-Pocket32

$Bridge = Join-Path $InstallDir 'Pocket32-Bridge.exe'
$Studio = Join-Path $InstallDir 'Pocket32-Studio.exe'
$Update = Join-Path $InstallDir 'Pocket32-Update-win64.exe'
$Uninstaller = Join-Path $InstallDir 'unins000.exe'
if (-not (Test-Path $Uninstaller -PathType Leaf)) { throw 'Uninstaller missing' }

try {
    if (-not (Test-Path $Bridge -PathType Leaf)) { throw 'Bridge executable missing' }
    if (-not (Test-Path $Studio -PathType Leaf)) { throw 'Studio executable missing' }
    if (-not (Test-Path $Update -PathType Leaf)) { throw 'Update executable missing' }
    foreach ($Doc in @('docs\HARDWARE.md', 'docs\firmware\FIRST_RUN.md', 'docs\firmware\UPDATE.md', 'docs\protocol\device-sd-setup.schema.json')) {
        if (-not (Test-Path (Join-Path $InstallDir $Doc) -PathType Leaf)) { throw "Missing $Doc" }
    }
    if (-not (Test-Path (Join-Path $InstallDir 'docs\licenses\webview2-sdk-license.txt') -PathType Leaf)) {
        throw 'WebView2 notices missing'
    }
    if (-not (Test-Path (Join-Path $InstallDir 'docs\THIRD_PARTY_NOTICES.md') -PathType Leaf)) {
        throw 'Third-party notices missing'
    }
    if (-not (Test-Path -LiteralPath $StartLink -PathType Leaf)) { throw 'Start shortcut missing' }
    $Shell = New-Object -ComObject WScript.Shell
    $Shortcut = $Shell.CreateShortcut($StartLink)
    if ($Shortcut.Arguments -or $Shortcut.TargetPath -ne $Launcher -or -not (Test-Path $Launcher -PathType Leaf)) {
        throw 'Start shortcut does not launch Pocket32 in the browser'
    }
    if (-not (Test-Path -LiteralPath $SimulatorLink -PathType Leaf) -or
        'URL=http://127.0.0.1:47322/simulator' -notin (Get-Content -LiteralPath $SimulatorLink)) {
        throw 'Simulator shortcut does not point to the local simulator'
    }
    if (Test-Path -LiteralPath $StartupLink) { throw 'Autostart was enabled without choosing the task' }

    $Stdout = Join-Path $TempDir "$SmokeID-bridge.log"
    $Stderr = Join-Path $TempDir "$SmokeID-bridge-error.log"
    $Profile = Join-Path $TempDir "$SmokeID-profile.json"
    $Actions = Join-Path $TempDir "$SmokeID-actions.json"
    Set-Content -LiteralPath $Actions -Value '{"actions":[]}' -NoNewline
    $StartedBridge = Start-Process -FilePath $Bridge -ArgumentList "--tray --port 0 --profile `"$Profile`" --actions `"$Actions`"" -PassThru -RedirectStandardOutput $Stdout -RedirectStandardError $Stderr
    try {
        $Origin = $null
        for ($Attempt = 0; $Attempt -lt 40 -and -not $Origin; $Attempt++) {
            if ($StartedBridge.HasExited) { throw "Installed Bridge exited with code $($StartedBridge.ExitCode)" }
            $Lines = Get-Content -LiteralPath $Stdout -ErrorAction SilentlyContinue
            foreach ($Line in $Lines) {
                if ($Line -match '^URL=(http://127\.0\.0\.1:[0-9]+)$') { $Origin = $Matches[1] }
            }
            if (-not $Origin) { Start-Sleep -Milliseconds 250 }
        }

        if (-not $Origin) { throw 'Bridge start timed out' }
        foreach ($Route in @('/studio','/simulator')) {
            $Page = Invoke-WebRequest -Uri "$Origin$Route" -NoProxy -TimeoutSec 5
            $Bundle = [regex]::Match($Page.Content, 'src="(/assets/[^"]+\.js)"')
            if ($Page.StatusCode -ne 200 -or ($Page.Headers['X-Pocket32-UI'] -join ',') -ne '1' -or -not $Bundle.Success) {
                throw "$Route did not serve the embedded interface"
            }
            $Asset = Invoke-WebRequest -Uri "$Origin$($Bundle.Groups[1].Value)" -NoProxy -TimeoutSec 5
            if ($Asset.StatusCode -ne 200 -or $Asset.RawContentLength -lt 5000) { throw 'Embedded bundle missing' }
        }

        $BlockedUninstall = Start-Process -FilePath $Uninstaller -ArgumentList $UninstallFlags -PassThru -Wait
        if ($BlockedUninstall.ExitCode -eq 0 -or $StartedBridge.HasExited) {
            throw 'Uninstall did not stop safely while the tray Bridge was running'
        }
        foreach ($Path in @($Bridge, $Studio, $Update, $Uninstaller, $StartLink, $Launcher, $SimulatorLink)) {
            if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
                throw "Blocked uninstall removed $Path"
            }
        }
    } finally {
        if (-not $StartedBridge.HasExited) {
            Stop-Process -Id $StartedBridge.Id
            $StartedBridge.WaitForExit()
        }
        Remove-Item -LiteralPath $Stdout, $Stderr, $Profile, $Actions -ErrorAction SilentlyContinue
    }

    foreach ($Tasks in @('autostart', '', 'autostart')) {
        Install-Pocket32 "/TASKS=$Tasks"
        if ($Tasks -eq 'autostart') {
            if (-not (Test-Path -LiteralPath $StartupLink -PathType Leaf)) { throw 'Autostart shortcut missing' }
            $StartupShortcut = $Shell.CreateShortcut($StartupLink)
            if ($StartupShortcut.TargetPath -ne $Launcher -or $StartupShortcut.Arguments -ne '--tray') {
                throw 'Autostart shortcut does not launch the tray entry point'
            }
        } elseif (Test-Path -LiteralPath $StartupLink) {
            throw 'Reinstall without autostart left a stale startup shortcut'
        }
    }
} finally {
    if (Test-Path -LiteralPath $Uninstaller -PathType Leaf) {
        $Uninstall = Start-Process -FilePath $Uninstaller -ArgumentList $UninstallFlags -PassThru -Wait
        if ($Uninstall.ExitCode -ne 0 -or (Test-Path $Bridge) -or (Test-Path $Studio) -or
            (Test-Path $Update) -or (Test-Path -LiteralPath $StartLink) -or
            (Test-Path -LiteralPath $Launcher) -or (Test-Path -LiteralPath $SimulatorLink) -or
            (Test-Path -LiteralPath $StartupLink) -or (Test-Path -LiteralPath $UninstallKey)) {
            throw 'Pocket32 uninstall failed'
        }
    }
}
Write-Output 'Pocket32 install, shortcuts, autostart changes, loopback pages, running-Bridge protection and uninstall passed.'
