package term

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func newTest(cols, rows, scrollback int) *Screen {
	return New(cols, rows, Options{ScrollbackLines: scrollback})
}

// lineText returns the runes of visible line y (test helper).
func lineText(s *Screen, y int) string {
	l := s.Line(s.histCount + y)
	var b strings.Builder
	for _, c := range l.Cells {
		if c.Rune != 0 {
			b.WriteRune(c.Rune)
		}
	}
	return b.String()
}

// cellAt returns the cell at (x, y) of the active buffer.
func cellAt(s *Screen, x, y int) Cell {
	return s.Line(s.histCount + y).Cells[x]
}

func writeStrs(s *Screen, parts ...string) {
	for _, p := range parts {
		s.Write([]byte(p))
	}
}

func imageByID(s *Screen, id uint32) *Image {
	for _, img := range s.Images() {
		if img.ID == id {
			return img
		}
	}
	return &Image{}
}

func mustResponses(t *testing.T, s *Screen) string {
	t.Helper()
	return string(s.TakeResponses())
}

// ---------------------------------------------------------------------------
// cursor movement
// ---------------------------------------------------------------------------

func TestCursorMovement(t *testing.T) {
	s := newTest(20, 10, 0)
	writeStrs(s, "\x1b[5;7H") // CUP to row 5, col 7 (1-based)
	if x, y := s.Cursor(); x != 6 || y != 4 {
		t.Fatalf("CUP: cursor = %d,%d want 6,4", x, y)
	}
	writeStrs(s, "\x1b[2A\x1b[3B\x1b[4C\x1b[2D")
	// from (6,4): up 2 -> (6,2); down 3 -> (6,5); right 4 -> (10,5); left 2 -> (8,5)
	if x, y := s.Cursor(); x != 8 || y != 5 {
		t.Fatalf("CUU/CUD/CUF/CUB: cursor = %d,%d want 8,5", x, y)
	}
	writeStrs(s, "\x1b[3G") // CHA col 3
	if x, _ := s.Cursor(); x != 2 {
		t.Fatalf("CHA: x = %d want 2", x)
	}
	writeStrs(s, "\x1b[7d") // VPA line 7
	if _, y := s.Cursor(); y != 6 {
		t.Fatalf("VPA: y = %d want 6", y)
	}
	// clamping: CUB does not wrap to the right edge (it stops at column 0)
	writeStrs(s, "\x1b[100A\x1b[100B\x1b[100C\x1b[100D")
	if x, y := s.Cursor(); x != 0 || y != 9 {
		t.Fatalf("clamped: cursor = %d,%d want 0,9", x, y)
	}
	// zero params default to 1
	writeStrs(s, "\x1b[1;1H\x1b[A")
	if x, y := s.Cursor(); x != 0 || y != 0 {
		t.Fatalf("CUU at top: cursor = %d,%d want 0,0", x, y)
	}
	// DECOM origin mode
	writeStrs(s, "\x1b[10;10H\x1b[?6h") // set DECOM: cursor homes to origin
	if x, y := s.Cursor(); x != 0 || y != 0 {
		t.Fatalf("DECOM set should home cursor: %d,%d", x, y)
	}
	writeStrs(s, "\x1b[3;4H") // origin-relative: row 3 -> y=2, col 4 -> x=3
	if x, y := s.Cursor(); x != 3 || y != 2 {
		t.Fatalf("DECOM CUP: cursor = %d,%d want 3,2", x, y)
	}
	writeStrs(s, "\x1b[?6l")
	writeStrs(s, "\x1b[3;4H")
	if x, y := s.Cursor(); x != 3 || y != 2 {
		t.Fatalf("non-DECOM CUP: cursor = %d,%d want 3,2", x, y)
	}
	// backspace crosses lines
	writeStrs(s, "\x1b[3;1H\x1b[2K")
	s.Write([]byte("ab"))
	s.Write([]byte("\x08\x08\x08"))
	if x, y := s.Cursor(); x != 19 || y != 1 {
		t.Fatalf("BS across lines: cursor = %d,%d want 19,1", x, y)
	}
}

func TestTabs(t *testing.T) {
	s := newTest(40, 5, 0)
	s.Write([]byte("a\tb"))
	// 'a' at col 0, tab to col 8, 'b' at col 8
	if r := cellAt(s, 0, 0).Rune; r != 'a' {
		t.Fatalf("cell0 = %q", r)
	}
	for x := 1; x < 8; x++ {
		if c := cellAt(s, x, 0); c.Rune != ' ' {
			t.Fatalf("tab fill cell %d = %q want space", x, c.Rune)
		}
	}
	if r := cellAt(s, 8, 0).Rune; r != 'b' {
		t.Fatalf("cell8 = %q want b", r)
	}
	// tab from col 8 -> 16: cells 9..15 filled with spaces, cursor at 16
	s.Write([]byte("\t"))
	for x := 9; x < 16; x++ {
		if c := cellAt(s, x, 0); c.Rune != ' ' {
			t.Fatalf("tab fill cell %d = %q want space", x, c.Rune)
		}
	}
	if x, _ := s.Cursor(); x != 16 {
		t.Fatalf("cursor after tabs = %d want 16", x)
	}
	// HTS/TBC
	writeStrs(s, "\x1b[1;3H\x1bH")  // HTS at col 2
	writeStrs(s, "\x1b[1;1H\x1b[Z") // not CBT-relevant; move to col 0
	s.Write([]byte("\t"))           // tab should stop at col 2 (custom stop) then... default stops 8,16
	if x, _ := s.Cursor(); x != 2 {
		t.Fatalf("tab to custom stop: x = %d want 2", x)
	}
	// clear the custom stop
	writeStrs(s, "\x1b[1;3H\x1b[0g")
	writeStrs(s, "\x1b[1;1H")
	s.Write([]byte("\t"))
	if x, _ := s.Cursor(); x != 8 {
		t.Fatalf("tab after TBC: x = %d want 8", x)
	}
	// CBT: from col 8 back to col 0
	writeStrs(s, "\x1b[1;9H\x1b[1Z")
	if x, _ := s.Cursor(); x != 0 {
		t.Fatalf("CBT: x = %d want 0", x)
	}
	// CHT
	writeStrs(s, "\x1b[1;1H\x1b[2I")
	if x, _ := s.Cursor(); x != 16 {
		t.Fatalf("CHT 2: x = %d want 16", x)
	}
}

// ---------------------------------------------------------------------------
// SGR
// ---------------------------------------------------------------------------

func TestSGR(t *testing.T) {
	tests := []struct {
		name string
		sgr  string
		want Attr
	}{
		{"reset", "\x1b[0m", Attr{}},
		{"bold", "\x1b[1m", Attr{Bold: true}},
		{"dim", "\x1b[2m", Attr{Dim: true}},
		{"italic", "\x1b[3m", Attr{Italic: true}},
		{"underline", "\x1b[4m", Attr{Underline: UnderlineSingle}},
		{"underline double via 21", "\x1b[21m", Attr{Underline: UnderlineDouble}},
		{"underline sub 3", "\x1b[4:3m", Attr{Underline: UnderlineCurly}},
		{"underline sub 4", "\x1b[4:4m", Attr{Underline: UnderlineDotted}},
		{"underline sub 5", "\x1b[4:5m", Attr{Underline: UnderlineDashed}},
		{"underline sub 2", "\x1b[4:2m", Attr{Underline: UnderlineDouble}},
		{"blink", "\x1b[5m", Attr{Blink: true}},
		{"reverse", "\x1b[7m", Attr{Reverse: true}},
		{"conceal", "\x1b[8m", Attr{Invisible: true}},
		{"strike", "\x1b[9m", Attr{Strike: true}},
		{"fg red", "\x1b[31m", Attr{FG: IndexedColor(1)}},
		{"fg bright black", "\x1b[90m", Attr{FG: IndexedColor(8)}},
		{"fg bright white", "\x1b[97m", Attr{FG: IndexedColor(15)}},
		{"bg blue", "\x1b[44m", Attr{BG: IndexedColor(4)}},
		{"bg bright blue", "\x1b[104m", Attr{BG: IndexedColor(12)}},
		{"fg 256", "\x1b[38;5;199m", Attr{FG: IndexedColor(199)}},
		{"bg 256", "\x1b[48;5;42m", Attr{BG: IndexedColor(42)}},
		{"fg rgb", "\x1b[38;2;10;20;30m", Attr{FG: RGBColor(10, 20, 30)}},
		{"bg rgb", "\x1b[48;2;200;100;50m", Attr{BG: RGBColor(200, 100, 50)}},
		{"fg rgb colon", "\x1b[38:2:10:20:30m", Attr{FG: RGBColor(10, 20, 30)}},
		{"fg rgb colon empty cs", "\x1b[38:2::10:20:30m", Attr{FG: RGBColor(10, 20, 30)}},
		{"bg rgb colon", "\x1b[48:2:1:2:3m", Attr{BG: RGBColor(1, 2, 3)}},
		{"fg rgb colon with colorspace", "\x1b[38:2:0:10:20:30m", Attr{FG: RGBColor(10, 20, 30)}},
		{"combined", "\x1b[1;3;4;31;42m", Attr{Bold: true, Italic: true, Underline: UnderlineSingle, FG: IndexedColor(1), BG: IndexedColor(2)}},
		{"combined colors", "\x1b[38;5;7;48;2;1;2;3m", Attr{FG: IndexedColor(7), BG: RGBColor(1, 2, 3)}},
		{"underline color idx", "\x1b[58;5;4m", Attr{UnderlineColor: IndexedColor(4)}},
		{"underline color rgb", "\x1b[58;2;9;8;7m", Attr{UnderlineColor: RGBColor(9, 8, 7)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTest(10, 2, 0)
			s.Write([]byte(tt.sgr))
			s.Write([]byte("x"))
			got := cellAt(s, 0, 0).Attr
			if got != tt.want {
				t.Fatalf("after %q: attr = %+v want %+v", tt.sgr, got, tt.want)
			}
			if cellAt(s, 0, 0).Rune != 'x' {
				t.Fatal("rune not drawn")
			}
		})
	}
	// off sequences
	offTests := []struct {
		name string
		seq  string
		want Attr
	}{
		{"22 clears bold+dim", "\x1b[1;2m\x1b[22m", Attr{}},
		{"23 italic off", "\x1b[3m\x1b[23m", Attr{}},
		{"24 underline off", "\x1b[4m\x1b[24m", Attr{}},
		{"25 blink off", "\x1b[5m\x1b[25m", Attr{}},
		{"27 reverse off", "\x1b[7m\x1b[27m", Attr{}},
		{"28 invisible off", "\x1b[8m\x1b[28m", Attr{}},
		{"29 strike off", "\x1b[9m\x1b[29m", Attr{}},
		{"39 fg default", "\x1b[31m\x1b[39m", Attr{}},
		{"49 bg default", "\x1b[41m\x1b[49m", Attr{}},
		{"59 underline color default", "\x1b[58;5;4m\x1b[59m", Attr{}},
		{"55 overline off", "\x1b[53m\x1b[55m", Attr{}},
		{"0 resets all", "\x1b[1;31;42;4m\x1b[0m", Attr{}},
	}
	for _, tt := range offTests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTest(10, 2, 0)
			s.Write([]byte(tt.seq))
			s.Write([]byte("x"))
			got := cellAt(s, 0, 0).Attr
			if got != tt.want {
				t.Fatalf("after %q: attr = %+v want %+v", tt.seq, got, tt.want)
			}
		})
	}
	// overline on
	s := newTest(10, 2, 0)
	s.Write([]byte("\x1b[53mx"))
	if !cellAt(s, 0, 0).Overline {
		t.Fatal("53m should set overline on the cell")
	}
	// CSI > m is a no-op (modifyOtherKeys)
	s2 := newTest(10, 2, 0)
	s2.Write([]byte("\x1b[31m\x1b[>4mx"))
	if cellAt(s2, 0, 0).Attr.FG != IndexedColor(1) {
		t.Fatal("CSI > m changed the pen")
	}
	// invalid color type drops the whole SGR
	s3 := newTest(10, 2, 0)
	s3.Write([]byte("\x1b[31m\x1b[38;9;1mx"))
	if cellAt(s3, 0, 0).Attr.FG != IndexedColor(1) {
		t.Fatalf("38;9 should be dropped, fg = %+v", cellAt(s3, 0, 0).Attr.FG)
	}
}

// ---------------------------------------------------------------------------
// wide characters and combining
// ---------------------------------------------------------------------------

