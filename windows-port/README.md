# KittyWin — kitty for Windows (portable)

A native Windows port of the kitty terminal's protocols and user interface,
written in Go (no cgo, no runtime, single self-contained `kitty.exe`).

This directory is the Windows port; the rest of the repository is upstream
kitty. See:

- `ARCHITECTURE.md` — how it is built and why a reimplementation was needed
- `dist/KittyWin/README.txt` — user documentation (features, keybindings, limits)
- `dist/KittyWin/kitty.conf` — default configuration (kitty.conf compatible)
- `tests/unit.sh`, `tests/verify.sh` — unit tests and end-to-end verification

Build (`GOOS=windows` cross-compile works on Linux too):

    ./build.sh          # -> dist/KittyWin/kitty.exe, kitty-wsl.exe + portable zip

Run: double-click `dist/KittyWin/kitty.exe` (WSL panes, graphics support) or
`kitty-wsl.exe`; `--override wsl_distro=off` gives a Windows shell via ConPTY.

Status: 9 unit-test groups pass; `tests/verify.sh` runs 12 end-to-end checks on
a real Windows desktop.
