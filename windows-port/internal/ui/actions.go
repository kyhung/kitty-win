package ui

import (
	"strconv"
	"strings"
	"unsafe"
)

// splitActionArgs parses the arguments of an action like `scroll_to_prompt -1`
// or `combine : scroll_line_up : scroll_line_down`.
func (w *OSWindow) executeAction(p *Pane, action string, args []string) {
	if p == nil {
		return
	}
	switch action {
	// ---- clipboard ----
	case "copy_to_clipboard":
		if txt := p.selectionText(); txt != "" {
			clipboardWrite(txt)
		}
	case "paste_from_clipboard":
		if txt := clipboardRead(); txt != "" {
			w.pasteText(p, txt)
		}
	case "paste_from_selection":
		if txt := p.selectionText(); txt != "" {
			w.pasteText(p, txt)
		}
	case "copy_and_clear_or_interrupt", "copy_or_interrupt":
		if txt := p.selectionText(); txt != "" {
			clipboardWrite(txt)
			p.clearSelection()
		} else {
			p.write([]byte{3})
		}

	// ---- scrolling ----
	case "scroll_line_up":
		p.scroll(1)
	case "scroll_line_down":
		p.scroll(-1)
	case "scroll_page_up":
		p.scroll(p.scr.Rows() - 1)
	case "scroll_page_down":
		p.scroll(-(p.scr.Rows() - 1))
	case "scroll_home":
		p.scrollOff = 1 << 30
		p.clampScroll()
		w.markDirty()
	case "scroll_end":
		p.scrollOff = 0
		w.markDirty()
	case "scroll_to_prompt":
		n := 1
		if len(args) > 0 {
			if v, err := strconv.Atoi(args[0]); err == nil {
				n = v
			}
		}
		w.scrollToPrompt(p, n)
	case "scroll_prompt_to_top":
		p.scrollOff = 0
		w.markDirty()
	case "scroll_prompt_to_bottom":
		p.scrollOff = 0
		w.markDirty()

	// ---- tabs ----
	case "new_tab":
		dir := p.cwd
		if len(args) > 0 {
			dir = args[0]
		}
		_ = w.newTab(dir, "")
	case "close_tab":
		w.closeTab(w.activeTab)
	case "next_tab":
		if len(w.tabs) > 1 {
			w.activeTab = (w.activeTab + 1) % len(w.tabs)
			w.relayout()
			w.markDirty()
		}
	case "previous_tab":
		if len(w.tabs) > 1 {
			w.activeTab = (w.activeTab - 1 + len(w.tabs)) % len(w.tabs)
			w.relayout()
			w.markDirty()
		}
	case "move_tab_forward":
		if w.activeTab < len(w.tabs)-1 {
			w.tabs[w.activeTab], w.tabs[w.activeTab+1] = w.tabs[w.activeTab+1], w.tabs[w.activeTab]
			w.activeTab++
			w.markDirty()
		}
	case "move_tab_backward":
		if w.activeTab > 0 {
			w.tabs[w.activeTab], w.tabs[w.activeTab-1] = w.tabs[w.activeTab-1], w.tabs[w.activeTab]
			w.activeTab--
			w.markDirty()
		}
	case "goto_tab":
		if len(args) > 0 {
			if n, err := strconv.Atoi(args[0]); err == nil && n >= 1 && n <= len(w.tabs) {
				w.activeTab = n - 1
				w.relayout()
				w.markDirty()
			}
		}
	case "set_tab_title":
		// no interactive prompt: use the first argument if given
		if len(args) > 0 {
			if t := w.tab(); t != nil {
				t.userTitle = strings.Join(args, " ")
				w.markDirty()
			}
		}

	// ---- windows (panes) ----
	case "new_window":
		w.newPane(dirOr(p, args))
	case "new_window_with_cwd":
		// same as new_window but always in the current working directory
		// (Windows Terminal's Terminal.DuplicatePaneAuto maps to this)
		w.newPane(p.cwd)
	case "close_window":
		w.closePane(p)
	case "next_window":
		w.cycleWindow(1)
	case "previous_window":
		w.cycleWindow(-1)
	case "first_window":
		w.nthWindow(0)
	case "second_window":
		w.nthWindow(1)
	case "third_window":
		w.nthWindow(2)
	case "fourth_window":
		w.nthWindow(3)
	case "fifth_window":
		w.nthWindow(4)
	case "sixth_window":
		w.nthWindow(5)
	case "seventh_window":
		w.nthWindow(6)
	case "eighth_window":
		w.nthWindow(7)
	case "ninth_window":
		w.nthWindow(8)
	case "tenth_window":
		w.nthWindow(9)
	case "nth_window":
		if len(args) > 0 {
			if n, err := strconv.Atoi(args[0]); err == nil {
				w.nthWindow(n - 1)
			}
		}
	case "neighboring_window":
		if len(args) > 0 {
			w.neighboringWindow(args[0])
		}
	case "move_window":
		if len(args) > 0 {
			w.moveWindow(args[0])
		}
	case "move_window_forward":
		w.moveWindow("right")
	case "move_window_backward":
		w.moveWindow("left")
	case "move_window_to_top":
		w.moveWindow("top")
	case "toggle_zoomed_window", "toggle_zoom":
		if t := w.tab(); t != nil {
			t.zoomed = !t.zoomed
			w.relayout()
			w.markDirty()
		}

	// ---- layouts ----
	case "next_layout":
		if t := w.tab(); t != nil {
			t.nextLayout()
			w.relayout()
			w.markDirty()
		}
	case "goto_layout":
		if t := w.tab(); t != nil && len(args) > 0 {
			t.gotoLayout(args[0])
			w.relayout()
			w.markDirty()
		}
	case "layout_action":
		w.layoutAction(args)

	// ---- OS windows ----
	case "new_os_window":
		dir := dirOr(p, args)
		_, _ = newOSWindow(w.app, dir, "")
	case "close_os_window":
		w.onClose()
	case "toggle_fullscreen":
		w.toggleFullscreen()
	case "toggle_maximized":
		if zoomed, _, _ := pIsZoomed.Call(w.hwnd); zoomed != 0 {
			pShowWindow.Call(w.hwnd, 9) // SW_RESTORE
		} else {
			pShowWindow.Call(w.hwnd, 3) // SW_MAXIMIZE
		}
	case "toggle_window_decorations":
		// no-op placeholder
	case "minimize_os_window":
		pShowWindow.Call(w.hwnd, 6)

	// ---- fonts ----
	case "change_font_size":
		w.changeFontSize(args)

	// ---- misc ----
	case "clear_terminal":
		mode := "scroll"
		if len(args) > 0 {
			mode = args[0]
		}
		switch mode {
		case "reset", "reset_and_clear":
			p.scr.Reset()
			p.writeString("\x1b[2J\x1b[H")
		case "scroll":
			p.writeString("\x1b[H\x1b[2J\x1b[3J")
		case "scrollback":
			p.writeString("\x1b[3J")
		case "all":
			p.scr.Reset()
			p.writeString("\x1b[H\x1b[2J\x1b[3J")
		}
		w.markDirty()
	case "set_background_opacity":
		if len(args) > 0 {
			v := args[0]
			if strings.HasPrefix(v, "+") || strings.HasPrefix(v, "-") {
				if d, err := strconv.ParseFloat(v, 64); err == nil {
					o := w.app.cfg.BackgroundOpacity + d
					if o < 0.1 {
						o = 0.1
					}
					if o > 1 {
						o = 1
					}
					w.app.cfg.BackgroundOpacity = o
				}
			} else if d, err := strconv.ParseFloat(v, 64); err == nil {
				if d < 0.1 {
					d = 0.1
				}
				if d > 1 {
					d = 1
				}
				w.app.cfg.BackgroundOpacity = d
			}
		}
		w.markDirty()
	case "pass_selection_to_program", "open_url_with_hints":
		if txt := strings.TrimSpace(p.selectionText()); txt != "" {
			shellOpen(txt)
		}
	case "show_scrollback", "show_last_command_output", "search_scrollback":
		// no pager: copy the scrollback text to the clipboard instead
		var sb strings.Builder
		total := p.scr.TotalLines()
		for i := 0; i < total; i++ {
			ln := p.scr.Line(i)
			for _, c := range ln.Cells {
				if c.Width == 0 {
					continue
				}
				if c.Rune == 0 {
					sb.WriteByte(' ')
				} else {
					sb.WriteRune(c.Rune)
				}
			}
			sb.WriteByte('\n')
		}
		clipboardWrite(sb.String())
	case "send_text":
		if len(args) >= 2 {
			txt := unescapeText(strings.Join(args[1:], " "))
			w.pasteText(p, txt)
		}
	case "combine":
		for i := 0; i < len(args); i++ {
			if args[i] == ":" {
				continue
			}
			name := args[i]
			var a []string
			for i+1 < len(args) && args[i+1] != ":" {
				a = append(a, args[i+1])
				i++
			}
			w.executeAction(p, name, a)
		}
	case "noop", "no_op", "discard_events", "ignore":
		// nothing
	case "debug_config", "load_config_file", "edit_config_file", "show_kitty_doc", "command_palette", "kitty_shell", "unicode_input":
		// not applicable in the Windows build
	case "start_resizing_window":
		// resizing is handled by the window manager
	case "focus_visible_window", "swap_with_window":
		// overlay UI not implemented
	default:
		// unknown action: ignore silently
	}
}