func TestWideChars(t *testing.T) {
	s := newTest(10, 2, 0)
	s.Write([]byte("中文x"))
	c0 := cellAt(s, 0, 0)
	if c0.Rune != '中' || c0.Width != 2 {
		t.Fatalf("cell0 = %q w=%d", c0.Rune, c0.Width)
	}
	c1 := cellAt(s, 1, 0)
	if c1.Rune != 0 || c1.Width != 0 {
		t.Fatalf("trailing cell = %q w=%d want 0/0", c1.Rune, c1.Width)
	}
	c2 := cellAt(s, 2, 0)
	if c2.Rune != '文' || c2.Width != 2 {
		t.Fatalf("cell2 = %q w=%d", c2.Rune, c2.Width)
	}
	if r := cellAt(s, 4, 0).Rune; r != 'x' {
		t.Fatalf("cell4 = %q want x", r)
	}
	if x, _ := s.Cursor(); x != 5 {
		t.Fatalf("cursor = %d want 5", x)
	}
	// wide char at the last column wraps
	s2 := newTest(5, 2, 0)
	writeStrs(s2, "abcd")         // cols 0-3
	writeStrs(s2, "\xe4\xb8\xad") // wide char: does not fit at col 4 -> wrap
	if x, y := s2.Cursor(); x != 2 || y != 1 {
		t.Fatalf("after wrapped wide char: cursor = %d,%d want 2,1", x, y)
	}
	if !s2.Line(s2.histCount + 0).Wrapped {
		t.Fatal("line 0 should be wrapped")
	}
	if r := cellAt(s2, 0, 1).Rune; r != '中' {
		t.Fatalf("wrapped wide char = %q", r)
	}
}

func TestCombining(t *testing.T) {
	s := newTest(10, 2, 0)
	// e + U+0301 (combining acute)
	s.Write([]byte("e\u0301x"))
	c := cellAt(s, 0, 0)
	if c.Rune != 'e' || len(c.Combining) != 1 || c.Combining[0] != 0x301 {
		t.Fatalf("cell0 = %q combining=%v", c.Rune, c.Combining)
	}
	if r := cellAt(s, 1, 0).Rune; r != 'x' {
		t.Fatalf("cell1 = %q want x", r)
	}
	// combining with no base is dropped
	s2 := newTest(10, 2, 0)
	writeStrs(s2, "\u0301a")
	if r := cellAt(s2, 0, 0).Rune; r != 'a' {
		t.Fatalf("leading combining: cell0 = %q want a", r)
	}
	// combining after a wide char attaches to the leading cell
	s3 := newTest(10, 2, 0)
	s3.Write([]byte("中\u0301"))
	c3 := cellAt(s3, 0, 0)
	if c3.Rune != '中' || len(c3.Combining) != 1 {
		t.Fatalf("wide+combining: %q %v", c3.Rune, c3.Combining)
	}
}

func TestInvalidUTF8(t *testing.T) {
	s := newTest(10, 2, 0)
	// invalid byte 0xFF -> U+FFFD
	s.Write([]byte{'a', 0xFF, 'b'})
	if r := cellAt(s, 0, 0).Rune; r != 'a' {
		t.Fatalf("cell0 = %q", r)
	}
	if r := cellAt(s, 1, 0).Rune; r != 0xFFFD {
		t.Fatalf("cell1 = %U want U+FFFD", r)
	}
	if r := cellAt(s, 2, 0).Rune; r != 'b' {
		t.Fatalf("cell2 = %q want b", r)
	}
	// truncated multi-byte at end of write, completed next write
	s2 := newTest(10, 2, 0)
	s2.Write([]byte{'\xe4'})
	s2.Write([]byte{'\xb8', '\xad'}) // 中
	if r := cellAt(s2, 0, 0).Rune; r != '中' {
		t.Fatalf("split utf8 = %q want 中", r)
	}
	// invalid continuation mid-sequence -> FFFD then resync
	s3 := newTest(10, 2, 0)
	s3.Write([]byte{'\xc3', '!', 'x'})
	if r := cellAt(s3, 0, 0).Rune; r != 0xFFFD {
		t.Fatalf("invalid cont: cell0 = %U want FFFD", r)
	}
	if r := cellAt(s3, 1, 0).Rune; r != '!' {
		t.Fatalf("invalid cont: cell1 = %q want !", r)
	}
}

// ---------------------------------------------------------------------------
// wrapping and scrollback
// ---------------------------------------------------------------------------

func TestWrapAndScrollback(t *testing.T) {
	s := newTest(5, 3, 10)
	s.Write([]byte("abcdefg")) // 7 chars on 5 cols: line0 "abcde" wrapped, line1 "fg"
	if got := lineText(s, 0); got != "abcde" {
		t.Fatalf("line0 = %q", got)
	}
	if got := lineText(s, 1); got != "fg" {
		t.Fatalf("line1 = %q", got)
	}
	if !s.Line(s.histCount + 0).Wrapped {
		t.Fatal("line0 should be wrapped")
	}
	if x, y := s.Cursor(); x != 2 || y != 1 {
		t.Fatalf("cursor = %d,%d want 2,1", x, y)
	}
	// now overflow into scrollback: write 3 more full lines
	s.Write([]byte("\r\nhhh\r\niii\r\njjj"))
	// after: visible should end with jjj; scrollback has abcde/fg lines
	if s.TotalLines() != 3+s.histCount {
		t.Fatalf("TotalLines = %d", s.TotalLines())
	}
	if got := lineText(s, 2); got != "jjj" {
		t.Fatalf("last visible = %q want jjj", got)
	}
	if s.histCount < 2 {
		t.Fatalf("histCount = %d want >= 2", s.histCount)
	}
	// oldest scrollback line is "abcde"
	if got := lineText(s, -s.histCount); got != "abcde" {
		t.Fatalf("oldest hist = %q want abcde", got)
	}
	// Line(0) is the oldest scrollback line
	if l := s.Line(0); l == nil || len(l.Cells) != 5 {
		t.Fatal("Line(0) invalid")
	}
	// scrollback limit
	s2 := newTest(5, 2, 2)
	for i := 0; i < 10; i++ {
		s2.Write([]byte(fmt.Sprintf("l%d\r\n", i)))
	}
	if s2.histCount > 2 {
		t.Fatalf("histCount = %d want <= 2", s2.histCount)
	}
	// unlimited scrollback
	s3 := newTest(5, 2, -1)
	for i := 0; i < 50; i++ {
		s3.Write([]byte(fmt.Sprintf("l%d\r\n", i)))
	}
	if s3.histCount != 49 {
		t.Fatalf("unlimited histCount = %d want 49", s3.histCount)
	}
	// no scrollback
	s4 := newTest(5, 2, 0)
	s4.Write([]byte("xxxxxxxxxx\r\n"))
	if s4.histCount != 0 {
		t.Fatalf("histCount = %d want 0", s4.histCount)
	}
}

// ---------------------------------------------------------------------------
// alt screen
// ---------------------------------------------------------------------------

func TestAltScreen(t *testing.T) {
	s := newTest(10, 4, 10)
	s.Write([]byte("MAIN\x1b[2;3Hsaved"))
	writeStrs(s, "\x1b[1;1H\x1b[2;3H") // cursor to (1,1) then save at (1,1)... use DECSC
	writeStrs(s, "\x1b7")              // DECSC at (1,1)
	writeStrs(s, "\x1b[3;4H\x1b7")     // save at (3,4)
	writeStrs(s, "\x1b[?1049h")
	if !s.AltScreen() {
		t.Fatal("should be on alt screen")
	}
	if got := lineText(s, 0); got != "" {
		t.Fatalf("alt screen should be clear, got %q", got)
	}
	if x, y := s.Cursor(); x != 0 || y != 0 {
		t.Fatalf("alt cursor = %d,%d want 0,0", x, y)
	}
	s.Write([]byte("ALT"))
	writeStrs(s, "\x1b[?1049l")
	if s.AltScreen() {
		t.Fatal("should be back on main screen")
	}
	if got := lineText(s, 0); got != "MAIN" {
		t.Fatalf("main line0 = %q want MAIN", got)
	}
	if x, y := s.Cursor(); x != 3 || y != 2 {
		t.Fatalf("restored cursor = %d,%d want 3,2", x, y)
	}
	// main content untouched while on alt
	writeStrs(s, "\x1b[?1049h")
	s.Write([]byte("XXXX"))
	writeStrs(s, "\x1b[?1049l")
	if got := lineText(s, 0); got != "MAIN" {
		t.Fatalf("main after alt writes = %q want MAIN", got)
	}
	// 1047 does not clear the alt screen on entry? it clears on entry too but not save cursor
	s2 := newTest(10, 4, 0)
	s2.Write([]byte("\x1b[?1047h"))
	if !s2.AltScreen() {
		t.Fatal("1047h should switch to alt")
	}
	writeStrs(s2, "\x1b[?1047l")
	if s2.AltScreen() {
		t.Fatal("1047l should switch back")
	}
	// scrollback is not used on the alt screen
	s3 := newTest(5, 2, 10)
	writeStrs(s3, "\x1b[?1049h")
	for i := 0; i < 5; i++ {
		s3.Write([]byte("ab\r\n"))
	}
	if s3.histCount != 0 {
		t.Fatalf("alt screen scrollback = %d want 0", s3.histCount)
	}
}

// ---------------------------------------------------------------------------
// DECSTBM scrolling
// ---------------------------------------------------------------------------

func TestDecstbm(t *testing.T) {
	s := newTest(10, 6, 10)
	writeStrs(s, "\x1b[1;1HAAA\r\nBBB\r\nCCC\r\nDDD\r\nEEE\r\nFFF")
	// set margins to rows 2..4 (1-based) -> 0-based 1..3
	writeStrs(s, "\x1b[2;4r")
	if x, y := s.Cursor(); x != 0 || y != 0 {
		t.Fatalf("DECSTBM should home cursor: %d,%d", x, y)
	}
	// cursor to bottom margin (row 4, 1-based = index 3), write, LF -> scroll within region
	writeStrs(s, "\x1b[4;1H")
	s.Write([]byte("ZZZ"))
	s.Write([]byte("\n"))
	// region rows 1..3: BBB->row1? wait: rows are AAA(0) BBB(1) CCC(2) DDD(3) EEE(4) FFF(5)
	// margins 1..3. cursor at row 3 (DDD), write ZZZ, LF at bottom margin -> scroll region up:
	// row1 CCC, row2 ZZZ, row3 blank
	if got := lineText(s, 0); got != "AAA" {
		t.Fatalf("row0 = %q want AAA (outside region)", got)
	}
	if got := lineText(s, 1); got != "CCC" {
		t.Fatalf("row1 = %q want CCC", got)
	}
	if got := lineText(s, 2); got != "ZZZ" {
		t.Fatalf("row2 = %q want ZZZ", got)
	}
	if got := lineText(s, 4); got != "EEE" {
		t.Fatalf("row4 = %q want EEE (outside region)", got)
	}
	// no scrollback for partial regions
	if s.histCount != 0 {
		t.Fatalf("hist = %d want 0 for partial region", s.histCount)
	}
	// full-screen region scrolls into scrollback
	s2 := newTest(5, 2, 10)
	s2.Write([]byte("one\r\ntwo\r\n"))
	s2.Write([]byte("\r\nthree"))
	if s2.histCount != 2 {
		t.Fatalf("hist = %d want 2", s2.histCount)
	}
	if got := lineText(s2, -s2.histCount); got != "one" {
		t.Fatalf("oldest scrolled line = %q want one", got)
	}
	// SU/SD
	s3 := newTest(5, 3, 0)
	s3.Write([]byte("aaa\r\nbbb\r\nccc"))
	writeStrs(s3, "\x1b[1S") // scroll up 1: aaa is dropped (no scrollback)
	if got := lineText(s3, 0); got != "bbb" {
		t.Fatalf("after SU: line0 = %q want bbb", got)
	}
	writeStrs(s3, "\x1b[1T") // scroll down 1
	if got := lineText(s3, 0); got != "" {
		t.Fatalf("after SD: line0 = %q want empty", got)
	}
	if got := lineText(s3, 1); got != "bbb" {
		t.Fatalf("after SD: line1 = %q want bbb", got)
	}
}

// ---------------------------------------------------------------------------
// erase variants
// ---------------------------------------------------------------------------

