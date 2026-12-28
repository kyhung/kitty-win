package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kittywin/internal/keys"
)

func TestDefaults(t *testing.T) {
	c := Default()
	if c.FontFamily != "monospace" || c.FontSize != 11.0 {
		t.Errorf("font defaults: %q %v", c.FontFamily, c.FontSize)
	}
	if c.CursorShape != 0 || c.Cursor.Hex() != "#cccccc" || c.CursorTextColor.Hex() != "#111111" {
		t.Errorf("cursor defaults wrong: %v %s %s", c.CursorShape, c.Cursor.Hex(), c.CursorTextColor.Hex())
	}
	if c.Foreground.Hex() != "#dddddd" || c.Background.Hex() != "#000000" {
		t.Errorf("fg/bg wrong: %s %s", c.Foreground.Hex(), c.Background.Hex())
	}
	if c.SelectionForeground.Hex() != "#000000" || c.SelectionBackground.Hex() != "#fffacd" {
		t.Errorf("selection wrong")
	}
	if c.ActiveBorderColor.Hex() != "#00ff00" || c.InactiveBorderColor.Hex() != "#cccccc" {
		t.Errorf("border colors wrong")
	}
	if c.ActiveTabBackground.Hex() != "#eeeeee" || c.ActiveTabForeground.Hex() != "#000000" {
		t.Errorf("active tab colors wrong")
	}
	if c.InactiveTabBackground.Hex() != "#999999" || c.InactiveTabForeground.Hex() != "#444444" {
		t.Errorf("inactive tab colors wrong")
	}
	if c.ScrollbackLines != 2000 || c.WheelScrollMultiplier != 5.0 || c.WheelScrollMinLines != 1 {
		t.Errorf("scroll defaults wrong")
	}
	if c.Scrollbar != "scrolled" || c.ScrollbarWidth != 0.5 {
		t.Errorf("scrollbar defaults wrong")
	}
	if c.TabBarEdge != "bottom" || c.TabBarStyle != "fade" || c.TabBarAlign != "start" || c.TabBarMinTabs != 2 {
		t.Errorf("tab bar defaults wrong")
	}
	if !c.RememberWindowSize || c.InitialWindowWidth != 640 || c.InitialWindowHeight != 400 {
		t.Errorf("window defaults wrong")
	}
	if len(c.EnabledLayouts) != 1 || c.EnabledLayouts[0] != "*" {
		t.Errorf("enabled_layouts wrong: %v", c.EnabledLayouts)
	}
	if !c.EnableAudioBell || c.VisualBellDuration != 0 || c.CopyOnSelect != "no" || c.URLStyle != "curly" || !c.AllowHyperlinks {
		t.Errorf("behaviour defaults wrong")
	}
	if c.Term != "xterm-kitty" || c.KittyMod != "ctrl+shift" || c.ConfirmOSWindowClose != -1 {
		t.Errorf("misc defaults wrong")
	}
	if c.BackgroundOpacity != 1.0 || c.HideWindowDecorations != "no" {
		t.Errorf("window misc defaults wrong")
	}
	if c.CursorBlinkInterval != 0 || c.CursorStopBlinkingAfter != 15.0 ||
		c.CursorBeamThickness != 1.5 || c.CursorUnderlineThickness != 2.0 || c.LineHeight != 100 {
		t.Errorf("cursor/line defaults wrong")
	}
	if c.DisableLigatures != "never" || c.MouseHideWait != 3.0 || c.StripTrailingSpaces != "never" || c.TabTitleMaxLength != 0 {
		t.Errorf("more defaults wrong")
	}
	for i := 0; i < 256; i++ {
		if c.ColorSet[i] {
			t.Fatalf("ColorSet[%d] should be false by default", i)
		}
	}
	// 16 ANSI defaults per the spec table
	want := [16]string{"#000000", "#cc0403", "#19cb00", "#cecb00", "#0d73cc", "#cb1ed1", "#0dcdcd", "#dddddd",
		"#767676", "#f2201f", "#23fd00", "#fffd00", "#1a8fff", "#fd28ff", "#14ffff", "#ffffff"}
	for i, w := range want {
		if got := c.Colors[i].Hex(); got != w {
			t.Errorf("color%d = %s, want %s", i, got, w)
		}
	}
	// cube and greyscale
	if got := c.Colors[16].Hex(); got != "#000000" {
		t.Errorf("color16 = %s", got)
	}
	if got := c.Colors[196].Hex(); got != "#ff0000" {
		t.Errorf("color196 = %s, want #ff0000", got)
	}
	if got := c.Colors[231].Hex(); got != "#ffffff" {
		t.Errorf("color231 = %s, want #ffffff", got)
	}
	if got := c.Colors[232].Hex(); got != "#080808" {
		t.Errorf("color232 = %s, want #080808", got)
	}
	if got := c.Colors[255].Hex(); got != "#eeeeee" {
		t.Errorf("color255 = %s, want #eeeeee", got)
	}
	// default maps exist and are resolvable
	if len(c.Maps) == 0 {
		t.Fatal("default maps missing")
	}
	seq, _ := ParseKeySeq("ctrl+shift+c", "ctrl+shift")
	if action, _, ok := c.Lookup(seq); !ok || action != "copy_to_clipboard" {
		t.Errorf("Default() lookup ctrl+shift+c: %q ok=%v", action, ok)
	}
}

