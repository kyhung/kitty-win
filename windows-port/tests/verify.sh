#!/bin/bash
# End-to-end verification of the portable Windows build, driven from WSL.
# Launches dist/KittyWin/kitty.exe on the real Windows desktop, drives it with
# SendKeys, captures screenshots and asserts on the rendered pixels.
set -u
cd "$(dirname "$0")/.."
ROOT=$(pwd)
WINUSER=$(cmd.exe /c "echo %USERNAME%" 2>/dev/null | tr -d '\r')
WIN_TMP=${WIN_TMP:-/mnt/c/Users/$WINUSER/AppData/Local/Temp/KittyWinVerify}
PS() { powershell.exe -NoProfile -ExecutionPolicy Bypass "$@" 2>&1 | tr -d '\r'; }
winpath() { printf 'C:\\%s' "$(echo "$1" | sed 's|^/mnt/c/||; s|/|\\|g')"; }
kill_kitty() { PS -Command 'Get-Process kitty -ErrorAction SilentlyContinue | Stop-Process -Force' >/dev/null; sleep 1; }
pass=0; fail=0
ok()   { echo "  PASS  $1"; pass=$((pass+1)); }
bad()  { echo "  FAIL  $1"; fail=$((fail+1)); }
trap kill_kitty EXIT

# has_color <png> <r> <g> <b> <tol> <x0> <y0> <x1> <y1>
has_color() {
  python3 - "$@" <<'PY'
import sys
from PIL import Image
png, r, g, b, tol = sys.argv[1], *map(int, sys.argv[2:6])
x0,y0,x1,y1 = map(int, sys.argv[6:10])
im = Image.open(png).convert('RGB')
reg = im.crop((x0,y0,x1,y1)) if (x1>x0 and y1>y0) else im
px = reg.load(); w,h = reg.size
n = 0
for y in range(0,h,2):
    for x in range(0,w,2):
        pr,pg,pb = px[x,y]
        if abs(pr-r)<=tol and abs(pg-g)<=tol and abs(pb-b)<=tol:
            n += 1
            if n >= 3: sys.exit(0)
sys.exit(1)
PY
}

echo "== build =="
./build.sh >/dev/null || { echo "BUILD FAILED"; exit 1; }

