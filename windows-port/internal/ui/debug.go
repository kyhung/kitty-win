package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"kittywin/internal/keys"
)

var (
	dbgOnce sync.Once
	dbgFile *os.File
	dbgMu   sync.Mutex
)

// debugEnabled reports whether the opt-in debug facilities are on (a
// kittywin.debug file next to the exe, or KITTYWIN_DEBUG in the environment).
// When on, KittyWin writes kittywin.log, kittywin.dump (visible screen text)
// and, if kittywin.capture exists, kittywin.ppm (last rendered frame).
func debugEnabled() bool {
	if os.Getenv("KITTYWIN_DEBUG") != "" {
		return true
	}
	dir := "."
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Dir(exe)
	}
	if st, err := os.Stat(filepath.Join(dir, "kittywin.debug")); err == nil && !st.IsDir() {
		return true
	}
	return false
}

// debugDir returns the directory next to the executable.
func debugDir() string {
	if exe, err := os.Executable(); err == nil {
		return filepath.Dir(exe)
	}
	return "."
}

// dbg appends a diagnostic line to kittywin.log next to the executable.
// It is used for non-fatal problems (config warnings, failed child spawns).
func dbg(format string, args ...any) {
	dbgOnce.Do(func() {
		// Logging is opt-in: set KITTYWIN_DEBUG=1 or create an empty file
		// named kittywin.debug next to kitty.exe. Nothing is written otherwise.
		if !debugEnabled() {
			return
		}
		dbgFile, _ = os.OpenFile(filepath.Join(debugDir(), "kittywin.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	})
	if dbgFile == nil {
		return
	}
	dbgMu.Lock()
	fmt.Fprintf(dbgFile, format+"\n", args...)
	dbgMu.Unlock()
}

// debugDump writes the visible screen text of the active pane to
// kittywin.dump (for automated verification without a desktop).
func debugDump(w *OSWindow) {
	if !debugEnabled() {
		return
	}
	var b strings.Builder
	p := w.pane()
	if p != nil {
		scr := p.scr
		cx, cy := scr.Cursor()
		shape, blink := scr.CursorShape()
		fmt.Fprintf(&b, "# title=%q cursor=%d,%d shape=%d blink=%v visible=%v flags=%d alt=%v images=%d cols=%d rows=%d scroll=%d\n",
			scr.Title(), cx, cy, shape, blink, scr.CursorVisible(), scr.KeyFlags(), scr.AltScreen(),
			len(scr.Images()), scr.Cols(), scr.Rows(), p.scrollOff)
		top := p.visibleTop()
		for row := 0; row < scr.Rows(); row++ {
			idx := top + row
			if idx < 0 || idx >= scr.TotalLines() {
				continue
			}
			ln := scr.Line(idx)
			var sb strings.Builder
			for _, c := range ln.Cells {
				if c.Width == 0 {
					continue
				}
				r := c.Rune
				if r == 0 {
					r = ' '
				}
				sb.WriteRune(r)
			}
			fmt.Fprintf(&b, "%02d|%s\n", row, strings.TrimRight(sb.String(), " "))
		}
	}
	_ = os.WriteFile(filepath.Join(debugDir(), "kittywin.dump"), []byte(b.String()), 0644)
}

// debugCapture saves the last rendered frame as a PPM when a file named
// kittywin.capture exists next to the executable.
func debugCaptureRequested(w *OSWindow) bool {
	if w.ren == nil || !debugEnabled() {
		return false
	}
	if _, err := os.Stat(filepath.Join(debugDir(), "kittywin.capture")); err != nil {
		return false
	}
	w.ren.RequestCapture()
	return true
}

func debugCapture(w *OSWindow) {
	if w.ren == nil || !debugEnabled() {
		return
	}
	pix, width, height := w.ren.CapturedFrame()
	if pix == nil || width <= 0 || height <= 0 {
		return
	}
	dir := debugDir()
	var b strings.Builder
	fmt.Fprintf(&b, "P6\n%d %d\n255\n", width, height)
	body := make([]byte, 0, width*height*3)
	for i := 0; i+3 < len(pix); i += 4 {
		body = append(body, pix[i], pix[i+1], pix[i+2])
	}
	_ = os.WriteFile(filepath.Join(dir, "kittywin.ppm"), append([]byte(b.String()), body...), 0644)
}

// debugInjectKeys feeds key events listed in kittywin.keys through the real
// key handler. Each line is one of:
//
//	vk <virtual-key-code> <mods-bitmask>   (Shift=1 Alt=2 Ctrl=4 Super=8)
//	char <codepoint>
//	postchar <codepoint>                  (a real WM_CHAR through the message loop)
//	mouse move|down|up <col> <row> [button]
//	mouse wheel <col> <row> <steps>
//
// It lets key bindings be verified without an interactive desktop. The file is
// consumed (deleted) after processing.
func debugInjectKeys(w *OSWindow) {
	if !debugEnabled() {
		return
	}
	path := filepath.Join(debugDir(), "kittywin.keys")
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return
	}
	_ = os.Remove(path)
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		dbg("inject %q", line)
		switch f[0] {
		case "vk":
			if len(f) < 2 {
				continue
			}
			vk, _ := strconv.Atoi(f[1])
			mods := 0
			if len(f) > 2 {
				mods, _ = strconv.Atoi(f[2])
			}
			sc, _, _ := pMapVirtualKeyW2.Call(uintptr(vk), 0) // VK -> scan code
			lp := uintptr(1) | ((sc & 0xFF) << 16)
			w.onKeyDownMods(uintptr(vk), lp, false, keys.Mods(mods))
		case "char":
			if len(f) < 2 {
				continue
			}
			cp, _ := strconv.Atoi(f[1])
			w.onChar(rune(cp))
		case "postchar":
			if len(f) < 2 {
				continue
			}
			cp, _ := strconv.Atoi(f[1])
			pPostMessageW.Call(w.hwnd, wmChar, uintptr(cp), 0)
		case "mouse":
			if len(f) < 4 {
				continue
			}
			col, _ := strconv.Atoi(f[2])
			row, _ := strconv.Atoi(f[3])
			button := 0
			if len(f) > 4 {
				button, _ = strconv.Atoi(f[4])
			}
			w.debugMouse(f[1], col, row, button)
		}
	}
}

// debugMouse synthesises a mouse event at a cell of the active pane (used by
// the kittywin.keys injector to test mouse reporting without a desktop).
func (w *OSWindow) debugMouse(action string, col, row, button int) {
	p := w.pane()
	if p == nil {
		return
	}
	r, ok := w.paneRects[p.id]
	if !ok {
		return
	}
	cw, ch, _ := w.ren.CellSize()
	if cw <= 0 || ch <= 0 {
		return
	}
	x := r.X + col*cw + cw/2
	y := r.Y + row*ch + ch/2
	lvl, proto := p.scr.MouseTracking()
	dbg("debugMouse %s col=%d row=%d btn=%d -> x=%d y=%d rect=%+v level=%d proto=%d", action, col, row, button, x, y, r, lvl, proto)
	switch action {
	case "move":
		w.onMouseMove(x, y, 0)
	case "down":
		w.onMouseDown(x, y, button, 0)
	case "up":
		w.onMouseUp(x, y, button, 0)
	case "wheel":
		w.onMouseWheel(x, y, button*120)
	}
}
