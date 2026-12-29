package term

// CSI dispatch: all CSI sequences, mirroring kitty's dispatch_csi.

// param returns the i-th CSI parameter or def when absent.
func (s *Screen) csiParam(i, def int) int {
	if i < s.p.csi.nparams {
		return s.p.csi.params[i]
	}
	return def
}

// clampParam clamps a CSI parameter into [lo, hi], treating negative and
// absent values as def.
func clampParam(v, def, lo, hi int) int {
	if v < 0 {
		v = def
	}
	if v < lo {
		v = lo
	}
	if v > hi {
		v = hi
	}
	return v
}

// dispatchCSI executes a completed CSI sequence.
func (s *Screen) dispatchCSI() {
	c := &s.p.csi
	if c.trailer == 0 {
		return
	}
	switch c.trailer {
	case '@': // ICH
		s.screenInsertCharacters(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1))
	case 'A': // CUU
		s.cursorUp(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1), false, -1)
		s.bump()
	case 'B': // CUD
		s.cursorUp(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1), false, 1)
		s.bump()
	case 'C', 'a': // CUF / HPR
		s.cursorMove(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1), 1, false)
		s.bump()
	case 'D': // CUB
		s.cursorMove(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1), -1, false)
		s.bump()
	case 'E': // CNL
		s.cursorUp(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1), true, 1)
		s.bump()
	case 'F': // CPL
		s.cursorUp(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1), true, -1)
		s.bump()
	case 'G', '`': // CHA / HPA
		s.cursorToColumn(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1))
		s.bump()
	case 'H', 'f': // CUP / HVP
		s.cursorPosition(s.csiParam(0, 1), s.csiParam(1, 1))
		s.bump()
	case 'J': // ED
		s.eraseInDisplay(s.csiParam(0, 0), c.primary == '?')
	case 'K': // EL
		s.eraseInLine(s.csiParam(0, 0), c.primary == '?')
	case 'L': // IL
		s.insertLines(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1))
	case 'M': // DL
		s.deleteLines(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1))
	case 'P': // DCH
		if c.secondary == '#' {
			// CSI # P: push colors (kitty); not modelled.
			return
		}
		s.screenDeleteCharacters(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1))
	case 'S': // SU
		s.scrollRegionUp(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1))
	case 'T': // SD
		if c.secondary == '+' {
			// SD with scrollback fill: treated as plain SD here.
			return
		}
		s.scrollRegionDown(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1))
	case 'X': // ECH
		s.screenEraseCharacters(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1))
	case 'b': // REP
		s.repeatLast(clampParam(s.csiParam(0, 1), 1, 0, 1<<31-1))
	case 'c': // DA
		s.reportDeviceAttributes(c.primary)
	case 'd': // VPA
		s.cursorToLine(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1))
		s.bump()
	case 'e': // VPR: unlike CUD, only limited by the screen edge.
		count := clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1)
		if count > s.rows {
			count = s.rows
		}
		s.cy += count
		s.ensureBounds(true)
		s.bump()
	case 'g': // TBC
		s.clearTabStop(s.csiParam(0, 0))
	case 'h': // SM
		s.setModes()
	case 'l': // RM
		s.resetModes()
	case 'm': // SGR
		if c.primary == '>' {
			// CSI > Ps m: xterm modifyOtherKeys; kitty only logs. No-op.
			return
		}
		s.applySGR()
	case 'n': // DSR
		s.reportDeviceStatus(s.csiParam(0, 0), c.primary == '?')
	case 'p': // DECSTR / DECRQM
		s.handleDecStr(c)
	case 'q': // DECSCUSR / XTVERSION
		s.handleCursorStyle(c)
	case 'r': // DECSTBM / restore modes / DECCARA
		s.handleDecStbm(c)
	case 's': // save cursor / save modes / save mode
		s.handleSaveCursor(c)
	case 't': // window manipulation
		s.handleWindowManip(c)
	case 'u': // restore cursor / kitty keyboard protocol
		s.handleCursorRestore(c)
	case 'I': // CHT
		s.tabn(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1))
	case 'Z': // CBT
		s.backtab(clampParam(s.csiParam(0, 1), 1, 1, 1<<31-1))
		s.bump()
	case 'x': // DECSACE / XTERMMOUSE etc.
		if c.secondary == '*' {
			s.modes.decsace = s.csiParam(0, 0) == 2
			s.bump()
		}
	case 'W':
		if c.primary == '?' && s.csiParam(0, 0) == 5 && c.nparams == 1 {
			s.tabStops[s.bufIndex()] = newTabStops(s.cols)
			s.bump()
		}
	}
	// Unknown trailers are ignored, as in kitty (which only logs).
}

