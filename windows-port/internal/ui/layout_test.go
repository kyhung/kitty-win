//go:build windows

package ui

import (
	"strings"
	"testing"

	"kittywin/internal/config"
	"kittywin/internal/keys"
	"kittywin/internal/term"
)

func newTestWindow(t *testing.T, cfg *config.Config, panes int) (*OSWindow, []*Pane) {
	t.Helper()
	app := &App{cfg: cfg}
	w := &OSWindow{
		app:       app,
		clientW:   800,
		clientH:   600,
		paneRects: map[int]paneRect{},
	}
	tab := &Tab{layoutIdx: 0}
	tab.initLayouts(cfg)
	var ps []*Pane
	for i := 0; i < panes; i++ {
		scr := term.New(80, 24, term.Options{ScrollbackLines: 100})
		p := &Pane{id: i + 1, app: app, scr: scr, parentTab: tab}
		tab.wins = append(tab.wins, p)
		ps = append(ps, p)
	}
	w.tabs = []*Tab{tab}
	return w, ps
}

func TestWindowsPathFromCwd(t *testing.T) {
	cases := map[string]string{
		"/C:/Users/me":                   `C:\Users\me`,
		"file://host/C:/Users/me":        `C:\Users\me`,
		"kitty-shell-cwd://host/C:/work": `C:\work`,
		"C:/Users/me":                    `C:\Users\me`,
		"/home/x":                        `\home\x`,
		"":                               "",
	}
	for in, want := range cases {
		if got := windowsPathFromCwd(in); got != want {
			t.Errorf("windowsPathFromCwd(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLayoutTallTwoPanesSideBySide(t *testing.T) {
	cfg := config.Default()
	cfg.EnabledLayouts = []string{"tall"}
	cfg.WindowPaddingWidth = [4]int{}
	cfg.WindowMarginWidth = [4]int{}
	w, ps := newTestWindow(t, cfg, 2)
	rects := w.computeLayout()
	if len(rects) != 2 {
		t.Fatalf("got %d rects, want 2: %v", len(rects), rects)
	}
	a, b := rects[ps[0].id], rects[ps[1].id]
	if a.W <= 0 || b.W <= 0 || a.H <= 0 || b.H <= 0 {
		t.Fatalf("empty rect: %+v %+v", a, b)
	}
	if a.X != 0 || b.X <= a.X+a.W-2 {
		t.Fatalf("panes not side by side: %+v %+v", a, b)
	}
	if a.H != b.H {
		t.Fatalf("tall panes should share height: %+v %+v", a, b)
	}
	if a.W+b.W > w.clientW+4 {
		t.Fatalf("panes exceed window width: %d+%d > %d", a.W, b.W, w.clientW)
	}
}

func TestLayoutVerticalHorizontalGridStack(t *testing.T) {
	cases := []struct {
		layout string
		n      int
		check  func(t *testing.T, rects map[int]paneRect, ps []*Pane)
	}{
		{"vertical", 3, func(t *testing.T, r map[int]paneRect, ps []*Pane) {
			// three stacked rows: increasing Y, same X, same W
			for i := 1; i < 3; i++ {
				if r[ps[i].id].Y <= r[ps[i-1].id].Y {
					t.Fatalf("vertical layout row %d not below row %d: %+v %+v", i, i-1, r[ps[i-1].id], r[ps[i].id])
				}
				if r[ps[i].id].X != r[ps[0].id].X {
					t.Fatalf("vertical layout should share X")
				}
			}
		}},
		{"horizontal", 3, func(t *testing.T, r map[int]paneRect, ps []*Pane) {
			for i := 1; i < 3; i++ {
				if r[ps[i].id].X <= r[ps[i-1].id].X {
					t.Fatalf("horizontal layout col %d not right of %d", i, i-1)
				}
				if r[ps[i].id].Y != r[ps[0].id].Y {
					t.Fatalf("horizontal layout should share Y")
				}
			}
		}},
		{"grid", 4, func(t *testing.T, r map[int]paneRect, ps []*Pane) {
			// 2x2: pane 0 and 2 share X; pane 0 and 1 share Y
			if r[ps[0].id].X != r[ps[2].id].X {
				t.Fatalf("grid: pane 0 and 2 should share X: %+v %+v", r[ps[0].id], r[ps[2].id])
			}
			if r[ps[0].id].Y != r[ps[1].id].Y {
				t.Fatalf("grid: pane 0 and 1 should share Y: %+v %+v", r[ps[0].id], r[ps[1].id])
			}
			if r[ps[1].id].X <= r[ps[0].id].X || r[ps[2].id].Y <= r[ps[0].id].Y {
				t.Fatalf("grid: panes not ordered: %+v", r)
			}
		}},
		{"stack", 3, func(t *testing.T, r map[int]paneRect, ps []*Pane) {
			if len(r) != 1 {
				t.Fatalf("stack layout should show only the active pane, got %d rects", len(r))
			}
			if _, ok := r[ps[0].id]; !ok {
				t.Fatalf("stack layout did not give the active pane a rect: %v", r)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.layout, func(t *testing.T) {
			cfg := config.Default()
			cfg.EnabledLayouts = []string{c.layout}
			cfg.WindowPaddingWidth = [4]int{}
			cfg.WindowMarginWidth = [4]int{}
			cfg.TabBarMinTabs = 99 // keep the tab bar out of the geometry
			w, ps := newTestWindow(t, cfg, c.n)
			rects := w.computeLayout()
			c.check(t, rects, ps)
			for id, r := range rects {
				if r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 {
					t.Fatalf("invalid rect for pane %d: %+v", id, r)
				}
				if r.X+r.W > w.clientW || r.Y+r.H > w.clientH {
					t.Fatalf("pane %d escapes the window: %+v in %dx%d", id, r, w.clientW, w.clientH)
				}
			}
		})
	}
}

func TestNextLayoutCyclesAndPersists(t *testing.T) {
	cfg := config.Default()
	cfg.EnabledLayouts = []string{"tall", "fat", "grid"}
	w, _ := newTestWindow(t, cfg, 2)
	tab := w.tab()
	want := []string{"tall", "fat", "grid", "tall"}
	for i, exp := range want {
		if got := string(tab.layout()); got != exp {
			t.Fatalf("step %d: layout = %q, want %q", i, got, exp)
		}
		tab.nextLayout()
	}
}

func TestSelectionTextExtraction(t *testing.T) {
	cfg := config.Default()
	app := &App{cfg: cfg}
	scr := term.New(80, 10, term.Options{ScrollbackLines: 20})
	scr.Write([]byte("hello world\r\nsecond line\r\nthird"))
	p := &Pane{id: 1, app: app, scr: scr}

	// whole first line
	p.sel = selection{active: true, startLine: 0, startCol: 0, endLine: 0, endCol: 10, mode: 0}
	if got := p.selectionText(); got != "hello world" {
		t.Fatalf("line selection = %q, want %q", got, "hello world")
	}
	// partial selection, trailing spaces trimmed
	p.sel = selection{active: true, startLine: 0, startCol: 6, endLine: 0, endCol: 10}
	if got := p.selectionText(); got != "world" {
		t.Fatalf("partial selection = %q, want %q", got, "world")
	}
	// backwards selection (drag up-left) must normalise
	p.sel = selection{active: true, startLine: 0, startCol: 4, endLine: 0, endCol: 0}
	if got := p.selectionText(); got != "hello" {
		t.Fatalf("backwards selection = %q, want %q", got, "hello")
	}
	// multi line
	p.sel = selection{active: true, startLine: 0, startCol: 6, endLine: 1, endCol: 5}
	if got := p.selectionText(); got != "world\nsecond" {
		t.Fatalf("multi-line selection = %q, want %q", got, "world\nsecond")
	}
	// inactive selection yields nothing
	p.sel = selection{}
	if got := p.selectionText(); got != "" {
		t.Fatalf("inactive selection = %q, want empty", got)
	}
}

func TestSelectWordAndLine(t *testing.T) {
	cfg := config.Default()
	app := &App{cfg: cfg}
	scr := term.New(40, 5, term.Options{ScrollbackLines: 10})
	scr.Write([]byte("foo bar-baz qux\r\nsecond"))
	p := &Pane{id: 1, app: app, scr: scr}

	p.selectWord(0, 5) // inside "bar-baz"
	if !p.sel.active {
		t.Fatal("selectWord did not activate a selection")
	}
	got := p.selectionText()
	if got != "bar-baz" {
		t.Fatalf("selectWord = %q, want %q", got, "bar-baz")
	}

	p.selectLine(1)
	if got := strings.TrimSpace(p.selectionText()); got != "second" {
		t.Fatalf("selectLine = %q, want %q", got, "second")
	}

	p.clearSelection()
	if p.sel.active {
		t.Fatal("clearSelection left an active selection")
	}
}

func TestPaneScrollClamped(t *testing.T) {
	cfg := config.Default()
	app := &App{cfg: cfg}
	scr := term.New(40, 5, term.Options{ScrollbackLines: 5})
	for i := 0; i < 40; i++ {
		scr.Write([]byte("line\r\n"))
	}
	p := &Pane{id: 1, app: app, scr: scr}

	p.scroll(3)
	if p.scrollOff != 3 {
		t.Fatalf("scrollOff = %d, want 3", p.scrollOff)
	}
	p.scroll(1 << 30)
	maxScroll := scr.TotalLines() - scr.Rows()
	if p.scrollOff != maxScroll {
		t.Fatalf("scrollOff = %d, want clamped to %d", p.scrollOff, maxScroll)
	}
	p.scroll(-(1 << 30))
	if p.scrollOff != 0 {
		t.Fatalf("scrollOff = %d, want 0", p.scrollOff)
	}
}

func TestPasteBracketing(t *testing.T) {
	cfg := config.Default()
	app := &App{cfg: cfg}
	scr := term.New(40, 5, term.Options{})
	p := &Pane{id: 1, app: app, scr: scr}
	// a fake ptyProc that records what is written
	fp := &fakeProc{}
	p.proc = fp

	w := &OSWindow{app: app, hwnd: 0}
	w.pasteText(p, "a\nb\r\nc")
	if got := fp.written(); got != "a\rb\rc" {
		t.Fatalf("plain paste = %q, want %q", got, "a\rb\rc")
	}

	// with bracketed paste enabled the text is wrapped
	fp.reset()
	scr.Write([]byte("\x1b[?2004h"))
	if !scr.ModeBracketedPaste() {
		t.Fatal("bracketed paste mode not enabled by CSI ?2004h")
	}
	w.pasteText(p, "x\ny")
	if got := fp.written(); got != "\x1b[200~x\ry\x1b[201~" {
		t.Fatalf("bracketed paste = %q", got)
	}
}

type fakeProc struct{ buf []byte }

func (f *fakeProc) Read(b []byte) (int, error)  { return 0, nil }
func (f *fakeProc) Write(b []byte) (int, error) { f.buf = append(f.buf, b...); return len(b), nil }
func (f *fakeProc) Resize(cols, rows int) error { return nil }
func (f *fakeProc) SetCellPixels(pxw, pxh int)  {}
func (f *fakeProc) Close()                      {}
func (f *fakeProc) Terminate()                  {}
func (f *fakeProc) Pid() int                    { return 1 }
func (f *fakeProc) ExitCode() (uint32, bool)    { return 0, false }
func (f *fakeProc) written() string             { return string(f.buf) }
func (f *fakeProc) reset()                      { f.buf = nil }

// TestCtrlSpaceAndAltKeyEncoding is the regression test for the tmux prefix
// (Ctrl+Space, NUL) and Alt+<key> (ESC prefix): with Ctrl or Alt held the
// OS text must be dropped so the legacy mappings run.
func TestCtrlSpaceAndAltKeyEncoding(t *testing.T) {
	// what the UI builds for Ctrl+Space on Windows: Rune ' ' with Text " "
	k := keys.Key{Rune: ' ', Shifted: ' ', Base: ' ', Text: []rune{' '}, Mods: keys.Ctrl, Type: keys.Press}
	if !suppressTextForMods(k.Mods) {
		t.Fatal("suppressTextForMods(Ctrl) = false")
	}
	k.Text = nil // what onKeyDown does now
	if got := string(keys.Encode(k, 0)); got != "\x00" {
		t.Fatalf("Ctrl+Space legacy = %q, want NUL", got)
	}
	// through tmux's kitty keyboard protocol path (flag 1/2/4/8) it must be CSI u
	if got := string(keys.Encode(k, 1)); got != "\x1b[32;5u" && got != "\x00" {
		t.Fatalf("Ctrl+Space with disambiguate = %q", got)
	}
	if got := string(keys.Encode(k, 8)); got != "\x1b[32;5u" {
		t.Fatalf("Ctrl+Space with report-all-keys = %q, want CSI 32;5u", got)
	}

	// Ctrl+Shift+Space must not print a space either
	ks := keys.Key{Rune: ' ', Base: ' ', Mods: keys.Ctrl | keys.Shift, Type: keys.Press}
	if out := string(keys.Encode(ks, 0)); out == " " {
		t.Fatalf("Ctrl+Shift+Space legacy = %q (must not be a plain space)", out)
	}

	// Alt+a: ESC prefix, not a bare 'a'
	alt := keys.Key{Rune: 'a', Base: 'a', Text: nil, Mods: keys.Alt, Type: keys.Press}
	if got := string(keys.Encode(alt, 0)); got != "\x1ba" {
		t.Fatalf("Alt+a legacy = %q, want ESC a", got)
	}
	if !suppressTextForMods(keys.Alt) || suppressTextForMods(keys.Shift) || suppressTextForMods(0) {
		t.Fatal("suppressTextForMods logic wrong")
	}

	// plain text keys still send their text
	plain := keys.Key{Rune: 'a', Base: 'a', Text: []rune{'a'}, Type: keys.Press}
	if got := string(keys.Encode(plain, 0)); got != "a" {
		t.Fatalf("plain 'a' = %q, want a", got)
	}
	// Ctrl+letter keeps its control code
	ctrla := keys.Key{Rune: 'a', Base: 'a', Mods: keys.Ctrl, Type: keys.Press}
	if got := string(keys.Encode(ctrla, 0)); got != "\x01" {
		t.Fatalf("Ctrl+a = %q, want 0x01", got)
	}
}
