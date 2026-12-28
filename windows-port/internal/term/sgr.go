package term

// SGR (CSI m) handling, mirroring kitty's _parse_sgr (vt-parser.c) and
// cursor_from_sgr (cursor.c), including the sub-parameter (':') grouping
// used for 38/48/58 extended colours and 4:x underline styles.

// parseSGRGroups walks the CSI params with the same state machine as
// kitty's _parse_sgr and calls fn for each SGR "group" (a slice of params
// plus an isGroup flag).
func (s *Screen) parseSGRGroups(fn func(params []int, isGroup bool)) {
	c := &s.p.csi
	n := c.nparams
	if n == 0 {
		fn([]int{0}, false)
		return
	}
	const (
		gNormal = iota
		gSubParams
		gColor
		gColor1
		gColor3
	)
	state := gNormal
	first := 0
	count := 0
	// send mirrors kitty's SEND_SGR macro.
	send := func() {
		if count > 0 {
			fn(c.params[first:first+count], state != gNormal)
		}
		state = gNormal
		first += count
		count = 0
	}
	for pos := 0; pos < n; pos++ {
		isSub := c.isSub[pos]
		p := c.params[pos]
		switch state {
		case gNormal:
			if isSub {
				if count == 0 || pos == 0 {
					// Unexpected sub-parameter: kitty drops the whole code.
					return
				}
				count--
				send()
				state = gSubParams
				first = pos - 1
				count = 1
			}
			switch p {
			case 38, 48, 58:
				send()
				state = gColor
				first = pos
				count = 1
			default:
				count++
			}
		case gSubParams:
			if isSub {
				count++
			} else {
				send()
				pos-- // reprocess this parameter in NORMAL state
			}
		case gColor:
			switch p {
			case 2:
				if isSub {
					state = gSubParams
				} else {
					state = gColor3
				}
				count++
			case 5:
				if isSub {
					state = gSubParams
				} else {
					state = gColor1
				}
				count++
			default:
				// Unknown colour type: kitty drops the whole SGR code.
				return
			}
		case gColor1:
			count++
			send()
		case gColor3:
			count++
			if count >= 5 {
				send()
			}
		}
	}
	send()
}

// applySGR processes a CSI m sequence.
func (s *Screen) applySGR() {
	s.parseSGRGroups(func(params []int, isGroup bool) {
		s.applySGRGroup(params, isGroup)
	})
	s.bump()
}

// parseColor parses the colour following a 38/48/58 group parameter, in the
// style of kitty's parse_color. i points just past the 38/48/58 code. It
// returns the colour and the new index. kind: 0 = not set (leave unchanged),
// 1 = indexed, 2 = RGB.
func parseColor(params []int, i int, count int) (c Color, kind uint8, ni int) {
	if i >= count {
		return
	}
	attr := params[i]
	i++
	switch attr {
	case 5:
		if i < count {
			return Color{Kind: ColorIndexed, Idx: uint8(params[i] & 0xFF)}, 1, i + 1
		}
	case 2:
		if i+2 < count {
			// Ignore the first parameter in a four-parameter RGB sequence
			// (unused colour space id).
			if i+3 < count {
				i++
			}
			r := uint8(params[i] & 0xFF)
			g := uint8(params[i+1] & 0xFF)
			b := uint8(params[i+2] & 0xFF)
			return Color{Kind: ColorRGB, R: r, G: g, B: b}, 2, i + 3
		}
	}
	return
}

// applySGRGroup applies one SGR group to the pen, as cursor_from_sgr.
func (s *Screen) applySGRGroup(params []int, isGroup bool) {
	count := len(params)
	i := 0
	for i < count {
		attr := params[i]
		i++
		switch {
		case attr == 0:
			s.pen = Attr{}
		case attr == 1:
			s.pen.Bold = true
		case attr == 2:
			s.pen.Dim = true
		case attr == 3:
			s.pen.Italic = true
		case attr == 4:
			if isGroup && i < count {
				v := params[i]
				if v > 5 {
					v = 5
				}
				s.pen.Underline = Underline(v)
				i++
			} else {
				s.pen.Underline = UnderlineSingle
			}
		case attr == 5:
			s.pen.Blink = true
		case attr == 7:
			s.pen.Reverse = true
		case attr == 9:
			s.pen.Strike = true
		case attr == 21:
			s.pen.Underline = UnderlineDouble
		case attr == 221:
			s.pen.Bold = false
		case attr == 222:
			s.pen.Dim = false
		case attr == 22:
			s.pen.Bold = false
			s.pen.Dim = false
		case attr == 23:
			s.pen.Italic = false
		case attr == 24:
			s.pen.Underline = UnderlineNone
		case attr == 25:
			s.pen.Blink = false
		case attr == 27:
			s.pen.Reverse = false
		case attr == 29:
			s.pen.Strike = false
		case attr == 53:
			s.penOverline = true
		case attr == 55:
			s.penOverline = false
		case attr >= 30 && attr <= 37:
			s.pen.FG = IndexedColor(uint8(attr - 30))
		case attr == 38:
			c, kind, ni := parseColor(params, i, count)
			if kind != 0 {
				s.pen.FG = c
			}
			i = ni
		case attr == 39:
			s.pen.FG = Color{}
		case attr >= 40 && attr <= 47:
			s.pen.BG = IndexedColor(uint8(attr - 40))
		case attr == 48:
			c, kind, ni := parseColor(params, i, count)
			if kind != 0 {
				s.pen.BG = c
			}
			i = ni
		case attr == 49:
			s.pen.BG = Color{}
		case attr >= 90 && attr <= 97:
			s.pen.FG = IndexedColor(uint8(attr - 90 + 8))
		case attr >= 100 && attr <= 107:
			s.pen.BG = IndexedColor(uint8(attr - 100 + 8))
		case attr == 58:
			c, kind, ni := parseColor(params, i, count)
			if kind != 0 {
				s.pen.UnderlineColor = c
			}
			i = ni
		case attr == 59:
			s.pen.UnderlineColor = Color{}
		case attr == 8:
			s.pen.Invisible = true
		case attr == 28:
			s.pen.Invisible = false
		}
		if isGroup {
			break
		}
	}
}
