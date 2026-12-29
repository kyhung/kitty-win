package term

// Terminal-generated replies: device attributes, device status reports,
// mode status (DECRQM), request capabilities (DECRQSS), window size reports
// and colour query answers. The byte strings match kitty exactly.

import "strconv"

// itoa formats a non-negative int (small helper to avoid fmt in hot paths).
func itoa(v int) string { return strconv.Itoa(v) }

// appendResp appends bytes to the reply queue, bounded by maxRespLen.
func (s *Screen) appendResp(b []byte) {
	if len(s.respBuf)+len(b) > maxRespLen {
		return // keep responses bounded; drop the excess
	}
	s.respBuf = append(s.respBuf, b...)
}

// reportDeviceAttributes implements CSI c (primary and secondary DA).
// Primary: CSI ?62;c (kitty's da1()). Secondary (CSI > c):
// CSI >1;4000;51c (kitty 0.51.1: primary version 4000, secondary 51).
// Tertiary DA (CSI = c) is not implemented by kitty and gets no reply.
func (s *Screen) reportDeviceAttributes(primary byte) {
	switch primary {
	case 0:
		// kitty also advertises the OSC 52 clipboard extension
		s.appendResp([]byte("\x1b[?62;52;c"))
	case '>':
		s.appendResp([]byte("\x1b[>1;4000;51c"))
	}
}

// reportDeviceStatus implements CSI n (DSR).
func (s *Screen) reportDeviceStatus(which int, priv bool) {
	switch which {
	case 5:
		s.appendResp([]byte("\x1b[0n"))
	case 6:
		x, y := s.cx, s.cy
		if x >= s.cols {
			// A wrap at the bottom margin scrolls the region, leaving the
			// cursor on the same row.
			if y < s.rows-1 && y != s.marginBottom {
				x = 0
				y++
			} else {
				x--
			}
		}
		if s.modes.decom {
			y -= min(y, s.marginTop)
		}
		s.appendResp([]byte("\x1b[" + itoa(y+1) + ";" + itoa(x+1) + "R"))
	}
}

// reportModeStatus implements DECRQM: CSI ? Ps $ p (private) or CSI Ps $ p.
// Reply: CSI [?] Ps ; Pm $ y with Pm: 0 = not recognised, 1 = set, 2 = reset.
func (s *Screen) reportModeStatus(which int, priv bool) {
	ans := 0
	if priv {
		switch which {
		case 1:
			ans = boolToMode(s.modes.decckm)
		case 5:
			ans = boolToMode(s.modes.decscnm)
		case 6:
			ans = boolToMode(s.modes.decom)
		case 7:
			ans = boolToMode(s.modes.decaum)
		case 8:
			ans = boolToMode(s.modes.decarm)
		case 25:
			ans = boolToMode(s.modes.dectcem)
		case 1000:
			ans = 2
			if s.modes.mouseTracking == 1 {
				ans = 1
			}
		case 1002:
			ans = 2
			if s.modes.mouseTracking == 2 {
				ans = 1
			}
		case 1003:
			ans = 2
			if s.modes.mouseTracking == 3 {
				ans = 1
			}
		case 1004:
			ans = boolToMode(s.modes.focusTracking)
		case 1005:
			ans = 2
			if s.modes.mouseProtocol == 1 {
				ans = 1
			}
		case 1006:
			ans = 2
			if s.modes.mouseProtocol == 2 {
				ans = 1
			}
		case 1015:
			ans = 2
			if s.modes.mouseProtocol == 3 {
				ans = 1
			}
		case 1016:
			ans = 2
			if s.modes.mouseProtocol == 4 {
				ans = 1
			}
		case 1049:
			ans = boolToMode(s.onAlt)
		case 2004:
			ans = boolToMode(s.modes.bracketedPaste)
		}
	} else {
		switch which {
		case 4:
			ans = boolToMode(s.modes.irm)
		case 20:
			ans = boolToMode(s.modes.lnm)
		}
	}
	prefix := ""
	if priv {
		prefix = "?"
	}
	s.appendResp([]byte("\x1b[" + prefix + itoa(which) + ";" + itoa(ans) + "$y"))
}

func boolToMode(b bool) int {
	if b {
		return 1
	}
	return 2
}

