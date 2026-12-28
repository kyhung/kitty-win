package ui

import (
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"kittywin/internal/config"
	"kittywin/internal/render"
	"kittywin/internal/term"
)

type rgbc struct{ r, g, b uint8 }

func (c rgbc) render() render.Color         { return render.Color{R: c.r, G: c.g, B: c.b, A: 255} }
func (c rgbc) renderA(a uint8) render.Color { return render.Color{R: c.r, G: c.g, B: c.b, A: a} }

func configColor(c config.Color) rgbc { return rgbc{c.R, c.G, c.B} }

func toRGB(c term.Color, pal *term.Palette, fallback rgbc) rgbc {
	switch c.Kind {
	case term.ColorIndexed:
		pc := pal.Colors[c.Idx]
		if pc.Kind == term.ColorRGB {
			return rgbc{pc.R, pc.G, pc.B}
		}
		return fallback
	case term.ColorRGB:
		return rgbc{c.R, c.G, c.B}
	default:
		return fallback
	}
}

func mixRGB(a, b rgbc, t float32) rgbc {
	return rgbc{
		uint8(float32(a.r)*(1-t) + float32(b.r)*t),
		uint8(float32(a.g)*(1-t) + float32(b.g)*t),
		uint8(float32(a.b)*(1-t) + float32(b.b)*t),
	}
}

// resolveCellColors computes the final foreground and background for a cell.
func resolveCellColors(a term.Attr, pal *term.Palette) (fg, bg rgbc) {
	fg = toRGB(a.FG, pal, rgbc{pal.FG.R, pal.FG.G, pal.FG.B})
	bg = toRGB(a.BG, pal, rgbc{pal.BG.R, pal.BG.G, pal.BG.B})
	if a.Reverse {
		fg, bg = bg, fg
	}
	if a.Dim {
		fg = mixRGB(bg, fg, 0.4)
	}
	if a.Invisible {
		fg = bg
	}
	return fg, bg
}

// draw renders the whole window.
func (w *OSWindow) draw() {
	if w.ren == nil || w.clientW <= 0 || w.clientH <= 0 {
		return
	}
	cfg := w.app.cfg
	bg := configColor(cfg.Background)
	w.ren.Begin(w.clientW, w.clientH)
	w.ren.Clear(bg.render())

	if len(w.tabs) == 0 {
		w.ren.End()
		return
	}
	// geometry
	rects := w.computeLayout()
	w.paneRects = rects

	tPhase := time.Now()
	// draw tab bar
	w.drawTabBar(bg)

	t := w.tab()
	if t != nil {
		// panes of the active tab
		for _, p := range t.wins {
			r, ok := rects[p.id]
			if !ok {
				continue
			}
			w.drawPane(p, r)
			active := p == t.activePane()
			if len(t.wins) > 1 || cfg.SingleWindowBorder {
				w.drawBorder(p, r, active)
			}
		}
	}
	w.buildTime += time.Since(tPhase)
	tPhase = time.Now()
	w.ren.End()
	w.swapTime += time.Since(tPhase)
}

func (w *OSWindow) drawBorder(p *Pane, r paneRect, active bool) {
	cfg := w.app.cfg
	bw := cfg.WindowBorderWidth
	if bw <= 0 {
		return
	}
	col := configColor(cfg.InactiveBorderColor)
	if active {
		col = configColor(cfg.ActiveBorderColor)
	}
	// 1px border around the pane
	w.ren.Rect(float32(r.X), float32(r.Y), float32(r.W), 1, col.render())
	w.ren.Rect(float32(r.X), float32(r.Y+r.H-1), float32(r.W), 1, col.render())
	w.ren.Rect(float32(r.X), float32(r.Y), 1, float32(r.H), col.render())
	w.ren.Rect(float32(r.X+r.W-1), float32(r.Y), 1, float32(r.H), col.render())
}

