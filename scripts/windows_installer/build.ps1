param(
    [Parameter(Mandatory = $true)][string]$Version,
    [Parameter(Mandatory = $true)][string]$Archive,
    [Parameter(Mandatory = $true)][string]$Checksums,
    [Parameter(Mandatory = $true)][string]$Output,
    [string]$Makensis = 'makensis.exe'
)

$ErrorActionPreference = 'Stop'
if ($Version -notmatch '^v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$') {
    throw 'Version must be a release tag like v0.2.12.'
}
$archivePath = (Resolve-Path -LiteralPath $Archive).Path
$checksumPath = (Resolve-Path -LiteralPath $Checksums).Path
$archiveName = [IO.Path]::GetFileName($archivePath)
$archiveMatch = [regex]::Match($archiveName, "^dexo-$([regex]::Escape($Version))-windows-(amd64|arm64)\.zip$")
if (-not $archiveMatch.Success) {
    throw "Archive name does not match $Version and a supported Windows architecture."
}
$architecture = $archiveMatch.Groups[1].Value
$matchedLine = @(Get-Content -LiteralPath $checksumPath | Where-Object {
    $_ -match ('^[0-9a-fA-F]{64}  ' + [regex]::Escape($archiveName) + '$')
})
if ($matchedLine.Count -ne 1) {
    throw "Expected exactly one SHA256SUMS entry for $archiveName."
}
$expected = $matchedLine[0].Substring(0, 64).ToLowerInvariant()
$actual = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
if ($expected -ne $actual) {
    throw "SHA-256 mismatch for $archiveName."
}

$root = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..\..'))
$outputPath = [IO.Path]::GetFullPath($Output)
$outputDir = Split-Path -Parent $outputPath
New-Item -ItemType Directory -Force -Path $outputDir | Out-Null
$temp = Join-Path ([IO.Path]::GetTempPath()) ('dexo-nsis-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $temp | Out-Null
try {
    $verifyDir = Join-Path $temp 'verify'
    New-Item -ItemType Directory -Path $verifyDir | Out-Null
    Copy-Item -LiteralPath $archivePath -Destination (Join-Path $verifyDir $archiveName)
    [IO.File]::WriteAllText((Join-Path $verifyDir 'SHA256SUMS'), "$expected  $archiveName`n", [Text.UTF8Encoding]::new($false))
    Push-Location $root
    try {
        & go run ./scripts/release/verify -version $Version -targets "windows/$architecture" -dir $verifyDir
        if ($LASTEXITCODE -ne 0) { throw 'Dexo release archive verifier rejected the payload.' }
    }
    finally { Pop-Location }
    Expand-Archive -LiteralPath $archivePath -DestinationPath $temp
    $payload = Join-Path $temp ([IO.Path]::GetFileNameWithoutExtension($archiveName))
    if (-not (Test-Path -LiteralPath $payload -PathType Container)) {
        throw 'Release archive has no expected top-level directory.'
    }
    foreach ($name in @('dxo.exe', 'dexo-install.exe', 'dexo-native-host.exe', 'dexo-host-install.exe', 'dexo-desktop.exe', 'LICENSE')) {
        if (-not (Test-Path -LiteralPath (Join-Path $payload $name) -PathType Leaf)) {
            throw "Release archive is missing $name."
        }
    }
    $script = Join-Path $PSScriptRoot 'dexo.nsi'
    & $Makensis "/DDEXO_VERSION=$Version" "/DDEXO_PAYLOAD=$payload" "/DDEXO_OUTPUT=$outputPath" $script
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $outputPath -PathType Leaf)) {
        throw "NSIS failed with exit code $LASTEXITCODE."
    }
    Write-Output $outputPath
}
finally {
    Remove-Item -LiteralPath $temp -Recurse -Force -ErrorAction SilentlyContinue
}
