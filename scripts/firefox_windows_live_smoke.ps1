# Exercise the exact unsigned release XPI in real Firefox on a disposable
# GitHub-hosted Windows runner. This is a temporary development install.
param(
    [Parameter(Mandatory = $true)][ValidatePattern('^v[0-9]+\.[0-9]+\.[0-9]+$')][string]$Tag,
    [switch]$PermissionHandoff
)
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_OS -ne 'Windows' -or !$env:RUNNER_TEMP) {
    throw 'This smoke requires a disposable GitHub-hosted Windows runner.'
}

$firefox = Join-Path $env:ProgramFiles 'Mozilla Firefox\firefox.exe'
$driver = Join-Path $env:GECKOWEBDRIVER 'geckodriver.exe'
if (!(Test-Path $firefox) -or !(Test-Path $driver)) {
    throw "Firefox or GeckoDriver missing from runner image: $firefox, $driver"
}

$packageDir = Join-Path $env:RUNNER_TEMP 'dexo-firefox-public-xpi'
if (Test-Path $packageDir) { throw "Refusing to reuse: $packageDir" }
New-Item -ItemType Directory -Path $packageDir | Out-Null
try {
    gh release download $Tag -R GetDexo/dexo -D $packageDir -p 'dexo-firefox.xpi' -p 'EXTENSION_SHA256SUMS'
    if ($LASTEXITCODE -ne 0) { throw 'Could not download the public Firefox package' }

    $xpi = Join-Path $packageDir 'dexo-firefox.xpi'
    $checksums = Get-Content -Raw (Join-Path $packageDir 'EXTENSION_SHA256SUMS')
    $match = [regex]::Match($checksums, '(?m)^([0-9a-f]{64})  dexo-firefox\.xpi\r?$')
    if (!$match.Success) { throw 'Release checksum file has no Firefox XPI entry' }
    $expected = $match.Groups[1].Value.ToLowerInvariant()
    $actual = (Get-FileHash -Path $xpi -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -ne $expected) { throw "Firefox XPI SHA-256 mismatch: $actual" }

    $env:FIREFOX_BINARY = $firefox
    $env:GECKODRIVER = $driver
    $env:DEXO_EXTENSION_ARCHIVE = $xpi
    $smokeArgs = @('scripts/firefox_live_smoke.mjs')
    if ($PermissionHandoff) { $smokeArgs += '--test-download-handoff' }
    node @smokeArgs
    if ($LASTEXITCODE -ne 0) { throw 'Real Firefox native handoff smoke failed' }
} finally {
    Remove-Item $packageDir -Recurse -Force -ErrorAction Stop
}
