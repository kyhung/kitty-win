// Package ui implements the Windows front-end: window, tabs, panes, input,
// clipboard, layout and rendering.
package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"kittywin/internal/config"
	"kittywin/internal/pty"
	"kittywin/internal/term"
)

// App is the whole application: configuration, open OS windows, and the
// shared state used by the PTY reader goroutines.
type App struct {
	cfg              *config.Config
	cfgPath          string
	windows          []*OSWindow
	active           *OSWindow
	fontSize         float64 // points, user-adjustable at runtime
	fontSizeAdjusted bool

	mu           sync.Mutex
	pending      [][]byte // raw pty output waiting to be parsed on the UI thread
	pendingBytes int

	startTime   time.Time
	quit        bool
	cmdOverride string
	hold        bool
	userTitle   string // -T/--title: overrides the child's title reports
	wslDistro   string // non-empty => run panes inside WSL via the bridge
	wslBridge   string // absolute path of the bridge inside the distribution
	wslHome     string // Linux home directory of the distribution

	// paths of the portable installation
	exeDir string
}

func (a *App) Config() *config.Config { return a.cfg }

// newApp loads the configuration and prepares the app.
func newApp(cfgPath string, overrides []string) (*App, error) {
	a := &App{startTime: time.Now()}
	if exe, err := os.Executable(); err == nil {
		a.exeDir = filepath.Dir(exe)
	}

	if cfgPath == "" {
		cfgPath = findConfigFile(a.exeDir)
	}
	var cfg *config.Config
	var err error
	if cfgPath != "" {
		cfg, err = config.ParseFile(cfgPath)
		if err != nil {
			if os.IsNotExist(err) {
				cfg = config.Default()
			} else {
				return nil, fmt.Errorf("failed to parse %s: %w", cfgPath, err)
			}
		}
	} else {
		cfg = config.Default()
	}
	if cfg == nil {
		cfg = config.Default()
	}
	// apply --override key=value options
	for _, ov := range overrides {
		if err := config.ApplyOverride(cfg, ov); err != nil {
			cfg.Warnings = append(cfg.Warnings, "override "+ov+": "+err.Error())
		}
	}
	a.cfg = cfg
	a.cfgPath = cfgPath
	a.fontSize = cfg.FontSize
	return a, nil
}

