package render

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pCreateCompatibleDC    = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection      = gdi32.NewProc("CreateDIBSection")
	pCreateFontW           = gdi32.NewProc("CreateFontW")
	pSelectObject          = gdi32.NewProc("SelectObject")
	pDeleteObject          = gdi32.NewProc("DeleteObject")
	pDeleteDC              = gdi32.NewProc("DeleteDC")
	pGetTextMetricsW       = gdi32.NewProc("GetTextMetricsW")
	pGetTextExtentPoint32W = gdi32.NewProc("GetTextExtentPoint32W")
	pExtTextOutW           = gdi32.NewProc("ExtTextOutW")
	pSetTextColor          = gdi32.NewProc("SetTextColor")
	pSetBkMode             = gdi32.NewProc("SetBkMode")
	pGetGlyphIndicesW      = gdi32.NewProc("GetGlyphIndicesW")
	pGetTextFaceW          = gdi32.NewProc("GetTextFaceW")
	pGdiFlush              = gdi32.NewProc("GdiFlush")
)

const (
	dibW = 96
	dibH = 96
)

// SymbolMap maps a code point range to a specific font family.
type SymbolMap struct {
	Start, End rune
	Family     string
}

// face is one font family with its four style variants and metrics.
type face struct {
	family  string
	fonts   [4]uintptr // 0 regular, 1 bold, 2 italic, 3 bold-italic
	CellW   int
	CellH   int
	Ascent  int
	Descent int
	Lead    int // GDI internal leading (part of tmHeight, not of the line box)
	// DrawY is the y offset passed to ExtTextOutW so the glyph sits inside the
	// cell: subtract the internal leading, then add half of the extra space
	// that line_height added above the font's line box (so the extra is split
	// evenly above and below the text instead of all at the bottom).
	DrawY int
	// Spill is how many rows the glyph slot extends above the cell, so
	// accents and tall glyphs are not clipped at the cell top.
	Spill int
	has   map[rune]bool
}

// FontSet holds the configured primary face plus per-range symbol faces.
type FontSet struct {
	faces        []*face
	fallback     []*face
	symbolRanges []symbolRange

	hdc    uintptr
	hbmp   uintptr
	oldBmp uintptr
	bits   unsafe.Pointer

	px      int
	dpi     int
	linePct float64
	// boldDisabled / italicDisabled: the configured bold/italic family was
	// "none", so bold/italic text is rendered with the regular face.
	boldDisabled   bool
	italicDisabled bool
	colorFont      *colorFont // COLR/CPAL colour emoji font
	emojiFace      *face      // the face of that font
	// italicOverhang is how many extra pixels an (oblique/synthetic) italic
	// glyph extends past the cell on the right.
	italicOverhang int

	mu sync.Mutex // not strictly needed (render thread only) but cheap
}

