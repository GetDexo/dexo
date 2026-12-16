# Exercise the checked-in manifest against its pinned public Windows ZIP.
# Intended for an ephemeral GitHub-hosted Windows runner, not a user's machine.
$ErrorActionPreference = 'Stop'
$scoopRoot = Join-Path $env:RUNNER_TEMP 'dexo-scoop-live-smoke'
$env:SCOOP = $scoopRoot
$env:XDG_CONFIG_HOME = Join-Path $scoopRoot 'config'
$env:DEXO_HOME = Join-Path $scoopRoot 'dexo-home'
$scoopCheckout = Join-Path $scoopRoot 'apps\scoop\current'
$scoopScript = Join-Path $scoopCheckout 'bin\scoop.ps1'
$manifest = (Resolve-Path (Join-Path $PSScriptRoot '..\packaging\scoop\dexo.json')).Path
$manifestVersion = (Get-Content -LiteralPath $manifest -Raw | ConvertFrom-Json).version
if ($manifestVersion -notmatch '^[0-9]+\.[0-9]+\.[0-9]+$') {
    throw "Invalid Scoop manifest version: $manifestVersion"
}
$shortcut = Join-Path ([Environment]::GetFolderPath('StartMenu')) 'Programs\Scoop Apps\Dexo.lnk'

if (Test-Path $shortcut) {
    throw "Refusing to overwrite an existing Start Menu shortcut: $shortcut"
}
if (Test-Path $scoopRoot) {
    throw "Refusing to reuse an existing Scoop smoke directory: $scoopRoot"
}

try {
    New-Item -ItemType Directory -Path (Split-Path $scoopCheckout -Parent) -Force | Out-Null
    git clone --depth 1 https://github.com/ScoopInstaller/Scoop.git $scoopCheckout
    if ($LASTEXITCODE -ne 0) { throw 'Could not fetch Scoop for the smoke test' }

    # A child PowerShell process contains Scoop script exits and leaves no PATH/profile changes.
    & pwsh -NoProfile -File $scoopScript install --no-update-scoop $manifest
    if ($LASTEXITCODE -ne 0) { throw 'Scoop failed to install the pinned Dexo manifest' }
    $prefix = (& pwsh -NoProfile -File $scoopScript prefix dexo | Select-Object -Last 1).Trim()
    if ($LASTEXITCODE -ne 0 -or !(Test-Path $prefix)) { throw 'Scoop did not expose a Dexo current directory' }
    $shim = Join-Path $scoopRoot 'shims\dxo.exe'
    if (!(Test-Path $shim)) { throw "Missing CLI shim: $shim" }
    $version = (& $shim version | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or $version -ne "dxo v$manifestVersion") {
        throw "Unexpected installed CLI version: $version"
    }
    $hostShim = Join-Path $scoopRoot 'shims\dexo-host-install.exe'
    if (!(Test-Path $hostShim)) { throw "Missing native host installer shim: $hostShim" }

    if (!(Test-Path $shortcut)) { throw "Missing desktop shortcut: $shortcut" }
    $link = (New-Object -ComObject WScript.Shell).CreateShortcut($shortcut)
    $desktopTargets = @(
        (Join-Path $prefix 'dexo-desktop.exe'),
        (Join-Path $scoopRoot "apps\dexo\$manifestVersion\dexo-desktop.exe")
    )
    if ($link.TargetPath -notin $desktopTargets -or !(Test-Path $link.TargetPath)) {
        throw "Desktop shortcut target is wrong: $($link.TargetPath)"
    }
    $icon = Join-Path (Split-Path $link.TargetPath -Parent) 'assets\Dexo.ico'
    if (($link.IconLocation -replace ',0$', '') -ine $icon -or !(Test-Path $icon)) {
        throw "Desktop shortcut icon is wrong: $($link.IconLocation)"
    }
    Write-Host "Scoop installed $version, CLI shims, and the desktop shortcut"
} finally {
    $uninstallFailed = $false
    if ((Test-Path $scoopScript) -and (Test-Path (Join-Path $scoopRoot 'apps\dexo'))) {
        & pwsh -NoProfile -File $scoopScript uninstall dexo
        if ($LASTEXITCODE -ne 0) { $uninstallFailed = $true }
    }
    $shortcutLeft = Test-Path $shortcut
    $shimLeft = Test-Path (Join-Path $scoopRoot 'shims\dxo.exe')
    if ($shortcutLeft) { Remove-Item $shortcut -Force }
    if (Test-Path $scoopRoot) { Remove-Item $scoopRoot -Recurse -Force }
    if ($uninstallFailed) { throw 'Scoop failed to uninstall the smoke installation' }
    if ($shortcutLeft) { throw "Scoop left the desktop shortcut behind: $shortcut" }
    if ($shimLeft) { throw 'Scoop left the CLI shim behind' }
}