func dirOr(p *Pane, args []string) string {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return args[0]
	}
	if p != nil {
		return p.cwd
	}
	return ""
}

func unescapeText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'e':
				b.WriteByte(0x1b)
			case 'x':
				if i+2 < len(s) {
					if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
						b.WriteByte(byte(v))
						i += 2
						continue
					}
				}
				b.WriteByte('x')
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// closeTab closes tab i, closing its panes.
func (w *OSWindow) closeTab(i int) {
	if i < 0 || i >= len(w.tabs) {
		return
	}
	t := w.tabs[i]
	if len(w.tabs) == 1 {
		// Closing the last tab closes the window; let onClose() do the
		// confirmation first so a cancelled close leaves a working window.
		w.onClose()
		return
	}
	for _, p := range t.wins {
		p.close()
	}
	w.tabs = append(w.tabs[:i], w.tabs[i+1:]...)
	if len(w.tabs) == 0 {
		return
	}
	if w.activeTab >= len(w.tabs) {
		w.activeTab = len(w.tabs) - 1
	}
	w.relayout()
	w.markDirty()
}

// newPane splits the active tab with a new pane.
func (w *OSWindow) newPane(dir string) {
	t := w.tab()
	if t == nil {
		return
	}
	cw, ch, _ := w.ren.CellSize()
	cols := max(w.clientW/max(cw, 1)/2, 10)
	rows := max(w.clientH/max(ch, 1)/2, 4)
	p, err := w.app.newPane(cols, rows, dir, w.winID)
	if err != nil {
		return
	}
	p.parentTab = t
	p.win.Store(w)
	t.wins = append(t.wins, p)
	t.active = len(t.wins) - 1
	t.zoomed = false
	w.relayout()
	w.markDirty()
}

