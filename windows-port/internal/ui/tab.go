package ui

import (
	"math"
	"strings"

	"kittywin/internal/config"
)

// LayoutKind is one of kitty's layouts.
type LayoutKind string

const (
	LayoutTall       LayoutKind = "tall"
	LayoutFat        LayoutKind = "fat"
	LayoutGrid       LayoutKind = "grid"
	LayoutVertical   LayoutKind = "vertical"
	LayoutHorizontal LayoutKind = "horizontal"
	LayoutStack      LayoutKind = "stack"
	LayoutSplits     LayoutKind = "splits"
)

var allLayouts = []LayoutKind{LayoutTall, LayoutFat, LayoutGrid, LayoutVertical, LayoutHorizontal, LayoutStack, LayoutSplits}

// Tab is a tab: an ordered list of panes arranged by a layout.
type Tab struct {
	wins      []*Pane
	active    int
	layouts   []LayoutKind
	layoutIdx int
	fullSize  int
	bias      int
	mirrored  bool
	zoomed    bool
	userTitle string
}

// initLayouts fills in the available layouts from the configuration.
func (t *Tab) initLayouts(cfg *config.Config) {
	t.layouts = nil
	// enabled_layouts accepts commas and/or whitespace as separators
	var names []string
	for _, chunk := range cfg.EnabledLayouts {
		for _, n := range strings.FieldsFunc(chunk, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
			names = append(names, n)
		}
	}
	for _, name := range names {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "*" || name == "" {
			t.layouts = append([]LayoutKind{}, allLayouts...)
			break
		}
		for _, l := range allLayouts {
			if string(l) == name {
				t.layouts = append(t.layouts, l)
			}
			if name == "splits" && l == LayoutSplits {
				// handled above
			}
		}
	}
	if len(t.layouts) == 0 {
		t.layouts = append([]LayoutKind{}, allLayouts...)
	}
	t.fullSize = 1
	t.bias = 50
}

func (t *Tab) layout() LayoutKind {
	if len(t.layouts) == 0 {
		return LayoutTall
	}
	return t.layouts[t.layoutIdx%len(t.layouts)]
}

func (t *Tab) activePane() *Pane {
	if t.zoomed {
		// zoom shows only the active pane
	}
	if t.active < 0 || t.active >= len(t.wins) {
		if len(t.wins) == 0 {
			return nil
		}
		t.active = 0
	}
	return t.wins[t.active]
}

func (t *Tab) nextLayout() {
	if len(t.layouts) == 0 {
		return
	}
	t.layoutIdx = (t.layoutIdx + 1) % len(t.layouts)
}

func (t *Tab) gotoLayout(name string) {
	for i, l := range t.layouts {
		if string(l) == name {
			t.layoutIdx = i
			return
		}
	}
}

// title returns the tab's display title.
func (t *Tab) title() string {
	if t.userTitle != "" {
		return t.userTitle
	}
	if p := t.activePane(); p != nil {
		if s := p.scr.Title(); s != "" {
			return s
		}
		if p.cwd != "" {
			return p.cwd
		}
	}
	return "kitty"
}

// cellSize returns the glyph cell size, falling back to a default when the
// renderer has not been initialised (headless unit tests, startup).
func (w *OSWindow) cellSize() (cw, ch int) {
	if w.ren != nil {
		c, h, _ := w.ren.CellSize()
		return c, h
	}
	return 8, 16
}

// paneRect is a pane's pixel rectangle.
type paneRect struct{ X, Y, W, H int }