// CreateFontSet builds the primary monospace face and the bold/italic variants.
// boldFamily/italicFamily may be "" to reuse the regular family.
func (fs *FontSet) Init(family, boldFamily, italicFamily, boldItalicFamily string, px, dpi int, linePercent float64, symbols []SymbolMap) error {
	if family == "" {
		family = "Consolas"
	}
	if px < 6 {
		px = 6
	}
	if dpi <= 0 {
		dpi = 96
	}
	if linePercent <= 0 {
		linePercent = 100
	}
	fs.px = px
	fs.dpi = dpi
	fs.linePct = linePercent
	fs.italicOverhang = px / 4
	if fs.italicOverhang < 2 {
		fs.italicOverhang = 2
	}

	fs.hdc, _, _ = pCreateCompatibleDC.Call(0)
	if fs.hdc == 0 {
		return fmt.Errorf("render: CreateCompatibleDC failed")
	}
	// 32bpp top-down DIB section we render single glyphs into
	var bi struct {
		biSize          uint32
		biWidth         int32
		biHeight        int32
		biPlanes        uint16
		biBitCount      uint16
		biCompression   uint32
		biSizeImage     uint32
		biXPelsPerMeter int32
		biYPelsPerMeter int32
		biClrUsed       uint32
		biClrImportant  uint32
	}
	bi.biSize = uint32(unsafe.Sizeof(bi))
	bi.biWidth = dibW
	bi.biHeight = -dibH
	bi.biPlanes = 1
	bi.biBitCount = 32
	bi.biCompression = 0 // BI_RGB
	var bits unsafe.Pointer
	hbmp, _, _ := pCreateDIBSection.Call(fs.hdc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbmp == 0 || bits == nil {
		pDeleteDC.Call(fs.hdc)
		fs.hdc = 0
		return fmt.Errorf("render: CreateDIBSection failed")
	}
	fs.hbmp = hbmp
	fs.bits = bits
	old, _, _ := pSelectObject.Call(fs.hdc, hbmp)
	fs.oldBmp = old

	if strings.EqualFold(boldFamily, "none") {
		fs.boldDisabled = true
		boldFamily = ""
	}
	if strings.EqualFold(italicFamily, "none") {
		fs.italicDisabled = true
		italicFamily = ""
	}
	primary := &face{family: family}
	for style := 0; style < 4; style++ {
		fam := family
		switch style {
		case 1:
			if boldFamily != "" && boldFamily != "auto" {
				fam = boldFamily
			}
		case 2:
			if italicFamily != "" && italicFamily != "auto" {
				fam = italicFamily
			}
		case 3:
			if boldItalicFamily != "" && boldItalicFamily != "auto" {
				fam = boldItalicFamily
			}
		}
		bold := style == 1 || style == 3
		italic := style == 2 || style == 3
		if fs.boldDisabled {
			bold = false
		}
		if fs.italicDisabled {
			italic = false
		}
		primary.fonts[style] = createFont(fam, px, bold, italic, true)
	}
	fs.measure(primary)
	fs.faces = append(fs.faces, primary)

	// Symbol map faces (one face per family so ranges share the face)
	byFamily := map[string]*face{}
	for _, sm := range symbols {
		f, ok := byFamily[sm.Family]
		if !ok {
			f = &face{family: sm.Family}
			for style := 0; style < 4; style++ {
				f.fonts[style] = createFont(sm.Family, px, style == 1 || style == 3, style == 2 || style == 3, false)
			}
			fs.measure(f)
			byFamily[sm.Family] = f
			fs.faces = append(fs.faces, f)
		}
		fs.symbolRanges = append(fs.symbolRanges, symbolRange{sm.Start, sm.End, f})
	}

	// fallback faces for glyphs missing in the primary face
	for _, fam := range []string{"Segoe UI Emoji", "Segoe UI Symbol", "MS Gothic", "Microsoft YaHei", "SimSun", "Cascadia Mono", "Consolas"} {
		f := &face{family: fam}
		for style := 0; style < 4; style++ {
			f.fonts[style] = createFont(fam, px, style == 1 || style == 3, style == 2 || style == 3, false)
		}
		if f.fonts[0] != 0 {
			fs.measure(f)
			fs.fallback = append(fs.fallback, f)
			if fam == "Segoe UI Emoji" {
				fs.emojiFace = f
				fs.colorFont = findColorFont()
			}
		}
	}
	return nil
}

type symbolRange struct {
	start, end rune
	face       *face
}

func createFont(family string, px int, bold, italic bool, fixedPitch bool) uintptr {
	famPtr, err := windows.UTF16PtrFromString(family)
	if err != nil {
		return 0
	}
	weight := 400
	if bold {
		weight = 700
	}
	italicFlag := 0
	if italic {
		italicFlag = 1
	}
	pitch := uintptr(0)
	if fixedPitch {
		pitch = 0x01 | 0x30 // FIXED_PITCH | FF_MODERN
	}
	h, _, _ := pCreateFontW.Call(
		uintptr(-px), 0, 0, 0,
		uintptr(weight),
		uintptr(italicFlag),
		0, 0,
		1, // DEFAULT_CHARSET
		0, // OUT_DEFAULT_PRECIS
		0, // CLIP_DEFAULT_PRECIS
		4, // ANTIALIASED_QUALITY (grayscale AA, good for our alpha atlas)
		pitch,
		uintptr(unsafe.Pointer(famPtr)),
	)
	return h
}

// measure fills in CellW/CellH/Ascent for a face using its regular variant.
func (fs *FontSet) measure(f *face) {
	hf := f.fonts[0]
	if hf == 0 {
		return
	}
	old, _, _ := pSelectObject.Call(fs.hdc, hf)
	var tm struct {
		tmHeight           int32
		tmAscent           int32
		tmDescent          int32
		tmInternalLeading  int32
		tmExternalLeading  int32
		tmAveCharWidth     int32
		tmMaxCharWidth     int32
		tmWeight           int32
		tmOverhang         int32
		tmDigitizedAspectX int32
		tmDigitizedAspectY int32
		tmFirstChar        uint16
		tmLastChar         uint16
		tmDefaultChar      uint16
		tmBreakChar        uint16
		tmItalic           uint8
		tmUnderlined       uint8
		tmStruckOut        uint8
		tmPitchAndFamily   uint8
		tmCharSet          uint8
		_                  [3]byte
	}
	pGetTextMetricsW.Call(fs.hdc, uintptr(unsafe.Pointer(&tm)))
	// Cell height is the font's line box (ascent+descent), like DirectWrite /
	// Windows Terminal and kitty do. GDI's tmHeight additionally includes the
	// internal leading, which would make every line ~15% taller than in other
	// terminals; the leading is subtracted from the glyph draw offset instead.
	// GDI's tmAscent already includes the internal leading, so the line box is
	// ascent + descent - internalLeading (== tmHeight - internalLeading).
	f.CellH = int(tm.tmAscent + tm.tmDescent - tm.tmInternalLeading)
	f.Ascent = int(tm.tmAscent)
	f.Descent = int(tm.tmDescent)
	f.Lead = int(tm.tmInternalLeading)

	// Measure the advance of "0" (and "M") for a monospace cell width.
	cw := int(tm.tmAveCharWidth)
	var sizes struct{ cx, cy int32 }
	for _, s := range []string{"0000", "MMMM"} {
		u := utf16.Encode([]rune(s))
		var r struct{ cx, cy int32 }
		pGetTextExtentPoint32W.Call(fs.hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&r)))
		w := int((r.cx + int32(len(s))/2) / int32(len(s)))
		if w > int(sizes.cx) {
			sizes.cx = int32(w)
		}
	}
	if sizes.cx > 0 {
		cw = int(sizes.cx)
	}
	if cw <= 0 {
		cw = fs.px / 2
	}
	f.CellW = cw
	if fs.linePct != 100 {
		// round (not truncate): 16px * 1.3 = 20.8 -> 21, same as Windows Terminal
		f.CellH = int(math.Round(float64(f.CellH) * fs.linePct / 100.0))
	}
	// GDI places the top of the text line (internal leading included as space
	// above the caps) at the y we pass, so drawing at the cell top puts the
	// capitals ~3px down the cell — the same as DirectWrite/Windows Terminal.
	// Extra line height therefore ends up below the text. +1: GDI truncates
	// the font ascent while DirectWrite (Windows Terminal) rounds it up, which
	// puts the baseline 1px higher than WT otherwise.
	f.DrawY = 1
	// Spill keeps accents/tall glyphs from clipping at the cell top (they draw
	// into the previous row, which is already painted).
	f.Spill = f.Lead
	pSelectObject.Call(fs.hdc, old)
	f.has = make(map[rune]bool, 256)
}