func TestErase(t *testing.T) {
	// EL 0: cursor to end
	s := newTest(6, 2, 0)
	s.Write([]byte("abcdef\x1b[1;3H\x1b[0K"))
	if got := lineText(s, 0); got != "ab" {
		t.Fatalf("EL0 = %q want ab", got)
	}
	// EL 1: start to cursor (inclusive); blanked cells are invisible to lineText
	s = newTest(6, 2, 0)
	s.Write([]byte("abcdef\x1b[1;3H\x1b[1K"))
	if got := lineText(s, 0); got != "def" {
		t.Fatalf("EL1 = %q want def", got)
	}
	for x := 0; x < 3; x++ {
		if c := cellAt(s, x, 0); c.Rune != 0 {
			t.Fatalf("EL1 cell %d = %q want blank", x, c.Rune)
		}
	}
	// check blanked cells have pen attrs
	s2 := newTest(6, 2, 0)
	writeStrs(s2, "\x1b[41mabcdef\x1b[1;3H\x1b[1K")
	if c := cellAt(s2, 0, 0); c.Attr.BG != IndexedColor(1) {
		t.Fatalf("EL blank should take current pen (red), bg=%+v", c.Attr.BG)
	}
	// EL 2: whole line
	s = newTest(6, 2, 0)
	s.Write([]byte("abcdef\x1b[1;1H\x1b[2K"))
	if got := lineText(s, 0); got != "" {
		t.Fatalf("EL2 = %q want empty", got)
	}
	// selective EL: attributes preserved, text cleared
	s = newTest(6, 2, 0)
	s.Write([]byte("\x1b[41mabcdef\x1b[1;1H\x1b[?2K"))
	c := cellAt(s, 0, 0)
	if c.Rune != 0 || c.Attr.BG != IndexedColor(1) {
		t.Fatalf("selective EL: rune=%q bg=%+v want rune=0 bg=red", c.Rune, c.Attr.BG)
	}
	// ED 0: cursor to end
	s = newTest(4, 3, 0)
	s.Write([]byte("AAAA\r\nBBBB\r\nCCCC\x1b[2;2H\x1b[0J"))
	if got := lineText(s, 0); got != "AAAA" {
		t.Fatalf("ED0 row0 = %q", got)
	}
	if got := lineText(s, 1); got != "B" {
		t.Fatalf("ED0 row1 = %q want B", got)
	}
	if got := lineText(s, 2); got != "" {
		t.Fatalf("ED0 row2 = %q want empty", got)
	}
	// ED 1: start to cursor
	s = newTest(4, 3, 0)
	s.Write([]byte("AAAA\r\nBBBB\r\nCCCC\x1b[2;2H\x1b[1J"))
	if got := lineText(s, 0); got != "" {
		t.Fatalf("ED1 row0 = %q want empty", got)
	}
	if got := lineText(s, 1); got != "BB" {
		t.Fatalf("ED1 row1 = %q want BB", got)
	}
	// ED 2: all
	s = newTest(4, 3, 0)
	s.Write([]byte("AAAA\r\nBBBB\r\nCCCC\x1b[2;1H\x1b[2J"))
	for y := 0; y < 3; y++ {
		if got := lineText(s, y); got != "" {
			t.Fatalf("ED2 row%d = %q want empty", y, got)
		}
	}
	// ED 3: all + scrollback
	s = newTest(4, 2, 10)
	s.Write([]byte("AA\r\nBB\r\nCC"))
	if s.histCount == 0 {
		t.Fatal("expected scrollback")
	}
	writeStrs(s, "\x1b[3J")
	if s.histCount != 0 {
		t.Fatalf("ED3 hist = %d want 0", s.histCount)
	}
	for y := 0; y < 2; y++ {
		if got := lineText(s, y); got != "" {
			t.Fatalf("ED3 row%d = %q want empty", y, got)
		}
	}
	// ED 22: move to scrollback then clear
	s = newTest(4, 2, 10)
	s.Write([]byte("AA\r\nBB\r\nCC\r\nDD"))
	// history now [AA, BB], visible [CC, DD]
	if s.histCount != 2 {
		t.Fatalf("hist before ED22 = %d want 2", s.histCount)
	}
	writeStrs(s, "\x1b[22J")
	if s.histCount != 4 {
		t.Fatalf("hist after ED22 = %d want 4", s.histCount)
	}
	for y := 0; y < 2; y++ {
		if got := lineText(s, y); got != "" {
			t.Fatalf("ED22 row%d = %q want empty", y, got)
		}
	}
}

func TestInsertDelete(t *testing.T) {
	// ICH: inserted cells are blank (invisible to lineText)
	s := newTest(8, 2, 0)
	s.Write([]byte("abcdef\x1b[1;3H\x1b[2@"))
	if got := lineText(s, 0); got != "abcdef" {
		t.Fatalf("ICH = %q want abcdef", got)
	}
	if cellAt(s, 2, 0).Rune != 0 || cellAt(s, 3, 0).Rune != 0 {
		t.Fatal("ICH did not insert blanks")
	}
	if cellAt(s, 4, 0).Rune != 'c' {
		t.Fatalf("ICH cell4 = %q want c", cellAt(s, 4, 0).Rune)
	}
	// DCH
	s = newTest(8, 2, 0)
	s.Write([]byte("abcdef\x1b[1;3H\x1b[2P"))
	if got := lineText(s, 0); got != "abef" {
		t.Fatalf("DCH = %q want abef", got)
	}
	// ECH
	s = newTest(8, 2, 0)
	s.Write([]byte("abcdef\x1b[1;3H\x1b[2X"))
	if got := lineText(s, 0); got != "abef" {
		t.Fatalf("ECH = %q want abef", got)
	}
	if cellAt(s, 2, 0).Rune != 0 || cellAt(s, 3, 0).Rune != 0 {
		t.Fatal("ECH did not erase")
	}
	// IL: insert blank line at cursor within region
	s = newTest(6, 4, 0)
	s.Write([]byte("r1\r\nr2\r\nr3\r\nr4"))
	writeStrs(s, "\x1b[2;1H\x1b[1L")
	if got := lineText(s, 0); got != "r1" {
		t.Fatalf("IL row0 = %q", got)
	}
	if got := lineText(s, 1); got != "" {
		t.Fatalf("IL row1 = %q want empty", got)
	}
	if got := lineText(s, 2); got != "r2" {
		t.Fatalf("IL row2 = %q want r2", got)
	}
	if got := lineText(s, 3); got != "r3" {
		t.Fatalf("IL row3 = %q want r3", got)
	}
	// DL
	s = newTest(6, 4, 0)
	s.Write([]byte("r1\r\nr2\r\nr3\r\nr4"))
	writeStrs(s, "\x1b[2;1H\x1b[1M")
	if got := lineText(s, 0); got != "r1" {
		t.Fatalf("DL row0 = %q", got)
	}
	if got := lineText(s, 1); got != "r3" {
		t.Fatalf("DL row1 = %q want r3", got)
	}
	if got := lineText(s, 2); got != "r4" {
		t.Fatalf("DL row2 = %q want r4", got)
	}
	if got := lineText(s, 3); got != "" {
		t.Fatalf("DL row3 = %q want empty", got)
	}
	// REP
	s = newTest(10, 2, 0)
	s.Write([]byte("abc\x1b[3b"))
	if got := lineText(s, 0); got != "abcccc" {
		t.Fatalf("REP = %q want abcccc", got)
	}
}

// ---------------------------------------------------------------------------
// charsets
// ---------------------------------------------------------------------------

func TestCharsets(t *testing.T) {
	s := newTest(20, 2, 0)
	writeStrs(s, "\x1b(0") // designate G0 = DEC special graphics
	s.Write([]byte("jklm"))
	want := "┘┐┌└"
	if got := lineText(s, 0); got != want {
		t.Fatalf("line drawing = %q want %q", got, want)
	}
	// box drawing: q->─ x->│ p->⎻ (clear the line first: a stale └ sits at cell 3)
	writeStrs(s, "\x1b[1;1H\x1b[2K")
	s.Write([]byte("qxp"))
	if got := lineText(s, 0); got != "─│⎻" {
		t.Fatalf("line drawing 2 = %q want ─│⎻", got)
	}
	// ESC ( B restores G0 to ASCII
	writeStrs(s, "\x1b[2;1H\x1b(B")
	s.Write([]byte("jk"))
	if got := lineText(s, 1); got != "jk" {
		t.Fatalf("after ESC ( B = %q want jk", got)
	}
	// SO activates G1
	s2 := newTest(20, 2, 0)
	writeStrs(s2, "\x1b)0\x0e") // G1 = graphics, activate
	s2.Write([]byte("j"))
	if r := cellAt(s2, 0, 0).Rune; r != '┘' {
		t.Fatalf("SO graphics = %q want ┘", r)
	}
	writeStrs(s2, "\x0f")
	s2.Write([]byte("j"))
	if r := cellAt(s2, 1, 0).Rune; r != 'j' {
		t.Fatalf("SI after SO = %q want j", r)
	}
	// ESC ( B restores ASCII on G0
	s3 := newTest(20, 2, 0)
	writeStrs(s3, "\x1b(0\x1b(B")
	s3.Write([]byte("j"))
	if r := cellAt(s3, 0, 0).Rune; r != 'j' {
		t.Fatalf("ESC ( B = %q want j", r)
	}
}

// ---------------------------------------------------------------------------
// OSC: title, cwd, hyperlinks, 133, 1337, clipboard, notifications
// ---------------------------------------------------------------------------

func TestOSCTitleCwd(t *testing.T) {
	var titles, cwds []string
	s := newTest(20, 4, 0)
	s.SetEvents(Events{
		OnTitle: func(title string) { titles = append(titles, title) },
		OnCwd:   func(cwd string) { cwds = append(cwds, cwd) },
	})
	writeStrs(s, "\x1b]0;My Title\x1b\\")
	if s.Title() != "My Title" {
		t.Fatalf("title = %q", s.Title())
	}
	writeStrs(s, "\x1b]2;Second\x07") // BEL-terminated
	if s.Title() != "Second" {
		t.Fatalf("title2 = %q", s.Title())
	}
	if len(titles) != 2 || titles[0] != "My Title" || titles[1] != "Second" {
		t.Fatalf("title events = %v", titles)
	}
	// OSC 7 file URI
	writeStrs(s, "\x1b]7;file:///home/user/proj\x1b\\")
	if s.Cwd() != "/home/user/proj" {
		t.Fatalf("cwd = %q", s.Cwd())
	}
	// kitty-shell-cwd URI
	writeStrs(s, "\x1b]7;kitty-shell-cwd://host/home/other\x1b\\")
	if s.Cwd() != "/home/other" {
		t.Fatalf("cwd2 = %q", s.Cwd())
	}
	// OSC 9;9 ConEmu
	writeStrs(s, "\x1b]9;9;C:\\Users\\me\x1b\\")
	// not absolute unix path -> ignored by kitty semantics; use unix path:
	writeStrs(s, "\x1b]9;9;/var/tmp\x1b\\")
	if s.Cwd() != "/var/tmp" {
		t.Fatalf("cwd3 = %q", s.Cwd())
	}
	if len(cwds) != 3 {
		t.Fatalf("cwd events = %v", cwds)
	}
	// hyperlink
	var hlID uint32
	s2 := newTest(20, 2, 0)
	writeStrs(s2, "\x1b]8;;http://example.com\x1b\\")
	s2.Write([]byte("link"))
	hlID = cellAt(s2, 0, 0).Hyperlink
	if hlID == 0 {
		t.Fatal("hyperlink not set")
	}
	if u := s2.Hyperlink(hlID); u != "http://example.com" {
		t.Fatalf("hyperlink url = %q", u)
	}
	// id= form
	s3 := newTest(20, 2, 0)
	writeStrs(s3, "\x1b]8;id=42;http://x\x1b\\")
	s3.Write([]byte("z"))
	if u := s3.Hyperlink(cellAt(s3, 0, 0).Hyperlink); u != "http://x" {
		t.Fatalf("hyperlink id form = %q", u)
	}
	// deactivate
	writeStrs(s3, "\x1b]8;;\x1b\\")
	s3.Write([]byte("plain"))
	if cellAt(s3, 1, 0).Hyperlink != 0 {
		t.Fatal("hyperlink should be deactivated")
	}
}

