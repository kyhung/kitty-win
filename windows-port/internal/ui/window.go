package ui

import (
	"fmt"
	"math"
	"runtime"
	"strings"

	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"kittywin/internal/config"
	"kittywin/internal/render"
)

const (
	className = "KittyWinTerminal"
	timerID   = 1
	timerMs   = 8
)

var (
	classOnce      sync.Once
	classErr       error
	classBigIcon   uintptr
	classSmallIcon uintptr
	hwndWindows    = map[uintptr]*OSWindow{}
	hwndLock       sync.Mutex
)

// OSWindow is one top-level Win32 window (kitty calls it an "OS window").
type OSWindow struct {
	hwnd      uintptr
	app       *App
	ren       *render.Renderer
	tabs      []*Tab
	activeTab int
	clientW   int
	clientH   int
	dpi       int
	dirty     bool
	focused   bool
	closed    bool

	// cursor blink
	blinkOn      bool
	lastBlink    time.Time
	lastActivity time.Time

	// keyboard state
	swallowChars int
	keyDown      map[uint32]bool // vk -> was sent as press
	chord        []config.KeyCombo
	chordUntil   time.Time

	// mouse
	mouseDown   bool
	mouseBtn    int    // the button currently held (0 left, 1 middle, 2 right)
	mouseCell   [2]int // last reported cell, for motion de-duplication
	tracking    bool
	lastClickAt time.Time
	clickCount  int
	lastClickPt point

	// cached geometry of the last frame
	frameless    bool
	fullscreen   bool
	lastDebug    time.Time
	lastStats    time.Time
	drawCount    int
	drawTime     time.Duration
	buildTime    time.Duration
	swapTime     time.Duration
	savedStyle   uintptr
	savedRect    rect
	paneRects    map[int]paneRect
	pendingClose []*Pane
	winID        int
}

var winIDCounter atomic.Int64

func nextWinID() int { return int(winIDCounter.Add(1)) }

// registerClass registers the window class exactly once.
func registerClass() error {
	classOnce.Do(func() {
		hInst, _, _ := pGetModuleHandleW.Call(0)
		hcursor, _, _ := pLoadCursorW.Call(0, 32512) // IDC_ARROW
		hicon, hiconSm := appIcons()
		classBigIcon, classSmallIcon = hicon, hiconSm
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			style:         0x0003, // CS_HREDRAW | CS_VREDRAW
			lpfnWndProc:   syscall.NewCallback(wndProc),
			hInstance:     hInst,
			hIcon:         hicon,
			hCursor:       hcursor,
			lpszClassName: u16(className),
			hIconSm:       hiconSm,
		}
		r, _, e := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if r == 0 {
			classErr = fmt.Errorf("RegisterClassExW failed: %v", e)
		}
	})
	return classErr
}