// cursorToColumn moves the cursor to a 1-based column.
func (s *Screen) cursorToColumn(column int) {
	x := column - 1
	if x < 0 {
		x = 0
	}
	if x != s.cx {
		s.cx = x
		s.ensureBounds(s.cursorWithinMargins())
	}
}

// cursorToLine moves the cursor to a 1-based line, keeping the column.
func (s *Screen) cursorToLine(line int) {
	s.cursorPosition(line, s.cx+1)
}

// screenInsertCharacters implements ICH.
func (s *Screen) screenInsertCharacters(count int) {
	if count == 0 {
		count = 1
	}
	if s.cy >= s.rows {
		return
	}
	if s.cx >= s.cols {
		return // cursor in pending wrap state
	}
	s.insertCharsAt(s.cy, s.cx, count)
	// Blank the inserted cells with the current pen.
	line := s.lineAt(s.cy)
	n := count
	if n > s.cols-s.cx {
		n = s.cols - s.cx
	}
	for i := s.cx; i < s.cx+n; i++ {
		s.blankCellFromPen(&line.Cells[i])
	}
	s.bump()
}

// screenDeleteCharacters implements DCH.
func (s *Screen) screenDeleteCharacters(count int) {
	if count == 0 {
		count = 1
	}
	if s.cy >= s.rows {
		return
	}
	if s.cx >= s.cols {
		return
	}
	n := count
	if n > s.cols-s.cx {
		n = s.cols - s.cx
	}
	s.deleteCharsAt(s.cy, s.cx, n)
	// The cells that moved in from the right leave blanks at the end of the
	// line, filled with the current pen.
	line := s.lineAt(s.cy)
	for i := s.cols - n; i < s.cols; i++ {
		s.blankCellFromPen(&line.Cells[i])
	}
	s.bump()
}

// screenEraseCharacters implements ECH: erase count cells from the cursor,
// keeping the cells' positions (filled with blanks in the current pen).
func (s *Screen) screenEraseCharacters(count int) {
	if count == 0 {
		count = 1
	}
	if s.cy >= s.rows {
		return
	}
	x := s.cx
	n := count
	if n > s.cols-x {
		n = s.cols - x
	}
	if n <= 0 {
		return
	}
	line := s.lineAt(s.cy)
	for i := x; i < x+n; i++ {
		s.blankCellFromPen(&line.Cells[i])
	}
	s.bump()
}

// setModes handles CSI Pn h (and CSI ? Pn h).
func (s *Screen) setModes() {
	c := &s.p.csi
	for i := 0; i < c.nparams; i++ {
		s.setMode(c.params[i], c.primary == '?')
	}
	s.bump()
}

// resetModes handles CSI Pn l (and CSI ? Pn l).
func (s *Screen) resetModes() {
	c := &s.p.csi
	for i := 0; i < c.nparams; i++ {
		s.setModeParam(c.params[i], c.primary == '?', false)
	}
	s.bump()
}

// setMode applies one SM parameter.
func (s *Screen) setMode(p int, priv bool) { s.setModeParam(p, priv, true) }