func TestDefaultMapsViaParse(t *testing.T) {
	c, err := Parse("", "")
	if err != nil {
		t.Fatal(err)
	}
	// ctrl+shift+c -> copy_to_clipboard
	seq, _ := ParseKeySeq("ctrl+shift+c", "ctrl+shift")
	action, _, ok := c.Lookup(seq)
	if !ok || action != "copy_to_clipboard" {
		t.Errorf("ctrl+shift+c: %q ok=%v", action, ok)
	}
	// kitty_mod+z -> scroll_to_prompt -1
	seq, _ = ParseKeySeq("kitty_mod+z", "ctrl+shift")
	action, args, ok := c.Lookup(seq)
	if !ok || action != "scroll_to_prompt" || len(args) != 1 || args[0] != "-1" {
		t.Errorf("kitty_mod+z: %q %v ok=%v", action, args, ok)
	}
	// change_font_size all +2.0
	seq, _ = ParseKeySeq("kitty_mod+equal", "ctrl+shift")
	action, args, ok = c.Lookup(seq)
	if !ok || action != "change_font_size" || len(args) != 2 || args[0] != "all" || args[1] != "+2.0" {
		t.Errorf("kitty_mod+equal: %q %v ok=%v", action, args, ok)
	}
	// multi-key sequence
	seq, _ = ParseKeySeq("kitty_mod+a>m", "ctrl+shift")
	action, args, ok = c.Lookup(seq)
	if !ok || action != "set_background_opacity" || len(args) != 1 || args[0] != "+0.1" {
		t.Errorf("kitty_mod+a>m: %q %v ok=%v", action, args, ok)
	}
	// shift+insert
	seq, _ = ParseKeySeq("shift+insert", "ctrl+shift")
	action, _, ok = c.Lookup(seq)
	if !ok || action != "paste_from_selection" {
		t.Errorf("shift+insert: %q ok=%v", action, ok)
	}
	// unmapped by default
	seq, _ = ParseKeySeq("ctrl+q", "ctrl+shift")
	if _, _, ok := c.Lookup(seq); ok {
		t.Error("ctrl+q should be unbound by default")
	}
}

func TestParseColors(t *testing.T) {
	text := `
foreground #abc
background #102030
cursor #ff0000ff
selection_background banana
color1 red
color2 notacolor
`
	c, err := Parse(text, "")
	if err != nil {
		t.Fatal(err)
	}
	if c.Foreground.Hex() != "#aabbcc" {
		t.Errorf("#rgb: %s", c.Foreground.Hex())
	}
	if c.Background.Hex() != "#102030" {
		t.Errorf("#rrggbb: %s", c.Background.Hex())
	}
	if c.Cursor.Hex() != "#ff0000" {
		t.Errorf("#rrggbbaa: %s", c.Cursor.Hex())
	}
	if c.SelectionBackground.Hex() != "#fffacd" {
		t.Errorf("invalid named color should keep default, got %s", c.SelectionBackground.Hex())
	}
	if !c.ColorSet[1] || c.Colors[1].Hex() != "#ff0000" {
		t.Errorf("color1: %s set=%v", c.Colors[1].Hex(), c.ColorSet[1])
	}
	if c.ColorSet[2] {
		t.Error("color2 should not be set on invalid value")
	}
	if len(c.Warnings) < 2 {
		t.Errorf("expected warnings for bad colors, got %v", c.Warnings)
	}
	// named colors
	c2, _ := Parse("foreground white\nbackground black\n", "")
	if c2.Foreground.Hex() != "#ffffff" || c2.Background.Hex() != "#000000" {
		t.Errorf("named colors: %s %s", c2.Foreground.Hex(), c2.Background.Hex())
	}
}

func TestParseFontSize(t *testing.T) {
	c, _ := Parse("font_size 12\n", "")
	if c.FontSize != 12 || c.FontSizePx != 0 {
		t.Errorf("font_size 12: %v px=%v", c.FontSize, c.FontSizePx)
	}
	c, _ = Parse("font_size 14px\n", "")
	if c.FontSize != 14 || c.FontSizePx != 14 {
		t.Errorf("font_size 14px: %v px=%v", c.FontSize, c.FontSizePx)
	}
	c, _ = Parse("font_size bogus\n", "")
	if c.FontSize != 11.0 {
		t.Errorf("invalid font_size should keep default: %v", c.FontSize)
	}
	if len(c.Warnings) == 0 {
		t.Error("expected warning for invalid font_size")
	}
}

