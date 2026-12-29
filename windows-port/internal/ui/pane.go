package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"kittywin/internal/term"
)

// windowsPathFromCwd converts the path part of an OSC 7 file:// URI into a
// Windows path: "/C:/Users/me" -> "C:\Users\me".
func windowsPathFromCwd(cwd string) string {
	if cwd == "" {
		return ""
	}
	// strip a file://host prefix if present
	if i := strings.Index(cwd, "://"); i >= 0 {
		rest := cwd[i+3:]
		if j := strings.IndexByte(rest, '/'); j >= 0 {
			cwd = rest[j:]
		}
	}
	if len(cwd) >= 3 && cwd[0] == '/' && cwd[2] == ':' {
		cwd = cwd[1:]
	}
	cwd = strings.ReplaceAll(cwd, "/", `\`)
	return cwd
}

// selection is a text selection in global line coordinates.
type selection struct {
	active    bool
	startLine int
	startCol  int
	endLine   int
	endCol    int
	mode      int // 0 = character, 1 = word, 2 = line
	dragging  bool
}

func (s *selection) ordered() (l1, c1, l2, c2 int) {
	if s.startLine > s.endLine || (s.startLine == s.endLine && s.startCol > s.endCol) {
		return s.endLine, s.endCol, s.startLine, s.startCol
	}
	return s.startLine, s.startCol, s.endLine, s.endCol
}

// Pane is one terminal: a screen plus the child process attached to it.
type Pane struct {
	id        int
	app       *App
	proc      ptyProc
	scr       *term.Screen
	lastVer   uint64
	parentTab *Tab
	win       atomic.Pointer[OSWindow]

	scrollOff int
	sel       selection
	cwd       string
	lastAct   time.Time
	dead      atomic.Bool
	closing   bool
	exitCode  uint32
	bellUntil time.Time
	started   time.Time
}

// ptyProc is the subset of *pty.Proc the UI needs (kept as an interface so the
// UI can be unit tested without spawning processes).
type ptyProc interface {
	Read(b []byte) (int, error)
	Write(b []byte) (int, error)
	Resize(cols, rows int) error
	SetCellPixels(pxw, pxh int)
	Close()
	Terminate()
	Pid() int
	ExitCode() (uint32, bool)
}

// readLoop reads the child's output in a goroutine and hands it to the UI.
func (p *Pane) readLoop() {
	defer func() {
		if r := recover(); r != nil {
			crashLogFile(fmt.Sprintf("panic in pty readLoop (pane %d): %v\n%s", p.id, r, debug.Stack()))
		}
	}()
	buf := make([]byte, 32*1024)
	for {
		n, err := p.proc.Read(buf)
		if n > 0 {
			p.app.queuePtyData(p.id, buf[:n])
			if w := p.win.Load(); w != nil {
				w.postWake()
			}
		}
		if err != nil {
			dbg("pane %d readLoop ended: %v (pid=%d)", p.id, err, p.proc.Pid())
			p.dead.Store(true)
			if w := p.win.Load(); w != nil {
				w.postWake()
			}
			return
		}
	}
}

// wireEvents connects the terminal core callbacks to the UI.
func (p *Pane) wireEvents() {
	p.scr.SetEvents(term.Events{
		OnBell: func() {
			if p.app.cfg.EnableAudioBell {
				pMessageBeep.Call(0xFFFFFFFF)
			}
			d := p.app.cfg.VisualBellDuration
			if d <= 0 {
				d = 0.08
			}
			p.bellUntil = time.Now().Add(time.Duration(d * float64(time.Second)))
			if w := p.win.Load(); w != nil {
				w.markDirty()
			}
		},
		OnTitle: func(title string) {
			if w := p.win.Load(); w != nil {
				w.updateTitle()
			}
		},
		OnCwd: func(cwd string) {
			if c := windowsPathFromCwd(cwd); c != "" {
				p.cwd = c
			}
		},
		OnClipboard: func(sel string, data []byte, query bool) {
			switch sel {
			case "c", "p", "":
			default:
				return // only the two standard selections
			}
			if query {
				text := clipboardRead()
				p.scr.ReplyClipboard(sel, []byte(text))
				return
			}
			if len(data) == 0 {
				clipboardWrite("")
				return
			}
			clipboardWrite(string(data))
		},
		OnUserVar: func(key, value string) {},
		OnNotification: func(title, body string) {
		},
		OnColorChange: func() {
			if w := p.win.Load(); w != nil {
				w.markDirty()
			}
		},
	})
}

// feed parses pty output into the screen and sends back any responses.
func (p *Pane) feed(data []byte) {
	if len(data) == 0 {
		return
	}
	before := p.scr.TotalLines()
	p.scr.Write(data)
	after := p.scr.TotalLines()
	if p.scrollOff > 0 && after > before {
		p.scrollOff += after - before
		p.clampScroll()
	}
	if resp := p.scr.TakeResponses(); len(resp) > 0 {
		_, _ = p.proc.Write(resp)
	}
	p.lastAct = time.Now()
}

// write sends bytes to the child program.
func (p *Pane) write(b []byte) {
	if len(b) == 0 || p.dead.Load() {
		return
	}
	if len(b) <= 16 {
		dbg("write %q", string(b))
	}
	if n, err := p.proc.Write(b); err != nil {
		dbg("write error (%d bytes): %v", n, err)
	}
	p.scrollOff = 0
	p.lastAct = time.Now()
}

// writeString sends text to the child program.
func (p *Pane) writeString(s string) { p.write([]byte(s)) }

func (p *Pane) clampScroll() {
	total := p.scr.TotalLines()
	rows := p.scr.Rows()
	maxScroll := total - rows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if p.scrollOff > maxScroll {
		p.scrollOff = maxScroll
	}
	if p.scrollOff < 0 {
		p.scrollOff = 0
	}
}

// scroll moves the viewport by delta lines (positive = towards scrollback).
func (p *Pane) scroll(delta int) {
	if p.scr.AltScreen() {
		return // alternate screen has no scrollback
	}
	p.scrollOff += delta
	p.clampScroll()
	if w := p.win.Load(); w != nil {
		w.markDirty()
	}
}

// resize updates the screen and the pseudo console.
func (p *Pane) resize(cols, rows int) {
	if cols < 1 || rows < 1 {
		return
	}
	p.scr.Resize(cols, rows)
	_ = p.proc.Resize(cols, rows)
	p.clampScroll()
}

// close terminates the child process and releases the pseudo console.
func (p *Pane) close() {
	if p.proc != nil {
		p.proc.Terminate()
		p.proc.Close()
	}
	p.dead.Store(true)
}

// visibleTop returns the global line index of the first visible row.
func (p *Pane) visibleTop() int {
	return p.scr.TotalLines() - p.scr.Rows() - p.scrollOff
}

// lineAt returns the line at a visible row (0-based), or nil.
func (p *Pane) lineAt(row int) *term.Line {
	idx := p.visibleTop() + row
	if idx < 0 || idx >= p.scr.TotalLines() {
		return nil
	}
	return p.scr.Line(idx)
}

// selectionText extracts the selected text.
func (p *Pane) selectionText() string {
	if !p.sel.active {
		return ""
	}
	l1, c1, l2, c2 := p.sel.ordered()
	var b strings.Builder
	rows := p.scr.Rows()
	total := p.scr.TotalLines()
	for l := l1; l <= l2; l++ {
		if l < 0 || l >= total {
			continue
		}
		ln := p.scr.Line(l)
		from, to := 0, len(ln.Cells)
		if l == l1 {
			from = c1
		}
		if l == l2 {
			to = c2 + 1
		}
		if from < 0 {
			from = 0
		}
		if to > len(ln.Cells) {
			to = len(ln.Cells)
		}
		var sb strings.Builder
		for c := from; c < to && c < len(ln.Cells); c++ {
			cell := ln.Cells[c]
			if cell.Width == 0 {
				continue
			}
			r := cell.Rune
			if r == 0 {
				r = ' '
			}
			sb.WriteRune(r)
		}
		line := strings.TrimRight(sb.String(), " ")
		if p.sel.mode != 2 && l == l2 {
			line = sb.String()
			// keep trailing spaces of the last line only if selected
		}
		b.WriteString(line)
		if l < l2 {
			if ln.Wrapped {
				// join soft-wrapped lines without a newline
			} else {
				b.WriteString("\n")
			}
		}
		_ = rows
	}
	return b.String()
}

// clearSelection drops the selection.
func (p *Pane) clearSelection() {
	if p.sel.active {
		p.sel = selection{}
		if w := p.win.Load(); w != nil {
			w.markDirty()
		}
	}
}

// cellAt converts a screen row/col to a global line index and col, returning
// ok=false when outside the visible area.
func (p *Pane) globalAt(row, col int) (line int, c int, ok bool) {
	rows := p.scr.Rows()
	cols := p.scr.Cols()
	if row < 0 || row >= rows || col < 0 || col >= cols {
		return 0, 0, false
	}
	return p.visibleTop() + row, col, true
}

// selectWord expands a selection to word boundaries around (line, col).
func (p *Pane) selectWord(line, col int) {
	if line < 0 || line >= p.scr.TotalLines() {
		return
	}
	ln := p.scr.Line(line)
	isWord := func(c int) bool {
		if c < 0 || c >= len(ln.Cells) {
			return false
		}
		r := ln.Cells[c].Rune
		if r == 0 {
			return false
		}
		if r == ' ' || r == '\t' {
			return false
		}
		return !strings.ContainsRune("()[]{}<>\"'`,;", r)
	}
	s, e := col, col
	for s > 0 && isWord(s-1) {
		s--
	}
	for e < len(ln.Cells)-1 && isWord(e+1) {
		e++
	}
	p.sel = selection{active: true, startLine: line, startCol: s, endLine: line, endCol: e, mode: 1}
	if w := p.win.Load(); w != nil {
		w.markDirty()
	}
}

// selectLine selects an entire line.
func (p *Pane) selectLine(line int) {
	if line < 0 || line >= p.scr.TotalLines() {
		return
	}
	cols := p.scr.Cols()
	p.sel = selection{active: true, startLine: line, startCol: 0, endLine: line, endCol: cols - 1, mode: 2}
	if w := p.win.Load(); w != nil {
		w.markDirty()
	}
}

// crashLogFile appends a panic report to kittywin-crash.log next to the exe.
func crashLogFile(msg string) {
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