func (s *Screen) setModeParam(p int, priv, val bool) {
	if p < 0 {
		return
	}
	if !priv {
		switch p {
		case 4:
			s.modes.irm = val
		case 20:
			s.modes.lnm = val
		default:
			// Unknown non-private modes are ignored.
		}
		return
	}
	switch p {
	case 1:
		s.modes.decckm = val
	case 3: // DECCOLM
		s.modes.deccolm = val
		if val {
			s.eraseInDisplay(2, false)
			s.cursorPosition(1, 1)
		}
	case 4: // IRM is non-private only in kitty; ?4 h is ignored

	case 5:
		s.modes.decscnm = val
	case 6: // DECOM
		s.modes.decom = val
		s.cursorPosition(1, 1)
	case 7:
		s.modes.decaum = val
	case 8:
		s.modes.decarm = val
	case 12:
		s.cursorBlink = !val
	case 25:
		s.modes.dectcem = val
		s.cursorVisible = val
	case 66:
		s.modes.deckpam = val
	case 1000:
		s.modes.mouseTracking = boolU8(val, 1)
	case 1002:
		s.modes.mouseTracking = boolU8(val, 2)
	case 1003:
		s.modes.mouseTracking = boolU8(val, 3)
	case 1004:
		s.modes.focusTracking = val
	case 1005:
		s.modes.mouseProtocol = boolU8(val, 1)
	case 1006:
		s.modes.mouseProtocol = boolU8(val, 2)
	case 1015:
		s.modes.mouseProtocol = boolU8(val, 3)
	case 1016:
		s.modes.mouseProtocol = boolU8(val, 4)
	case 2004:
		s.modes.bracketedPaste = val
	case 47, 1047, 1049:
		s.toggleAltScreen(p, val)
	case 1048:
		if val {
			s.saveCursor()
		} else {
			s.restoreCursor()
		}
	default:
		// Unsupported private modes are ignored, as in kitty.
	}
}

// toggleAltScreen switches between the main and alternate line buffers.
// mode: 47 (no save, no clear), 1047 (no save, clear), 1049 (save, clear).
func (s *Screen) toggleAltScreen(mode int, val bool) {
	saveCursor := mode == 1049
	clearAlt := mode != 47
	if val && !s.onAlt {
		// enter alt
		if clearAlt {
			for y := range s.altLines {
				s.blankLine(s.altLines[y])
			}
		}
		if saveCursor {
			s.saveCursor()
		}
		s.onAlt = true
		s.activeHyperlink = 0
		s.cursorPosition(1, 1)
		s.cursorShape = shapeNoShape
		s.cursorBlink = true
		s.pen = Attr{}
		s.penOverline = false
	} else if !val && s.onAlt {
		// leave alt
		s.onAlt = false
		s.activeHyperlink = 0
		if saveCursor {
			s.restoreCursor()
		}
	}
}

// handleDecStr handles CSI Ps p with end modifier: DECRQM ('?') or DECSTR
// ('!').
func (s *Screen) handleDecStr(c *csiState) {
	if c.secondary == '$' {
		s.reportModeStatus(s.csiParam(0, 0), c.primary == '?')
		return
	}
	if c.secondary == '!' && c.nparams == 0 {
		s.softReset()
	}
}

// handleCursorStyle handles DECSCUSR (CSI Ps SP q) and XTVERSION.
func (s *Screen) handleCursorStyle(c *csiState) {
	if c.secondary == ' ' {
		mode := s.csiParam(0, 0)
		if mode < 0 {
			mode = 0
		}
		switch {
		case mode == 0:
			// 0 means "default" which is the blinking block cursor
			s.cursorShape = shapeBlock
			s.cursorBlink = true
		case mode <= 2:
			s.cursorShape = shapeBlock
			s.cursorBlink = mode%2 == 1
		case mode <= 4:
			s.cursorShape = shapeUnderline
			s.cursorBlink = mode%2 == 1
		case mode <= 6:
			s.cursorShape = shapeBeam
			s.cursorBlink = mode%2 == 1
		default:
			s.cursorShape = shapeNoShape
			s.cursorBlink = mode%2 == 1
		}
		s.bump()
		return
	}
	// XTVERSION: both "CSI > q" and "CSI > 0 q" request it (kitty: mode 0).
	if c.primary == '>' && (c.nparams == 0 || s.csiParam(0, 0) == 0) {
		// DCS > |kitty(0.51.1) ST
		s.appendResp([]byte("\x1bP>|kitty(0.51.1)\x1b\\"))
	}
}