// drawTabBar draws the row of tabs.
func (w *OSWindow) drawTabBar(windowBG rgbc) {
	cfg := w.app.cfg
	cw, ch, _ := w.ren.CellSize()
	if cfg.TabBarStyle == "hidden" || len(w.tabs) < cfg.TabBarMinTabs || len(w.tabs) <= 1 {
		return
	}
	barH := ch + 8
	y := 0
	if cfg.TabBarEdge != "top" && cfg.TabBarEdge != "left" && cfg.TabBarEdge != "right" {
		y = w.clientH - barH
	}
	barBG := configColor(cfg.Background)
	if cfg.TabBarBackground.R != 0 || cfg.TabBarBackground.G != 0 || cfg.TabBarBackground.B != 0 {
		barBG = configColor(cfg.TabBarBackground)
	} else {
		barBG = mixRGB(windowBG, rgbc{255, 255, 255}, 0.06)
	}
	w.ren.Rect(0, float32(y), float32(w.clientW), float32(barH), barBG.render())

	n := len(w.tabs)
	tabW := w.clientW / n
	if tabW > cw*28 {
		tabW = cw * 28
	}
	for i, t := range w.tabs {
		x := i * tabW
		active := i == w.activeTab
		fg := configColor(cfg.InactiveTabForeground)
		bgc := configColor(cfg.InactiveTabBackground)
		if active {
			fg = configColor(cfg.ActiveTabForeground)
			bgc = configColor(cfg.ActiveTabBackground)
		}
		w.ren.Rect(float32(x), float32(y), float32(tabW), float32(barH), bgc.render())
		// title text, truncated
		title := t.title()
		maxChars := (tabW - 12) / cw
		if maxChars < 1 {
			maxChars = 1
		}
		runes := []rune(title)
		if len(runes) > maxChars {
			runes = runes[:maxChars]
		}
		tx := float32(x + 6)
		ty := float32(y + 4)
		for _, r := range runes {
			adv := w.ren.Text(tx, ty, r, active, false, fg.render())
			tx += adv
			if tx > float32(x+tabW-4) {
				break
			}
		}
		// active tab underline
		if active {
			w.ren.Rect(float32(x), float32(y+barH-2), float32(tabW), 2, configColor(cfg.ActiveBorderColor).render())
		}
	}
}