// handleDCS handles a completed DCS sequence. Only DECRQSS (DCS $ q ...) is
// answered; everything else (+q remote control, =1s/=2s pending mode, @kitty
// remote control) is ignored, as in kitty.
func (s *Screen) handleDCS(payload []byte) {
	// tmux passthrough: "DCS tmux; <inner sequence with ESC doubled> ST".
	// The parser has already collapsed the doubled ESCs, so re-feed the inner
	// sequence (normally an APC graphics command) through the normal parser.
	if len(payload) > 5 && string(payload[:5]) == "tmux;" {
		inner := make([]byte, len(payload)-5)
		copy(inner, payload[5:])
		s.writeBytes(inner)
		return
	}
	if len(payload) < 2 {
		return
	}
	if payload[0] != '$' || payload[1] != 'q' {
		return
	}
	query := string(payload[2:])
	var resp string
	switch query {
	case " q":
		// DECSCUSR cursor style report.
		shape := 1
		switch s.cursorShape {
		case shapeBlock:
			if !s.cursorBlink {
				shape = 2
			}
		case shapeUnderline:
			if s.cursorBlink {
				shape = 3
			} else {
				shape = 4
			}
		case shapeBeam:
			if s.cursorBlink {
				shape = 5
			} else {
				shape = 6
			}
		default:
			shape = 1
		}
		resp = "1$r" + itoa(shape) + " q"
	case "m":
		// SGR of the current cursor style relative to the default.
		sgr := s.penAsSGR()
		if sgr != "" {
			resp = "1$r0;" + sgr + "m"
		} else {
			resp = "1$rm"
		}
	case "r":
		// DECSTBM margins.
		resp = "1$r" + itoa(s.marginTop+1) + ";" + itoa(s.marginBottom+1) + "r"
	case "*x":
		// DECSACE.
		v := 0
		if s.modes.decsace {
			v = 2
		}
		resp = "1$r" + itoa(v) + "*x"
	default:
		resp = "0$r"
	}
	s.appendResp([]byte("\x1bP" + resp + "\x1b\\"))
}

// penAsSGR renders the current pen as an SGR parameter string relative to
// the default style (used for the DECRQSS m query).
func (s *Screen) penAsSGR() string {
	d := Attr{}
	if s.pen == d && !s.penOverline {
		return ""
	}
	var parts []string
	add := func(p string) { parts = append(parts, p) }
	if s.pen.Bold != d.Bold {
		if s.pen.Bold {
			add("1")
		} else {
			add("22")
		}
	}
	if s.pen.Dim != d.Dim {
		if s.pen.Dim {
			add("2")
		} else {
			add("22")
		}
	}
	if s.pen.Italic != d.Italic {
		if s.pen.Italic {
			add("3")
		} else {
			add("23")
		}
	}
	if s.pen.Underline != d.Underline {
		if s.pen.Underline == UnderlineNone {
			add("24")
		} else if s.pen.Underline == UnderlineSingle {
			add("4")
		} else {
			add("4:" + itoa(int(s.pen.Underline)))
		}
	}
	if s.pen.Blink != d.Blink {
		if s.pen.Blink {
			add("5")
		} else {
			add("25")
		}
	}
	if s.pen.Reverse != d.Reverse {
		if s.pen.Reverse {
			add("7")
		} else {
			add("27")
		}
	}
	if s.pen.Strike != d.Strike {
		if s.pen.Strike {
			add("9")
		} else {
			add("29")
		}
	}
	if s.pen.Invisible != d.Invisible {
		if s.pen.Invisible {
			add("8")
		} else {
			add("28")
		}
	}
	if s.penOverline {
		add("53")
	}
	addColorSGR(&parts, s.pen.FG, 38)
	addColorSGR(&parts, s.pen.BG, 48)
	addColorSGR(&parts, s.pen.UnderlineColor, 58)
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += ";"
		}
		out += p
	}
	return out
}

func addColorSGR(parts *[]string, c Color, ext int) {
	switch c.Kind {
	case ColorDefault:
		// default: nothing to report when it matches the default pen colour
	case ColorIndexed:
		base := map[int]int{38: 30, 48: 40, 58: 0}[ext]
		idx := int(c.Idx)
		if ext != 58 && idx < 8 {
			*parts = append(*parts, itoa(base+idx))
			return
		}
		if ext != 58 && idx >= 8 && idx < 16 {
			*parts = append(*parts, itoa(base-30+90+idx-8))
			return
		}
		*parts = append(*parts, itoa(ext), "5", itoa(idx))
	case ColorRGB:
		*parts = append(*parts, itoa(ext), "2", itoa(int(c.R)), itoa(int(c.G)), itoa(int(c.B)))
	}
}
