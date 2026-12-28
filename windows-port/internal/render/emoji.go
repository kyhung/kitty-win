package render

import (
	"encoding/binary"
	"os"
	"path/filepath"
)

// Colour emoji support: Segoe UI Emoji is a COLR v0 + CPAL colour font. Each
// base glyph is a stack of layers (glyph index + palette colour index). We
// parse those tables and composite the layers ourselves, because GDI's
// ExtTextOutW renders only the monochrome base glyph.

type emojiLayers struct {
	first, count uint16
}

type cmapGroup struct {
	start, end, gid uint32
}

type colorFont struct {
	base    map[uint16]emojiLayers
	layers  []struct{ gid, pal uint16 }
	palette [][4]uint8 // RGBA
	cmap    []cmapGroup
	loaded  bool
	failed  bool
}

var colorFonts = map[string]*colorFont{}

// loadColorFont parses the COLR/CPAL tables of a TrueType collection or font.
func loadColorFont(path string) *colorFont {
	if cf, ok := colorFonts[path]; ok {
		return cf
	}
	cf := &colorFont{}
	colorFonts[path] = cf
	data, err := os.ReadFile(path)
	if err != nil {
		cf.failed = true
		return cf
	}
	cf.parse(data)
	cf.loaded = len(cf.base) > 0 && len(cf.layers) > 0
	if !cf.loaded {
		cf.failed = true
	}
	return cf
}

func (cf *colorFont) parse(d []byte) {
	if len(d) < 12 {
		return
	}
	be := binary.BigEndian
	numTables := int(be.Uint16(d[4:6]))
	off := 12
	var colrOff, cpalOff, cmapOff uint32
	var colrLen, cpalLen uint32
	for i := 0; i < numTables && off+16 <= len(d); i++ {
		tag := string(d[off : off+4])
		o := be.Uint32(d[off+8 : off+12])
		l := be.Uint32(d[off+12 : off+16])
		switch tag {
		case "COLR":
			colrOff, colrLen = o, l
		case "CPAL":
			cpalOff, cpalLen = o, l
		case "cmap":
			cmapOff = o
		}
		off += 16
	}
	if cmapOff != 0 {
		cf.parseCmap(d, int(cmapOff))
	}
	if colrOff == 0 || cpalOff == 0 {
		return
	}
	_ = colrLen
	_ = cpalLen
	// ---- COLR: v0 fields are always present, even in a version 1 table ----
	c := int(colrOff)
	if c+14 > len(d) {
		return
	}
	numBase := int(be.Uint16(d[c+2 : c+4]))
	baseOff := int(be.Uint32(d[c+4 : c+8]))
	layerOff := int(be.Uint32(d[c+8 : c+12]))
	numLayers := int(be.Uint16(d[c+12 : c+14]))
	cf.base = make(map[uint16]emojiLayers, numBase)
	for i := 0; i < numBase; i++ {
		p := c + baseOff + i*6
		if p+6 > len(d) {
			break
		}
		gid := be.Uint16(d[p : p+2])
		first := be.Uint16(d[p+2 : p+4])
		cnt := be.Uint16(d[p+4 : p+6])
		cf.base[gid] = emojiLayers{first, cnt}
	}
	cf.layers = make([]struct{ gid, pal uint16 }, 0, numLayers)
	for i := 0; i < numLayers; i++ {
		p := c + layerOff + i*4
		if p+4 > len(d) {
			break
		}
		cf.layers = append(cf.layers, struct{ gid, pal uint16 }{
			be.Uint16(d[p : p+2]), be.Uint16(d[p+2 : p+4]),
		})
	}
	// ---- CPAL v0 ----
	if int(cpalOff)+12 > len(d) {
		return
	}
	p := int(cpalOff)
	numEntries := int(be.Uint16(d[p+2 : p+4]))
	numPalettes := int(be.Uint16(d[p+4 : p+6]))
	firstRecord := int(be.Uint32(d[p+8 : p+12]))
	base := p + firstRecord
	n := numEntries
	if numPalettes > 0 {
		// first palette's index
		idx := 0
		if p+14 <= len(d) {
			idx = int(be.Uint16(d[p+12 : p+14]))
		}
		if idx*4+numEntries*4 <= len(d) {
			base = p + firstRecord + idx*4
		}
	}
	cf.palette = make([][4]uint8, n)
	for i := 0; i < n && base+i*4+4 <= len(d); i++ {
		b, g, r, a := d[base+i*4], d[base+i*4+1], d[base+i*4+2], d[base+i*4+3]
		cf.palette[i] = [4]uint8{r, g, b, a}
	}
}