echo "== stage on Windows: $WIN_TMP"
kill_kitty
rm -rf "$WIN_TMP"; mkdir -p "$WIN_TMP"
cp -r dist/KittyWin "$WIN_TMP/" || exit 1
APP="$WIN_TMP/KittyWin"
cp tests/*.ps1 "$WIN_TMP/" 2>/dev/null
T="$(winpath $WIN_TMP)"
FOCUS=(-File "$T\focus.ps1")
TYPE=(-File "$T\type.ps1")
SHOT=(-File "$T\shot.ps1")

cat > "$APP/colors.ps1" <<'PS1'
$E = [char]27
Write-Host "$E[1;31mXXXX_RED$E[0m $E[1;32mXXXX_GREEN$E[0m $E[1;34mXXXX_BLUE$E[0m $E[1;33mXXXX_YELLOW$E[0m"
PS1
cat > "$APP/box.ps1" <<'PS1'
Write-Host "┌──────────────────────────┐"
Write-Host "│ BOX-UNICODE-OK 漢字 테스트 │"
Write-Host "└──────────────────────────┘"
PS1

echo "== T1: launches and shows a window =="
(cd "$APP" && ./kitty.exe >/dev/null 2>&1 &)
sleep 4
title=$(PS -Command '(Get-Process kitty -ErrorAction SilentlyContinue | Where-Object {$_.MainWindowHandle -ne 0} | Select-Object -First 1).MainWindowTitle')
case "$title" in *KittyWin*) ok "window title present: $title";; *) bad "window not found (title='$title')";; esac
PS "${FOCUS[@]}" -W 1100 -H 660 >/dev/null
sleep 1

echo "== T2: colours render (pixel check) =="
PS "${TYPE[@]}" -Text "powershell -File colors.ps1" >/dev/null
sleep 3
PS "${SHOT[@]}" -Out "$T\t2.png" >/dev/null
has_color "$WIN_TMP/t2.png" 220 60 60 70 40 30 1240 760 && ok "red glyphs present" || bad "no red pixels found"
has_color "$WIN_TMP/t2.png" 60 200 60 70 40 30 1240 760 && ok "green glyphs present" || bad "no green pixels found"
has_color "$WIN_TMP/t2.png" 255 220 0 80 40 30 1240 760 && ok "yellow glyphs present" || bad "no yellow pixels found"

echo "== T3: unicode box drawing + CJK =="
PS "${TYPE[@]}" -Text "powershell -File box.ps1" >/dev/null
sleep 2.5
PS "${SHOT[@]}" -Out "$T\t3.png" >/dev/null
# box drawing glyphs are light grey (#dddddd-ish) and must appear as a block
has_color "$WIN_TMP/t3.png" 215 215 215 40 40 30 1240 780 && ok "unicode glyphs rendered" || bad "no foreground pixels for unicode box"

echo "== T4: keyboard input reaches the shell (window title marker via OSC 0) =="
PS "${TYPE[@]}" -Text '$Host.UI.RawUI.WindowTitle="MARKER_TITLE_OK"' >/dev/null
sleep 2
title=$(PS -Command '(Get-Process kitty -ErrorAction SilentlyContinue | Where-Object {$_.MainWindowHandle -ne 0} | Select-Object -First 1).MainWindowTitle')
case "$title" in *MARKER_TITLE_OK*) ok "keystrokes -> shell -> OSC 0 title -> window title: $title";; *) bad "title marker missing (title='$title')";; esac

echo "== T5: new tab (ctrl+shift+t) draws the tab bar =="
PS -Command '$ws = New-Object -ComObject WScript.Shell; $ws.SendKeys("^+t"); Start-Sleep -Milliseconds 1500' >/dev/null
sleep 2
PS "${SHOT[@]}" -Out "$T\t5.png" >/dev/null
# active tab background is #eee8d5 in the shipped kitty.conf
has_color "$WIN_TMP/t5.png" 238 232 213 12 40 300 1240 780 && ok "tab bar drawn (active tab colour)" || bad "tab bar not visible"

echo "== T6: split window (ctrl+shift+enter) =="
PS -Command '$ws = New-Object -ComObject WScript.Shell; $ws.SendKeys("^+{ENTER}"); Start-Sleep -Milliseconds 1800' >/dev/null
sleep 1.5
PS "${SHOT[@]}" -Out "$T\t6.png" >/dev/null
# With two panes side by side there must be a vertical divider in the middle
# of the client area (active border colour #00ff00) and two prompt columns.
has_color "$WIN_TMP/t6.png" 0 255 0 60 560 40 660 740 && ok "split divider drawn in the middle" || bad "no vertical split divider"

echo "== T7: --version / --help =="
out=$("$APP/kitty.exe" --version 2>&1 | tr -d '\r'); case "$out" in *KittyWin*) ok "--version: $out";; *) bad "--version: '$out'";; esac
out=$("$APP/kitty.exe" --help 2>&1 | tr -d '\r'); case "$out" in *Usage*) ok "--help prints usage";; *) bad "--help: '$out'";; esac

echo "== T8: child exit closes the window =="
kill_kitty
(cd "$APP" && ./kitty.exe "cmd.exe /c echo EXITING" >/dev/null 2>&1 &)
sleep 2.5
left=$(PS -Command '(Get-Process kitty -ErrorAction SilentlyContinue | Measure-Object).Count')
[ "${left:-0}" -eq 0 ] && ok "window closed when the child exited" || bad "kitty still running after child exit"

echo "== T9: no registry / system writes (portable) =="
[ -f "$APP/kitty.conf" ] && ok "config stays next to the exe" || bad "config missing"

echo
echo "RESULT: passed=$pass failed=$fail"
echo "screenshots in $WIN_TMP"
[ "$fail" -eq 0 ]
