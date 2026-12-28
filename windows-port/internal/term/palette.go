package term

// Palette: kitty's default colours, SetPalette/Palette and the colour
// resolution used for query replies.

// DefaultPalette returns kitty's default palette: foreground #dddddd,
// background #000000, cursor #cccccc, the 16 ANSI colours from kitty
// colors.c (FG_BG_256), the 6x6x6 cube for 16..231 and the greyscale ramp
// for 232..255.
func DefaultPalette() Palette {
	var p Palette
	p.FG = RGBColor(0xdd, 0xdd, 0xdd)
	p.BG = RGBColor(0x00, 0x00, 0x00)
	p.Cursor = RGBColor(0xcc, 0xcc, 0xcc)
	ansi := [16]uint32{
		0x000000, // 0
		0xcd0000, // 1
		0x00cd00, // 2
		0xcdcd00, // 3
		0x0000ee, // 4
		0xcd00cd, // 5
		0x00cdcd, // 6
		0xe5e5e5, // 7
		0x7f7f7f, // 8
		0xff0000, // 9
		0x00ff00, // 10
		0xffff00, // 11
		0x5c5cff, // 12
		0xff00ff, // 13
		0x00ffff, // 14
		0xffffff, // 15
	}
	for i := 0; i < 16; i++ {
		p.Colors[i] = RGBColor(uint8(ansi[i]>>16), uint8(ansi[i]>>8), uint8(ansi[i]))
	}
	// colors 16..231: the 6x6x6 color cube
	valuerange := [6]uint8{0x00, 0x5f, 0x87, 0xaf, 0xd7, 0xff}
	for i := 0; i < 216; i++ {
		r := valuerange[(i/36)%6]
		g := valuerange[(i/6)%6]
		b := valuerange[i%6]
		p.Colors[16+i] = RGBColor(r, g, b)
	}
	// colors 232..255: grayscale ramp, v = 8 + i*10
	for i := 0; i < 24; i++ {
		v := uint8(8 + i*10)
		p.Colors[232+i] = RGBColor(v, v, v)
	}
	return p
}

// SetPalette installs the concrete palette used for colour query replies and
// by the UI for rendering. The palette is copied in.
func (s *Screen) SetPalette(p *Palette) {
	if p == nil {
		return
	}
	s.configured = *p
	s.palette = *p
	s.bump()
}

// Palette returns a copy of the current palette (as mutated by OSC 4/10/11/12).
func (s *Screen) Palette() Palette { return s.palette }

// resolveColor resolves a palette entry to concrete RGB values. ColorDefault
// and unresolvable entries resolve to black, matching kitty's behaviour for
// query replies of unset colours.
func (p *Palette) resolveColor(c Color) (r, g, b uint8) {
	switch c.Kind {
	case ColorRGB:
		return c.R, c.G, c.B
	case ColorIndexed:
		return p.resolveColor(p.Colors[c.Idx])
	default:
		return 0, 0, 0
	}
}

// setTableColor sets palette entry idx (0..255).
func (p *Palette) setTableColor(idx int, c Color) {
	if idx >= 0 && idx < 256 {
		p.Colors[idx] = c
	}
}