// handleDecStbm handles CSI r: DECSTBM, restore modes, DECCARA.
func (s *Screen) handleDecStbm(c *csiState) {
	if c.primary == '?' {
		if c.nparams == 0 {
			// XTRESTORE: restore saved modes.
			s.modes = s.savedModes
			s.cursorVisible = s.modes.dectcem
			s.bump()
		} else {
			for i := 0; i < c.nparams; i++ {
				s.setModeParam(c.params[i], true, false)
			}
			s.bump()
		}
		return
	}
	if c.secondary == '$' {
		// DECCARA (change attributes in region): not modelled.
		return
	}
	if c.secondary != 0 {
		return
	}
	top := s.csiParam(0, 1)
	bottom := s.csiParam(1, s.rows)
	if top <= 0 {
		top = 1
	}
	if bottom <= 0 {
		bottom = s.rows
	}
	if top > s.rows {
		top = s.rows
	}
	if bottom > s.rows {
		bottom = s.rows
	}
	if bottom > top {
		s.marginTop = top - 1
		s.marginBottom = bottom - 1
		s.cursorPosition(1, 1)
		s.bump()
	}
}

// handleSaveCursor handles CSI s / CSI ? s / CSI ? Ps s.
func (s *Screen) handleSaveCursor(c *csiState) {
	if c.primary == '?' {
		if c.nparams == 0 {
			s.savedModes = s.modes
			return
		}
		for i := 0; i < c.nparams; i++ {
			s.saveSingleMode(c.params[i])
		}
		return
	}
	if c.nparams == 0 && c.primary == 0 && c.secondary == 0 {
		s.saveCursor()
	}
}

// saveSingleMode saves one mode (XTSAVE).
func (s *Screen) saveSingleMode(p int) {
	switch p {
	case 1:
		s.savedModes.decckm = s.modes.decckm
	case 4:
		s.savedModes.irm = s.modes.irm
	case 7:
		s.savedModes.decaum = s.modes.decaum
	case 20:
		s.savedModes.lnm = s.modes.lnm
	case 25:
		s.savedModes.dectcem = s.modes.dectcem
	case 1000, 1002, 1003:
		s.savedModes.mouseTracking = s.modes.mouseTracking
	case 1004:
		s.savedModes.focusTracking = s.modes.focusTracking
	case 1005, 1006, 1015, 1016:
		s.savedModes.mouseProtocol = s.modes.mouseProtocol
	case 2004:
		s.savedModes.bracketedPaste = s.modes.bracketedPaste
	}
}

// handleCursorRestore handles CSI u / CSI ? u / CSI = u / CSI > u / CSI < u.
func (s *Screen) handleCursorRestore(c *csiState) {
	switch c.primary {
	case '?':
		if c.nparams == 0 {
			s.reportKeyEncodingFlags()
		}
	case '=':
		flags := uint32(s.csiParam(0, 0))
		mode := s.csiParam(1, 1)
		s.setKeyEncodingFlags(flags, mode)
	case '>':
		s.pushKeyEncodingFlags(uint32(s.csiParam(0, 0)))
	case '<':
		s.popKeyEncodingFlags(uint32(s.csiParam(0, 0)))
	default:
		if c.nparams == 0 && c.primary == 0 && c.secondary == 0 {
			s.restoreCursor()
		}
	}
}

// handleWindowManip handles CSI t window manipulation.
func (s *Screen) handleWindowManip(c *csiState) {
	if c.nparams == 0 || c.primary != 0 || c.secondary != 0 {
		return
	}
	switch c.params[0] {
	case 14:
		// Report cell size in pixels: CSI 4;H;Wt
		s.appendResp([]byte("\x1b[4;" + itoa(s.rows*s.cellH) + ";" + itoa(s.cols*s.cellW) + "t"))
	case 16:
		// Report cell size in pixels: CSI 6;H;Wt
		s.appendResp([]byte("\x1b[6;" + itoa(s.cellH) + ";" + itoa(s.cellW) + "t"))
	case 18:
		// Report text area size in characters: CSI 8;rows;colst
		s.appendResp([]byte("\x1b[8;" + itoa(s.rows) + ";" + itoa(s.cols) + "t"))
	case 22, 23:
		// Title stack manipulation: not modelled.
	}
}

// clearTabStop implements TBC.
func (s *Screen) clearTabStop(how int) {
	stops := s.activeTabStops()
	switch how {
	case 0:
		if s.cx < s.cols {
			stops[s.cx] = false
		}
	case 3:
		for i := range stops {
			stops[i] = false
		}
	}
	s.bump()
}

// boolU8 returns v when a mode is being set, 0 when it is being reset (kitty's
// MOUSE_MODE macro: attr = val ? value : 0).
func boolU8(val bool, v uint8) uint8 {
	if val {
		return v
	}
	return 0
}