// drawPane draws one terminal pane inside r.
func (w *OSWindow) drawPane(p *Pane, r paneRect) {
	cw, ch, _ := w.ren.CellSize()
	if cw <= 0 || ch <= 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	cols := r.W / cw
	rows := r.H / ch
	scr := p.scr
	pal := scr.Palette()
	cfg := w.app.cfg

	// background fill of the pane
	paneBG := rgbc{pal.BG.R, pal.BG.G, pal.BG.B}
	w.ren.Rect(float32(r.X), float32(r.Y), float32(r.W), float32(r.H), paneBG.render())

	// visual bell flash
	if time.Now().Before(p.bellUntil) {
		w.ren.Rect(float32(r.X), float32(r.Y), float32(r.W), float32(r.H), rgbc{255, 255, 255}.renderA(40))
	}

	selFG := configColor(cfg.SelectionForeground)
	selBG := configColor(cfg.SelectionBackground)
	selActive := p.sel.active
	var selL1, selC1, selL2, selC2 int
	if selActive {
		selL1, selC1, selL2, selC2 = p.sel.ordered()
	}

	topLine := p.visibleTop()
	baseY := r.Y
	type run struct {
		x     float32
		w     float32
		color rgbc
	}
	var runStart int
	var runColor rgbc
	runActive := false
	flushRun := func(row int, endCol int) {
		if !runActive {
			return
		}
		if endCol > runStart {
			w.ren.Rect(float32(r.X+runStart*cw), float32(baseY+row*ch), float32((endCol-runStart)*cw), float32(ch), runColor.render())
		}
		runActive = false
	}
	// flushForCell draws the pending background run up to and including col, so
	// that a solid foreground element (box-drawing line, underline, strike)
	// appended afterwards is not painted over by the deferred background quad.
	// The run itself stays active and continues from col+1.
	flushForCell := func(row, col int) {
		if !runActive || col < runStart {
			return
		}
		w.ren.Rect(float32(r.X+runStart*cw), float32(baseY+row*ch), float32((col+1-runStart)*cw), float32(ch), runColor.render())
		runStart = col + 1
	}

	for row := 0; row < rows; row++ {
		lineIdx := topLine + row
		var ln *term.Line
		if lineIdx >= 0 && lineIdx < scr.TotalLines() {
			ln = scr.Line(lineIdx)
		}
		y := float32(baseY + row*ch)
		runActive = false
		runStart = 0
		for col := 0; col < cols; col++ {
			var cell term.Cell
			if ln != nil && col < len(ln.Cells) {
				cell = ln.Cells[col]
			}
			fg, bg := resolveCellColors(cell.Attr, &pal)
			if selActive && lineIdx >= selL1 && lineIdx <= selL2 {
				if (lineIdx > selL1 || col >= selC1) && (lineIdx < selL2 || col <= selC2) {
					bg = selBG
					fg = selFG
				}
			}
			// background run merging
			if !runActive || bg != runColor {
				flushRun(row, col)
				runStart = col
				runColor = bg
				runActive = true
			}
			// glyph (U+10EEEE is a graphics placeholder, never drawn)
			if cell.Rune != 0 && cell.Rune != ' ' && cell.Width != 0 && cell.Rune != 0x10EEEE {
				x := float32(r.X + col*cw)
				// box-drawing and block characters are drawn as rectangles so
				// lines join across cells whatever the line height is
				if isBoxRune(cell.Rune) {
					flushForCell(row, col)
					if w.ren.BoxRune(cell.Rune, x, y, float32(cw), float32(ch), fg.render()) {
						goto afterGlyph
					}
				}
				adv := w.ren.Text(x, y, cell.Rune, cell.Attr.Bold, cell.Attr.Italic, fg.render())
				_ = adv
				// combining marks
				if len(cell.Combining) > 0 {
					for _, cr := range cell.Combining {
						w.ren.Text(x, y, cr, cell.Attr.Bold, cell.Attr.Italic, fg.render())
					}
				}
			}
		afterGlyph:
			// underline / strike
			x := float32(r.X + col*cw)
			if cell.Attr.Underline != term.UnderlineNone && cell.Width != 0 {
				flushForCell(row, col)
				ue := fg
				if !cell.Attr.UnderlineColor.IsDefault() {
					ue = toRGB(cell.Attr.UnderlineColor, &pal, fg)
				}
				uy := y + float32(ch) - 2
				if cell.Attr.Underline == term.UnderlineDouble {
					w.ren.Rect(x, uy-2, float32(cw), 1, ue.render())
					w.ren.Rect(x, uy, float32(cw), 1, ue.render())
				} else {
					w.ren.Rect(x, uy, float32(cw), 1, ue.render())
				}
			}
			if cell.Attr.Strike && cell.Width != 0 {
				flushForCell(row, col)
				w.ren.Rect(x, y+float32(ch)/2, float32(cw), 1, fg.render())
			}
		}
		flushRun(row, cols)
	}

	// kitty graphics protocol: unicode placeholder cells (U+10EEEE) carry the
	// image id in their foreground colour; the image is drawn across the
	// bounding box of all such cells for that id.
	ph := map[uint32]*phBox{}
	var lastID uint32
	for row := 0; row < rows; row++ {
		lastID = 0
		lineIdx := topLine + row
		if lineIdx < 0 || lineIdx >= scr.TotalLines() {
			continue
		}
		ln := scr.Line(lineIdx)
		for col := 0; col < cols && col < len(ln.Cells); col++ {
			c := ln.Cells[col]
			if c.Rune != 0x10EEEE {
				lastID = 0
				continue
			}
			id := placeholderImageID(c.Attr.FG)
			// The most significant byte of the image id is carried by the
			// third combining mark (row and column are the first two). Cells
			// without it inherit the value from the placeholder to the left
			// (kitty's unicode placeholder inheritance rules).
			if len(c.Combining) >= 3 {
				if v := term.PlaceholderDiacriticValue(c.Combining[2]); v >= 0 {
					id |= uint32(v) << 24
				} else if lastID != 0 && (lastID&0xFFFFFF) == id&0xFFFFFF {
					id |= lastID & 0xFF000000
				}
			} else if lastID != 0 && (lastID&0xFFFFFF) == id&0xFFFFFF {
				id |= lastID & 0xFF000000
			}
			lastID = id
			if id == 0 {
				continue
			}
			b := ph[id]
			if b == nil {
				b = &phBox{minC: col, maxC: col, minR: row, maxR: row}
				ph[id] = b
			}
			if col < b.minC {
				b.minC = col
			}
			if col > b.maxC {
				b.maxC = col
			}
			if row < b.minR {
				b.minR = row
			}
			if row > b.maxR {
				b.maxR = row
			}
		}
	}
	if len(ph) > 0 {
		for _, img := range scr.Images() {
			b := ph[img.ID]
			if b == nil {
				continue
			}
			x := float32(r.X + b.minC*cw)
			y := float32(baseY + b.minR*ch)
			w.ren.DrawImage(img.ID, img.Seq, img.Pix, img.W, img.H, x, y,
				float32((b.maxC-b.minC+1)*cw), float32((b.maxR-b.minR+1)*ch),
				[4]int32{int32(r.X), int32(r.Y), int32(r.W), int32(r.H)})
		}
	}

	// kitty graphics protocol images placed on the screen
	if imgs := scr.Images(); len(imgs) > 0 {
		for _, img := range imgs {
			if img.Placeholder {
				continue // positioned by its U+10EEEE cells above
			}
			for _, pl := range img.Placements {
				vrow := pl.Row + p.scrollOff
				dw := float32(pl.Cols * cw)
				dh := float32(pl.Rows * ch)
				if pl.Cols <= 0 || pl.Rows <= 0 {
					dw, dh = float32(img.W), float32(img.H)
					pl.Cols = (img.W + cw - 1) / cw
					pl.Rows = (img.H + ch - 1) / ch
					if pl.Cols < 1 {
						pl.Cols = 1
					}
					if pl.Rows < 1 {
						pl.Rows = 1
					}
				}
				x := float32(r.X+pl.Col*cw) + float32(pl.XPx)
				y := float32(baseY+vrow*ch) + float32(pl.YPx)
				w.ren.DrawImage(img.ID, img.Seq, img.Pix, img.W, img.H, x, y, dw, dh,
					[4]int32{int32(r.X), int32(r.Y), int32(r.W), int32(r.H)})
			}
		}
	}

	// cursor
	if p == w.tab().activePane() && scr.CursorVisible() && !p.dead.Load() {
		cx, cy := scr.Cursor()
		shape, blink := scr.CursorShape()
		blinkOn := true
		if blink && !w.blinkOn {
			blinkOn = false
		}
		if cx >= 0 && cx < cols && cy >= 0 && cy < rows && p.scrollOff == 0 && blinkOn {
			x := float32(r.X + cx*cw)
			y := float32(baseY + cy*ch)
			cur := rgbc{pal.Cursor.R, pal.Cursor.G, pal.Cursor.B}
			if cur.r == 0 && cur.g == 0 && cur.b == 0 {
				cur = rgbc{pal.FG.R, pal.FG.G, pal.FG.B}
			}
			if !w.focused {
				// hollow block when unfocused
				w.ren.Rect(x, y, float32(cw), 1, cur.render())
				w.ren.Rect(x, y+float32(ch)-1, float32(cw), 1, cur.render())
				w.ren.Rect(x, y, 1, float32(ch), cur.render())
				w.ren.Rect(x+float32(cw)-1, y, 1, float32(ch), cur.render())
			} else {
				switch shape {
				case 1: // beam
					t := int(cfg.CursorBeamThickness)
					if t < 1 {
						t = 2
					}
					w.ren.Rect(x, y, float32(t), float32(ch), cur.render())
				case 2: // underline
					t := int(cfg.CursorUnderlineThickness)
					if t < 1 {
						t = 2
					}
					w.ren.Rect(x, y+float32(ch)-float32(t), float32(cw), float32(t), cur.render())
				default: // block
					w.ren.Rect(x, y, float32(cw), float32(ch), cur.render())
					// redraw the glyph under the cursor in cursor_text_color
					if idx := topLine + cy; idx >= 0 && idx < scr.TotalLines() {
						ln := scr.Line(idx)
						if cx < len(ln.Cells) {
							cell := ln.Cells[cx]
							if cell.Rune != 0 && cell.Rune != ' ' && cell.Width != 0 {
								ctc := configColor(cfg.CursorTextColor)
								if !w.ren.BoxRune(cell.Rune, x, y, float32(cw), float32(ch), ctc.render()) {
									w.ren.Text(x, y, cell.Rune, cell.Attr.Bold, cell.Attr.Italic, ctc.render())
								}
							}
						}
					}
				}
			}
		}
	}

	// scrollbar
	if p.scrollOff > 0 || cfg.Scrollbar == "always" {
		w.drawScrollbar(p, r)
	}
}

