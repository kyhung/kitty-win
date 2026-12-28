package render

// BoxRune draws box-drawing characters (U+2500..U+257F) and block elements
// (U+2580..U+259F) as rectangles covering the whole cell, so that vertical and
// horizontal lines join seamlessly across cells even when line_height makes
// the cell taller than the font's own line box. Returns true when the rune was
// drawn (the caller then skips the font glyph).
func (r *Renderer) BoxRune(ch rune, x, y, w, h float32, c Color) bool {
	if ch < 0x2500 || ch > 0x259F {
		return false
	}
	if ch >= 0x2580 {
		return r.blockRune(ch, x, y, w, h, c)
	}
	return r.lineRune(ch, x, y, w, h, c)
}

const (
	dirL = 1 << iota
	dirR
	dirU
	dirD
)

type lineSpec struct {
	dirs  uint8
	style uint8 // 0 light, 1 heavy, 2 double
}

var lineChars = map[rune]lineSpec{
	// light
	'─': {dirL | dirR, 0}, '│': {dirU | dirD, 0},
	'┌': {dirR | dirD, 0}, '┐': {dirL | dirD, 0}, '└': {dirR | dirU, 0}, '┘': {dirL | dirU, 0},
	'├': {dirU | dirD | dirR, 0}, '┤': {dirU | dirD | dirL, 0},
	'┬': {dirL | dirR | dirD, 0}, '┴': {dirL | dirR | dirU, 0}, '┼': {dirL | dirR | dirU | dirD, 0},
	// heavy
	'━': {dirL | dirR, 1}, '┃': {dirU | dirD, 1},
	'┏': {dirR | dirD, 1}, '┓': {dirL | dirD, 1}, '┗': {dirR | dirU, 1}, '┛': {dirL | dirU, 1},
	'┣': {dirU | dirD | dirR, 1}, '┫': {dirU | dirD | dirL, 1},
	'┳': {dirL | dirR | dirD, 1}, '┻': {dirL | dirR | dirU, 1}, '╋': {dirL | dirR | dirU | dirD, 1},
	// double
	'═': {dirL | dirR, 2}, '║': {dirU | dirD, 2},
	'╔': {dirR | dirD, 2}, '╗': {dirL | dirD, 2}, '╚': {dirR | dirU, 2}, '╝': {dirL | dirU, 2},
	'╠': {dirU | dirD | dirR, 2}, '╣': {dirU | dirD | dirL, 2},
	'╦': {dirL | dirR | dirD, 2}, '╩': {dirL | dirR | dirU, 2}, '╬': {dirL | dirR | dirU | dirD, 2},
	// rounded corners (drawn as light corners)
	'╭': {dirR | dirD, 0}, '╮': {dirL | dirD, 0}, '╯': {dirL | dirU, 0}, '╰': {dirR | dirU, 0},
	// half lines
	'╴': {dirL, 0}, '╵': {dirU, 0}, '╶': {dirR, 0}, '╷': {dirD, 0},
	'╸': {dirL, 1}, '╹': {dirU, 1}, '╺': {dirR, 1}, '╻': {dirD, 1},
}

func (r *Renderer) lineRune(ch rune, x, y, w, h float32, c Color) bool {
	spec, ok := lineChars[ch]
	if !ok {
		// dashes and mixed light/heavy characters fall back to the font
		return false
	}
	// line thickness relative to the cell height
	t := float32(int(h/14 + 0.5))
	if t < 1 {
		t = 1
	}
	if spec.style == 1 {
		t *= 2
	}
	cx := x + w/2
	cy := y + h/2

	// vertical arms (full height so consecutive cells join)
	if spec.dirs&dirU != 0 {
		r.vline(cx-t/2, y, t, cy-y+t/2, spec.style, t, c)
	}
	if spec.dirs&dirD != 0 {
		r.vline(cx-t/2, cy-t/2, t, y+h-(cy-t/2), spec.style, t, c)
	}
	// horizontal arms (full width)
	if spec.dirs&dirL != 0 {
		r.hline(x, cy-t/2, cx-x+t/2, t, spec.style, t, c)
	}
	if spec.dirs&dirR != 0 {
		r.hline(cx-t/2, cy-t/2, x+w-(cx-t/2), t, spec.style, t, c)
	}
	return true
}

// vline draws a vertical line of thickness t at (x, y, t, h). For double
// style it draws two parallel lines separated by t.
func (r *Renderer) vline(x, y, t, h float32, style uint8, th float32, c Color) {
	if style == 2 {
		r.Rect(x-th, y, th, h, c)
		r.Rect(x+th, y, th, h, c)
		return
	}
	r.Rect(x, y, t, h, c)
}

func (r *Renderer) hline(x, y, w, t float32, style uint8, th float32, c Color) {
	if style == 2 {
		r.Rect(x, y, w, th, c)
		r.Rect(x, y+2*th, w, th, c)
		return
	}
	r.Rect(x, y, w, t, c)
}

// blockRune draws U+2580..U+259F (block elements).
func (r *Renderer) blockRune(ch rune, x, y, w, h float32, c Color) bool {
	switch ch {
	case '▀': // upper half
		r.Rect(x, y, w, h/2, c)
	case '▄': // lower half
		r.Rect(x, y+h/2, w, h/2, c)
	case '█': // full block
		r.Rect(x, y, w, h, c)
	case '▌': // left half
		r.Rect(x, y, w/2, h, c)
	case '▐': // right half
		r.Rect(x+w/2, y, w/2, h, c)
	case '▁', '▂', '▃', '▅', '▆', '▇':
		// lower fractional blocks (1/8 .. 7/8) at the bottom of the cell
		f := float32(ch-'▁'+1) / 8
		r.Rect(x, y+h-h*f, w, h*f, c)
	case '▏', '▎', '▍', '▋', '▊', '▉':
		// left fractional blocks (1/8 .. 7/8)
		f := float32(ch-'▏'+1) / 8
		r.Rect(x, y, w*f, h, c)
	case '░': // light shade
		r.Rect(x, y, w, h, Color{c.R, c.G, c.B, 64})
	case '▒': // medium shade
		r.Rect(x, y, w, h, Color{c.R, c.G, c.B, 128})
	case '▓': // dark shade
		r.Rect(x, y, w, h, Color{c.R, c.G, c.B, 190})
	case '▔': // upper one eighth
		r.Rect(x, y, w, h/8, c)
	case '▕': // right one eighth
		r.Rect(x+w-w/8, y, w/8, h, c)
	case '▖', '▗', '▘', '▙', '▚', '▛', '▜', '▝', '▞', '▟':
		// quadrant blocks: bits = TL, TR, BL, BR
		bits := map[rune]uint8{
			'▖': 0b0010, '▗': 0b0011, '▘': 0b0001, '▙': 0b1011, '▚': 0b0101,
			'▛': 0b1001, '▜': 0b1101, '▝': 0b0100, '▞': 0b0110, '▟': 0b1110,
		}[ch]
		qw, qh := w/2, h/2
		if bits&0b0001 != 0 {
			r.Rect(x, y, qw, qh, c)
		}
		if bits&0b0100 != 0 {
			r.Rect(x+qw, y, qw, qh, c)
		}
		if bits&0b0010 != 0 {
			r.Rect(x, y+qh, qw, qh, c)
		}
		if bits&0b1000 != 0 {
			r.Rect(x+qw, y+qh, qw, qh, c)
		}
	default:
		return false
	}
	return true
}
