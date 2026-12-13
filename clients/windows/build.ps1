$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
function Check-Exit {
  if ($LASTEXITCODE -ne 0) { throw "Command failed ($LASTEXITCODE)" }
}
$desktop = Resolve-Path ../desktop
Push-Location $desktop
try {
  $version = (Get-Content package.json -Raw | ConvertFrom-Json).version
  npm ci --ignore-scripts --no-audit
  Check-Exit
  node --test windows-tunnel.test.mjs usage.test.mjs updates.test.mjs
  Check-Exit
  npm run build
  Check-Exit
  New-Item -ItemType Directory -Force release | Out-Null
  node ../windows/icon.mjs
  Check-Exit
  $testData = Join-Path $env:TEMP ([guid]::NewGuid().ToString())
  node node_modules/electron/cli.js ../windows/desktop-smoke.cjs "--user-data-dir=$testData" --save-test-session
  Check-Exit
  node node_modules/electron/cli.js ../windows/desktop-smoke.cjs "--user-data-dir=$testData"
  Check-Exit
  node ./node_modules/@electron/packager/bin/electron-packager.mjs . CloudVPN --platform=win32 --arch=x64 --app-version=$version --icon=release/CloudVPN.ico --out=release --overwrite --asar --ignore=^/release
  Check-Exit
  node ../windows/icon.mjs --verify
  Check-Exit
} finally { Pop-Location }

$vpn = New-Item -ItemType Directory -Force "$desktop/release/CloudVPN-win32-x64/resources/vpn"
go build -mod=readonly -trimpath -o "$vpn/CloudVPNService.exe" .
Check-Exit
$archive = "$desktop/release/wireguard-nt.zip"
Invoke-WebRequest https://download.wireguard.com/wireguard-nt/wireguard-nt-1.1.zip -OutFile $archive
if ((Get-FileHash $archive).Hash -ne 'dceb30a9bc4be48cce0f74160fc88a585a2c2627366e8f846fc6658f9038dace') {
  throw 'Invalid WireGuardNT archive'
}
Expand-Archive $archive "$desktop/release" -Force
$nt = "$desktop/release/wireguard-nt"
Copy-Item "$nt/bin/amd64/wireguard.dll" $vpn
Copy-Item "$nt/LICENSE.txt" "$vpn/WireGuardNT-LICENSE.txt"
$modules = go list -deps -f '{{with .Module}}{{if not .Main}}{{.Dir}}{{end}}{{end}}' . | Sort-Object -Unique
Check-Exit
foreach ($module in $modules) {
  $license = Get-ChildItem -Path $module -File | Where-Object Name -Match '^(COPYING|LICENSE(\.txt)?)$' | Select-Object -First 1
  if ($license) { Copy-Item $license.FullName "$vpn/$(Split-Path $module -Leaf)-LICENSE.txt" }
}
Copy-Item "$(go env GOROOT)/LICENSE" "$vpn/Go-LICENSE.txt"
& "${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe" "/DDesktopVersion=$version" setup.iss
Check-Exit