// hasGlyph reports whether face f contains a glyph for ch.
func (fs *FontSet) hasGlyph(f *face, ch rune) bool {
	if v, ok := f.has[ch]; ok {
		return v
	}
	if f.fonts[0] == 0 {
		return false
	}
	if f == fs.emojiFace && fs.colorFont != nil && len(fs.colorFont.cmap) > 0 {
		_, ok := fs.colorFont.glyphForRune(ch)
		if len(f.has) < 200000 {
			f.has[ch] = ok
		}
		return ok
	}
	u := utf16.Encode([]rune{ch})
	var gi uint16
	// GetGlyphIndicesW queries the font selected into the DC, so select this
	// face's regular variant for the duration of the call.
	old, _, _ := pSelectObject.Call(fs.hdc, f.fonts[0])
	r, _, _ := pGetGlyphIndicesW.Call(fs.hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&gi)), 1 /*GGI_MARK_NONEXISTING_GLYPHS*/)
	pSelectObject.Call(fs.hdc, old)
	ok := r != 0 && gi != 0xFFFF
	if len(f.has) < 200000 {
		f.has[ch] = ok
	}
	return ok
}

// faceFor returns the index of the face that should render ch.
func (fs *FontSet) faceFor(ch rune) uint8 {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	// 1. explicit symbol maps
	for _, sr := range fs.symbolRanges {
		if ch >= sr.start && ch <= sr.end {
			for i, f := range fs.faces {
				if f == sr.face {
					return uint8(i)
				}
			}
		}
	}
	// 1b. emoji are taken from the colour emoji font when it has the glyph
	if fs.emojiFace != nil && isEmojiRune(ch) && fs.hasGlyph(fs.emojiFace, ch) {
		for i, f := range fs.faces {
			if f == fs.emojiFace {
				return uint8(i)
			}
		}
		fs.faces = append(fs.faces, fs.emojiFace)
		return uint8(len(fs.faces) - 1)
	}
	// 2. primary face
	if len(fs.faces) > 0 {
		primary := fs.faces[0]
		if ch < 0x80 || fs.hasGlyph(primary, ch) {
			return 0
		}
	}
	// 3. fallback chain
	for _, f := range fs.fallback {
		if fs.hasGlyph(f, ch) {
			for i, ff := range fs.faces {
				if ff == f {
					return uint8(i)
				}
			}
			// fallback face not in faces list: append on demand
			fs.faces = append(fs.faces, f)
			return uint8(len(fs.faces) - 1)
		}
	}
	return 0
}