// isBoxRune reports whether the rune is drawn geometrically (box drawing or
// block elements) by the renderer rather than with a font glyph.
func isBoxRune(r rune) bool { return r >= 0x2500 && r <= 0x259F }

// phBox is the bounding box (in pane-local cells) of the placeholder cells of
// one image.
type phBox struct{ minC, maxC, minR, maxR int }

// placeholderImageID extracts the image id encoded in a placeholder cell's
// foreground colour (24-bit colour for truecolor ids, palette index otherwise).
func placeholderImageID(c term.Color) uint32 {
	switch c.Kind {
	case term.ColorRGB:
		return uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
	case term.ColorIndexed:
		return uint32(c.Idx)
	}
	return 0
}

func (w *OSWindow) drawScrollbar(p *Pane, r paneRect) {
	cols := p.scr.Cols()
	if cols <= 0 {
		return
	}
	total := p.scr.TotalLines()
	rows := p.scr.Rows()
	if total <= rows {
		return
	}
	cw, _, _ := w.ren.CellSize()
	sbw := w.app.cfg.ScrollbarWidth * float64(cw)
	if sbw < 3 {
		sbw = 3
	}
	x := float32(r.X+r.W) - float32(sbw) - 2
	y := float32(r.Y) + 2
	h := float32(r.H) - 4
	// track
	w.ren.Rect(x, y, float32(sbw), h, rgbc{128, 128, 128}.renderA(60))
	// handle
	view := float32(rows) / float32(total)
	handleH := h * view
	if handleH < 12 {
		handleH = 12
	}
	if handleH > h {
		handleH = h
	}
	pos := float32(total-rows-p.scrollOff) / float32(total-rows)
	hy := y + (h-handleH)*pos
	w.ren.Rect(x, hy, float32(sbw), handleH, rgbc{200, 200, 200}.renderA(170))
}

// updateTitle sets the OS window title from the active pane.
func (w *OSWindow) updateTitle() {
	t := w.tab()
	title := AppName
	if ut := w.app.userTitle; ut != "" {
		// -T/--title wins over the console title ConPTY publishes at startup
		title = ut + " — " + AppName
		if tp, err := windows.UTF16PtrFromString(title); err == nil {
			pSetWindowTextW.Call(w.hwnd, uintptr(unsafe.Pointer(tp)))
			runtime.KeepAlive(tp)
		}
		return
	}
	if t != nil {
		if p := t.activePane(); p != nil {
			if s := p.scr.Title(); s != "" {
				title = s + " — " + AppName
			}
		}
	}
	if tp, err := windows.UTF16PtrFromString(title); err == nil {
		pSetWindowTextW.Call(w.hwnd, uintptr(unsafe.Pointer(tp)))
		runtime.KeepAlive(tp)
	}
}