func TestOSC133(t *testing.T) {
	s := newTest(20, 6, 0)
	writeStrs(s, "\x1b]133;A\x1b\\")
	if p := s.Line(s.histCount + 0).Prompt; p != PromptStart {
		t.Fatalf("prompt = %d want PromptStart", p)
	}
	writeStrs(s, "\r\n\x1b]133;A;k=s\x1b\\")
	if p := s.Line(s.histCount + 1).Prompt; p != PromptSecondary {
		t.Fatalf("prompt2 = %d want PromptSecondary", p)
	}
	writeStrs(s, "\r\n\x1b]133;C\x1b\\")
	if p := s.Line(s.histCount + 2).Prompt; p != PromptOutputStart {
		t.Fatalf("prompt3 = %d want PromptOutputStart", p)
	}
	writeStrs(s, "\r\noutput\x1b]133;D;0\x1b\\")
	// D does not change visible state
	if p := s.Line(s.histCount + 3).Prompt; p != PromptNone {
		t.Fatalf("prompt4 = %d want PromptNone", p)
	}
	// unknown sub-command ignored
	writeStrs(s, "\r\n\x1b]133;Z\x1b\\")
	if p := s.Line(s.histCount + 4).Prompt; p != PromptNone {
		t.Fatalf("prompt5 = %d want PromptNone", p)
	}
}

func TestOSC1337AndNotify(t *testing.T) {
	type uv struct{ k, v string }
	var vars []uv
	var notes [][2]string
	s := newTest(20, 4, 0)
	s.SetEvents(Events{
		OnUserVar:      func(k, v string) { vars = append(vars, uv{k, v}) },
		OnNotification: func(title, body string) { notes = append(notes, [2]string{title, body}) },
	})
	writeStrs(s, "\x1b]1337;SetUserVar=in_editor=YWJj\x1b\\")
	if len(vars) != 1 || vars[0].k != "in_editor" || vars[0].v != "abc" {
		t.Fatalf("uservar = %v", vars)
	}
	writeStrs(s, "\x1b]9;hello\x1b\\")
	writeStrs(s, "\x1b]777;notify;Title;Body\x1b\\")
	if len(notes) != 2 {
		t.Fatalf("notifications = %v", notes)
	}
	if notes[0] != [2]string{"", "hello"} || notes[1] != [2]string{"Title", "Body"} {
		t.Fatalf("notifications = %v", notes)
	}
}

func TestOSC52(t *testing.T) {
	type clip struct {
		sel   string
		data  []byte
		query bool
	}
	var clips []clip
	s := newTest(20, 4, 0)
	s.SetEvents(Events{
		OnClipboard: func(sel string, data []byte, query bool) {
			clips = append(clips, clip{sel, data, query})
		},
	})
	// write
	writeStrs(s, "\x1b]52;c;aGVsbG8=\x1b\\")
	if len(clips) != 1 || clips[0].sel != "c" || string(clips[0].data) != "hello" || clips[0].query {
		t.Fatalf("clipboard write = %+v", clips)
	}
	// query
	writeStrs(s, "\x1b]52;p;?\x1b\\")
	if len(clips) != 2 || !clips[1].query || clips[1].sel != "p" || clips[1].data != nil {
		t.Fatalf("clipboard query = %+v", clips)
	}
	// ReplyClipboard
	s.ReplyClipboard("p", []byte("hi"))
	resp := mustResponses(t, s)
	if resp != "\x1b]52;p;aGk=\x1b\\" {
		t.Fatalf("clipboard reply = %q", resp)
	}
}

// ---------------------------------------------------------------------------
// colours: OSC 4/10/11/12/104
// ---------------------------------------------------------------------------

func TestColours(t *testing.T) {
	var changes int
	s := newTest(20, 4, 0)
	s.SetEvents(Events{OnColorChange: func() { changes++ }})
	// query palette entry 1 (default #cd0000)
	writeStrs(s, "\x1b]4;1;?\x1b\\")
	resp := mustResponses(t, s)
	if resp != "\x1b]4;1;rgb:cdcd/0000/0000\x1b\\" {
		t.Fatalf("color query = %q", resp)
	}
	// set entry 1
	writeStrs(s, "\x1b]4;1;#ff8800\x1b\\")
	p := s.Palette()
	if p.Colors[1] != (Color{Kind: ColorRGB, R: 0xff, G: 0x88, B: 0x00}) {
		t.Fatalf("color 1 = %+v", p.Colors[1])
	}
	if changes != 1 {
		t.Fatalf("color changes = %d want 1", changes)
	}
	// query again (16-bit components: r|r<<8)
	writeStrs(s, "\x1b]4;1;?\x1b\\")
	resp = mustResponses(t, s)
	if resp != "\x1b]4;1;rgb:ffff/8888/0000\x1b\\" {
		t.Fatalf("color query 2 = %q", resp)
	}
	// multiple pairs
	writeStrs(s, "\x1b]4;2;?;3;?\x1b\\")
	resp = mustResponses(t, s)
	if resp != "\x1b]4;2;rgb:0000/cdcd/0000\x1b\\\x1b]4;3;rgb:cdcd/cdcd/0000\x1b\\" {
		t.Fatalf("multi query = %q", resp)
	}
	// rgb: spec form
	writeStrs(s, "\x1b]4;5;rgb:11/22/33\x1b\\")
	if s.Palette().Colors[5] != (Color{Kind: ColorRGB, R: 0x11, G: 0x22, B: 0x33}) {
		t.Fatalf("rgb: form = %+v", s.Palette().Colors[5])
	}
	// dynamic colours
	writeStrs(s, "\x1b]11;#102030\x1b\\")
	if s.Palette().BG != (Color{Kind: ColorRGB, R: 0x10, G: 0x20, B: 0x30}) {
		t.Fatalf("OSC 11 = %+v", s.Palette().BG)
	}
	writeStrs(s, "\x1b]11;?\x1b\\")
	resp = mustResponses(t, s)
	if resp != "\x1b]11;rgb:1010/2020/3030\x1b\\" {
		t.Fatalf("OSC 11 query = %q", resp)
	}
	writeStrs(s, "\x1b]12;red\x1b\\") // named colour unsupported -> ignored
	// reset via 111
	writeStrs(s, "\x1b]111\x1b\\")
	if s.Palette().BG != (Color{Kind: ColorRGB, R: 0, G: 0, B: 0}) {
		t.Fatalf("OSC 111 reset = %+v", s.Palette().BG)
	}
	// OSC 104 reset all
	writeStrs(s, "\x1b]4;1;#ffffff\x1b\\")
	writeStrs(s, "\x1b]104\x1b\\")
	if s.Palette().Colors[1] != (Color{Kind: ColorRGB, R: 0xcd, G: 0, B: 0}) {
		t.Fatalf("OSC 104 reset = %+v", s.Palette().Colors[1])
	}
	// Palette() returns a copy
	pal := s.Palette()
	pal.Colors[2] = RGBColor(1, 2, 3)
	if s.Palette().Colors[2] == (Color{Kind: ColorRGB, R: 1, G: 2, B: 3}) {
		t.Fatal("Palette() must return a copy")
	}
	// SetPalette copies in
	custom := DefaultPalette()
	custom.FG = RGBColor(9, 9, 9)
	s.SetPalette(&custom)
	if s.Palette().FG != (Color{Kind: ColorRGB, R: 9, G: 9, B: 9}) {
		t.Fatal("SetPalette")
	}
	// reset restores the configured palette
	writeStrs(s, "\x1b]10;#abcdef\x1b\\")
	s.Reset()
	if s.Palette().FG != (Color{Kind: ColorRGB, R: 9, G: 9, B: 9}) {
		t.Fatalf("reset should restore configured palette, got %+v", s.Palette().FG)
	}
}

func TestDefaultPalette(t *testing.T) {
	p := DefaultPalette()
	if p.FG != (Color{Kind: ColorRGB, R: 0xdd, G: 0xdd, B: 0xdd}) {
		t.Fatalf("fg = %+v", p.FG)
	}
	if p.BG != (Color{Kind: ColorRGB, R: 0, G: 0, B: 0}) {
		t.Fatalf("bg = %+v", p.BG)
	}
	if p.Cursor != (Color{Kind: ColorRGB, R: 0xcc, G: 0xcc, B: 0xcc}) {
		t.Fatalf("cursor = %+v", p.Cursor)
	}
	if p.Colors[0] != (Color{Kind: ColorRGB, R: 0, G: 0, B: 0}) ||
		p.Colors[1] != (Color{Kind: ColorRGB, R: 0xcd, G: 0, B: 0}) ||
		p.Colors[7] != (Color{Kind: ColorRGB, R: 0xe5, G: 0xe5, B: 0xe5}) ||
		p.Colors[12] != (Color{Kind: ColorRGB, R: 0x5c, G: 0x5c, B: 0xff}) {
		t.Fatalf("ansi palette wrong: %+v", p.Colors[:16])
	}
	// cube: 16 = (0,0,0), 21 = (0,0,9ff->ff)? 16+5 = blue 5 -> (0,0,0xff)
	if p.Colors[16] != (Color{Kind: ColorRGB, R: 0, G: 0, B: 0}) {
		t.Fatalf("cube 16 = %+v", p.Colors[16])
	}
	if p.Colors[21] != (Color{Kind: ColorRGB, R: 0, G: 0, B: 0xff}) {
		t.Fatalf("cube 21 = %+v", p.Colors[21])
	}
	if p.Colors[231] != (Color{Kind: ColorRGB, R: 0xff, G: 0xff, B: 0xff}) {
		t.Fatalf("cube 231 = %+v", p.Colors[231])
	}
	// greyscale 232 = 8,8,8; 255 = 238
	if p.Colors[232] != (Color{Kind: ColorRGB, R: 8, G: 8, B: 8}) {
		t.Fatalf("grey 232 = %+v", p.Colors[232])
	}
	if p.Colors[255] != (Color{Kind: ColorRGB, R: 238, G: 238, B: 238}) {
		t.Fatalf("grey 255 = %+v", p.Colors[255])
	}
}

// ---------------------------------------------------------------------------
// responses: DA, DSR, DECRQM, DECRQSS, size reports, keyboard query
// ---------------------------------------------------------------------------

func TestResponses(t *testing.T) {
	s := newTest(80, 24, 0)
	// primary DA
	writeStrs(s, "\x1b[c")
	if r := mustResponses(t, s); r != "\x1b[?62;52;c" {
		t.Fatalf("DA1 = %q", r)
	}
	// secondary DA
	writeStrs(s, "\x1b[>c")
	if r := mustResponses(t, s); r != "\x1b[>1;4000;51c" {
		t.Fatalf("DA2 = %q", r)
	}
	// DSR 5
	writeStrs(s, "\x1b[5n")
	if r := mustResponses(t, s); r != "\x1b[0n" {
		t.Fatalf("DSR5 = %q", r)
	}
	// DSR 6 at known position: row=y+1 first, then x+1
	writeStrs(s, "\x1b[3;4H\x1b[6n")
	if r := mustResponses(t, s); r != "\x1b[3;4R" {
		t.Fatalf("DSR6 = %q", r)
	}
	// DECRQM: mode 25 (cursor visible, default set)
	writeStrs(s, "\x1b[?25$p")
	if r := mustResponses(t, s); r != "\x1b[?25;1$y" {
		t.Fatalf("DECRQM 25 = %q", r)
	}
	// DECRQM: mode 7 off then on
	writeStrs(s, "\x1b[?7l\x1b[?7$p")
	if r := mustResponses(t, s); r != "\x1b[?7;2$y" {
		t.Fatalf("DECRQM 7 off = %q", r)
	}
	writeStrs(s, "\x1b[?7h\x1b[?7$p")
	if r := mustResponses(t, s); r != "\x1b[?7;1$y" {
		t.Fatalf("DECRQM 7 on = %q", r)
	}
	// DECRQM non-private LNM
	writeStrs(s, "\x1b[20$p")
	if r := mustResponses(t, s); r != "\x1b[20;2$y" {
		t.Fatalf("DECRQM 20 = %q", r)
	}
	writeStrs(s, "\x1b[20h\x1b[20$p")
	if r := mustResponses(t, s); r != "\x1b[20;1$y" {
		t.Fatalf("DECRQM 20 on = %q", r)
	}
	// DECRQM unknown mode -> 0
	writeStrs(s, "\x1b[?12345$p")
	if r := mustResponses(t, s); r != "\x1b[?12345;0$y" {
		t.Fatalf("DECRQM unknown = %q", r)
	}
	// DECRQSS: DECSTBM
	writeStrs(s, "\x1b[3;5r")
	writeStrs(s, "\x1bP$qr\x1b\\")
	if r := mustResponses(t, s); r != "\x1bP1$r3;5r\x1b\\" {
		t.Fatalf("DECRQSS r = %q", r)
	}
	// DECRQSS: cursor style (default -> 1)
	writeStrs(s, "\x1bP$q q\x1b\\")
	if r := mustResponses(t, s); r != "\x1bP1$r1 q\x1b\\" {
		t.Fatalf("DECRQSS q = %q", r)
	}
	// cursor style after DECSCUSR 5 (beam blinking)
	writeStrs(s, "\x1b[5 q\x1bP$q q\x1b\\")
	if r := mustResponses(t, s); r != "\x1bP1$r5 q\x1b\\" {
		t.Fatalf("DECRQSS q beam = %q", r)
	}
	// DECRQSS: unknown -> 0$r
	writeStrs(s, "\x1bP$qq\x1b\\")
	if r := mustResponses(t, s); r != "\x1bP0$r\x1b\\" {
		t.Fatalf("DECRQSS unknown = %q", r)
	}
	// window size reports
	writeStrs(s, "\x1b[18t")
	if r := mustResponses(t, s); r != "\x1b[8;24;80t" {
		t.Fatalf("CSI 18t = %q", r)
	}
	writeStrs(s, "\x1b[16t")
	if r := mustResponses(t, s); r != "\x1b[6;16;8t" {
		t.Fatalf("CSI 16t = %q", r)
	}
	writeStrs(s, "\x1b[14t")
	if r := mustResponses(t, s); r != "\x1b[4;384;640t" {
		t.Fatalf("CSI 14t = %q", r)
	}
	// XTVERSION
	writeStrs(s, "\x1b[>q")
	if r := mustResponses(t, s); r != "\x1bP>|kitty(0.51.1)\x1b\\" {
		t.Fatalf("XTVERSION = %q", r)
	}
	// no responses when nothing pending
	if r := s.TakeResponses(); r != nil {
		t.Fatalf("expected no responses, got %q", r)
	}
}