// rasterize draws ch with hfont at the top-left of the DIB and copies the
// coverage (0..255) of the w x h region into out as BGRA-with-alpha-in-byte-0.
// out must be len(w*h*4) and is zeroed by the caller.
func (fs *FontSet) rasterize(hfont uintptr, ch rune, w, h, yOff int, out []byte) bool {
	if fs.hdc == 0 || fs.hbmp == 0 || w > dibW || h > dibH || w <= 0 || h <= 0 {
		return false
	}
	// clear the used region of the DIB
	// Clear the w x h cell of the top-down DIB row by row (the row stride is
	// dibW pixels, not w).
	dst := unsafe.Slice((*byte)(fs.bits), dibW*dibH*4)
	for y := 0; y < h; y++ {
		row := y * dibW * 4
		clear(dst[row : row+w*4])
	}

	oldFont, _, _ := pSelectObject.Call(fs.hdc, hfont)
	pSetBkMode.Call(fs.hdc, 1)             // TRANSPARENT
	pSetTextColor.Call(fs.hdc, 0x00FFFFFF) // white => coverage in every channel

	u := utf16.Encode([]rune{ch})
	if len(u) == 0 {
		return false
	}
	pExtTextOutW.Call(fs.hdc, 0, uintptr(yOff), 0, 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), 0)
	pGdiFlush.Call()
	pSelectObject.Call(fs.hdc, oldFont)

	src := unsafe.Slice((*byte)(fs.bits), dibW*dibH*4)
	for y := 0; y < h; y++ {
		s := y * dibW * 4
		d := y * w * 4
		copy(out[d:d+w*4], src[s:s+w*4])
	}
	return true
}

func (fs *FontSet) destroy() {
	for _, f := range fs.faces {
		for _, h := range f.fonts {
			if h != 0 {
				pDeleteObject.Call(h)
			}
		}
	}
	for _, f := range fs.fallback {
		for _, h := range f.fonts {
			if h != 0 {
				pDeleteObject.Call(h)
			}
		}
	}
	if fs.hbmp != 0 {
		if fs.hdc != 0 && fs.oldBmp != 0 {
			pSelectObject.Call(fs.hdc, fs.oldBmp)
		}
		pDeleteObject.Call(fs.hbmp)
		fs.hbmp = 0
	}
	if fs.hdc != 0 {
		pDeleteDC.Call(fs.hdc)
		fs.hdc = 0
	}
	fs.faces, fs.fallback, fs.symbolRanges = nil, nil, nil
}