// newOSWindow creates a top-level window with an OpenGL context and one tab.
func newOSWindow(app *App, dir string, title string) (*OSWindow, error) {
	if err := registerClass(); err != nil {
		return nil, err
	}
	hInst, _, _ := pGetModuleHandleW.Call(0)

	frameless := false
	switch strings.ToLower(app.cfg.HideWindowDecorations) {
	case "yes", "true", "1", "titlebar-only", "titlebar-and-corners":
		frameless = true
	}
	w := &OSWindow{
		app:          app,
		frameless:    frameless,
		dpi:          96,
		blinkOn:      true,
		mouseBtn:     -1,
		mouseCell:    [2]int{-1, -1},
		keyDown:      map[uint32]bool{},
		paneRects:    map[int]paneRect{},
		winID:        len(app.windows) + 1,
		lastActivity: time.Now(),
		lastBlink:    time.Now(),
	}

	cx := app.cfg.InitialWindowWidth
	cy := app.cfg.InitialWindowHeight
	if cx <= 0 {
		cx = 900
	}
	if cy <= 0 {
		cy = 600
	}
	style := uint32(wsOverlappedWindow)

	wndW, wndH := cx, cy
	if !frameless {
		var rc = rect{0, 0, int32(cx), int32(cy)}
		pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), uintptr(style), 0, 0)
		wndW = int(rc.right - rc.left)
		wndH = int(rc.bottom - rc.top)
	}
	sx := 100
	sy := 100
	if sw, _, _ := pGetSystemMetrics.Call(0); sw > 0 {
		sx = (int(sw) - wndW) / 2
		if sx < 0 {
			sx = 0
		}
	}
	if sh, _, _ := pGetSystemMetrics.Call(1); sh > 0 {
		sy = (int(sh) - wndH) / 2
		if sy < 0 {
			sy = 0
		}
	}
	if title == "" {
		title = AppName
	}

	clsName := u16(className)
	winTitle := u16(title)
	hwnd, _, e := pCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(winTitle)),
		uintptr(style|wsVisible),
		uintptr(sx), uintptr(sy), uintptr(wndW), uintptr(wndH),
		0, 0, hInst, uintptr(unsafe.Pointer(w)),
	)
	runtime.KeepAlive(clsName)
	runtime.KeepAlive(winTitle)
	if hwnd == 0 {
		return nil, fmt.Errorf("CreateWindowExW failed: %v", e)
	}
	w.hwnd = hwnd
	hwndLock.Lock()
	hwndWindows[hwnd] = w
	hwndLock.Unlock()
	// Set the window icons explicitly (WM_SETICON) in addition to the class
	// icons, so the taskbar and Alt-Tab always show kitty's icon.
	const wmSetIcon = 0x0080
	if classBigIcon != 0 {
		pSendMessageW.Call(hwnd, wmSetIcon, 1, classBigIcon) // ICON_BIG
	}
	if classSmallIcon != 0 {
		pSendMessageW.Call(hwnd, wmSetIcon, 0, classSmallIcon) // ICON_SMALL
	}

	dpi, _, _ := pGetDpiForWindow.Call(hwnd)
	if dpi != 0 {
		w.dpi = int(dpi)
	}

	w.ren = &render.Renderer{}
	if err := w.ren.Init(hwnd); err != nil {
		destroyWindow(w)
		return nil, err
	}
	if err := w.applyFont(); err != nil {
		destroyWindow(w)
		return nil, err
	}

	w.updateClientSize()
	pSetTimer.Call(hwnd, timerID, timerMs, 0)
	pShowWindow.Call(hwnd, 5) // SW_SHOW
	pSetFocus.Call(hwnd)

	app.windows = append(app.windows, w)
	app.active = w

	if err := w.newTab(dir, ""); err != nil {
		destroyWindow(w)
		return nil, err
	}
	return w, nil
}

func destroyWindow(w *OSWindow) {
	if w.ren != nil {
		w.ren.Destroy()
		w.ren = nil
	}
	if w.hwnd != 0 {
		hwnd, h := w.hwnd, w.hwnd
		_ = hwnd
		pDestroyWindow.Call(h)
	}
	hwndLock.Lock()
	delete(hwndWindows, w.hwnd)
	hwndLock.Unlock()
}

// applyFont (re)creates the glyph atlas font from the config and current DPI.
func (w *OSWindow) applyFont() error {
	cfg := w.app.cfg
	px := int(math.Round(w.app.fontSize * float64(w.dpi) / 72.0))
	if cfg.FontSizePx > 0 {
		px = int(math.Round(cfg.FontSizePx))
	}
	if px < 6 {
		px = 6
	}
	symbols := make([]render.SymbolMap, 0, len(cfg.SymbolMaps))
	for _, sm := range cfg.SymbolMaps {
		symbols = append(symbols, render.SymbolMap{Start: sm.Start, End: sm.End, Family: sm.Family})
	}
	return w.ren.SetFont(cfg.FontFamily, cfg.BoldFont, cfg.ItalicFont, cfg.BoldItalicFont, px, w.dpi, cfg.LineHeight, symbols)
}

func (w *OSWindow) updateClientSize() {
	var rc rect
	pGetClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(&rc)))
	w.clientW = int(rc.right - rc.left)
	w.clientH = int(rc.bottom - rc.top)
}

// tab returns the active tab.
func (w *OSWindow) tab() *Tab {
	if w.activeTab < 0 || w.activeTab >= len(w.tabs) {
		return nil
	}
	return w.tabs[w.activeTab]
}

// pane returns the active pane of the active tab.
func (w *OSWindow) pane() *Pane {
	t := w.tab()
	if t == nil {
		return nil
	}
	return t.activePane()
}

func (w *OSWindow) markDirty() {
	w.dirty = true
}

// postWake asks the message loop to run a tick soon.
func (w *OSWindow) postWake() {
	pPostMessageW.Call(w.hwnd, wmAppPty, 0, 0)
}

// ---- window procedure ----

func wndProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	// WM_NCCREATE is sent during CreateWindowExW, before the hwnd is in the
	// map; register the window pointer (passed as lpCreateParams) right here
	// so the WM_NCCALCSIZE that follows is handled (needed for frameless).
	if msg == wmNCCreate && lp != 0 {
		if w2 := *(**OSWindow)(unsafe.Pointer(lp)); w2 != nil {
			w2.hwnd = hwnd
			hwndLock.Lock()
			hwndWindows[hwnd] = w2
			hwndLock.Unlock()
			// Fall through to DefWindowProcW: it applies the window title
			// (and style) from CREATESTRUCT.
		}
	}
	hwndLock.Lock()
	w := hwndWindows[hwnd]
	hwndLock.Unlock()
	if w == nil {
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
		return r
	}
	switch msg {
	case wmSize:
		w.clientW = loWord(lp)
		w.clientH = hiWord(lp)
		if w.clientW < 0 {
			w.clientW = 0
		}
		w.relayout()
		w.markDirty()
		return 0
	case wmPaint:
		var ps struct {
			hdc         uintptr
			fErase      int32
			rcPaint     rect
			fRestore    int32
			fIncUpdate  int32
			rgbReserved [32]byte
		}
		pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		w.draw()
		return 0
	case wmEraseBkgnd:
		return 1
	case wmTimer:
		w.tick()
		return 0
	case wmAppPty:
		w.tick()
		return 0
	case wmSetFocus:
		w.focused = true
		w.onFocusChange(true)
		w.markDirty()
		return 0
	case wmKillFocus:
		w.focused = false
		w.onFocusChange(false)
		w.markDirty()
		return 0
	case wmKeyDown:
		if w.onKeyDown(wp, lp, false) {
			return 0
		}
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
		return r
	case wmSysKeyDown:
		if w.onKeyDown(wp, lp, true) {
			return 0
		}
		r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
		return r
	case wmKeyUp, wmSysKeyUp:
		w.onKeyUp(wp, lp)
		return 0
	case wmChar, wmSysChar:
		if w.swallowChars > 0 {
			w.swallowChars--
			return 0
		}
		w.onChar(rune(wp))
		return 0
	case wmUnichar:
		w.onChar(rune(wp))
		return 0
	case wmMouseMove:
		w.onMouseMove(loWord(lp), hiWord(lp), wp)
		return 0
	case wmLButtonDown:
		w.onMouseDown(loWord(lp), hiWord(lp), 0, wp)
		return 0
	case wmLButtonUp:
		w.onMouseUp(loWord(lp), hiWord(lp), 0, wp)
		return 0
	case wmLButtonDblClk:
		w.onMouseDown(loWord(lp), hiWord(lp), 0, wp)
		return 0
	case wmRButtonDown:
		w.onMouseDown(loWord(lp), hiWord(lp), 2, wp)
		return 0
	case wmRButtonUp:
		w.onMouseUp(loWord(lp), hiWord(lp), 2, wp)
		return 0
	case wmMButtonDown:
		w.onMouseDown(loWord(lp), hiWord(lp), 1, wp)
		return 0
	case wmMButtonUp:
		w.onMouseUp(loWord(lp), hiWord(lp), 1, wp)
		return 0
	case wmMouseWheel:
		delta := int(int16(uint16((wp >> 16) & 0xFFFF)))
		w.onMouseWheel(loWord(lp), hiWord(lp), delta)
		return 0
	case wmSetCursor:
		w.onSetCursor(loWord(lp), hiWord(lp))
		return 1
	case wmGetMinMaxInfo:
		w.onGetMinMaxInfo(lp)
		return 0
	case wmNCCalcSize:
		if w.frameless {
			// The whole window is the client area (no title bar/borders).
			// When maximized, Windows inflates the window rect by the frame
			// thickness on all sides, which would put 8px of content outside
			// the monitor; inset the client rect back to the monitor/work
			// area so nothing is cut.
			if wp != 0 && lp != 0 {
				if zoomed, _, _ := pIsZoomed.Call(w.hwnd); zoomed != 0 {
					type nccsp struct {
						rgrc  [3]rect
						lppos uintptr
					}
					fx := int32(frameBorderX())
					fy := int32(frameBorderY())
					p := (*nccsp)(unsafe.Pointer(lp))
					p.rgrc[0].left += fx
					p.rgrc[0].right -= fx
					p.rgrc[0].top += fy
					p.rgrc[0].bottom -= fy
				}
			}
			return 0
		}
	case wmNCHitTest:
		if w.frameless {
			if r := w.frameHitTest(lp); r != 0 {
				return r
			}
		}
	case wmDPICHanged:
		w.onDPIChanged(wp, lp)
		return 0
	case wmClose:
		w.onClose()
		return 0
	case wmDestroy:
		w.closed = true
		if w.ren != nil {
			w.ren.Destroy()
			w.ren = nil
		}
		hwndLock.Lock()
		delete(hwndWindows, hwnd)
		hwndLock.Unlock()
		// remove from app
		for i, ow := range w.app.windows {
			if ow == w {
				w.app.windows = append(w.app.windows[:i], w.app.windows[i+1:]...)
				break
			}
		}
		if len(w.app.windows) == 0 {
			pPostQuitMessage.Call(0)
		} else if w.app.active == w {
			w.app.active = w.app.windows[0]
		}
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

// onDPIChanged re-creates the font for the new monitor DPI.
func (w *OSWindow) onDPIChanged(wp, lp uintptr) {
	newDPI := int(wp & 0xFFFF)
	if newDPI > 0 && newDPI != w.dpi {
		w.dpi = newDPI
		if w.ren != nil && w.ren.InitDone() {
			_ = w.applyFont()
		}
	}
	// Windows suggests a new window rectangle in lParam
	if lp != 0 {
		rc := (*rect)(unsafe.Pointer(lp))
		pSetWindowPos.Call(w.hwnd, 0, uintptr(rc.left), uintptr(rc.top),
			uintptr(rc.right-rc.left), uintptr(rc.bottom-rc.top), 0x0004|0x0010) // NOZORDER|NOACTIVATE
	}
	w.relayout()
	w.markDirty()
}

// onGetMinMaxInfo sets a minimum window size.
func (w *OSWindow) onGetMinMaxInfo(lp uintptr) {
	type minmax struct {
		ptReserved     point
		ptMaxSize      point
		ptMaxPosition  point
		ptMinTrackSize point
		ptMaxTrackSize point
	}
	mm := (*minmax)(unsafe.Pointer(lp))
	cw, ch, _ := w.ren.CellSize()
	mm.ptMinTrackSize.x = int32(cw*10 + 40)
	mm.ptMinTrackSize.y = int32(ch*4 + 80)
	if w.frameless {
		// a frameless window has no frame to be clipped by, so restrict the
		// maximized size to the monitor work area (keeps the taskbar visible)
		if hm, _, _ := pMonitorFromWindow.Call(w.hwnd, 2); hm != 0 {
			var mi monitorInfo
			mi.cbSize = uint32(unsafe.Sizeof(mi))
			if r, _, _ := pGetMonitorInfoW.Call(hm, uintptr(unsafe.Pointer(&mi))); r != 0 {
				mm.ptMaxPosition.x = mi.rcWork.left - mi.rcMonitor.left
				mm.ptMaxPosition.y = mi.rcWork.top - mi.rcMonitor.top
				mm.ptMaxSize.x = mi.rcWork.right - mi.rcWork.left
				mm.ptMaxSize.y = mi.rcWork.bottom - mi.rcWork.top
			}
		}
	}
}

// frameBorderX/Y return the window frame thickness (SM_CXSIZEFRAME /
// SM_CYSIZEFRAME + SM_CXPADDEDBORDER) which Windows subtracts/ adds around a
// maximized window.
func frameBorderX() int {
	xs, _, _ := pGetSystemMetrics.Call(32)  // SM_CXSIZEFRAME
	pad, _, _ := pGetSystemMetrics.Call(92) // SM_CXPADDEDBORDER
	return int(xs) + int(pad)
}

func frameBorderY() int {
	ys, _, _ := pGetSystemMetrics.Call(33) // SM_CYSIZEFRAME
	pad, _, _ := pGetSystemMetrics.Call(92)
	return int(ys) + int(pad)
}

// frameHitTest implements resizing and dragging for a frameless window:
// thin resize borders along the edges and a drag strip at the top (which
// Windows also lets you double-click to maximize, and right-click for the
// system menu).
func (w *OSWindow) frameHitTest(lp uintptr) uintptr {
	x := int(int16(uint16(lp & 0xFFFF)))
	y := int(int16(uint16((lp >> 16) & 0xFFFF)))
	pt := point{int32(x), int32(y)}
	pScreenToClient.Call(w.hwnd, uintptr(unsafe.Pointer(&pt)))
	scale := w.dpi
	if scale <= 0 {
		scale = 96
	}
	b := 6 * scale / 96
	if b < 4 {
		b = 4
	}
	zoomed, _, _ := pIsZoomed.Call(w.hwnd)
	if zoomed == 0 {
		left := int(pt.x) < b
		right := int(pt.x) >= w.clientW-b
		top := int(pt.y) < b
		bottom := int(pt.y) >= w.clientH-b
		switch {
		case left && top:
			return htTopLeft
		case right && top:
			return htTopRight
		case left && bottom:
			return htBottomLeft
		case right && bottom:
			return htBottomRight
		case left:
			return htLeft
		case right:
			return htRight
		case top:
			return htTop
		case bottom:
			return htBottom
		}
	}
	// drag strip: a band just below the top resize border (scaled with DPI)
	dragH := 10 * scale / 96
	if dragH < 8 {
		dragH = 8
	}
	topBorder := 0
	if zoomed == 0 {
		topBorder = b
	}
	if y0 := int(pt.y); y0 >= topBorder && y0 < topBorder+dragH {
		return htCaption
	}
	return htClient
}

// onClose asks for confirmation when configured.
func (w *OSWindow) onClose() {
	n := w.app.cfg.ConfirmOSWindowClose
	confirm := false
	if n < 0 {
		confirm = true
	} else if n > 0 {
		count := 0
		for _, t := range w.tabs {
			count += len(t.wins)
		}
		if count > n {
			confirm = true
		}
	}
	if confirm {
		const mbYesNo = 0x00000004
		const mbQuestion = 0x00000020
		res, _, _ := pMessageBoxW.Call(w.hwnd,
			uintptr(unsafe.Pointer(u16("Close this window and terminate all running programs?"))),
			uintptr(unsafe.Pointer(u16(AppName))),
			mbYesNo|mbQuestion)
		if res != 6 { // IDYES
			return
		}
	}
	w.closeAll()
	pDestroyWindow.Call(w.hwnd)
}

// closeAll terminates every child process in this window.
func (w *OSWindow) closeAll() {
	for _, t := range w.tabs {
		for _, p := range t.wins {
			p.close()
		}
	}
}

// tick is the timer handler: drains pty output, handles blink, redraws if needed.
func (w *OSWindow) tick() {
	if w.closed {
		return
	}
	// drain pty data for all panes
	feedStart := time.Now()
	feedBytes := 0
	chunks := w.app.drainPtyData()
	for ci, chunk := range chunks {
		if ci > 0 && time.Since(feedStart) > 5*time.Millisecond {
			// Keep the UI responsive: parse the rest on the next tick.
			w.app.requeuePtyData(chunks[ci:])
			break
		}
		feedBytes += len(chunk)
		// Chunks are tagged with the pane id in the first 4 bytes.
		if len(chunk) < 4 {
			continue
		}
		id := int(chunk[0]) | int(chunk[1])<<8 | int(chunk[2])<<16 | int(chunk[3])<<24
		p := w.app.paneByID(id)
		if p == nil {
			continue
		}
		p.feed(chunk[4:])
		w.dirty = true
		if pw := p.win.Load(); pw != nil && pw != w {
			pw.markDirty()
		}
	}

	if feedBytes > 0 {
		if d := time.Since(feedStart); d > 2*time.Millisecond {
			dbg("tick feed: %d chunks %d bytes in %v", len(chunks), feedBytes, d)
		}
	}
	// panes whose child exited are closed (like kitty does)
	for _, t := range w.tabs {
		for _, p := range t.wins {
			if p.scr.Version() != p.lastVer {
				p.lastVer = p.scr.Version()
				w.dirty = true
			}
		}
	}
	for _, t := range w.tabs {
		for _, p := range t.wins {
			if !p.dead.Load() {
				if code, exited := p.proc.ExitCode(); exited {
					p.exitCode = code
					p.dead.Store(true)
				}
			}
			if p.dead.Load() && !p.closing && !w.app.hold {
				p.closing = true
				w.pendingClose = append(w.pendingClose, p)
			}
		}
	}
	if len(w.pendingClose) > 0 {
		todo := w.pendingClose
		w.pendingClose = nil
		for _, p := range todo {
			w.closePane(p)
			if w.closed || w.hwnd == 0 {
				return
			}
		}
	}

	// cursor blink
	if w.focused {
		now := time.Now()
		if now.Sub(w.lastBlink) > 530*time.Millisecond {
			w.lastBlink = now
			w.blinkOn = !w.blinkOn
			w.dirty = true
		}
	} else if !w.blinkOn {
		w.blinkOn = true
		w.dirty = true
	}
	if !w.blinkOn && w.dirty {
		// still redraw for other changes
	}
	// debug facilities: refresh the screen-text dump and, if requested, the
	// rendered frame (the frame grab happens inside the next draw, before the
	// buffer swap, so it works even when the desktop is not displayed)
	if debugEnabled() {
		debugInjectKeys(w)
	}
	if debugEnabled() && time.Since(w.lastDebug) > 500*time.Millisecond {
		w.lastDebug = time.Now()
		debugDump(w)
		if debugCaptureRequested(w) {
			w.dirty = true
		}
	}
	if w.dirty {
		w.dirty = false
		t0 := time.Now()
		w.draw()
		w.drawTime += time.Since(t0)
		w.drawCount++
		debugCapture(w)
	}
	if debugEnabled() && time.Since(w.lastStats) > time.Second && w.drawCount > 0 {
		w.lastStats = time.Now()
		dbg("fps=%d avgdraw=%.2fms build=%.2fms swap=%.2fms frames=%d", w.drawCount,
			float64(w.drawTime.Microseconds())/1000.0/float64(w.drawCount),
			float64(w.buildTime.Microseconds())/1000.0/float64(w.drawCount),
			float64(w.swapTime.Microseconds())/1000.0/float64(w.drawCount), w.drawCount)
		w.drawCount, w.drawTime, w.buildTime, w.swapTime = 0, 0, 0, 0
	}
}

// relayout recomputes pane sizes and resizes their ptys/screens.
func (w *OSWindow) relayout() {
	if w.ren == nil || w.app == nil {
		return // WM_SIZE can arrive during CreateWindowExW, before Init
	}
	cw, ch, _ := w.ren.CellSize()
	if cw <= 0 || ch <= 0 {
		return
	}
	rects := w.computeLayout()
	w.paneRects = rects
	for _, t := range w.tabs {
		for i, p := range t.wins {
			r, ok := rects[p.id]
			if !ok {
				continue
			}
			cols := r.W / cw
			rows := r.H / ch
			if cols < 1 {
				cols = 1
			}
			if rows < 1 {
				rows = 1
			}
			p.scr.SetCellSize(cw, ch)
			p.proc.SetCellPixels(cw, ch)
			if cols != p.scr.Cols() || rows != p.scr.Rows() {
				p.resize(cols, rows)
			}
			_ = i
		}
	}
	w.markDirty()
}

// run starts the message loop for the app.
func (a *App) Run() int {
	for len(a.windows) > 0 {
		var m msgStruct
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) == 0 || int32(r) == -1 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return 0
}

// newTab creates a tab with a single pane.
func (w *OSWindow) newTab(dir, title string) error {
	cw, ch, _ := w.ren.CellSize()
	cols := (w.clientW / max(cw, 1)) - 2
	rows := (w.clientH / max(ch, 1)) - 2
	if cols < 10 {
		cols = 80
	}
	if rows < 4 {
		rows = 24
	}
	p, err := w.app.newPane(cols, rows, dir, w.winID)
	if err != nil {
		return err
	}
	p.win.Store(w)
	t := &Tab{wins: []*Pane{p}, layoutIdx: 0}
	t.initLayouts(w.app.cfg)
	p.parentTab = t
	w.tabs = append(w.tabs, t)
	w.activeTab = len(w.tabs) - 1
	w.relayout()
	w.markDirty()
	return nil
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// appIcons loads the big and small window icons from the executable's own
// resource (rsrc_windows_amd64.syso embeds kitty's icon), falling back to the
// stock application icon.
func appIcons() (big, small uintptr) {
	var exe [windows.MAX_PATH + 1]uint16
	if n, _, _ := pGetModuleFileNameW.Call(0, uintptr(unsafe.Pointer(&exe[0])), uintptr(len(exe))); n > 0 && n < uintptr(len(exe)) {
		pExtractIconExW.Call(uintptr(unsafe.Pointer(&exe[0])), 0,
			uintptr(unsafe.Pointer(&big)), uintptr(unsafe.Pointer(&small)), 1)
	}
	if big == 0 {
		const idiApplication = 32512
		big, _, _ = pLoadIconW.Call(0, idiApplication)
	}
	if small == 0 {
		small = big
	}
	return big, small
}