func TestCursorShapeAPI(t *testing.T) {
	s := newTest(10, 4, 0)
	shape, blink := s.CursorShape()
	if shape != 0 || !blink {
		t.Fatalf("default shape = %d blink=%v want 0/true", shape, blink)
	}
	writeStrs(s, "\x1b[5 q") // beam blinking
	shape, blink = s.CursorShape()
	if shape != 1 || !blink {
		t.Fatalf("beam = %d %v", shape, blink)
	}
	writeStrs(s, "\x1b[6 q") // beam steady
	shape, blink = s.CursorShape()
	if shape != 1 || blink {
		t.Fatalf("beam steady = %d %v", shape, blink)
	}
	writeStrs(s, "\x1b[3 q") // underline blinking
	shape, _ = s.CursorShape()
	if shape != 2 {
		t.Fatalf("underline = %d", shape)
	}
	writeStrs(s, "\x1b[2 q") // block steady
	shape, blink = s.CursorShape()
	if shape != 0 || blink {
		t.Fatalf("block steady = %d %v", shape, blink)
	}
	// DECTCEM
	if !s.CursorVisible() {
		t.Fatal("cursor should be visible by default")
	}
	writeStrs(s, "\x1b[?25l")
	if s.CursorVisible() {
		t.Fatal("cursor should be hidden")
	}
	writeStrs(s, "\x1b[?25h")
	if !s.CursorVisible() {
		t.Fatal("cursor should be visible again")
	}
}

// ---------------------------------------------------------------------------
// kitty keyboard protocol
// ---------------------------------------------------------------------------

func TestKeyFlags(t *testing.T) {
	s := newTest(20, 4, 0)
	if s.KeyFlags() != 0 {
		t.Fatalf("initial flags = %d", s.KeyFlags())
	}
	writeStrs(s, "\x1b[?u")
	if r := mustResponses(t, s); r != "\x1b[?0u" {
		t.Fatalf("query = %q", r)
	}
	// set (replace)
	writeStrs(s, "\x1b[=3u")
	if s.KeyFlags() != 3 {
		t.Fatalf("flags = %d want 3", s.KeyFlags())
	}
	writeStrs(s, "\x1b[?u")
	if r := mustResponses(t, s); r != "\x1b[?3u" {
		t.Fatalf("query = %q", r)
	}
	// OR
	writeStrs(s, "\x1b[=4;2u")
	if s.KeyFlags() != 7 {
		t.Fatalf("OR flags = %d want 7", s.KeyFlags())
	}
	// clear
	writeStrs(s, "\x1b[=3;3u")
	if s.KeyFlags() != 4 {
		t.Fatalf("clear flags = %d want 4", s.KeyFlags())
	}
	// push/pop
	writeStrs(s, "\x1b[>1u")
	if s.KeyFlags() != 1 {
		t.Fatalf("pushed flags = %d want 1", s.KeyFlags())
	}
	writeStrs(s, "\x1b[>2u")
	if s.KeyFlags() != 2 {
		t.Fatalf("pushed flags 2 = %d want 2", s.KeyFlags())
	}
	writeStrs(s, "\x1b[?u")
	if r := mustResponses(t, s); r != "\x1b[?2u" {
		t.Fatalf("query = %q", r)
	}
	writeStrs(s, "\x1b[<1u")
	if s.KeyFlags() != 1 {
		t.Fatalf("popped flags = %d want 1", s.KeyFlags())
	}
	writeStrs(s, "\x1b[<1u")
	if s.KeyFlags() != 4 {
		t.Fatalf("popped to base = %d want 4", s.KeyFlags())
	}
	writeStrs(s, "\x1b[<5u") // pop everything
	if s.KeyFlags() != 0 {
		t.Fatalf("popped all = %d want 0", s.KeyFlags())
	}
	// per-screen stacks
	writeStrs(s, "\x1b[=9u")
	writeStrs(s, "\x1b[?1049h")
	if s.KeyFlags() != 0 {
		t.Fatalf("alt flags = %d want 0", s.KeyFlags())
	}
	writeStrs(s, "\x1b[=5u")
	if s.KeyFlags() != 5 {
		t.Fatalf("alt flags = %d want 5", s.KeyFlags())
	}
	writeStrs(s, "\x1b[?1049l")
	if s.KeyFlags() != 9 {
		t.Fatalf("main flags after alt = %d want 9", s.KeyFlags())
	}
	// flags are masked to 0x3f
	writeStrs(s, "\x1b[=999u")
	if s.KeyFlags() != 999&0x3f {
		t.Fatalf("masked flags = %d", s.KeyFlags())
	}
}

// ---------------------------------------------------------------------------
// kitty graphics protocol
// ---------------------------------------------------------------------------

func rgba2x2() []byte {
	// 2x2 RGBA: red, green, blue, white
	return []byte{
		255, 0, 0, 255, 0, 255, 0, 255,
		0, 0, 255, 255, 255, 255, 255, 255,
	}
}

func TestGraphicsTransmitPlace(t *testing.T) {
	s := newTest(20, 10, 0)
	b64 := base64.StdEncoding.EncodeToString(rgba2x2())
	writeStrs(s, "\x1b[5;7H") // cursor to (6,4)
	writeStrs(s, fmt.Sprintf("\x1b_Ga=T,f=32,s=2,v=2,i=7;%s\x1b\\", b64))
	// response
	if r := mustResponses(t, s); r != "\x1b_Gi=7;OK\x1b\\" {
		t.Fatalf("graphics response = %q", r)
	}
	imgs := s.Images()
	if len(imgs) != 1 {
		t.Fatalf("images = %d want 1", len(imgs))
	}
	img := imgs[0]
	if img.ID != 7 || img.W != 2 || img.H != 2 {
		t.Fatalf("image = %+v", img)
	}
	if !bytes.Equal(img.Pix, rgba2x2()) {
		t.Fatalf("pix mismatch: %v", img.Pix)
	}
	if len(img.Placements) != 1 {
		t.Fatalf("placements = %d want 1", len(img.Placements))
	}
	p := img.Placements[0]
	if p.Col != 6 || p.Row != 4 || p.Cols != 1 || p.Rows != 1 {
		t.Fatalf("placement = %+v want col 6 row 4", p)
	}
	// cursor moved past the image (C=0 default): x += 1, y += 0
	if x, y := s.Cursor(); x != 7 || y != 4 {
		t.Fatalf("cursor after place = %d,%d want 7,4", x, y)
	}
	// query the image: loads and validates the data, answers OK, and does not
	// store anything nor replace the existing image
	writeStrs(s, fmt.Sprintf("\x1b_Ga=q,i=7,f=32,s=2,v=2;%s\x1b\\", b64))
	if r := mustResponses(t, s); r != "\x1b_Gi=7;OK\x1b\\" {
		t.Fatalf("query response = %q", r)
	}
	if imgs := s.Images(); len(imgs) != 1 || imgs[0].ID != 7 || imgs[0].W != 2 {
		t.Fatalf("query disturbed stored images: %d", len(imgs))
	}
	// a query with bad data answers an error
	writeStrs(s, "\x1b_Ga=q,i=99,f=32,s=3,v=3;AAAA\x1b\\")
	if r := mustResponses(t, s); !strings.Contains(r, "EINVAL") {
		t.Fatalf("bad query response = %q", r)
	}
	// put with explicit placement size and C=1 (no cursor move)
	writeStrs(s, "\x1b[1;1H\x1b_Ga=p,i=7,c=3,r=2,C=1,p=3\x1b\\")
	if r := mustResponses(t, s); r != "\x1b_Gi=7,p=3;OK\x1b\\" {
		t.Fatalf("put response = %q", r)
	}
	if x, y := s.Cursor(); x != 0 || y != 0 {
		t.Fatalf("cursor with C=1 = %d,%d want 0,0", x, y)
	}
	if len(img.Placements) != 2 {
		t.Fatalf("placements = %d want 2", len(img.Placements))
	}
	p2 := img.Placements[1]
	if p2.Col != 0 || p2.Row != 0 || p2.Cols != 3 || p2.Rows != 2 || p2.ID != 3 {
		t.Fatalf("placement 2 = %+v", p2)
	}
	// delete
	writeStrs(s, "\x1b_Ga=d,i=7\x1b\\")
	if r := mustResponses(t, s); r != "" {
		t.Fatalf("delete response = %q", r)
	}
	if len(s.Images()) != 0 {
		t.Fatalf("images after delete = %d", len(s.Images()))
	}
	// put missing image -> ENOENT
	writeStrs(s, "\x1b_Ga=p,i=42\x1b\\")
	r := mustResponses(t, s)
	if !strings.HasPrefix(r, "\x1b_Gi=42;ENOENT:") || !strings.HasSuffix(r, "\x1b\\") {
		t.Fatalf("put missing = %q", r)
	}
}

func TestGraphicsChunked(t *testing.T) {
	s := newTest(20, 10, 0)
	data := rgba2x2()
	// split base64 into two chunks; first chunk m=1, second m=0
	full := base64.StdEncoding.EncodeToString(data)
	half := len(full) / 2
	half -= half % 4
	c1 := full[:half]
	c2 := full[half:]
	writeStrs(s, fmt.Sprintf("\x1b_Gf=32,s=2,v=2,i=3,m=1;%s\x1b\\", c1))
	writeStrs(s, fmt.Sprintf("\x1b_Gm=0;%s\x1b\\", c2))
	if r := mustResponses(t, s); r != "\x1b_Gi=3;OK\x1b\\" {
		t.Fatalf("chunked response = %q", r)
	}
	imgs := s.Images()
	if len(imgs) != 1 || imgs[0].ID != 3 || !bytes.Equal(imgs[0].Pix, data) {
		t.Fatalf("chunked image = %+v", imgs)
	}
}