// CellMetrics returns the primary face metrics scaled by linePercent.
func (fs *FontSet) CellMetrics() (cellW, cellH int) {
	if len(fs.faces) == 0 {
		return 8, 16
	}
	return fs.faces[0].CellW, fs.faces[0].CellH
}

// isWide reports whether ch occupies two cells (East Asian wide / emoji).
func isWide(ch rune) bool {
	switch {
	case ch < 0x1100:
		return false
	case ch >= 0x231A && ch <= 0x2B55 && wideBMPEmoji(ch):
		return true
	case ch <= 0x115F, // Hangul Jamo
		ch == 0x2329, ch == 0x232A,
		ch >= 0x2E80 && ch <= 0xA4CF && ch != 0x303F,
		ch >= 0xAC00 && ch <= 0xD7A3,
		ch >= 0xF900 && ch <= 0xFAFF,
		ch >= 0xFE10 && ch <= 0xFE19,
		ch >= 0xFE30 && ch <= 0xFE6F,
		ch >= 0xFF00 && ch <= 0xFF60,
		ch >= 0xFFE0 && ch <= 0xFFE6,
		ch >= 0x1F300 && ch <= 0x1FAFF,
		ch >= 0x20000 && ch <= 0x3FFFD:
		return true
	}
	return false
}

// IsWide is the exported wide-character predicate used by the UI.
func IsWide(ch rune) bool { return isWide(ch) }

// rasterizeGlyphIndex draws a glyph by its glyph index (ETO_GLYPH_INDEX) into
// the DIB and copies the coverage into out (same layout as rasterize).
func (fs *FontSet) rasterizeGlyphIndex(hfont uintptr, gid uint16, w, h, yOff int, out []byte) bool {
	if fs.hdc == 0 || fs.hbmp == 0 || w > dibW || h > dibH || w <= 0 || h <= 0 {
		return false
	}
	dst := unsafe.Slice((*byte)(fs.bits), dibW*dibH*4)
	for y := 0; y < h; y++ {
		row := y * dibW * 4
		clear(dst[row : row+w*4])
	}
	oldFont, _, _ := pSelectObject.Call(fs.hdc, hfont)
	pSetBkMode.Call(fs.hdc, 1)
	pSetTextColor.Call(fs.hdc, 0x00FFFFFF)
	u := [1]uint16{gid}
	const etoGlyphIndex = 0x0010
	pExtTextOutW.Call(fs.hdc, 0, uintptr(yOff), etoGlyphIndex, 0, uintptr(unsafe.Pointer(&u[0])), 1, 0)
	pGdiFlush.Call()
	pSelectObject.Call(fs.hdc, oldFont)
	src := unsafe.Slice((*byte)(fs.bits), dibW*dibH*4)
	for y := 0; y < h; y++ {
		copy(out[y*w*4:(y+1)*w*4], src[y*dibW*4:y*dibW*4+w*4])
	}
	return true
}

// glyphIndex returns the glyph index of ch in face f (0xFFFF = missing).
func (fs *FontSet) glyphIndex(f *face, ch rune) uint16 {
	if f == nil || f.fonts[0] == 0 {
		return 0xFFFF
	}
	if f == fs.emojiFace && fs.colorFont != nil && len(fs.colorFont.cmap) > 0 {
		if gid, ok := fs.colorFont.glyphForRune(ch); ok {
			return gid
		}
		return 0xFFFF
	}
	u := utf16.Encode([]rune{ch})
	// a code point outside the BMP is a surrogate pair (2 UTF-16 units); GDI
	// returns one glyph index per unit, with the glyph in the first slot
	gi := [2]uint16{0xFFFF, 0xFFFF}
	old, _, _ := pSelectObject.Call(fs.hdc, f.fonts[0])
	r, _, _ := pGetGlyphIndicesW.Call(fs.hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&gi[0])), 1)
	pSelectObject.Call(fs.hdc, old)
	if r == 0 || gi[0] == 0xFFFF {
		return 0xFFFF
	}
	return gi[0]
}

