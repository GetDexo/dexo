$ErrorActionPreference = 'Stop'

$packageArgs = @{
  packageName    = 'dexo'
  fileType       = 'exe'
  url64bit       = 'https://github.com/GetDexo/dexo/releases/download/v0.2.34/dexo-v0.2.34-windows-amd64-setup-unsigned.exe'
  checksum64     = 'd010c105e62853d827363f2b1886794811e5462f22c21f2d6150ab5440023f81'
  checksumType64 = 'sha256'
  silentArgs     = '/S'
  validExitCodes = @(0)
}

Install-ChocolateyPackage @packageArgs