func TestGraphicsFormats(t *testing.T) {
	// f=24 RGB
	s := newTest(20, 10, 0)
	rgb := []byte{1, 2, 3, 4, 5, 6} // 2x1
	b64 := base64.StdEncoding.EncodeToString(rgb)
	writeStrs(s, fmt.Sprintf("\x1b_Gf=24,s=2,v=1,i=1,C=1;%s\x1b\\", b64))
	if r := mustResponses(t, s); r != "\x1b_Gi=1;OK\x1b\\" {
		t.Fatalf("f24 response = %q", r)
	}
	img := s.Images()[0]
	want := []byte{1, 2, 3, 255, 4, 5, 6, 255}
	if !bytes.Equal(img.Pix, want) {
		t.Fatalf("f24 pix = %v want %v", img.Pix, want)
	}
	// f=100 PNG
	var pngBuf bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, 3, 2))
	im.Set(0, 0, color.RGBA{10, 20, 30, 255})
	png.Encode(&pngBuf, im)
	s2 := newTest(20, 10, 0)
	writeStrs(s2, fmt.Sprintf("\x1b_Gf=100,i=2,C=1;%s\x1b\\", base64.StdEncoding.EncodeToString(pngBuf.Bytes())))
	if r := mustResponses(t, s2); r != "\x1b_Gi=2;OK\x1b\\" {
		t.Fatalf("png response = %q", r)
	}
	img2 := s2.Images()[0]
	if img2.W != 3 || img2.H != 2 {
		t.Fatalf("png dims = %dx%d", img2.W, img2.H)
	}
	if img2.Pix[0] != 10 || img2.Pix[1] != 20 || img2.Pix[2] != 30 || img2.Pix[3] != 255 {
		t.Fatalf("png pixel = %v", img2.Pix[:4])
	}
	// o=z zlib compression
	s3 := newTest(20, 10, 0)
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	zw.Write(rgba2x2())
	zw.Close()
	writeStrs(s3, fmt.Sprintf("\x1b_Gf=32,s=2,v=2,i=4,o=z,C=1;%s\x1b\\", base64.StdEncoding.EncodeToString(zbuf.Bytes())))
	if r := mustResponses(t, s3); r != "\x1b_Gi=4;OK\x1b\\" {
		t.Fatalf("zlib response = %q", r)
	}
	if !bytes.Equal(s3.Images()[0].Pix, rgba2x2()) {
		t.Fatal("zlib decode mismatch")
	}
	// q=1 suppresses OK, q=2 suppresses everything
	s4 := newTest(20, 10, 0)
	writeStrs(s4, fmt.Sprintf("\x1b_Gf=32,s=2,v=2,i=5,q=1,C=1;%s\x1b\\", base64.StdEncoding.EncodeToString(rgba2x2())))
	if r := mustResponses(t, s4); r != "" {
		t.Fatalf("q=1 response = %q", r)
	}
	writeStrs(s4, fmt.Sprintf("\x1b_Gf=32,s=2,v=2,i=6,q=2,C=1;%s\x1b\\", base64.StdEncoding.EncodeToString(rgba2x2())))
	if r := mustResponses(t, s4); r != "" {
		t.Fatalf("q=2 response = %q", r)
	}
	// q=1 still reports errors: bad dimensions
	writeStrs(s4, "\x1b_Gf=32,s=3,v=3,i=8,q=1,C=1;AAAA\x1b\\")
	r := mustResponses(t, s4)
	if !strings.Contains(r, "EINVAL") {
		t.Fatalf("q=1 error response = %q", r)
	}
	// unsupported format
	writeStrs(s4, "\x1b_Gf=16,i=9,C=1;AA\x1b\\")
	if r := mustResponses(t, s4); !strings.Contains(r, "ENOTSUPPORTED") {
		t.Fatalf("f=16 response = %q", r)
	}
	// unsupported transmission type
	writeStrs(s4, "\x1b_Gt=s,i=10;AA\x1b\\")
	if r := mustResponses(t, s4); !strings.Contains(r, "ENOTSUPPORTED") {
		t.Fatalf("t=s response = %q", r)
	}
	// animation actions
	writeStrs(s4, "\x1b_Ga=f,i=10\x1b\\")
	if r := mustResponses(t, s4); !strings.Contains(r, "ENOTSUPPORTED") {
		t.Fatalf("a=f response = %q", r)
	}
	// dimension mismatch error
	writeStrs(s4, fmt.Sprintf("\x1b_Gf=32,s=2,v=2,i=11,C=1;%s\x1b\\", base64.StdEncoding.EncodeToString([]byte{1, 2, 3})))
	if r := mustResponses(t, s4); !strings.Contains(r, "EINVAL") {
		t.Fatalf("mismatch response = %q", r)
	}
}

func TestGraphicsFileTransmit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "img.png")
	var pngBuf bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, 2, 2))
	im.Set(1, 1, color.RGBA{1, 2, 3, 4})
	png.Encode(&pngBuf, im)
	if err := os.WriteFile(path, pngBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTest(20, 10, 0)
	encodedPath := base64.StdEncoding.EncodeToString([]byte(path))
	writeStrs(s, fmt.Sprintf("\x1b_Gf=100,t=f,i=20,C=1;%s\x1b\\", encodedPath))
	if r := mustResponses(t, s); r != "\x1b_Gi=20;OK\x1b\\" {
		t.Fatalf("file transmit response = %q", r)
	}
	img := s.Images()[0]
	if img.W != 2 || img.H != 2 {
		t.Fatalf("file image dims = %dx%d", img.W, img.H)
	}
	// missing file -> EBADF error
	s2 := newTest(20, 10, 0)
	missing := base64.StdEncoding.EncodeToString([]byte(filepath.Join(dir, "nope.png")))
	writeStrs(s2, fmt.Sprintf("\x1b_Gf=100,t=f,i=21;%s\x1b\\", missing))
	r := mustResponses(t, s2)
	if !strings.Contains(r, "EBADF:Failed to read image file") {
		t.Fatalf("missing file response = %q", r)
	}
}

func TestGraphicsPlacementScrolls(t *testing.T) {
	s := newTest(10, 5, 100)
	b64 := base64.StdEncoding.EncodeToString(rgba2x2())
	writeStrs(s, fmt.Sprintf("\x1b_Ga=T,f=32,s=2,v=2,i=1,C=1;%s\x1b\\", b64))
	mustResponses(t, s)
	// placement at row 0 (cursor was at 0,0), Rows=1
	img := imageByID(s, 1)
	if len(img.Placements) != 1 || img.Placements[0].Row != 0 {
		t.Fatalf("initial placement = %+v", img.Placements)
	}
	// 5 linefeeds from row 0 scroll the screen once; the placement (Rows=1)
	// then sits above the top and is removed.
	for i := 0; i < 5; i++ {
		s.Write([]byte("\n"))
	}
	img = imageByID(s, 1)
	if len(img.Placements) != 0 {
		t.Fatalf("placement after scroll off top = %+v", img.Placements)
	}
	// place again at row 2, scroll twice: row 2 -> 1 -> 0
	writeStrs(s, "\x1b[3;1H")
	writeStrs(s, fmt.Sprintf("\x1b_Ga=T,f=32,s=2,v=2,i=2,C=1;%s\x1b\\", b64))
	mustResponses(t, s)
	for i := 0; i < 4; i++ {
		s.Write([]byte("\n"))
	}
	img = imageByID(s, 2)
	if len(img.Placements) != 1 || img.Placements[0].Row != 0 {
		t.Fatalf("placement after 2 scrolls = %+v", img.Placements)
	}
	// erase the screen: placement removed
	writeStrs(s, "\x1b[2J")
	img = imageByID(s, 2)
	if len(img.Placements) != 0 {
		t.Fatalf("placement after ED2 = %+v", img.Placements)
	}
}

// ---------------------------------------------------------------------------
// modes
// ---------------------------------------------------------------------------

func TestModes(t *testing.T) {
	s := newTest(20, 6, 0)
	if s.ModeAutoWrap() != true {
		t.Fatal("DECAWM default on")
	}
	if s.ModeInsert() || s.ModeNewline() || s.ModeApplicationCursorKeys() || s.ModeApplicationKeypad() || s.ModeBracketedPaste() || s.ModeFocusReporting() {
		t.Fatal("modes default off")
	}
	writeStrs(s, "\x1b[4h\x1b[20h\x1b[?1h\x1b[?66h\x1b[?2004h\x1b[?1004h")
	if !s.ModeInsert() || !s.ModeNewline() || !s.ModeApplicationCursorKeys() || !s.ModeApplicationKeypad() || !s.ModeBracketedPaste() || !s.ModeFocusReporting() {
		t.Fatal("modes not set")
	}
	writeStrs(s, "\x1b[4l\x1b[20l\x1b[?1l\x1b[?66l\x1b[?2004l\x1b[?1004l")
	if s.ModeInsert() || s.ModeNewline() || s.ModeApplicationCursorKeys() || s.ModeApplicationKeypad() || s.ModeBracketedPaste() || s.ModeFocusReporting() {
		t.Fatal("modes not reset")
	}
	// ESC = / ESC >
	writeStrs(s, "\x1b=")
	if !s.ModeApplicationKeypad() {
		t.Fatal("DECKPAM")
	}
	writeStrs(s, "\x1b>")
	if s.ModeApplicationKeypad() {
		t.Fatal("DECKPNM")
	}
	// mouse modes: a single tracking level (1000 < 1002 < 1003) and a single
	// reporting protocol, so enabling 1003 also enables drag/click reporting
	writeStrs(s, "\x1b[?1003h\x1b[?1006h")
	c, d, m, sgr, u := s.MouseMode()
	if !c || !d || !m || !sgr || u {
		t.Fatalf("mouse modes = %v %v %v %v %v", c, d, m, sgr, u)
	}
	writeStrs(s, "\x1b[?1005h") // switching protocol replaces SGR
	if c, d, m, sgr, u = s.MouseMode(); !c || !d || !m || sgr || !u {
		t.Fatalf("after 1005h: mouse modes = %v %v %v %v %v", c, d, m, sgr, u)
	}
	writeStrs(s, "\x1b[?1003l\x1b[?1005l")
	if c, d, m, sgr, u = s.MouseMode(); c || d || m || sgr || u {
		t.Fatal("mouse modes not reset")
	}
	// IRM: insert mode
	s2 := newTest(10, 2, 0)
	writeStrs(s2, "\x1b[4h")
	s2.Write([]byte("xy\x1b[1;1Hz"))
	// 'x','y' drawn; then CUP to (0,0) and draw 'z' with IRM -> shifts right
	if r := cellAt(s2, 0, 0).Rune; r != 'z' {
		t.Fatalf("IRM cell0 = %q want z", r)
	}
	if r := cellAt(s2, 1, 0).Rune; r != 'x' {
		t.Fatalf("IRM cell1 = %q want x", r)
	}
	// LNM: LF also CR
	s3 := newTest(10, 2, 0)
	writeStrs(s3, "\x1b[20h")
	s3.Write([]byte("ab\ncd"))
	if x, y := s3.Cursor(); x != 2 || y != 1 {
		t.Fatalf("LNM cursor = %d,%d want 2,1", x, y)
	}
	// DECSTR soft reset: modes reset, contents kept
	s4 := newTest(10, 2, 0)
	writeStrs(s4, "\x1b[4hhello\x1b[!p")
	if s4.ModeInsert() {
		t.Fatal("DECSTR should reset IRM")
	}
	if got := lineText(s4, 0); got != "hello" {
		t.Fatalf("DECSTR should keep contents, got %q", got)
	}
	// RIS: everything cleared
	s5 := newTest(10, 2, 0)
	writeStrs(s5, "\x1b[4hhello\x1bc")
	if s5.ModeInsert() {
		t.Fatal("RIS should reset IRM")
	}
	if got := lineText(s5, 0); got != "" {
		t.Fatalf("RIS should clear, got %q", got)
	}
	if x, y := s5.Cursor(); x != 0 || y != 0 {
		t.Fatalf("RIS cursor = %d,%d", x, y)
	}
	// DEACSM/DECSACE store
	writeStrs(s5, "\x1b[*x") // no param -> 0
	// save/restore cursor per buffer
	s6 := newTest(10, 2, 0)
	writeStrs(s6, "\x1b[2;3H\x1b7\x1b[1;1H\x1b8")
	if x, y := s6.Cursor(); x != 2 || y != 1 {
		t.Fatalf("DECSC/DECRC = %d,%d want 2,1", x, y)
	}
	writeStrs(s6, "\x1b[u") // CSI u restores
	if x, y := s6.Cursor(); x != 2 || y != 1 {
		t.Fatalf("CSI u = %d,%d want 2,1", x, y)
	}
	writeStrs(s6, "\x1b[1;1H\x1b[s\x1b[5;5H\x1b[u")
	if x, y := s6.Cursor(); x != 0 || y != 0 {
		t.Fatalf("CSI s/u = %d,%d want 0,0", x, y)
	}
}

// ---------------------------------------------------------------------------
// resize, version, reset
// ---------------------------------------------------------------------------

func TestResizeVersion(t *testing.T) {
	s := newTest(10, 4, 10)
	v0 := s.Version()
	s.Write([]byte("hello"))
	if s.Version() == v0 {
		t.Fatal("version should bump on write")
	}
	v1 := s.Version()
	writeStrs(s, "\x1b[1;1H")
	if s.Version() <= v1 {
		t.Fatal("version should bump on cursor move")
	}
	s.Resize(20, 6)
	if s.Cols() != 20 || s.Rows() != 6 {
		t.Fatalf("resize = %dx%d", s.Cols(), s.Rows())
	}
	if s.Version() <= v1 {
		t.Fatal("version should bump on resize")
	}
	if x, y := s.Cursor(); x > 19 || y > 5 {
		t.Fatalf("cursor after resize = %d,%d", x, y)
	}
	// shrink keeps content anchored at the bottom rows
	s2 := newTest(5, 4, 0)
	s2.Write([]byte("aaa\r\nbbb\r\nccc\r\nddd"))
	s2.Resize(5, 2)
	if got := lineText(s2, 0); got != "ccc" {
		t.Fatalf("after shrink row0 = %q want ccc", got)
	}
	if got := lineText(s2, 1); got != "ddd" {
		t.Fatalf("after shrink row1 = %q want ddd", got)
	}
	// grow adds blank rows at the bottom
	s2.Resize(5, 4)
	if got := lineText(s2, 3); got != "" {
		t.Fatalf("after grow row3 = %q want empty", got)
	}
	if got := lineText(s2, 0); got != "ccc" {
		t.Fatalf("after grow row0 = %q want ccc", got)
	}
}

