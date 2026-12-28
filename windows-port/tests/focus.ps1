# Put the KittyWin window in the foreground and optionally resize it.
param([int]$X = 40, [int]$Y = 30, [int]$W = 1200, [int]$H = 720)
# Make this process per-monitor DPI aware so MoveWindow/GetWindowRect use real
# pixels (otherwise at 125%/150% scaling the coordinates are virtualized and
# screenshots show the window somewhere else than requested).
try { Add-Type -MemberDefinition '[DllImport("user32.dll")] public static extern bool SetProcessDpiAwarenessContext(IntPtr v);' -Name Dpi -Namespace KitWin } catch {}
try { [KitWin.Dpi]::SetProcessDpiAwarenessContext([IntPtr](-4)) | Out-Null } catch {}
Add-Type @"
using System; using System.Runtime.InteropServices;
public class KitWin {
  [DllImport("user32.dll")] public static extern bool MoveWindow(IntPtr h,int x,int y,int w,int hh,bool r);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
}
"@
$p = Get-Process kitty -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 } | Select-Object -First 1
if (-not $p) { Write-Output "NO_KITTY"; exit 1 }
[KitWin]::MoveWindow($p.MainWindowHandle, $X, $Y, $W, $H, $true) | Out-Null
[KitWin]::SetForegroundWindow($p.MainWindowHandle) | Out-Null
Write-Output "focused pid=$($p.Id) hwnd=$($p.MainWindowHandle)"