func TestParseEdgeWidths(t *testing.T) {
	c, _ := Parse("window_padding_width 5\nwindow_margin_width 1 2 3 4\n", "")
	// 5 points -> round(5*96/72) = round(6.67) = 7 px on all edges
	if c.WindowPaddingWidth != [4]int{7, 7, 7, 7} {
		t.Errorf("padding 5: %v", c.WindowPaddingWidth)
	}
	// 1pt->1px (1.33->1), 2pt->3px (2.67->3), 3pt->4px, 4pt->5px (5.33->5)
	if c.WindowMarginWidth != [4]int{1, 3, 4, 5} {
		t.Errorf("margin 1 2 3 4: %v", c.WindowMarginWidth)
	}
	// CSS order with 2 values: top/bottom, left/right
	c, _ = Parse("window_padding_width 10 20\n", "")
	if c.WindowPaddingWidth != [4]int{13, 27, 13, 27} {
		t.Errorf("padding 10 20: %v", c.WindowPaddingWidth)
	}
	c, _ = Parse("window_padding_width one two\n", "")
	if c.WindowPaddingWidth != [4]int{0, 0, 0, 0} || len(c.Warnings) == 0 {
		t.Errorf("invalid edges should warn and keep zeros: %v %v", c.WindowPaddingWidth, c.Warnings)
	}
}

func TestParseWindowDimension(t *testing.T) {
	c, _ := Parse("initial_window_width c80\ninitial_window_height c24\n", "")
	if c.InitialWindowWidth != 80 || !c.InitialWindowWidthCells {
		t.Errorf("c80: %v cells=%v", c.InitialWindowWidth, c.InitialWindowWidthCells)
	}
	if c.InitialWindowHeight != 24 || !c.InitialWindowHeightCells {
		t.Errorf("c24: %v cells=%v", c.InitialWindowHeight, c.InitialWindowHeightCells)
	}
	c, _ = Parse("initial_window_width 1024\n", "")
	if c.InitialWindowWidth != 1024 || c.InitialWindowWidthCells {
		t.Errorf("1024: %v cells=%v", c.InitialWindowWidth, c.InitialWindowWidthCells)
	}
}

func TestParseMisc(t *testing.T) {
	c, _ := Parse(`
scrollback_lines -1
enable_audio_bell no
remember_window_size false
term foot
cursor_shape beam
enabled_layouts tall fat grid
`, "")
	if c.ScrollbackLines != -1 {
		t.Errorf("negative scrollback should pass through: %v", c.ScrollbackLines)
	}
	if c.EnableAudioBell {
		t.Error("audio bell should be off")
	}
	if c.RememberWindowSize {
		t.Error("remember_window_size should be false")
	}
	if c.Term != "foot" {
		t.Errorf("term: %q", c.Term)
	}
	if c.CursorShape != 1 {
		t.Errorf("cursor_shape beam: %v", c.CursorShape)
	}
	if len(c.EnabledLayouts) != 3 {
		t.Errorf("enabled_layouts: %v", c.EnabledLayouts)
	}
	// booleans
	c, _ = Parse("enable_audio_bell 1\nremember_window_size no\nallow_hyperlinks n\n", "")
	if !c.EnableAudioBell || c.RememberWindowSize || c.AllowHyperlinks {
		t.Error("bool parsing failed")
	}
}