// ---------------------------------------------------------------------------
// sequences split across Write calls, oversized OSC, robustness
// ---------------------------------------------------------------------------

func TestSplitSequences(t *testing.T) {
	s := newTest(20, 4, 0)
	writeStrs(s, "\x1b", "[", "3", "1", "m", "x")
	if cellAt(s, 0, 0).Attr.FG != IndexedColor(1) {
		t.Fatal("split SGR failed")
	}
	// split OSC with ST split across writes
	writeStrs(s, "\x1b", "]0;Ti", "tle", "\x1b", "\\")
	if s.Title() != "Title" {
		t.Fatalf("split OSC title = %q", s.Title())
	}
	// ESC at end of write, ST continuation next write
	s2 := newTest(20, 4, 0)
	writeStrs(s2, "\x1b]2;Split")
	writeStrs(s2, "\x1b\\")
	if s2.Title() != "Split" {
		t.Fatalf("straddling ST title = %q", s2.Title())
	}
	// ESC payload then non-backslash: ESC was payload
	s3 := newTest(20, 4, 0)
	writeStrs(s3, "\x1b]0;A")
	writeStrs(s3, "\x1bX") // ESC not followed by \ -> payload
	writeStrs(s3, "\x1b\\")
	if s3.Title() != "A\x1bX" {
		t.Fatalf("ESC payload title = %q", s3.Title())
	}
	// split CSI with parameters across writes
	s4 := newTest(20, 10, 0)
	writeStrs(s4, "\x1b[", "10", ";", "5", "H")
	if x, y := s4.Cursor(); x != 4 || y != 9 {
		t.Fatalf("split CUP = %d,%d want 4,9", x, y)
	}
	// split ESC two-char sequence
	s5 := newTest(20, 4, 0)
	writeStrs(s5, "\x1b(")
	writeStrs(s5, "0")
	s5.Write([]byte("j"))
	if r := cellAt(s5, 0, 0).Rune; r != '┘' {
		t.Fatalf("split designate = %q", r)
	}
}

func TestOversizedOSC(t *testing.T) {
	s := newTest(20, 4, 0)
	// 2 MiB OSC string: must be dropped gracefully
	huge := "\x1b]0;" + strings.Repeat("x", 2*1024*1024) + "\x1b\\"
	s.Write([]byte(huge))
	if s.Title() != "" {
		t.Fatal("oversized OSC should be dropped")
	}
	// the terminal still works afterwards
	s.Write([]byte("\x1b]0;ok\x1b\\hello"))
	if s.Title() != "ok" {
		t.Fatalf("title after oversized = %q", s.Title())
	}
	if r := lineText(s, 0); !strings.Contains(r, "hello") {
		t.Fatalf("text after oversized = %q", r)
	}
}

func TestFuzzRobustness(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	s := newTest(24, 8, 50)
	s.SetEvents(Events{
		OnBell:         func() {},
		OnTitle:        func(string) {},
		OnCwd:          func(string) {},
		OnClipboard:    func(string, []byte, bool) {},
		OnUserVar:      func(string, string) {},
		OnNotification: func(string, string) {},
		OnColorChange:  func() {},
	})
	// random bytes
	buf := make([]byte, 64*1024)
	for iter := 0; iter < 20; iter++ {
		rng.Read(buf)
		// feed in random chunks to also split sequences
		i := 0
		for i < len(buf) {
			n := 1 + rng.Intn(7)
			if i+n > len(buf) {
				n = len(buf) - i
			}
			s.Write(buf[i : i+n])
			i += n
			if rng.Intn(4) == 0 {
				_ = s.TakeResponses()
			}
		}
		_ = s.TotalLines()
		_ = s.Version()
	}
	// truncated escape sequences
	trunc := []string{
		"\x1b", "\x1b[", "\x1b[0", "\x1b[;", "\x1b[?1", "\x1b]0", "\x1b]0;abc",
		"\x1bP", "\x1bP$q", "\x1b_", "\x1b_Ga=T,f=32,s=2,v=2,i=1;AAAA",
		"\x1b_Ga=T,f=32,s=2,v=2,i=1,AAAA", "\x1b(", "\x1b)", "\x1b%", "\x1b#",
		"\x1b[99999999999999999999H", "\x1b[1;2;3;4;5;6;7;8;9;10;11;12;13;14;15;16;17;18;19;20;21m",
		"\x1b[38;2;1;2", "\x1b[38:m", "\x1b[:m", "\x1b[::m", "\x1b[m\x1b[m\x1b[m",
		"\x18\x1a\x1b[1;1H\x07\x08\x0b\x0c\x0e\x0f",
		"\xc3\x28\xe0\xa0\x80\xff\xfe\xf0\x90\x28",
		"\x1b]52;c;!!!notbase64\x1b\\", "\x1b]52;\x1b\\", "\x1b]133;\x1b\\",
		"\x1b]1337;SetUserVar=\x1b\\", "\x1b[?999999$p", "\x1bP$qqq\x1b\\",
		"\x1b[t", "\x1b[22t", "\x1b[?1049h\x1b[?1049l", "\x1b[?1049h\x1b[999x",
		"\x1b[0I\x1b[0m\x1b[0b\x1b[0J\x1b[0K\x1b[0L\x1b[0M\x1b[0P\x1b[0S\x1b[0T\x1b[0X",
	}
	for _, seq := range trunc {
		for i := 0; i <= len(seq); i++ {
			s2 := newTest(12, 5, 10)
			s2.Write([]byte(seq[:i]))
			s2.Write([]byte(seq[i:]))
			s2.Write([]byte("tail"))
			_ = s2.TakeResponses()
			_ = s2.TotalLines()
		}
	}
	// random valid-ish escape sequences
	for iter := 0; iter < 2000; iter++ {
		var b strings.Builder
		n := 1 + rng.Intn(30)
		for j := 0; j < n; j++ {
			switch rng.Intn(6) {
			case 0:
				b.WriteByte(byte(rng.Intn(256)))
			case 1:
				b.WriteString("\x1b[")
				b.WriteString(fmt.Sprint(rng.Intn(100)))
				b.WriteByte(byte('A' + rng.Intn(26)))
			case 2:
				b.WriteString("\x1b]")
				b.WriteString(fmt.Sprint(rng.Intn(200)))
				b.WriteString(";payload\x1b\\")
			case 3:
				b.WriteString("\x1b_Gi=")
				b.WriteString(fmt.Sprint(rng.Intn(10)))
				b.WriteString("\x1b\\")
			case 4:
				b.WriteString("\x1b[?")
				b.WriteString(fmt.Sprint(rng.Intn(3000)))
				b.WriteString("$p")
			case 5:
				b.WriteString("\x1bP$q")
				b.WriteString("r\x1b\\")
			}
		}
		s.Write([]byte(b.String()))
		if iter%100 == 0 {
			_ = s.TakeResponses()
			_ = s.Line(0)
		}
	}
	_ = s.TakeResponses()
}

// ---------------------------------------------------------------------------
// misc behaviours
// ---------------------------------------------------------------------------

func TestScrollRegionEraseAndMargins(t *testing.T) {
	s := newTest(6, 4, 0)
	s.Write([]byte("111111\r\n222222\r\n333333\r\n444444"))
	writeStrs(s, "\x1b[2;3r") // margins rows 2..3 -> 0-based 1..2
	writeStrs(s, "\x1b[3;1H\x1b[2K")
	// EL on row 2 (inside region)
	if got := lineText(s, 2); got != "" {
		t.Fatalf("row2 = %q", got)
	}
	if got := lineText(s, 0); got != "111111" {
		t.Fatalf("row0 = %q", got)
	}
	// invalid margins ignored
	writeStrs(s, "\x1b[3;2r")
	writeStrs(s, "\x1b[2;1H")
	// cursor still at (0,1)? margins unchanged (2;3 -> top=1 bottom=2)
	// set margins bigger than screen
	writeStrs(s, "\x1b[1;100r")
	if s.marginBottom != 3 {
		t.Fatalf("marginBottom = %d want 3", s.marginBottom)
	}
}

func TestHyperlinkAndEventsNilSafe(t *testing.T) {
	// no events set at all: nothing panics
	s := newTest(20, 4, 0)
	writeStrs(s, "\x07\x1b]0;t\x1b\\hello\x1b]52;c;aGk=\x1b\\\x1b]9;n\x1b\\\x1b]1337;SetUserVar=k\x1b\\")
	_ = s.TakeResponses()
}

func TestLinePointerValidity(t *testing.T) {
	s := newTest(10, 3, 10)
	s.Write([]byte("abc"))
	l := s.Line(0)
	if l == nil || len(l.Cells) != 10 {
		t.Fatal("Line(0)")
	}
	// pointer is into the internal slice (not a copy)
	l.Cells[0].Rune = 'Z'
	if s.Line(0).Cells[0].Rune != 'Z' {
		t.Fatal("Line() must return the internal line")
	}
}

func TestResponseBound(t *testing.T) {
	s := newTest(20, 4, 0)
	// generate many responses: each DSR 6n is ~10 bytes; 200k of them = 2MB
	for i := 0; i < 200000; i++ {
		s.Write([]byte("\x1b[6n"))
	}
	r := s.TakeResponses()
	if len(r) > 1024*1024+64 {
		t.Fatalf("responses unbounded: %d bytes", len(r))
	}
	if len(r) == 0 {
		t.Fatal("expected some responses")
	}
}

func TestDECSCUSRAndDecrqssSGR(t *testing.T) {
	s := newTest(20, 4, 0)
	// DECRQSS m with default pen -> 1$rm
	writeStrs(s, "\x1bP$qm\x1b\\")
	if r := mustResponses(t, s); r != "\x1bP1$rm\x1b\\" {
		t.Fatalf("DECRQSS m default = %q", r)
	}
	writeStrs(s, "\x1b[1;31m\x1bP$qm\x1b\\")
	r := mustResponses(t, s)
	if !strings.HasPrefix(r, "\x1bP1$r0;") || !strings.HasSuffix(r, "m\x1b\\") {
		t.Fatalf("DECRQSS m sgr = %q", r)
	}
	if !strings.Contains(r, "1") || !strings.Contains(r, "31") {
		t.Fatalf("DECRQSS m should contain bold and fg: %q", r)
	}
}

func TestAltScreenKeyboardFlagsAndModes(t *testing.T) {
	// keyboard flag stacks are independent per buffer (also checked in TestKeyFlags);
	// here check that mode 1048 saves/restores cursor like DECSC/DECRC.
	s := newTest(10, 3, 0)
	writeStrs(s, "\x1b[2;2H\x1b[?1048h\x1b[1;1H\x1b[?1048l")
	if x, y := s.Cursor(); x != 1 || y != 1 {
		t.Fatalf("1048 save/restore = %d,%d want 1,1", x, y)
	}
}

// TestXTVersionWithParam guards the query emacs sends at startup: "CSI > 0 q"
// must be answered like "CSI > q" (kitty's screen_xtversion mode 0).
func TestXTVersionWithParam(t *testing.T) {
	for _, seq := range []string{"\x1b[>q", "\x1b[>0q"} {
		s := newTest(80, 24, 0)
		writeStrs(s, seq)
		got := mustResponses(t, s)
		if !strings.HasPrefix(got, "\x1bP>|kitty(") || !strings.HasSuffix(got, ")\x1b\\") {
			t.Fatalf("XTVERSION reply to %q = %q", seq, got)
		}
	}
	// a non-zero mode must not be answered
	s := newTest(80, 24, 0)
	writeStrs(s, "\x1b[>1q")
	if got := mustResponses(t, s); got != "" {
		t.Fatalf("XTVERSION with mode 1 answered: %q", got)
	}
}

