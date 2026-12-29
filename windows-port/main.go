// KittyWin - a portable Windows port of the kitty terminal emulator.
//
// Green/portable: no installer, no registry writes, no administrator rights.
// All settings live next to the executable (kitty.conf).
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"kittywin/internal/ui"
)

const usage = `kitty win %s - the fast, feature-rich, GPU based terminal (Windows port)

Usage: kitty.exe [options] [program-to-run ...]

Options:
  --config FILE, -c FILE   Load configuration from FILE
  --override K=V           Override a configuration option (repeatable)
  -d, --directory DIR      Working directory for the shell
  -T, --title TITLE        Window title
  --hold                   Keep the window open after the program exits
  --wsl[=DISTRO]           Run panes inside WSL through a Linux pty bridge
                           (default distribution unless given with =DISTRO).
                           Gives Linux programs a real terminal with the kitty
                           protocols, including graphics, which ConPTY cannot
                           carry. Example: kitty.exe --wsl -- tmux new -s work
  --version                Print version and exit
  --help, -h               Show this help and exit

Configuration is read from kitty.conf next to kitty.exe (portable mode),
kitty.conf in a config/ subdirectory, or %%APPDATA%%\kitty\kitty.conf.
Nothing is ever written to the registry or to the system directories.
`

func main() {
	// A GUI-subsystem process has no visible stderr, so a panic would kill the
	// window silently. Record it next to the executable for diagnosis.
	defer func() {
		if r := recover(); r != nil {
			crashLog(fmt.Sprintf("panic in main: %v\n%s", r, debug.Stack()))
			panic(r)
		}
	}()
	// The whole UI (window proc, OpenGL context, rendering) runs on the main
	// goroutine, which must stay on the same OS thread.
	runtime.LockOSThread()

	var (
		cfgPath   string
		overrides []string
		dir       string
		title     string
		hold      bool
		wsl       string
		args      []string
	)
	argv := os.Args[1:]
	// A copy of the executable named kitty-wsl.exe enables WSL mode unless
	// --wsl is given explicitly (convenience launcher for WSL workflows).
	if len(os.Args) > 0 {
		base := strings.ToLower(filepath.Base(os.Args[0]))
		if strings.HasPrefix(base, "kitty-wsl") {
			wsl = "auto"
		}
	}
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "--version":
			fmt.Printf("kitty win %s (kitty %s compatible, Windows port)\n", ui.Version, ui.KittyCompatVersion)
			return
		case a == "--help" || a == "-h":
			fmt.Printf(usage, ui.Version)
			return
		case a == "--config" || a == "-c":
			if i+1 < len(argv) {
				i++
				cfgPath = argv[i]
			}
		case strings.HasPrefix(a, "--config="):
			cfgPath = strings.TrimPrefix(a, "--config=")
		case a == "--override":
			if i+1 < len(argv) {
				i++
				overrides = append(overrides, argv[i])
			}
		case strings.HasPrefix(a, "--override="):
			overrides = append(overrides, strings.TrimPrefix(a, "--override="))
		case a == "-d" || a == "--directory":
			if i+1 < len(argv) {
				i++
				dir = argv[i]
			}
		case strings.HasPrefix(a, "--directory="):
			dir = strings.TrimPrefix(a, "--directory=")
		case a == "-T" || a == "--title":
			if i+1 < len(argv) {
				i++
				title = argv[i]
			}
		case strings.HasPrefix(a, "--title="):
			title = strings.TrimPrefix(a, "--title=")
		case a == "--hold":
			hold = true
		case a == "--wsl":
			wsl = "auto"
		case strings.HasPrefix(a, "--wsl="):
			wsl = strings.TrimPrefix(a, "--wsl=")
		case a == "--":
			args = append(args, argv[i+1:]...)
			i = len(argv)
		case strings.HasPrefix(a, "-"):
			// ignore unknown kitty flags gracefully
		default:
			args = append(args, argv[i:]...)
			i = len(argv)
		}
	}
	code := ui.Run(ui.Options{
		ConfigPath: cfgPath,
		Overrides:  overrides,
		Directory:  dir,
		Title:      title,
		Args:       args,
		Hold:       hold,
		WSL:        wsl,
	})
	os.Exit(code)
}

// crashLog appends a panic report to kittywin-crash.log next to the executable.
func crashLog(msg string) {
	dir := "."
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Dir(exe)
	}
	f, err := os.OpenFile(filepath.Join(dir, "kittywin-crash.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "=== %s ===\n%s\n", time.Now().Format(time.RFC3339), msg)
}