// PrimaryMetrics returns the cell geometry of the primary (text) face, which
// every glyph slot uses regardless of which fallback face supplies the glyph.
func (fs *FontSet) PrimaryMetrics() (cellW, cellH, spill, baseline int) {
	if len(fs.faces) == 0 {
		return 8, 16, 0, 12
	}
	p := fs.faces[0]
	return p.CellW, p.CellH, p.Spill, p.DrawY + p.Ascent
}

// GlyphYOff returns the ExtTextOutW y offset (inside a slot that starts
// `spill` rows above the cell) that puts the glyph of face f on the primary
// face's baseline.
func (fs *FontSet) GlyphYOff(f *face, spill int) int {
	_, _, _, baseline := fs.PrimaryMetrics()
	return spill + baseline - f.Ascent
}

// ColorGlyph renders ch as a colour emoji (COLR/CPAL layers) into a straight
// RGBA buffer of w x h (top-down, transparent background). The glyph is
// rasterised on a wider canvas and then scaled to fit the cell slot (emoji
// glyphs are usually a bit wider than two cells), keeping the bottom on the
// baseline so they line up with the surrounding text.
func (fs *FontSet) ColorGlyph(ch rune, w, h, yOff int) (rgba []byte, ok bool) {
	if fs.emojiFace == nil || fs.colorFont == nil || !fs.colorFont.loadedOK() {
		return nil, false
	}
	gid := fs.glyphIndex(fs.emojiFace, ch)
	if gid == 0xFFFF {
		return nil, false
	}
	layers, ok := fs.colorFont.layersFor(gid)
	if !ok || len(layers) == 0 {
		return nil, false
	}
	// rasterise on a canvas wide enough for the natural glyph
	cw := w * 2
	if cw > dibW {
		cw = dibW
	}
	premul := make([]float32, cw*h*4)
	cov := make([]byte, cw*h*4)
	hfont := fs.emojiFace.fonts[0]
	for _, l := range layers {
		if !fs.rasterizeGlyphIndex(hfont, l.gid, cw, h, yOff, cov) {
			continue
		}
		cr, cg, cb, ca := fs.colorFont.color(l.pal)
		r, g, b, a := float32(cr)/255, float32(cg)/255, float32(cb)/255, float32(ca)/255
		for i := 0; i < cw*h; i++ {
			alpha := float32(cov[i*4]) / 255 * a
			if alpha <= 0 {
				continue
			}
			premul[i*4+0] = r*alpha + premul[i*4+0]*(1-alpha)
			premul[i*4+1] = g*alpha + premul[i*4+1]*(1-alpha)
			premul[i*4+2] = b*alpha + premul[i*4+2]*(1-alpha)
			premul[i*4+3] = alpha + premul[i*4+3]*(1-alpha)
		}
	}
	// ink bounding box on the canvas
	minx, maxx, miny, maxy := cw, -1, h, -1
	for y := 0; y < h; y++ {
		for x := 0; x < cw; x++ {
			if premul[(y*cw+x)*4+3] > 0.05 {
				if x < minx {
					minx = x
				}
				if x > maxx {
					maxx = x
				}
				if y < miny {
					miny = y
				}
				if y > maxy {
					maxy = y
				}
			}
		}
	}
	if maxx < minx {
		return nil, false
	}
	inkW, inkH := maxx-minx+1, maxy-miny+1
	out := make([]byte, w*h*4)
	// scale only when the natural ink is wider than the two-cell slot (emoji
	// glyphs are usually ~1 em wide, which fits); no extra margin so they keep
	// their full size
	availW := w
	scale := 1.0
	if inkW > availW {
		scale = float64(availW) / float64(inkW)
	}
	dstW := int(float64(inkW) * scale)
	dstH := int(float64(inkH) * scale)
	if dstW > w {
		dstW = w
	}
	if dstH > h {
		dstH = h
	}
	if dstW < 1 || dstH < 1 {
		return nil, false
	}
	x0 := (w - dstW) / 2
	// keep the bottom of the ink where it was (baseline alignment)
	y0 := maxy - dstH + 1
	if y0 < 0 {
		y0 = 0
	}
	sample := func(sx, sy float64) (r, g, b, a float32) {
		ix, iy := int(sx), int(sy)
		if ix < 0 {
			ix = 0
		}
		if iy < 0 {
			iy = 0
		}
		if ix >= cw {
			ix = cw - 1
		}
		if iy >= h {
			iy = h - 1
		}
		i := (iy*cw + ix) * 4
		return premul[i], premul[i+1], premul[i+2], premul[i+3]
	}
	any := false
	for dy := 0; dy < dstH; dy++ {
		for dx := 0; dx < dstW; dx++ {
			// map the destination pixel centre back to source coordinates and
			// bilinear-sample the (premultiplied) canvas
			sx := float64(minx) + (float64(dx)+0.5)/scale - 0.5
			sy := float64(miny) + (float64(dy)+0.5)/scale - 0.5
			ix, iy := int(math.Floor(sx)), int(math.Floor(sy))
			fx, fy := float32(sx-float64(ix)), float32(sy-float64(iy))
			r00, g00, b00, a00 := sample(float64(ix), float64(iy))
			r10, g10, b10, a10 := sample(float64(ix+1), float64(iy))
			r01, g01, b01, a01 := sample(float64(ix), float64(iy+1))
			r11, g11, b11, a11 := sample(float64(ix+1), float64(iy+1))
			top := func(a, b float32) float32 { return a*(1-fx) + b*fx }
			lerp := func(a, b float32) float32 { return a*(1-fy) + b*fy }
			sr := lerp(top(r00, r10), top(r01, r11))
			sg := lerp(top(g00, g10), top(g01, g11))
			sb := lerp(top(b00, b10), top(b01, b11))
			sa := lerp(top(a00, a10), top(a01, a11))
			if sa <= 0.002 {
				continue
			}
			dxp, dyp := x0+dx, y0+dy
			if dxp < 0 || dxp >= w || dyp < 0 || dyp >= h {
				continue
			}
			any = true
			i := (dyp*w + dxp) * 4
			out[i+0] = clamp8(sr / sa)
			out[i+1] = clamp8(sg / sa)
			out[i+2] = clamp8(sb / sa)
			out[i+3] = clamp8(sa)
		}
	}
	if !any {
		return nil, false
	}
	return out, true
}

