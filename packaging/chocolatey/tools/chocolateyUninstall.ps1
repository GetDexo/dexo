$ErrorActionPreference = 'Stop'

$expected = Join-Path $env:LOCALAPPDATA 'Dexo\Uninstall.exe'
$key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Dexo'
if (-not (Test-Path -LiteralPath $key)) {
  throw 'Dexo uninstall registry entry is missing; leaving the application untouched.'
}
$registered = (Get-ItemProperty -LiteralPath $key -Name UninstallString).UninstallString
if ($registered -ne ('"' + $expected + '"') -or -not (Test-Path -LiteralPath $expected)) {
  throw 'Dexo uninstall ownership check failed; leaving the application untouched.'
}

Uninstall-ChocolateyPackage -PackageName 'dexo' -FileType 'exe' -SilentArgs '/S' -File $expected -ValidExitCodes @(0)