func (w *OSWindow) closePane(p *Pane) {
	p.close()
	for ti, t := range w.tabs {
		for i, wp := range t.wins {
			if wp != p {
				continue
			}
			t.wins = append(t.wins[:i], t.wins[i+1:]...)
			if t.active >= len(t.wins) {
				t.active = len(t.wins) - 1
			}
			if len(t.wins) == 0 {
				w.closeTab(ti)
				return
			}
			w.relayout()
			w.markDirty()
			return
		}
	}
}

func (w *OSWindow) cycleWindow(delta int) {
	t := w.tab()
	if t == nil || len(t.wins) < 2 {
		return
	}
	t.active = (t.active + delta + len(t.wins)) % len(t.wins)
	w.relayout()
	w.markDirty()
}

func (w *OSWindow) nthWindow(idx int) {
	t := w.tab()
	if t == nil || idx < 0 || idx >= len(t.wins) {
		return
	}
	t.active = idx
	t.zoomed = false
	w.relayout()
	w.markDirty()
}

func (w *OSWindow) neighboringWindow(dir string) {
	t := w.tab()
	if t == nil || len(t.wins) < 2 {
		return
	}
	// choose the pane whose center is nearest in the requested direction
	rects := w.computeLayout()
	cur, ok := rects[t.wins[t.active].id]
	if !ok {
		return
	}
	cx, cy := cur.X+cur.W/2, cur.Y+cur.H/2
	best := -1
	bestDist := 1 << 30
	for i, p := range t.wins {
		if i == t.active {
			continue
		}
		r, ok := rects[p.id]
		if !ok {
			continue
		}
		px, py := r.X+r.W/2, r.Y+r.H/2
		dx, dy := px-cx, py-cy
		var dist int
		switch dir {
		case "left":
			if dx >= 0 {
				continue
			}
			dist = -dx + abs(dy)
		case "right":
			if dx <= 0 {
				continue
			}
			dist = dx + abs(dy)
		case "up":
			if dy >= 0 {
				continue
			}
			dist = -dy + abs(dx)
		case "down":
			if dy <= 0 {
				continue
			}
			dist = dy + abs(dx)
		default:
			continue
		}
		if dist < bestDist {
			bestDist = dist
			best = i
		}
	}
	if best >= 0 {
		t.active = best
		w.markDirty()
	}
}