func TestParseKittyModAndMaps(t *testing.T) {
	// custom kitty_mod before map lines
	c, err := Parse(`
kitty_mod alt
map kitty_mod+equal change_font_size all +1.0
`, "")
	if err != nil {
		t.Fatal(err)
	}
	seq, _ := ParseKeySeq("alt+equal", "alt")
	action, args, ok := c.Lookup(seq)
	if !ok || action != "change_font_size" || len(args) != 2 || args[1] != "+1.0" {
		t.Errorf("alt+equal: %q %v ok=%v", action, args, ok)
	}
	// default ctrl+shift+equal must be gone (kitty_mod was replaced)
	seq, _ = ParseKeySeq("ctrl+shift+equal", "ctrl+shift")
	if action, _, ok := c.Lookup(seq); ok {
		t.Errorf("ctrl+shift+equal should be unbound with kitty_mod alt, got %q", action)
	}
	// user map overrides default (last wins)
	c, _ = Parse(`
map ctrl+shift+c do_nothing
`, "")
	seq, _ = ParseKeySeq("ctrl+shift+c", "ctrl+shift")
	action, _, ok = c.Lookup(seq)
	if !ok || action != "do_nothing" {
		t.Errorf("override failed: %q ok=%v", action, ok)
	}
	// unmap: user map with no action removes the binding
	c, _ = Parse(`
map ctrl+shift+c
`, "")
	if _, _, ok := c.Lookup(seq); ok {
		t.Error("unmap failed")
	}
	// clear_all_shortcuts
	c, _ = Parse(`
clear_all_shortcuts yes
map ctrl+shift+c copy_to_clipboard
`, "")
	if len(c.Maps) != 1 {
		t.Errorf("clear_all_shortcuts should drop defaults, got %d maps", len(c.Maps))
	}
	seq, _ = ParseKeySeq("ctrl+shift+c", "ctrl+shift")
	if action, _, ok := c.Lookup(seq); !ok || action != "copy_to_clipboard" {
		t.Errorf("user map after clear: %q ok=%v", action, ok)
	}
	// multi-key sequence in user map
	c, _ = Parse("map ctrl+shift+p>x do_thing arg1 arg2\n", "")
	seq, _ = ParseKeySeq("ctrl+shift+p>x", "ctrl+shift")
	action, args, ok = c.Lookup(seq)
	if !ok || action != "do_thing" || len(args) != 2 || args[0] != "arg1" || args[1] != "arg2" {
		t.Errorf("multi-key map: %q %v ok=%v", action, args, ok)
	}
	// LookupPrefix: exact match found, no longer sequence extends it
	prefix, exact := c.LookupPrefix(seq)
	if prefix || exact == nil || exact.Action != "do_thing" {
		t.Errorf("LookupPrefix exact: %v %v", prefix, exact)
	}
	// partial: a longer mapped sequence (ctrl+shift+p>x) starts with it
	partial, _ := ParseKeySeq("ctrl+shift+p", "ctrl+shift")
	prefix, exact = c.LookupPrefix(partial)
	if !prefix || exact != nil {
		t.Errorf("LookupPrefix partial: %v %v", prefix, exact)
	}
	unknown, _ := ParseKeySeq("ctrl+shift+z", "ctrl+shift")
	prefix, _ = c.LookupPrefix(unknown)
	if prefix {
		t.Error("LookupPrefix should be false for unrelated seq")
	}
}

func TestParseSymbolMap(t *testing.T) {
	c, _ := Parse("symbol_map U+E0A0-U+E0A3,U+E0C0-U+E0C7 PowerlineSymbols\n", "")
	if len(c.SymbolMaps) != 2 {
		t.Fatalf("symbol maps: %v", c.SymbolMaps)
	}
	if c.SymbolMaps[0].Start != 0xE0A0 || c.SymbolMaps[0].End != 0xE0A3 || c.SymbolMaps[0].Family != "PowerlineSymbols" {
		t.Errorf("range 0: %+v", c.SymbolMaps[0])
	}
	if c.SymbolMaps[1].Start != 0xE0C0 || c.SymbolMaps[1].End != 0xE0C7 {
		t.Errorf("range 1: %+v", c.SymbolMaps[1])
	}
	c, _ = Parse("symbol_map U+1F600 NotoColorEmoji\n", "")
	if len(c.SymbolMaps) != 1 || c.SymbolMaps[0].Start != 0x1F600 || c.SymbolMaps[0].End != 0x1F600 {
		t.Errorf("single codepoint: %+v", c.SymbolMaps)
	}
	c, _ = Parse("symbol_map garbage\n", "")
	if len(c.SymbolMaps) != 0 || len(c.Warnings) == 0 {
		t.Errorf("garbage symbol_map should warn: %v %v", c.SymbolMaps, c.Warnings)
	}
}

func TestParseUnknownOption(t *testing.T) {
	c, _ := Parse("totally_bogus_option 42\nforeground #ffffff\n", "")
	if c.Foreground.Hex() != "#ffffff" {
		t.Error("parse should continue after unknown option")
	}
	found := false
	for _, w := range c.Warnings {
		if strings.Contains(w, "totally_bogus_option") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected warning about unknown option, got %v", c.Warnings)
	}
}

func TestParseContinuationsAndComments(t *testing.T) {
	text := `
# a comment
foreground #ffffff
#another comment
window_padding_width
\ 5
map ctrl+shift+a
\ do_x
`
	c, _ := Parse(text, "")
	if c.Foreground.Hex() != "#ffffff" {
		t.Errorf("fg: %s", c.Foreground.Hex())
	}
	if c.WindowPaddingWidth != [4]int{7, 7, 7, 7} {
		t.Errorf("continued padding: %v", c.WindowPaddingWidth)
	}
	seq, _ := ParseKeySeq("ctrl+shift+a", "ctrl+shift")
	if action, _, ok := c.Lookup(seq); !ok || action != "do_x" {
		t.Errorf("continued map: %q ok=%v", action, ok)
	}
}