// TestImageSeqChangesOnRetransmit guards the renderer's texture cache: yazi and
// other previewers reuse the same image id for different pictures of the same
// size, so the terminal must bump Image.Seq every time the pixels change.
func TestImageSeqChangesOnRetransmit(t *testing.T) {
	s := newTest(80, 24, 0)
	transmit := func(id uint32, r, g, b byte) {
		// direct RGB (f=24), 2x1 image
		payload := base64.StdEncoding.EncodeToString([]byte{r, g, b, r, g, b})
		writeStrs(s, fmt.Sprintf("\x1b_Ga=t,f=24,i=%d,s=2,v=1,q=2;%s\x1b\\", id, payload))
	}
	transmit(7, 255, 0, 0)
	imgs := s.Images()
	if len(imgs) != 1 || imgs[0].ID != 7 {
		t.Fatalf("first transmit: %d images", len(imgs))
	}
	seq1 := imgs[0].Seq
	if imgs[0].Pix[0] != 255 {
		t.Fatalf("first image pix = %v", imgs[0].Pix[:4])
	}
	// same id, same dimensions, different pixels
	transmit(7, 0, 255, 0)
	imgs = s.Images()
	if len(imgs) != 1 {
		t.Fatalf("second transmit: %d images", len(imgs))
	}
	if imgs[0].Seq == seq1 {
		t.Fatalf("Seq did not change when the image was retransmitted (seq=%d)", seq1)
	}
	if imgs[0].Pix[1] != 255 || imgs[0].Pix[0] != 0 {
		t.Fatalf("second image pix = %v (not replaced)", imgs[0].Pix[:4])
	}
}

func TestGraphicsQueryRespondsOK(t *testing.T) {
	// kitten icat's support detection: a=q with i=, f=24, s=1, v=1, t=d and a
	// 3-byte payload must answer OK (and leave no image behind).
	s := newTest(20, 10, 0)
	writeStrs(s, "\x1b_Gi=1,a=q,f=24,s=1,v=1,t=d,S=3;MTIz\x1b\\")
	if r := mustResponses(t, s); r != "\x1b_Gi=1;OK\x1b\\" {
		t.Fatalf("query response = %q want OK", r)
	}
	if imgs := s.Images(); len(imgs) != 0 {
		t.Fatalf("query left %d images behind", len(imgs))
	}
	// A query for an unsupported transmission type answers an error.
	writeStrs(s, "\x1b_Gi=2,a=q,f=24,s=1,v=1,t=t,S=3;MTIz\x1b\\")
	if r := mustResponses(t, s); !strings.Contains(r, "ENOTSUPPORTED") {
		t.Fatalf("t=t query response = %q want ENOTSUPPORTED", r)
	}
	// Invalid data size answers an error.
	writeStrs(s, "\x1b_Gi=3,a=q,f=24,s=2,v=2,t=d,S=3;MTIz\x1b\\")
	if r := mustResponses(t, s); !strings.Contains(r, "EINVAL") {
		t.Fatalf("bad size query response = %q want EINVAL", r)
	}
	// Query without an id: kitty cannot address a response (no id), so
	// nothing is sent.
	writeStrs(s, "\x1b_Ga=q,f=24,s=1,v=1,t=d,S=3;MTIz\x1b\\")
	if r := mustResponses(t, s); r != "" {
		t.Fatalf("id-less query response = %q want none", r)
	}
}

func TestGraphicsFeatureQuery(t *testing.T) {
	s := newTest(20, 10, 0)
	writeStrs(s, "\x1b_Gi=9,a=q,e=t,t=d,f=24,s=1,v=1,S=3;MTIz\x1b\\")
	r := mustResponses(t, s)
	if !strings.HasPrefix(r, "\x1b_Gi=9,e=t") || !strings.HasSuffix(r, ";OK\x1b\\") {
		t.Fatalf("feature query response = %q", r)
	}
	if !strings.Contains(r, ",t=d") || !strings.Contains(r, ",f=24") || !strings.Contains(r, ",S=3") {
		t.Fatalf("feature query did not echo keys: %q", r)
	}
}

func TestTmuxPassthroughGraphics(t *testing.T) {
	// kitten icat under tmux wraps each graphics APC in DCS tmux; ... ST with
	// every ESC doubled.
	s := newTest(20, 10, 0)
	inner := "\x1b_Ga=q,f=24,s=1,v=1,t=d,S=3,i=1;MTIz\x1b\\"
	escaped := strings.ReplaceAll(inner, "\x1b", "\x1b\x1b")
	writeStrs(s, "\x1bPtmux;"+escaped+"\x1b\\")
	if r := mustResponses(t, s); r != "\x1b_Gi=1;OK\x1b\\" {
		t.Fatalf("tmux-wrapped query response = %q want OK", r)
	}
	// And a tmux-wrapped image transmission must actually store the image.
	b64 := base64.StdEncoding.EncodeToString(rgba2x2())
	inner2 := fmt.Sprintf("\x1b_Ga=t,f=32,s=2,v=2,i=7;%s\x1b\\", b64)
	escaped2 := strings.ReplaceAll(inner2, "\x1b", "\x1b\x1b")
	writeStrs(s, "\x1bPtmux;"+escaped2+"\x1b\\")
	if r := mustResponses(t, s); r != "\x1b_Gi=7;OK\x1b\\" {
		t.Fatalf("tmux-wrapped transmit response = %q", r)
	}
	if imgs := s.Images(); len(imgs) != 1 || imgs[0].ID != 7 {
		t.Fatalf("tmux-wrapped transmit stored %d images", len(imgs))
	}
	// A tmux-wrapped query must not clobber the text stream: feed a text byte
	// after the DCS and check the cursor advanced by one cell.
	writeStrs(s, "\x1bPtmux;"+escaped+"\x1b\\X")
	if r := mustResponses(t, s); r != "\x1b_Gi=1;OK\x1b\\" {
		t.Fatalf("second tmux query response = %q", r)
	}
	if x, _ := s.Cursor(); x != 1 {
		t.Fatalf("cursor x after wrapped query + text = %d want 1", x)
	}
}

func TestPlaceholderDiacritics(t *testing.T) {
	// U+0305 is row/column 0, U+030D is 1, U+030E is 2; U+A66F encodes 245
	// (used as the high byte of a 32-bit image id on a placeholder cell).
	cases := map[rune]int{0x0305: 0, 0x030D: 1, 0x030E: 2, 0x0821: 118, 0xA66F: 245}
	for r, want := range cases {
		if got := PlaceholderDiacriticValue(r); got != want {
			t.Errorf("PlaceholderDiacriticValue(%U) = %d want %d", r, got, want)
		}
	}
	if got := PlaceholderDiacriticValue('A'); got != -1 {
		t.Errorf("PlaceholderDiacriticValue('A') = %d want -1", got)
	}
}

func TestPlaceholderDiacriticsZeroWidth(t *testing.T) {
	// Every placeholder diacritic must be zero-width, otherwise a diacritic
	// that happens to encode a cell's row/column/id byte would be laid out as
	// a separate cell (which breaks the placeholder grid).
	for _, r := range placeholderDiacritics {
		if w := runeWidth(r); w != 0 {
			t.Errorf("placeholder diacritic %U has width %d, want 0", r, w)
		}
	}
}

func TestTmuxPassthroughChunked(t *testing.T) {
	// A chunked image transfer wrapped in tmux passthrough (as kitten sends
	// larger images under tmux): every chunk is its own DCS tmux; ... ST and
	// continuation chunks repeat the action key (a=T) and other keys.
	s := newTest(20, 10, 0)
	data := rgba2x2()
	full := base64.StdEncoding.EncodeToString(data)
	wrap := func(inner string) string {
		return "\x1bPtmux;" + strings.ReplaceAll(inner, "\x1b", "\x1b\x1b") + "\x1b\\"
	}
	half := len(full) / 2
	half -= half % 4
	writeStrs(s, wrap(fmt.Sprintf("\x1b_Ga=T,q=2,f=32,s=2,v=2,i=3,U=1,c=1,r=1,m=1;%s\x1b\\", full[:half])))
	writeStrs(s, wrap(fmt.Sprintf("\x1b_Ga=T,q=2,m=0;%s\x1b\\", full[half:])))
	imgs := s.Images()
	if len(imgs) != 1 {
		t.Fatalf("tmux chunked: images = %d, want 1", len(imgs))
	}
	if imgs[0].ID != 3 || !bytes.Equal(imgs[0].Pix, data) {
		t.Fatalf("tmux chunked image = %+v", imgs[0])
	}
	if !imgs[0].Placeholder {
		t.Fatal("tmux chunked image not marked placeholder")
	}
}

func TestImageToRGBA(t *testing.T) {
	// NRGBA: copied verbatim (straight alpha).
	nr := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	nr.Pix = []byte{255, 255, 255, 128, 255, 0, 0, 255}
	w, h, pix := imageToRGBA(nr)
	if w != 2 || h != 1 || !bytes.Equal(pix, nr.Pix) {
		t.Fatalf("NRGBA: %d %d %v", w, h, pix)
	}
	// RGBA: premultiplied input is un-premultiplied (128*255/128 = 255).
	rg := image.NewRGBA(image.Rect(0, 0, 1, 1))
	rg.Pix = []byte{128, 0, 0, 128}
	_, _, pix = imageToRGBA(rg)
	if pix[0] != 255 || pix[3] != 128 {
		t.Fatalf("RGBA un-premultiply: %v want [255 0 0 128]", pix)
	}
	// Gray: expanded to opaque RGBA.
	gr := image.NewGray(image.Rect(0, 0, 1, 1))
	gr.Pix = []byte{77}
	_, _, pix = imageToRGBA(gr)
	if !bytes.Equal(pix, []byte{77, 77, 77, 255}) {
		t.Fatalf("Gray: %v", pix)
	}
	// Paletted with transparency.
	pl := image.NewPaletted(image.Rect(0, 0, 2, 1), color.Palette{color.NRGBA{0, 255, 0, 255}, color.NRGBA{0, 0, 0, 0}})
	pl.Pix = []byte{0, 1}
	_, _, pix = imageToRGBA(pl)
	if !bytes.Equal(pix, []byte{0, 255, 0, 255, 0, 0, 0, 0}) {
		t.Fatalf("Paletted: %v", pix)
	}
}

func TestMouseTrackingModes(t *testing.T) {
	s := newTest(20, 10, 0)
	// kitty has a single mouse tracking level: enabling one mode selects it,
	// disabling any of them turns tracking off (MOUSE_MODE macro).
	steps := []struct {
		seq      string
		level    uint8
		protocol uint8
	}{
		{"\x1b[?1000h", 1, 0},
		{"\x1b[?1002h", 2, 0},
		{"\x1b[?1003h", 3, 0},
		{"\x1b[?1000h", 1, 0}, // enabling 1000 overrides any-event
		{"\x1b[?1003l", 0, 0}, // disabling turns tracking off
		{"\x1b[?1002h", 2, 0},
		{"\x1b[?1006h", 2, 2}, // protocol is independent of the level
		{"\x1b[?1005h", 2, 1},
		{"\x1b[?1015h", 2, 3},
		{"\x1b[?1016h", 2, 4},
		{"\x1b[?1016l", 2, 0},
		{"\x1b[?1006h", 2, 2},
		{"\x1b[?1002l", 0, 2},
	}
	for _, st := range steps {
		writeStrs(s, st.seq)
		lvl, proto := s.MouseTracking()
		if lvl != st.level || proto != st.protocol {
			t.Fatalf("%q: level=%d protocol=%d, want %d %d", st.seq, lvl, proto, st.level, st.protocol)
		}
		s.TakeResponses()
	}
	// DECRQM reports 1 when the queried mode is the active one, 2 otherwise.
	writeStrs(s, "\x1b[?1002h\x1b[?1002$p")
	if r := mustResponses(t, s); r != "\x1b[?1002;1$y" {
		t.Fatalf("DECRQM 1002 while active = %q", r)
	}
	writeStrs(s, "\x1b[?1000$p")
	if r := mustResponses(t, s); r != "\x1b[?1000;2$y" {
		t.Fatalf("DECRQM 1000 while 1002 active = %q", r)
	}
	// XTSAVE / XTRESTORE round-trips the tracking level.
	writeStrs(s, "\x1b[?1003h\x1b[?1003$s\x1b[?1000h")
	if lvl, _ := s.MouseTracking(); lvl != 1 {
		t.Fatalf("after save+1000h level=%d want 1", lvl)
	}
	writeStrs(s, "\x1b[?r")
	if lvl, _ := s.MouseTracking(); lvl != 3 {
		t.Fatalf("after XTRESTORE level=%d want 3", lvl)
	}
}
