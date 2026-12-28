#!/bin/sh
# Build the portable Windows distribution from Linux/macOS (cross-compile).
set -e
cd "$(dirname "$0")"
VER=$(grep -o 'Version = "[^"]*"' internal/ui/version.go 2>/dev/null | head -1 | cut -d'"' -f2)
[ -n "$VER" ] || VER=0.1.0
mkdir -p dist/KittyWin
echo "building Linux pty bridge (embedded for --wsl) ..."
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" \
    -o internal/ui/kittywin-bridge-linux-amd64 ./bridge
# Windows icon resource (assets/kitty.ico -> rsrc_windows_amd64.syso). The
# generated .syso is committed; regenerate it when the icon changes:
#   rsrc -ico assets/kitty.ico -o rsrc_windows_amd64.syso
echo "building kitty.exe $VER ..."
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -H=windowsgui" -o dist/KittyWin/kitty.exe .
# convenience launcher: same binary, defaults to WSL mode (raw pipe transport)
cp dist/KittyWin/kitty.exe dist/KittyWin/kitty-wsl.exe
cd dist
if command -v zip >/dev/null 2>&1; then
    rm -f "kitty-win-${VER}-portable.zip"
    zip -qr "kitty-win-${VER}-portable.zip" KittyWin
    echo "created dist/kitty-win-${VER}-portable.zip"
else
    echo "(zip not installed; dist/KittyWin is ready to copy)"
fi