func TestParseIncludes(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "kitty.conf")
	inc := filepath.Join(dir, "inc.conf")
	inc2 := filepath.Join(dir, "inc2.conf")
	os.WriteFile(inc, []byte("foreground #ff0000\ninclude inc2.conf\n"), 0o644)
	os.WriteFile(inc2, []byte("background #00ff00\n"), 0o644)
	os.WriteFile(main, []byte("include inc.conf\nselection_background #0000ff\n"), 0o644)

	c, err := ParseFile(main)
	if err != nil {
		t.Fatal(err)
	}
	if c.Foreground.Hex() != "#ff0000" {
		t.Errorf("included fg: %s", c.Foreground.Hex())
	}
	if c.Background.Hex() != "#00ff00" {
		t.Errorf("nested included bg: %s", c.Background.Hex())
	}
	if c.SelectionBackground.Hex() != "#0000ff" {
		t.Errorf("main bg: %s", c.SelectionBackground.Hex())
	}

	// cycle protection: a includes b, b includes a
	os.WriteFile(inc, []byte("include cycle_b.conf\n"), 0o644)
	os.WriteFile(inc2, []byte("include cycle_a.conf\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "cycle_a.conf"), []byte("include cycle_b.conf\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "cycle_b.conf"), []byte("include cycle_a.conf\n"), 0o644)
	c, err = ParseFile(inc)
	if err != nil {
		t.Fatal(err)
	}
	// should terminate without infinite recursion; no warnings required but no hang either

	// deep include chain beyond depth 10
	// build a chain: d0 includes d1 ... d12 includes d13 (beyond max depth)
	for i := 0; i < 13; i++ {
		name := filepath.Join(dir, fmt.Sprintf("deep%d.conf", i))
		body := "foreground #000001\n"
		if i < 12 {
			body += fmt.Sprintf("include deep%d.conf\n", i+1)
		}
		os.WriteFile(name, []byte(body), 0o644)
	}
	c, err = ParseFile(filepath.Join(dir, "deep0.conf"))
	if err != nil {
		t.Fatal(err)
	}
	// the last file (depth > 10) should be refused with a warning
	warned := false
	for _, w := range c.Warnings {
		if strings.Contains(w, "depth") {
			warned = true
		}
	}
	if !warned {
		t.Errorf("expected depth warning, got %v", c.Warnings)
	}

	// missing include warns but does not fail
	os.WriteFile(main, []byte("include nonexistent.conf\nforeground #123456\n"), 0o644)
	c, err = ParseFile(main)
	if err != nil {
		t.Fatal(err)
	}
	if c.Foreground.Hex() != "#123456" {
		t.Error("parse should continue after missing include")
	}
	if len(c.Warnings) == 0 {
		t.Error("expected warning for missing include")
	}

	// env var expansion in include path
	os.Setenv("KITTYWIN_TEST_INC", "envinc.conf")
	defer os.Unsetenv("KITTYWIN_TEST_INC")
	os.WriteFile(filepath.Join(dir, "envinc.conf"), []byte("foreground #abcdef\n"), 0o644)
	os.WriteFile(main, []byte("include ${KITTYWIN_TEST_INC}\n"), 0o644)
	c, _ = ParseFile(main)
	if c.Foreground.Hex() != "#abcdef" {
		t.Errorf("envinclude path expansion: %s", c.Foreground.Hex())
	}

	// envinclude directive: env var NAME matches pattern, value is config text
	os.Setenv("KITTYWIN_TEST_SNIPPET", "foreground #654321\n")
	defer os.Unsetenv("KITTYWIN_TEST_SNIPPET")
	c, _ = Parse("envinclude KITTYWIN_TEST_*\n", "")
	if c.Foreground.Hex() != "#654321" {
		t.Errorf("envinclude: %s", c.Foreground.Hex())
	}

	// globinclude
	os.WriteFile(filepath.Join(dir, "g1.conf"), []byte("foreground #111111\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "g2.conf"), []byte("selection_background #222222\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "globmain.conf"), []byte("globinclude g*.conf\n"), 0o644)
	c, _ = ParseFile(filepath.Join(dir, "globmain.conf"))
	if c.Foreground.Hex() != "#111111" || c.SelectionBackground.Hex() != "#222222" {
		t.Errorf("globinclude: %s %s", c.Foreground.Hex(), c.SelectionBackground.Hex())
	}
}

func TestParseKeyComboTable(t *testing.T) {
	tests := []struct {
		in      string
		mods    keys.Mods
		special uint32
		rune    rune
	}{
		{"ctrl+shift+a", keys.Ctrl | keys.Shift, keys.KeyNone, 'a'},
		{"ctrl+a", keys.Ctrl, keys.KeyNone, 'a'},
		{"A", keys.Shift, keys.KeyNone, 'a'}, // letter keys are lowercased, no implicit shift
		{"shift+a", keys.Shift, keys.KeyNone, 'a'},
		{"ctrl+alt+delete", keys.Ctrl | keys.Alt, keys.KeyDelete, 0},
		{"alt+enter", keys.Alt, keys.KeyEnter, 0},
		{"return", 0, keys.KeyEnter, 0},
		{"escape", 0, keys.KeyEscape, 0},
		{"esc", 0, keys.KeyEscape, 0},
		{"tab", 0, keys.KeyTab, 0},
		{"backspace", 0, keys.KeyBackspace, 0},
		{"up", 0, keys.KeyUp, 0},
		{"arrowup", 0, keys.KeyUp, 0},
		{"down", 0, keys.KeyDown, 0},
		{"left", 0, keys.KeyLeft, 0},
		{"right", 0, keys.KeyRight, 0},
		{"home", 0, keys.KeyHome, 0},
		{"end", 0, keys.KeyEnd, 0},
		{"page_up", 0, keys.KeyPageUp, 0},
		{"pgup", 0, keys.KeyPageUp, 0},
		{"pageup", 0, keys.KeyPageUp, 0},
		{"page_down", 0, keys.KeyPageDown, 0},
		{"pgdn", 0, keys.KeyPageDown, 0},
		{"pagedown", 0, keys.KeyPageDown, 0},
		{"insert", 0, keys.KeyInsert, 0},
		{"delete", 0, keys.KeyDelete, 0},
		{"del", 0, keys.KeyDelete, 0},
		{"f1", 0, keys.KeyF1, 0},
		{"f12", 0, keys.KeyF12, 0},
		{"f36", 0, keys.KeyF36, 0},
		{"ctrl+f5", keys.Ctrl, keys.KeyF5, 0},
		{"kp_0", 0, keys.KeyKP0, 0},
		{"kp_9", 0, keys.KeyKP9, 0},
		{"kp_add", 0, keys.KeyKPAdd, 0},
		{"kp_plus", 0, keys.KeyKPAdd, 0},
		{"kp_subtract", 0, keys.KeyKPSubtract, 0},
		{"kp_minus", 0, keys.KeyKPSubtract, 0},
		{"kp_multiply", 0, keys.KeyKPMultiply, 0},
		{"kp_divide", 0, keys.KeyKPDivide, 0},
		{"kp_decimal", 0, keys.KeyKPDecimal, 0},
		{"kp_enter", 0, keys.KeyKPEnter, 0},
		{"kp_equal", 0, keys.KeyKPEqual, 0},
		{"kp_separator", 0, keys.KeyKPSeparator, 0},
		{"kp_up", 0, keys.KeyKPUp, 0},
		{"kp_down", 0, keys.KeyKPDown, 0},
		{"kp_left", 0, keys.KeyKPLeft, 0},
		{"kp_right", 0, keys.KeyKPRight, 0},
		{"kp_page_up", 0, keys.KeyKPPageUp, 0},
		{"kp_page_down", 0, keys.KeyKPPageDown, 0},
		{"kp_home", 0, keys.KeyKPHome, 0},
		{"kp_end", 0, keys.KeyKPEnd, 0},
		{"kp_insert", 0, keys.KeyKPInsert, 0},
		{"kp_delete", 0, keys.KeyKPDelete, 0},
		{"kp_begin", 0, keys.KeyKPBegin, 0},
		{"media_play", 0, keys.KeyMediaPlay, 0},
		{"media_pause", 0, keys.KeyMediaPause, 0},
		{"media_stop", 0, keys.KeyMediaStop, 0},
		// punctuation names
		{"space", 0, keys.KeyNone, ' '},
		{"spc", 0, keys.KeyNone, ' '},
		{"plus", 0, keys.KeyNone, '+'},
		{"minus", 0, keys.KeyNone, '-'},
		{"hyphen", 0, keys.KeyNone, '-'},
		{"equal", 0, keys.KeyNone, '='},
		{"equals", 0, keys.KeyNone, '='},
		{"bar", 0, keys.KeyNone, '|'},
		{"pipe", 0, keys.KeyNone, '|'},
		{"tilde", 0, keys.KeyNone, '~'},
		{"grave", 0, keys.KeyNone, '`'},
		{"grave_accent", 0, keys.KeyNone, '`'},
		{"apostrophe", 0, keys.KeyNone, '\''},
		{"semicolon", 0, keys.KeyNone, ';'},
		{"colon", 0, keys.KeyNone, ':'},
		{"left_bracket", 0, keys.KeyNone, '['},
		{"right_bracket", 0, keys.KeyNone, ']'},
		{"comma", 0, keys.KeyNone, ','},
		{"period", 0, keys.KeyNone, '.'},
		{"dot", 0, keys.KeyNone, '.'},
		{"slash", 0, keys.KeyNone, '/'},
		{"backslash", 0, keys.KeyNone, '\\'},
		{"less", 0, keys.KeyNone, '<'},
		{"greater", 0, keys.KeyNone, '>'},
		{"question", 0, keys.KeyNone, '?'},
		{"exclam", 0, keys.KeyNone, '!'},
		{"at", 0, keys.KeyNone, '@'},
		{"numbersign", 0, keys.KeyNone, '#'},
		{"dollar", 0, keys.KeyNone, '$'},
		{"percent", 0, keys.KeyNone, '%'},
		{"asciicircum", 0, keys.KeyNone, '^'},
		{"ampersand", 0, keys.KeyNone, '&'},
		{"asterisk", 0, keys.KeyNone, '*'},
		{"star", 0, keys.KeyNone, '*'},
		{"parenleft", 0, keys.KeyNone, '('},
		{"parenright", 0, keys.KeyNone, ')'},
		{"underscore", 0, keys.KeyNone, '_'},
		{"braceleft", 0, keys.KeyNone, '{'},
		{"braceright", 0, keys.KeyNone, '}'},
		{"quotedbl", 0, keys.KeyNone, '"'},
		// literal chars and digits
		{"a", 0, keys.KeyNone, 'a'},
		{"0", 0, keys.KeyNone, '0'},
		{"9", 0, keys.KeyNone, '9'},
		{"[", 0, keys.KeyNone, '['},
		// modifier spellings
		{"control+shift+x", keys.Ctrl | keys.Shift, keys.KeyNone, 'x'},
		{"opt+x", keys.Alt, keys.KeyNone, 'x'},
		{"option+x", keys.Alt, keys.KeyNone, 'x'},
		{"cmd+x", keys.Super, keys.KeyNone, 'x'},
		{"command+x", keys.Super, keys.KeyNone, 'x'},
		{"super+x", keys.Super, keys.KeyNone, 'x'},
		{"hyper+x", keys.Hyper, keys.KeyNone, 'x'},
		{"meta+x", keys.Meta, keys.KeyNone, 'x'},
		{"none+x", 0, keys.KeyNone, 'x'},
		// symbol aliases
		{"⌃x", keys.Ctrl, keys.KeyNone, 'x'},
		{"⇧x", keys.Shift, keys.KeyNone, 'x'},
		{"⌥x", keys.Alt, keys.KeyNone, 'x'},
		{"⌘x", keys.Super, keys.KeyNone, 'x'},
		// native codes
		{"0x61", 0, keys.KeyNone, 'a'},
		{"ctrl+0x61", keys.Ctrl, keys.KeyNone, 'a'},
		// trailing plus means the plus key
		{"ctrl++", keys.Ctrl, keys.KeyNone, '+'},
	}
	for _, tc := range tests {
		got, err := ParseKeyCombo(tc.in)
		if err != nil {
			t.Errorf("ParseKeyCombo(%q): %v", tc.in, err)
			continue
		}
		if got.Mods != tc.mods || got.Special != tc.special || got.Rune != tc.rune {
			t.Errorf("ParseKeyCombo(%q) = mods=%v special=%d rune=%q, want mods=%v special=%d rune=%q",
				tc.in, got.Mods, got.Special, got.Rune, tc.mods, tc.special, tc.rune)
		}
	}
	// invalid combos must error
	for _, bad := range []string{"", "notamodifier+q", "shift", "zzz", "0x"} {
		if _, err := ParseKeyCombo(bad); err == nil {
			t.Errorf("ParseKeyCombo(%q) should fail", bad)
		}
	}
	// kitty_mod resolves with the default when called standalone
	got, err := ParseKeyCombo("kitty_mod+c")
	if err != nil || got.Mods != keys.Ctrl|keys.Shift || got.Rune != 'c' {
		t.Errorf("kitty_mod+c standalone: %+v %v", got, err)
	}
}

func TestParseKeySeq(t *testing.T) {
	seq, err := ParseKeySeq("kitty_mod+p>shift+f", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(seq) != 2 {
		t.Fatalf("seq len: %d", len(seq))
	}
	if seq[0].Mods != keys.Ctrl|keys.Shift || seq[0].Rune != 'p' {
		t.Errorf("first combo: %+v", seq[0])
	}
	if seq[1].Mods != keys.Shift || seq[1].Rune != 'f' {
		t.Errorf("second combo: %+v", seq[1])
	}
	// custom kitty mod
	seq, err = ParseKeySeq("alt+p>x", "alt")
	if err != nil || len(seq) != 2 || seq[0].Mods != keys.Alt {
		t.Errorf("alt seq: %+v %v", seq, err)
	}
	// error on empty part
	if _, err := ParseKeySeq("ctrl+a>", ""); err == nil {
		t.Error("expected error for trailing >")
	}
}

func TestResolveAlias(t *testing.T) {
	c := Default()
	c.ActionAliases = []ActionAlias{
		{Name: "foo", Args: []string{"bar", "baz"}},
		{Name: "bar", Args: []string{"qux"}},
	}
	action, args := c.ResolveAlias("foo", []string{"x"})
	if action != "qux" || strings.Join(args, " ") != "baz x" {
		t.Errorf("recursive alias: %q %v", action, args)
	}
	action, args = c.ResolveAlias("plain", []string{"a"})
	if action != "plain" || strings.Join(args, " ") != "a" {
		t.Errorf("non-alias: %q %v", action, args)
	}
	// simple alias: alias args followed by call args
	c2 := Default()
	c2.ActionAliases = []ActionAlias{{Name: "hint_path", Args: []string{"kitten", "hints", "--type", "path"}}}
	action, args = c2.ResolveAlias("hint_path", []string{"--program", "-"})
	if action != "kitten" || strings.Join(args, " ") != "hints --type path --program -" {
		t.Errorf("alias expansion: %q %v", action, args)
	}
}

func TestActionAliasAndEnvDirectives(t *testing.T) {
	c, _ := Parse(`
action_alias hp kitten hints --type path
env MY_VAR=hello
env OTHER=world
`, "")
	if len(c.ActionAliases) != 1 || c.ActionAliases[0].Name != "hp" {
		t.Errorf("action_alias: %+v", c.ActionAliases)
	}
	if len(c.ActionAliases[0].Args) != 4 {
		t.Errorf("alias args: %v", c.ActionAliases[0].Args)
	}
	if c.Env["MY_VAR"] != "hello" || c.Env["OTHER"] != "world" {
		t.Errorf("env: %v", c.Env)
	}
}

func TestLookupDefaultsAndOverrides(t *testing.T) {
	c, _ := Parse(`
map ctrl+shift+t new_os_window
map ctrl+shift+j scroll_line_up
`, "")
	seq, _ := ParseKeySeq("ctrl+shift+t", "ctrl+shift")
	if action, _, ok := c.Lookup(seq); !ok || action != "new_os_window" {
		t.Errorf("override t: %q %v", action, ok)
	}
	// other defaults intact
	seq, _ = ParseKeySeq("ctrl+shift+v", "ctrl+shift")
	if action, _, ok := c.Lookup(seq); !ok || action != "paste_from_clipboard" {
		t.Errorf("default v: %q %v", action, ok)
	}
	// unmap one default
	c2, _ := Parse("map ctrl+shift+v\n", "")
	if _, _, ok := c2.Lookup(seq); ok {
		t.Error("unmap of default failed")
	}
	// unmap then re-map
	c3, _ := Parse("map ctrl+shift+v\nmap ctrl+shift+v paste_from_clipboard\n", "")
	if action, _, ok := c3.Lookup(seq); !ok || action != "paste_from_clipboard" {
		t.Errorf("re-map: %q %v", action, ok)
	}
}

func TestRobustnessGarbage(t *testing.T) {
	// Random garbage lines must never panic.
	garbage := []string{
		"", " ", "\t", "#", "\\", "map", "map ++++", "map > > >", "symbol_map", "include",
		"include /nonexistent/\x00path", "font_size -5", "font_size 1e999", "foreground #ggg",
		"color999 red", "color-1 red", "window_padding_width 1 2 3 4 5", "initial_window_width c",
		"cursor_shape wat", "enable_audio_bell maybe", "kitty_mod", "kitty_mod nonsense+plus",
		"\x00\x01\x02", "ünicödé #ffffff", "map ⌃⌘⌥⇧+", "map 0x", "map 0xFFFFFFFFFFFF",
		"env", "env =", "env =x", "action_alias", "map --timeout abc ctrl+a",
		"map ctrl+a send_text all hello world", "include ~", "include $HOME",
		strings.Repeat("a", 10000), "map " + strings.Repeat("+", 500) + "a",
	}
	for _, g := range garbage {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("panic on garbage %q: %v", g, r)
				}
			}()
			Parse(g, "")
		}()
	}
	// whole-config fuzz: random bytes as config text
	for i := 0; i < 200; i++ {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("panic on fuzz iteration %d: %v", i, r)
				}
			}()
			b := make([]byte, 64)
			for j := range b {
				b[j] = byte((i*31 + j*17) % 256)
			}
			Parse(string(b), "")
		}()
	}
}

func TestParseKeyComboAliasesCaseInsensitive(t *testing.T) {
	got, err := ParseKeyCombo("CTRL+SHIFT+A")
	if err != nil || got.Mods != keys.Ctrl|keys.Shift || got.Rune != 'a' {
		t.Errorf("uppercase: %+v %v", got, err)
	}
}
