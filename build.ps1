$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$env:CGO_ENABLED='0'
New-Item -ItemType Directory dist -Force | Out-Null
if ((Get-Content installer.go -Raw -Encoding utf8) -notmatch '(?m)^const version = "([0-9]+[.][0-9]+[.][0-9]+)"') {throw '无法识别版本号'}
$version=$Matches[1]
go run ./cmd/icons
if ($LASTEXITCODE) {throw '生成系统图标失败'}
foreach ($platform in 'windows','darwin') {
  foreach ($arch in 'amd64','arm64') {
    $env:GOOS=$platform
    $env:GOARCH=$arch
    if ($platform -eq 'windows') {
      go build -buildvcs=false -trimpath -ldflags '-s -w -H=windowsgui' -o "dist/PeopleAI-v${version}-Windows-$arch.exe" .
    } else {
      go build -buildvcs=false -trimpath -ldflags '-s -w' -o "dist/PeopleAI-macOS-$arch" .
    }
    if ($LASTEXITCODE) {throw "构建失败 $platform $arch"}
  }
}
py -3 package.py
if ($LASTEXITCODE) {throw '打包失败'}