func clamp8(v float32) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	return uint8(v*255 + 0.5)
}

// wideBMPEmoji reports whether r is one of the BMP emoji that Unicode gives
// East Asian Width "W" (Emoji_Presentation=Yes): ⌚ ⏰ ⚡ ✅ etc. They occupy
// two cells like the supplementary-plane emoji.
func wideBMPEmoji(r rune) bool {
	switch {
	case r >= 0x231A && r <= 0x231B, r >= 0x23E9 && r <= 0x23EC, r == 0x23F0, r == 0x23F3,
		r >= 0x25FD && r <= 0x25FE, r >= 0x2614 && r <= 0x2615, r >= 0x2648 && r <= 0x2653,
		r == 0x267F, r == 0x2693, r == 0x26A1, r >= 0x26AA && r <= 0x26AB, r >= 0x26BD && r <= 0x26BE,
		r >= 0x26C4 && r <= 0x26C5, r == 0x26CE, r == 0x26D4, r == 0x26EA, r >= 0x26F2 && r <= 0x26F3,
		r == 0x26F5, r == 0x26FA, r == 0x26FD, r == 0x2705, r >= 0x270A && r <= 0x270B, r == 0x2728,
		r == 0x274C, r == 0x274E, r >= 0x2753 && r <= 0x2755, r == 0x2757, r >= 0x2795 && r <= 0x2797,
		r == 0x27B0, r == 0x27BF, r >= 0x2B1B && r <= 0x2B1C, r == 0x2B50, r == 0x2B55:
		return true
	}
	return false
}