// findConfigFile looks for kitty.conf in the portable locations: next to the
// executable, in ./config next to the executable, then %APPDATA%\kitty.
func findConfigFile(exeDir string) string {
	cands := []string{}
	if exeDir != "" {
		cands = append(cands,
			filepath.Join(exeDir, "kitty.conf"),
			filepath.Join(exeDir, "config", "kitty.conf"),
			filepath.Join(exeDir, "kitty", "kitty.conf"),
		)
	}
	if appdata := os.Getenv("APPDATA"); appdata != "" {
		cands = append(cands, filepath.Join(appdata, "kitty", "kitty.conf"))
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

// queuePtyData is called from a pty reader goroutine. The chunk is prefixed
// with the pane id (little endian) so the UI thread can route it.
func (a *App) queuePtyData(paneID int, b []byte) {
	// Backpressure: if the UI thread has not consumed the queue yet, pause the
	// reader instead of growing without bound (e.g. `yes` at full speed).
	for {
		a.mu.Lock()
		sz := a.pendingBytes
		a.mu.Unlock()
		if sz < 8<<20 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	cp := make([]byte, len(b)+4)
	cp[0] = byte(paneID)
	cp[1] = byte(paneID >> 8)
	cp[2] = byte(paneID >> 16)
	cp[3] = byte(paneID >> 24)
	copy(cp[4:], b)
	a.mu.Lock()
	a.pending = append(a.pending, cp)
	a.pendingBytes += len(cp)
	a.mu.Unlock()
}

// drainPtyData returns all queued pty output (UI thread only).
func (a *App) drainPtyData() [][]byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.pending) == 0 {
		return nil
	}
	out := a.pending
	a.pending = nil
	a.pendingBytes = 0
	return out
}

// requeuePtyData puts unprocessed chunks back at the front of the queue (UI
// thread only), so a large burst of output cannot monopolise one tick.
func (a *App) requeuePtyData(chunks [][]byte) {
	if len(chunks) == 0 {
		return
	}
	a.mu.Lock()
	rest := make([][]byte, 0, len(chunks)+len(a.pending))
	rest = append(rest, chunks...)
	rest = append(rest, a.pending...)
	total := 0
	for _, c := range rest {
		total += len(c)
	}
	a.pending = rest
	a.pendingBytes = total
	a.mu.Unlock()
}

// envFor returns the environment variables for a new pane, following kitty's
// conventions (TERM, COLORTERM, KITTY_* identifiers).
func (a *App) envFor(paneID int, winID int) []string {
	env := []string{
		"TERM=" + a.cfg.Term,
		"COLORTERM=truecolor",
		"TERM_PROGRAM=kitty",
		"TERM_PROGRAM_VERSION=" + Version,
		"KITTY_WINDOW_ID=" + fmt.Sprint(winID),
		"KITTY_PID=" + fmt.Sprint(os.Getpid()),
		"KITTY_OS=windows",
		"KITTY_INSTALLATION_DIR=" + a.exeDir,
	}
	if a.cfg.Env != nil {
		for k, v := range a.cfg.Env {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// paletteFor builds the concrete colour palette the screen and renderer use.
func (a *App) paletteFor() *term.Palette {
	p := &term.Palette{
		FG:     rgbColor(a.cfg.Foreground),
		BG:     rgbColor(a.cfg.Background),
		Cursor: rgbColor(a.cfg.Cursor),
	}
	for i := 0; i < 256; i++ {
		p.Colors[i] = rgbColor(a.cfg.Colors[i])
	}
	return p
}

func rgbColor(c config.Color) term.Color {
	return term.RGBColor(c.R, c.G, c.B)
}

// newPane starts a shell for a new pane.
func (a *App) newPane(cols, rows int, dir string, winID int) (*Pane, error) {
	paneID := nextPaneID()
	var proc *pty.Proc
	var err error
	if a.wslDistro != "" && a.wslBridge != "" {
		// WSL: raw pipe transport through the Linux pty bridge, so the byte
		// stream is untouched (ConPTY would strip APC / kitty graphics).
		shellCmd := a.cfg.Shell
		if a.cmdOverride != "" {
			shellCmd = a.cmdOverride
		}
		cd := a.wslHome
		if dir != "" {
			cd = dir // -d: used as given (a Linux path when running WSL panes)
		}
		cmdLine := wslPaneCommand(a.wslDistro, a.wslBridge, cd, rows, cols, shellCmd)
		dbg("starting WSL pane: %s", cmdLine)
		proc, err = pty.StartPipes(pty.Config{
			CommandLine: cmdLine,
			Env:         a.envFor(paneID, winID),
			Cols:        cols,
			Rows:        rows,
		})
	} else {
		cmdLine := a.shellCommandLine()
		proc, err = pty.Start(pty.Config{
			CommandLine: cmdLine,
			Dir:         dir,
			Env:         a.envFor(paneID, winID),
			Cols:        cols,
			Rows:        rows,
		})
	}
	if err != nil {
		return nil, err
	}
	scr := term.New(cols, rows, term.Options{ScrollbackLines: a.cfg.ScrollbackLines})
	scr.SetPalette(a.paletteFor())
	p := &Pane{
		id:      paneID,
		proc:    proc,
		scr:     scr,
		app:     a,
		lastVer: ^uint64(0),
		cwd:     dir,
		lastAct: time.Now(),
	}
	p.wireEvents()
	go p.readLoop()
	return p, nil
}

// shellCommandLine returns the command line to run in new panes.
func (a *App) shellCommandLine() string {
	if a.cmdOverride != "" {
		return a.cmdOverride
	}
	if s := strings.TrimSpace(a.cfg.Shell); s != "" && s != "." {
		return s
	}
	return pty.DefaultShell()
}

var paneCounter atomic.Int64

func nextPaneID() int { return int(paneCounter.Add(1)) }

// paneByID finds a pane across all windows/tabs.
func (a *App) paneByID(id int) *Pane {
	for _, w := range a.windows {
		for _, t := range w.tabs {
			for _, p := range t.wins {
				if p.id == id {
					return p
				}
			}
		}
	}
	return nil
}