// computeLayout computes the pixel rectangles for all panes of the active tab,
// and records the tab bar / content geometry on the window.
func (w *OSWindow) computeLayout() map[int]paneRect {
	out := map[int]paneRect{}
	cfg := w.app.cfg
	cw, ch := w.cellSize()
	if cw <= 0 {
		cw = 8
	}
	if ch <= 0 {
		ch = 16
	}
	t := w.tab()
	if t == nil {
		return out
	}
	W, H := w.clientW, w.clientH

	// tab bar
	showTabBar := len(w.tabs) >= cfg.TabBarMinTabs && cfg.TabBarStyle != "hidden" && len(w.tabs) > 1
	tabBarH := 0
	if showTabBar {
		tabBarH = ch + 8
	}

	// padding and margins: css order top right bottom left (already px)
	pad := cfg.WindowPaddingWidth
	mar := cfg.WindowMarginWidth

	x0 := mar[3] + pad[3]
	x1 := W - mar[1] - pad[1]
	y0 := mar[0] + pad[0]
	y1 := H - mar[2] - pad[2]
	edge := cfg.TabBarEdge
	if edge != "top" && edge != "left" && edge != "right" {
		edge = "bottom"
	}
	switch edge {
	case "top":
		y0 += tabBarH
	case "bottom":
		y1 -= tabBarH
	}
	if x1 < x0 {
		x1 = x0
	}
	if y1 < y0 {
		y1 = y0
	}
	area := paneRect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}

	// gap between panes (window_border_width + one cell margin)
	gap := 1
	if cfg.WindowBorderWidth > 0.5 {
		gap = 2
	}

	if t.zoomed || len(t.wins) == 1 || t.layout() == LayoutStack {
		if len(t.wins) > 0 {
			p := t.activePane()
			if p != nil {
				out[p.id] = area
			}
		}
		return out
	}

	n := len(t.wins)
	kind := t.layout()
	rects := make([]paneRect, n)

	splitH := func(r paneRect, i, count int) paneRect {
		// i-th of count columns
		x0 := r.X + i*r.W/count
		x1 := r.X + (i+1)*r.W/count
		return paneRect{X: x0, Y: r.Y, W: x1 - x0, H: r.H}
	}
	splitV := func(r paneRect, i, count int) paneRect {
		y0 := r.Y + i*r.H/count
		y1 := r.Y + (i+1)*r.H/count
		return paneRect{X: r.X, Y: y0, W: r.W, H: y1 - y0}
	}

	switch kind {
	case LayoutHorizontal:
		for i := range rects {
			rects[i] = splitH(area, i, n)
		}
	case LayoutVertical:
		for i := range rects {
			rects[i] = splitV(area, i, n)
		}
	case LayoutGrid:
		cols := int(math.Ceil(math.Sqrt(float64(n))))
		rows := int(math.Ceil(float64(n) / float64(cols)))
		for i := range rects {
			row := i / cols
			col := i % cols
			// number of windows in this row
			inRow := n - row*cols
			if inRow > cols {
				inRow = cols
			}
			r := splitV(area, row, rows)
			rects[i] = splitH(r, col, inRow)
		}
	case LayoutFat:
		fs := t.fullSize
		if fs < 0 {
			fs = 0
		}
		if fs > n-1 {
			fs = n - 1
		}
		if fs < 0 {
			fs = 0
		}
		bias := t.bias
		if bias < 10 {
			bias = 10
		}
		if bias > 90 {
			bias = 90
		}
		topH := area.H * bias / 100
		if fs == 0 {
			topH = 0
		}
		rest := n - fs
		for i := 0; i < fs; i++ {
			r := paneRect{X: area.X, Y: area.Y, W: area.W, H: topH}
			rects[i] = splitH(r, i, fs)
		}
		bottom := paneRect{X: area.X, Y: area.Y + topH, W: area.W, H: area.H - topH}
		for i := 0; i < rest; i++ {
			rects[fs+i] = splitH(bottom, i, rest)
		}
	default: // LayoutTall and LayoutSplits
		fs := t.fullSize
		if fs < 0 {
			fs = 0
		}
		if fs > n-1 {
			fs = n - 1
		}
		bias := t.bias
		if bias < 10 {
			bias = 10
		}
		if bias > 90 {
			bias = 90
		}
		leftW := area.W * bias / 100
		if fs == 0 {
			leftW = 0
		}
		for i := 0; i < fs; i++ {
			r := paneRect{X: area.X, Y: area.Y, W: leftW, H: area.H}
			rects[i] = splitV(r, i, fs)
		}
		rest := n - fs
		right := paneRect{X: area.X + leftW, Y: area.Y, W: area.W - leftW, H: area.H}
		for i := 0; i < rest; i++ {
			rects[fs+i] = splitV(right, i, rest)
		}
	}
	for i, r := range rects {
		// leave a gap between panes and inset by border
		if r.W > gap*2 {
			r.X += gap / 2
			r.W -= gap
		}
		if r.H > gap*2 {
			r.Y += gap / 2
			r.H -= gap
		}
		out[t.wins[i].id] = r
	}
	return out
}
