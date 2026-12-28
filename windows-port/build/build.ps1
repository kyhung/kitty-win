# Build kitty.exe natively on Windows (requires Go 1.24+ from https://go.dev/dl/)
# Usage:  powershell -ExecutionPolicy Bypass -File build\build.ps1
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path -Parent $PSScriptRoot)
Write-Host "building kitty.exe ..."
$env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
go build -trimpath -ldflags '-s -w -H=windowsgui' -o dist\KittyWin\kitty.exe .
Write-Host "done: dist\KittyWin\kitty.exe"