func (w *OSWindow) moveWindow(dir string) {
	t := w.tab()
	if t == nil || len(t.wins) < 2 {
		return
	}
	i := t.active
	j := i
	switch dir {
	case "left", "up", "backward":
		j = i - 1
	case "right", "down", "forward":
		j = i + 1
	case "top", "first":
		j = 0
	case "bottom", "last":
		j = len(t.wins) - 1
	}
	if j < 0 || j >= len(t.wins) || j == i {
		return
	}
	w.tabs[w.activeTab].wins[i], w.tabs[w.activeTab].wins[j] = w.tabs[w.activeTab].wins[j], w.tabs[w.activeTab].wins[i]
	t.active = j
	w.relayout()
	w.markDirty()
}

func (w *OSWindow) layoutAction(args []string) {
	t := w.tab()
	if t == nil || len(args) == 0 {
		return
	}
	switch args[0] {
	case "increase_num_full_size_windows":
		t.fullSize++
	case "decrease_num_full_size_windows":
		if t.fullSize > 0 {
			t.fullSize--
		}
	case "mirror":
		if len(args) > 1 {
			t.mirrored = args[1] == "true"
		} else {
			t.mirrored = !t.mirrored
		}
	case "bias":
		if len(args) > 1 {
			if v, err := strconv.Atoi(args[1]); err == nil {
				t.bias = v
			}
		}
	case "equalize":
		t.bias = 50
		w.relayout()
	case "rotate", "maximize", "move_to_screen_edge":
		// splits-only actions
	}
	w.relayout()
	w.markDirty()
}

func (w *OSWindow) changeFontSize(args []string) {
	if len(args) == 0 {
		return
	}
	delta := 0.0
	if len(args) > 1 {
		if v, err := strconv.ParseFloat(args[len(args)-1], 64); err == nil {
			delta = v
		}
	}
	app := w.app
	if delta == 0 {
		app.fontSize = app.cfg.FontSize
	} else {
		app.fontSize += delta
		if app.fontSize < 4 {
			app.fontSize = 4
		}
		if app.fontSize > 64 {
			app.fontSize = 64
		}
	}
	for _, ow := range app.windows {
		_ = ow.applyFont()
		ow.relayout()
		ow.markDirty()
	}
}

// toggleFullscreen switches between a normal window and a borderless window
// covering the whole monitor.
func (w *OSWindow) toggleFullscreen() {
	const (
		gwlStyle    = ^uintptr(15) // GWL_STYLE
		wsPopup     = 0x80000000
		wsVisible   = 0x10000000
		swpNoZOrder = 0x0004
		swpFrameChg = 0x0020
	)
	if !w.fullscreen {
		var rc rect
		pGetWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&rc)))
		w.savedRect = rc
		w.savedStyle, _, _ = pGetWindowLongPtrW.Call(w.hwnd, gwlStyle)
		style := uint32(wsPopup | wsVisible)
		pSetWindowLongPtrW.Call(w.hwnd, gwlStyle, uintptr(style))
		sw, _, _ := pGetSystemMetrics.Call(0) // SM_CXSCREEN
		sh, _, _ := pGetSystemMetrics.Call(1)
		pSetWindowPos.Call(w.hwnd, 0, 0, 0, sw, sh, swpNoZOrder|swpFrameChg)
		w.fullscreen = true
	} else {
		pSetWindowLongPtrW.Call(w.hwnd, gwlStyle, w.savedStyle)
		rc := w.savedRect
		pSetWindowPos.Call(w.hwnd, 0, uintptr(rc.left), uintptr(rc.top),
			uintptr(rc.right-rc.left), uintptr(rc.bottom-rc.top), swpNoZOrder|swpFrameChg)
		w.fullscreen = false
	}
	w.updateClientSize()
	w.relayout()
	w.markDirty()
}

// scrollToPrompt jumps between shell integration prompt marks (OSC 133;A).
func (w *OSWindow) scrollToPrompt(p *Pane, n int) {
	total := p.scr.TotalLines()
	rows := p.scr.Rows()
	cur := p.visibleTop()
	if cur < 0 {
		cur = 0
	}
	step := 1
	if n < 0 {
		step = -1
		n = -n
	}
	found := cur
	for k := 0; k < n; k++ {
		l := found
		for {
			l += step
			if l < 0 || l >= total {
				break
			}
			ln := p.scr.Line(l)
			if ln.Prompt == 1 { // PromptStart
				found = l
				break
			}
		}
	}
	// scroll so that `found` is the top visible line
	p.scrollOff = (total - rows) - found
	p.clampScroll()
	w.markDirty()
}
