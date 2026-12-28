//go:build windows

package render

import "testing"

func TestIsWide(t *testing.T) {
	wide := []rune{'漢', '字', '한', 'Ａ', '🚀', 0x20000}
	// halfwidth katakana (U+FF61..U+FF9F) are East Asian Narrow, not wide
	narrow := []rune{'a', 'Z', '0', ' ', 'é', '─', '│', '┌', '▀', '█', 'Ω', 'ｱ', 'ｶ'}
	for _, r := range wide {
		if !isWide(r) {
			t.Errorf("isWide(%U) = false, want true", r)
		}
	}
	for _, r := range narrow {
		if isWide(r) {
			t.Errorf("isWide(%U) = true, want false", r)
		}
	}
}

// TestFontSetRasterizesGlyphs checks that the GDI pipeline produces non-empty
// coverage for a real glyph and nothing for a space. It needs no window.
func TestFontSetRasterizesGlyphs(t *testing.T) {
	var fs FontSet
	if err := fs.Init("Consolas", "", "", "", 16, 96, 100, nil); err != nil {
		t.Fatalf("FontSet.Init: %v", err)
	}
	defer fs.destroy()

	cw, ch := fs.CellMetrics()
	if cw <= 0 || ch <= 0 {
		t.Fatalf("bad cell metrics %dx%d", cw, ch)
	}
	if cw > 64 || ch > 64 {
		t.Fatalf("implausible cell metrics %dx%d", cw, ch)
	}
	face := fs.faces[0]
	if face.Ascent <= 0 || face.Ascent >= ch+4 {
		t.Fatalf("implausible ascent %d for cell height %d", face.Ascent, ch)
	}

	// 'A' must have ink
	buf := make([]byte, cw*ch*4)
	if !fs.rasterize(face.fonts[0], 'A', cw, ch, face.DrawY, buf) {
		t.Fatal("rasterize returned false")
	}
	ink := 0
	for i := 3; i < len(buf); i += 4 { // alpha channel of the DIB copy
		if buf[i-1] != 0 {
			ink++
		}
	}
	if ink == 0 {
		t.Fatal("'A' produced no coverage pixels")
	}
	if ink > cw*ch {
		t.Fatalf("ink count %d exceeds cell area %d", ink, cw*ch)
	}

	// a space must be blank
	blank := make([]byte, cw*ch*4)
	fs.rasterize(face.fonts[0], ' ', cw, ch, face.DrawY, blank)
	for i := 0; i < len(blank); i++ {
		if blank[i] != 0 {
			t.Fatal("space produced non-zero pixels")
		}
	}

	// the bold face must differ from the regular one
	bold := make([]byte, cw*ch*4)
	fs.rasterize(face.fonts[1], 'A', cw, ch, face.DrawY, bold)
	if string(bold) == string(buf) {
		t.Fatal("bold 'A' is identical to regular 'A'")
	}
}

func TestGlyphCoverageAbstraction(t *testing.T) {
	// glyphFor/rasterize are exercised through the FontSet above; here we
	// check the fallback face lookup returns a valid index for a symbol that
	// the monospace font may lack.
	var fs FontSet
	if err := fs.Init("Consolas", "", "", "", 16, 96, 100, nil); err != nil {
		t.Fatal(err)
	}
	defer fs.destroy()
	for _, r := range []rune{'A', '漢', '✓', '🚀', '─'} {
		idx := fs.faceFor(r)
		if int(idx) >= len(fs.faces) {
			t.Fatalf("faceFor(%U) = %d out of range (faces=%d)", r, idx, len(fs.faces))
		}
	}
}

