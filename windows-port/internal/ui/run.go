package ui

import (
	"strings"
)

// KittyCompatVersion is the upstream kitty version whose protocols we implement.
const KittyCompatVersion = "0.51.1"

// Options are the command line options that shape the UI session.
type Options struct {
	ConfigPath string
	Overrides  []string
	Directory  string
	Title      string
	Args       []string
	// Hold keeps the window open (showing the final screen) after the child
	// program exits.
	Hold bool
	// WSL runs panes inside Windows Subsystem for Linux through a Linux pty
	// bridge ("auto" picks the default distribution, "" disables WSL mode).
	WSL string
}

// Run starts the application and blocks until all windows are closed.
func Run(opts Options) int {
	// Per-monitor DPI awareness (no-op on very old Windows).
	pSetProcessDpiAwareness.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 == -4
	app, err := newApp(opts.ConfigPath, opts.Overrides)
	if err != nil {
		messageBox(0, err.Error(), "KittyWin")
		return 1
	}
	if len(opts.Args) > 0 {
		app.cmdOverride = strings.Join(opts.Args, " ")
	}
	app.hold = opts.Hold
	app.userTitle = opts.Title
	wslOpt := opts.WSL
	if wslOpt == "" && app.cfg.WSLDistro != "" && app.cfg.WSLDistro != "off" && app.cfg.WSLDistro != "no" {
		wslOpt = app.cfg.WSLDistro
	}
	if wslOpt != "" {
		distro := wslOpt
		if distro == "auto" || distro == "1" || distro == "yes" {
			distro = defaultWSLDistro()
		}
		if distro == "" {
			dbg("wsl mode requested but no distribution is installed")
		} else {
			path, err := ensureWSLBridge(distro)
			if err != nil {
				// Do not block on a dialog: fall back to the ConPTY shell.
				dbg("wsl bridge unavailable: %v", err)
			} else {
				app.wslDistro = distro
				app.wslBridge = path
				if home, _, err := wslProbe(distro); err == nil {
					app.wslHome = home
				}
			}
		}
	}
	w, err := newOSWindow(app, opts.Directory, opts.Title)
	if err != nil {
		messageBox(0, err.Error(), "KittyWin")
		return 1
	}
	for _, warn := range app.cfg.Warnings {
		dbg("config: %s", warn)
	}
	_ = w
	return app.Run()
}