func (cf *colorFont) loadedOK() bool { return cf != nil && cf.loaded }

// parseCmap reads a format 12 (UCS-4) cmap subtable so that code points
// outside the BMP (surrogate pairs in UTF-16) can be mapped to glyph ids;
// GetGlyphIndicesW cannot do that.
func (cf *colorFont) parseCmap(d []byte, o int) {
	be := binary.BigEndian
	if o+4 > len(d) {
		return
	}
	n := int(be.Uint16(d[o+2 : o+4]))
	best := -1
	for i := 0; i < n; i++ {
		p := o + 4 + i*8
		if p+8 > len(d) {
			return
		}
		plat := be.Uint16(d[p : p+2])
		enc := be.Uint16(d[p+2 : p+4])
		sub := o + int(be.Uint32(d[p+4:p+8]))
		if sub+2 > len(d) {
			continue
		}
		f := be.Uint16(d[sub : sub+2])
		if f == 12 && ((plat == 3 && enc == 10) || plat == 0) {
			best = sub
			break
		}
		if f == 4 && (plat == 3 && enc == 1) && best < 0 {
			best = sub
		}
	}
	if best < 0 {
		return
	}
	sub := best
	f := be.Uint16(d[sub : sub+2])
	if f != 12 {
		return // format 4 (BMP only) is handled by GetGlyphIndicesW
	}
	if sub+16 > len(d) {
		return
	}
	nGroups := int(be.Uint32(d[sub+12 : sub+16]))
	for i := 0; i < nGroups; i++ {
		p := sub + 16 + i*12
		if p+12 > len(d) {
			return
		}
		cf.cmap = append(cf.cmap, cmapGroup{
			start: be.Uint32(d[p : p+4]),
			end:   be.Uint32(d[p+4 : p+8]),
			gid:   be.Uint32(d[p+8 : p+12]),
		})
	}
}

// glyphForRune maps a code point to a glyph id via the parsed cmap.
func (cf *colorFont) glyphForRune(r rune) (uint16, bool) {
	if cf == nil || len(cf.cmap) == 0 {
		return 0, false
	}
	lo, hi := 0, len(cf.cmap)-1
	for lo <= hi {
		mid := (lo + hi) / 2
		g := cf.cmap[mid]
		cp := uint32(r)
		switch {
		case cp < g.start:
			hi = mid - 1
		case cp > g.end:
			lo = mid + 1
		default:
			gid := g.gid + (cp - g.start)
			if gid > 0xFFFF {
				return 0, false
			}
			return uint16(gid), true
		}
	}
	return 0, false
}

func (cf *colorFont) layersFor(gid uint16) ([]struct{ gid, pal uint16 }, bool) {
	l, ok := cf.base[gid]
	if !ok || int(l.first)+int(l.count) > len(cf.layers) {
		return nil, false
	}
	return cf.layers[l.first : int(l.first)+int(l.count)], true
}

func (cf *colorFont) color(idx uint16) (r, g, b, a uint8) {
	if int(idx) >= len(cf.palette) {
		return 255, 255, 255, 255
	}
	c := cf.palette[idx]
	return c[0], c[1], c[2], c[3]
}

// findColorFont returns a parser for the system's colour emoji font, if any.
func findColorFont() *colorFont {
	var cands []string
	if w := os.Getenv("WINDIR"); w != "" {
		cands = append(cands, filepath.Join(w, "Fonts", "seguiemj.ttf"))
	}
	cands = append(cands, `C:\Windows\Fonts\seguiemj.ttf`)
	for _, p := range cands {
		if _, err := os.Stat(p); err == nil {
			if cf := loadColorFont(p); cf.loadedOK() {
				return cf
			}
		}
	}
	return nil
}

// isEmojiRune reports whether the rune is an emoji (or in a symbol range that
// colour fonts cover).
func isEmojiRune(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF: // emoji, pictographs, transport, flags
		return true
	case r >= 0x2600 && r <= 0x27BF: // misc symbols, dingbats
		return true
	case r >= 0x2300 && r <= 0x23FF: // ⌚ ⏰ ⏳ etc.
		return true
	case r == 0x203C || r == 0x2049 || r == 0x2122 || r == 0x2139, r == 0x24C2:
		return true
	case r >= 0x2194 && r <= 0x21AA:
		return true
	case r >= 0x25AA && r <= 0x25FE:
		return true
	case r >= 0x2B00 && r <= 0x2BFF:
		return true
	}
	return false
}