// TestBoldFontNone checks that bold_font=none renders bold text with the
// regular face (identical glyphs, no synthetic bold).
func TestBoldFontNone(t *testing.T) {
	var fs FontSet
	if err := fs.Init("Sarasa Term SC Nerd", "none", "", "", 20, 96, 130, nil); err != nil {
		t.Fatal(err)
	}
	defer fs.destroy()
	if !fs.boldDisabled {
		t.Fatal("boldDisabled not set for bold_font=none")
	}
	f := fs.faces[0]
	cw, ch := fs.CellMetrics()
	a := make([]byte, cw*ch*4)
	b := make([]byte, cw*ch*4)
	fs.rasterize(f.fonts[0], 'M', cw, ch, f.DrawY, a)
	fs.rasterize(f.fonts[1], 'M', cw, ch, f.DrawY, b)
	if string(a) != string(b) {
		t.Fatal("regular and bold faces differ with bold_font=none")
	}
}

// TestGlyphPlacementNotClipped checks the glyph has top padding inside the
// cell (the top of the ink is not at row 0) and does not overflow the cell.
func TestGlyphPlacementNotClipped(t *testing.T) {
	var fs FontSet
	if err := fs.Init("Sarasa Term SC Nerd", "none", "", "", 20, 96, 130, nil); err != nil {
		t.Fatal(err)
	}
	defer fs.destroy()
	f := fs.faces[0]
	cw, ch := fs.CellMetrics()
	if ch != 26 {
		t.Fatalf("cellH = %d, want 26 (line_height 130 of a 20px line box)", ch)
	}
	slotH := ch + f.Spill
	for _, r := range []rune{'A', 'g', 'Å', '|', '('} {
		buf := make([]byte, cw*slotH*4)
		fs.rasterize(f.fonts[0], r, cw, slotH, f.Spill+f.DrawY, buf)
		top, bottom := -1, -1
		for y := 0; y < slotH; y++ {
			for x := 0; x < cw; x++ {
				if buf[(y*cw+x)*4] != 0 {
					if top < 0 {
						top = y
					}
					bottom = y
				}
			}
		}
		t.Logf("glyph %q: ink rows %d..%d (slot 0..%d, cell starts at %d)", r, top, bottom, slotH-1, f.Spill)
		if top <= 0 {
			t.Fatalf("glyph %q ink starts at row %d: top is clipped", r, top)
		}
		if bottom >= slotH {
			t.Fatalf("glyph %q ink ends at row %d >= slot height %d", r, bottom, slotH)
		}
	}
}

// TestColorEmoji checks that emoji are rendered with their COLR/CPAL colours
// (more than one distinct colour, not a monochrome glyph).
func TestColorEmoji(t *testing.T) {
	var fs FontSet
	if err := fs.Init("Sarasa Term SC Nerd", "none", "", "", 20, 96, 130, nil); err != nil {
		t.Fatal(err)
	}
	defer fs.destroy()
	if fs.colorFont == nil || !fs.colorFont.loadedOK() {
		t.Skip("no COLR/CPAL colour emoji font available")
	}
	if fs.emojiFace == nil {
		t.Fatal("emoji face not found")
	}
	cw, ch := fs.CellMetrics()
	for _, r := range []rune{'🚀', '📅', '⏰'} {
		pix, ok := fs.ColorGlyph(r, cw*2, ch+fs.emojiFace.Spill, fs.GlyphYOff(fs.emojiFace, fs.emojiFace.Spill))
		if !ok {
			t.Fatalf("no colour glyph for %q", r)
		}
		colors := map[uint32]bool{}
		opaque := 0
		for i := 0; i+3 < len(pix); i += 4 {
			if pix[i+3] > 128 {
				opaque++
				colors[uint32(pix[i])<<16|uint32(pix[i+1])<<8|uint32(pix[i+2])] = true
			}
		}
		t.Logf("%q: opaque px=%d distinct colours=%d", r, opaque, len(colors))
		if opaque == 0 {
			t.Fatalf("%q rendered empty", r)
		}
		if len(colors) < 2 {
			t.Fatalf("%q rendered monochrome (%d colour)", r, len(colors))
		}
	}
}
