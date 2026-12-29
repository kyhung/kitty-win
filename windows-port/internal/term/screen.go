package term

// The screen model: line buffers, scrollback, cursor, modes, erase/insert/
// delete operations, tabs, text drawing, resize and reset. Semantics follow
// kitty's screen.c / line-buf.c.

import "time"

// Character set designations.
const (
	csASCII       uint8 = 0 // US-ASCII (also A, B, U, V designations)
	csDECGraphics uint8 = 1 // DEC special graphics (line drawing)
)

// Cursor shapes (internal); the API maps these to 0=block, 1=beam,
// 2=underline.
const (
	shapeBlock     uint8 = 0
	shapeBeam      uint8 = 1
	shapeUnderline uint8 = 2
	shapeNoShape   uint8 = 3
)

// modesSet holds the DEC private/non-private modes this screen tracks.
type modesSet struct {
	decckm           bool  // 1  DECCKM
	irm              bool  // 4  IRM insert/replace
	deccolm          bool  // 3  DECCOLM
	decscnm          bool  // 5  DECSCNM
	decom            bool  // 6  DECOM origin
	decaum           bool  // 7  DECAWM auto-wrap
	decarm           bool  // 8  DECARM
	controlCursorBln bool  // 12 cursor blink
	lnm              bool  // 20 LNM
	dectcem          bool  // 25 DECTCEM cursor visible
	deckpam          bool  // 66 DECKPAM
	mouseTracking    uint8 // 0 none, 1 button (1000), 2 drag (1002), 3 any (1003)
	focusTracking    bool  // 1004
	mouseProtocol    uint8 // 0 default, 1 UTF8 (1005), 2 SGR (1006), 3 URXVT (1015), 4 SGR pixels (1016)
	bracketedPaste   bool  // 2004
	decsace          bool  // DECSACE (CSI * x 2), selective erase control
}

// savepoint is the state saved by DECSC / CSI s.
type savepoint struct {
	valid   bool
	x, y    int
	pen     Attr
	penOver bool
	shape   uint8
	blink   bool
	decom   bool
	decaum  bool
	charset [2]uint8
	active  uint8
}

// newScreen creates a Screen.
func newScreen(cols, rows int, opts Options) *Screen {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	s := &Screen{}
	s.cols = cols
	s.rows = rows
	s.marginTop = 0
	s.marginBottom = rows - 1
	s.cellW, s.cellH = 8, 16
	s.cursorVisible = true
	s.cursorBlink = true
	s.modes.decaum = true
	s.modes.dectcem = true
	s.modes.decarm = true
	s.histMax = opts.ScrollbackLines
	s.initBuffers()
	dp := DefaultPalette()
	s.SetPalette(&dp)
	return s
}

// initBuffers allocates the visible line arrays and tab stops.
func (s *Screen) initBuffers() {
	s.mainLines = make([]*Line, s.rows)
	s.altLines = make([]*Line, s.rows)
	for y := range s.mainLines {
		s.mainLines[y] = newLine(s.cols)
		s.altLines[y] = newLine(s.cols)
	}
	s.tabStops[0] = newTabStops(s.cols)
	s.tabStops[1] = newTabStops(s.cols)
}

func newTabStops(cols int) []bool {
	t := make([]bool, cols)
	for i := range t {
		t[i] = i%8 == 0
	}
	return t
}

func newLine(cols int) *Line {
	return &Line{Cells: make([]Cell, cols), Timestamp: time.Now().UnixNano()}
}

// blankLine resets a Line in place for reuse (cells zeroed, flags cleared).
func (s *Screen) blankLine(l *Line) {
	for i := range l.Cells {
		l.Cells[i] = Cell{}
	}
	l.Prompt = PromptNone
	l.Wrapped = false
	l.Timestamp = time.Now().UnixNano()
}

func (s *Screen) activeLines() []*Line {
	if s.onAlt {
		return s.altLines
	}
	return s.mainLines
}

func (s *Screen) bufIndex() int {
	if s.onAlt {
		return 1
	}
	return 0
}

func (s *Screen) activeTabStops() []bool { return s.tabStops[s.bufIndex()] }

// bump increments the redraw version counter.
func (s *Screen) bump() { s.version++ }

// lineAt returns the visible line y (0 <= y < rows).
func (s *Screen) lineAt(y int) *Line { return s.activeLines()[y] }

// ---------------------------------------------------------------------------
// Public API: geometry, queries
// ---------------------------------------------------------------------------

// Cols returns the number of columns.
func (s *Screen) Cols() int { return s.cols }

// Rows returns the number of visible rows.
func (s *Screen) Rows() int { return s.rows }

// AltScreen reports whether the alternate screen buffer is active.
func (s *Screen) AltScreen() bool { return s.onAlt }

// TotalLines returns the number of lines in scrollback plus the visible screen.
func (s *Screen) TotalLines() int { return s.histCount + s.rows }

// Line returns the line at global index y, where 0 <= y < TotalLines().
// The returned pointer is only valid until the next Write/Resize call.
func (s *Screen) Line(y int) *Line {
	if y < 0 {
		y = 0
	}
	if y >= s.histCount {
		return s.activeLines()[y-s.histCount]
	}
	return s.hist[(s.histStart+y)%s.histCap]
}

// Cursor returns the cursor position relative to the top-left of the visible
// screen (0-based).
func (s *Screen) Cursor() (x, y int) { return s.cx, s.cy }

// CursorVisible reports whether the cursor should be drawn (DECTCEM).
func (s *Screen) CursorVisible() bool { return s.modes.dectcem }

// CursorShape returns the DECSCUSR cursor shape (0 = block, 1 = beam,
// 2 = underline) and whether blinking is requested.
func (s *Screen) CursorShape() (shape int, blink bool) {
	switch s.cursorShape {
	case shapeBeam:
		return 1, s.cursorBlink
	case shapeUnderline:
		return 2, s.cursorBlink
	default:
		return 0, s.cursorBlink
	}
}

// Title returns the window title set with OSC 0/2.
func (s *Screen) Title() string { return s.title }

// Cwd returns the working directory reported with OSC 7 (or OSC 9;9), or "".
func (s *Screen) Cwd() string { return s.cwd }

// Hyperlink returns the URI for a hyperlink id stored in a Cell, or "".
func (s *Screen) Hyperlink(id uint32) string {
	if id == 0 || int(id) > len(s.hyperlinkURLs) {
		return ""
	}
	return s.hyperlinkURLs[id-1]
}

// ModeApplicationCursorKeys reports DECCKM.
func (s *Screen) ModeApplicationCursorKeys() bool { return s.modes.decckm }

// ModeApplicationKeypad reports DECKPAM.
func (s *Screen) ModeApplicationKeypad() bool { return s.modes.deckpam }

// ModeBracketedPaste reports mode 2004.
func (s *Screen) ModeBracketedPaste() bool { return s.modes.bracketedPaste }

// ModeInsert reports IRM (insert mode, CSI 4 h).
func (s *Screen) ModeInsert() bool { return s.modes.irm }

// ModeNewline reports LNM (CSI 20 h): LF also performs CR.
func (s *Screen) ModeNewline() bool { return s.modes.lnm }

// ModeAutoWrap reports DECAWM.
func (s *Screen) ModeAutoWrap() bool { return s.modes.decaum }

// ModeFocusReporting reports mode 1004.
func (s *Screen) ModeFocusReporting() bool { return s.modes.focusTracking }

// MouseMode reports the active mouse reporting modes.
func (s *Screen) MouseMode() (click, drag, motion, sgr, utf8 bool) {
	lvl := s.modes.mouseTracking
	return lvl >= 1, lvl >= 2, lvl >= 3, s.modes.mouseProtocol == 2, s.modes.mouseProtocol == 1
}

// MouseTracking returns the mouse tracking level (0 none, 1 button, 2 drag,
// 3 any-event) and the reporting protocol (0 default, 1 UTF8, 2 SGR,
// 3 URXVT, 4 SGR pixels), matching kitty's mouse_tracking_mode /
// mouse_tracking_protocol.
func (s *Screen) MouseTracking() (level, protocol uint8) {
	return s.modes.mouseTracking, s.modes.mouseProtocol
}

// KeyFlags returns the active kitty keyboard protocol flags for the current
// screen buffer (0 when no program has enabled the protocol).
func (s *Screen) KeyFlags() uint32 { return s.currentKeyFlags() }

// SetCellSize sets the cell size in pixels used for graphics placement and
// for the CSI 14 t / CSI 16 t window size reports. The default is 8x16.
func (s *Screen) SetCellSize(w, h int) {
	if w > 0 {
		s.cellW = w
	}
	if h > 0 {
		s.cellH = h
	}
}

// CellSize returns the cell size in pixels.
func (s *Screen) CellSize() (w, h int) { return s.cellW, s.cellH }

// Version returns a counter that is incremented on every mutation of the
// screen contents, so the UI can cheaply detect when a redraw is needed.
func (s *Screen) Version() uint64 { return s.version }

// Images returns the currently live images and their placements.
func (s *Screen) Images() []*Image {
	if len(s.images) == 0 {
		return nil
	}
	out := make([]*Image, 0, len(s.images))
	for _, img := range s.images {
		out = append(out, img)
	}
	return out
}

// TakeResponses returns and clears the bytes the terminal wants to send back
// to the child program.
func (s *Screen) TakeResponses() []byte {
	if len(s.respBuf) == 0 {
		return nil
	}
	out := s.respBuf
	s.respBuf = nil
	return out
}

// ReplyClipboard appends an OSC 52 reply carrying data to the response queue.
// The payload is capped so the reply always fits in the response buffer (a
// truncated base64 stream would make the reader wait forever).
func (s *Screen) ReplyClipboard(sel string, data []byte) {
	const maxClipboardReply = 96 << 10
	if len(data) > maxClipboardReply {
		data = data[:maxClipboardReply]
	}
	b64 := base64StdEncode(data)
	var b []byte
	b = append(b, 0x1b, ']', '5', '2', ';')
	if sel != "" {
		b = append(b, sel...)
		b = append(b, ';')
	}
	b = append(b, b64...)
	b = append(b, 0x1b, '\\') // ST
	s.appendResp(b)
}

// SetEvents installs the callback set.
func (s *Screen) SetEvents(e Events) { s.events = e }

// Reset performs a full terminal reset (RIS, ESC c).
func (s *Screen) Reset() { s.hardReset() }

// ---------------------------------------------------------------------------
// Scrollback
// ---------------------------------------------------------------------------

// histPush adds a line to the scrollback, dropping the oldest when the limit
// is reached. It returns a line object the caller may reuse: the evicted
// oldest line, or l itself when the push was a no-op (scrollback disabled).
// It returns nil when l was retained by the scrollback.
func (s *Screen) histPush(l *Line) *Line {
	if s.histMax == 0 {
		return l // discarded; caller may reuse
	}
	if s.histCount == s.histCap {
		if s.histMax >= 0 && s.histCount >= s.histMax {
			// Overwrite the oldest; the evicted object becomes garbage.
			evicted := s.hist[s.histStart]
			s.hist[s.histStart] = l
			s.histStart = (s.histStart + 1) % s.histCap
			return evicted
		}
		// Grow the ring, but never beyond the scrollback limit.
		newCap := s.histCap * 2
		if newCap < 16 {
			newCap = 16
		}
		if s.histMax >= 0 && newCap > s.histMax {
			newCap = s.histMax
		}
		nh := make([]*Line, newCap)
		for i := 0; i < s.histCount; i++ {
			nh[i] = s.hist[(s.histStart+i)%s.histCap]
		}
		s.hist, s.histStart, s.histCap = nh, 0, newCap
	}
	s.hist[(s.histStart+s.histCount)%s.histCap] = l
	s.histCount++
	return nil
}

// scrollUpRegion scrolls the region [top, bottom] up by one line. When the
// region starts at the top of the screen and the main buffer is active, the
// line leaving the top enters the scrollback. The bottom slot gets a blank
// line, reusing a discarded object when possible (no allocation in steady
// state).
func (s *Screen) scrollUpRegion(top, bottom int) {
	if bottom <= top {
		return
	}
	lines := s.activeLines()
	oldest := lines[top]
	copy(lines[top:bottom], lines[top+1:bottom+1])
	var reusable *Line
	if top == 0 && !s.onAlt {
		reusable = s.histPush(oldest)
	} else {
		reusable = oldest // discarded with the scroll
	}
	if reusable == nil {
		reusable = newLine(s.cols)
	}
	lines[bottom] = reusable
	s.blankLine(reusable)
	s.gfxScrollImages(top, bottom, -1)
}

// ---------------------------------------------------------------------------
// Cursor movement
// ---------------------------------------------------------------------------

func (s *Screen) cursorWithinMargins() bool {
	return s.marginTop <= s.cy && s.cy <= s.marginBottom
}

// ensureBounds clamps the cursor into the screen (and the scroll region when
// in origin mode within margins), as kitty's screen_ensure_bounds.
func (s *Screen) ensureBounds(inMargins bool) {
	if inMargins && s.modes.decom {
		if s.cy < s.marginTop {
			s.cy = s.marginTop
		}
		if s.cy > s.marginBottom {
			s.cy = s.marginBottom
		}
	} else {
		if s.cy < 0 {
			s.cy = 0
		}
		if s.cy > s.rows-1 {
			s.cy = s.rows - 1
		}
	}
	if s.cx > s.cols-1 {
		s.cx = s.cols - 1
	}
}

// cursorMove moves the cursor by count columns in direction dir (+1 forward,
// -1 back), optionally moving to the previous line when moving back past
// column 0. Mirrors kitty's screen_cursor_move.
func (s *Screen) cursorMove(count, dir int, allowPrevLine bool) {
	if count == 0 {
		count = 1
	}
	inM := s.cursorWithinMargins()
	if dir > 0 {
		s.cx += count
		s.ensureBounds(inM)
		return
	}
	top := 0
	if inM && s.modes.decom {
		top = s.marginTop
	}
	for count > 0 {
		if count <= s.cx {
			s.cx -= count
			count = 0
		} else {
			if s.cx > 0 {
				count -= s.cx
				s.cx = 0
			} else {
				if s.cy == top || !allowPrevLine {
					count = 0
				} else {
					count--
					s.cy--
					s.cx = s.cols - 1
				}
			}
		}
	}
	s.ensureBounds(inM)
}

// cursorUp moves up count lines (stopping at the margin being approached),
// optionally with carriage return.
func (s *Screen) cursorUp(count int, doCR bool, dir int) {
	if count == 0 {
		count = 1
	}
	y := s.cy
	if dir < 0 {
		top := s.marginTop
		if y < top {
			top = 0
		}
		if count < y-top {
			s.cy = y - count
		} else {
			s.cy = top
		}
	} else {
		bottom := s.marginBottom
		if y > bottom {
			bottom = s.rows - 1
		}
		if count < bottom-y {
			s.cy = y + count
		} else {
			s.cy = bottom
		}
	}
	if doCR {
		s.cx = 0
	}
	s.ensureBounds(false)
}

// cursorPosition sets the cursor to 1-based line/column, honouring DECOM.
func (s *Screen) cursorPosition(line, column int) {
	inM := s.cursorWithinMargins()
	if line == 0 {
		line = 1
	}
	if column == 0 {
		column = 1
	}
	line--
	column--
	if s.modes.decom {
		line += s.marginTop
		if line < s.marginTop {
			line = s.marginTop
		}
		if line > s.marginBottom {
			line = s.marginBottom
		}
	}
	s.cx = column
	s.cy = line
	s.ensureBounds(inM)
}

// ---------------------------------------------------------------------------
// Scrolling / line operations
// ---------------------------------------------------------------------------

// index moves the cursor down one line, scrolling when at the bottom margin.
func (s *Screen) index() {
	if s.cy == s.marginBottom {
		s.scrollUpRegion(s.marginTop, s.marginBottom)
	} else {
		s.cursorUp(1, false, 1)
	}
	s.bump()
}

// reverseIndex moves the cursor up one line, scrolling down when at the top
// margin.
func (s *Screen) reverseIndex() {
	if s.cy == s.marginTop {
		s.scrollDownRegion(s.marginTop, s.marginBottom)
	} else {
		s.cursorUp(1, false, -1)
	}
	s.bump()
}

// scrollDownRegion scrolls the region [top, bottom] down by one line; the
// top line becomes blank.
func (s *Screen) scrollDownRegion(top, bottom int) {
	if bottom <= top {
		return
	}
	lines := s.activeLines()
	oldest := lines[bottom]
	for i := bottom; i > top; i-- {
		lines[i] = lines[i-1]
	}
	lines[top] = oldest
	s.blankLine(oldest)
	s.gfxScrollImages(top, bottom, 1)
}

// scrollRegionUp scrolls the region up by count lines (SU).
func (s *Screen) scrollRegionUp(count int) {
	if count == 0 {
		count = 1
	}
	if count > s.rows {
		count = s.rows
	}
	for count > 0 {
		count--
		s.scrollUpRegion(s.marginTop, s.marginBottom)
	}
	s.bump()
}

// scrollRegionDown scrolls the region down by count lines (SD).
func (s *Screen) scrollRegionDown(count int) {
	if count == 0 {
		count = 1
	}
	if count > s.rows {
		count = s.rows
	}
	for count > 0 {
		count--
		s.scrollDownRegion(s.marginTop, s.marginBottom)
	}
	s.bump()
}

// linefeed: LF/VT/FF.
func (s *Screen) linefeed() {
	inM := s.cursorWithinMargins()
	s.index()
	if s.modes.lnm {
		s.cx = 0
	}
	s.ensureBounds(inM)
}

// ---------------------------------------------------------------------------
// Erase operations
// ---------------------------------------------------------------------------

// blankCellFromPen blanks a cell using the current pen (non-selective erase).
func (s *Screen) blankCellFromPen(c *Cell) {
	c.Rune = 0
	c.Width = 0
	c.Attr = s.pen
	c.Hyperlink = 0
	c.Combining = nil
	c.Overline = s.penOverline
}

// clearTextCell blanks a cell keeping its attributes (selective erase).
func (s *Screen) clearTextCell(c *Cell) {
	c.Rune = 0
	c.Width = 0
	c.Hyperlink = 0
	c.Combining = nil
}

// eraseInLine erases part of the current line. how: 0 cursor..end, 1
// start..cursor, 2 whole line. private = selective (keep attributes).
func (s *Screen) eraseInLine(how int, private bool) {
	var start, n int
	switch how {
	case 0:
		start = s.cx
		n = s.cols - s.cx
	case 1:
		n = s.cx + 1
	case 2:
		n = s.cols
	default:
		return
	}
	if n <= 0 {
		return
	}
	line := s.lineAt(s.cy)
	for i := start; i < start+n && i < s.cols; i++ {
		c := &line.Cells[i]
		if private {
			s.clearTextCell(c)
		} else {
			s.blankCellFromPen(c)
		}
	}
	s.bump()
}

// eraseInDisplay erases parts of the screen. how: 0 cursor..end, 1
// start..cursor, 2 whole screen, 22 move-to-scrollback then 2, 3 whole screen
// and scrollback. private = selective.
func (s *Screen) eraseInDisplay(how int, private bool) {
	var a, b int
	switch how {
	case 0:
		a = s.cy + 1
		b = s.rows
	case 1:
		a = 0
		b = s.cy
	case 22:
		s.moveIntoScrollback()
		how = 2
		fallthrough
	case 2:
		a = 0
		b = s.rows
	case 3:
		a = 0
		b = s.rows
		s.clearScrollback()
	default:
		return
	}
	lines := s.activeLines()
	for y := a; y < b; y++ {
		line := lines[y]
		for i := range line.Cells {
			c := &line.Cells[i]
			if private {
				s.clearTextCell(c)
			} else {
				s.blankCellFromPen(c)
			}
		}
		line.Wrapped = false
		line.Prompt = PromptNone
	}
	// Remove image placements anchored to erased cells: ED 3 removes every
	// placement (screen and scrollback), ED 2/22 the on-screen ones, ED 0/1
	// those intersecting the erased rows.
	switch how {
	case 3:
		s.removeAllPlacements()
	case 2, 22:
		s.removePlacementsInRows(0, s.rows-1)
	default:
		lo, hi := a, b-1
		if lo > hi {
			lo, hi = 0, -1
		}
		s.removePlacementsInRows(lo, hi)
		if s.cy >= 0 && s.cy < s.rows {
			s.removePlacementAtRow(s.cy)
		}
	}
	if how < 2 {
		s.eraseInLine(how, private)
	}
	s.bump()
}

// moveIntoScrollback pushes copies of all visible screen lines into the
// scrollback (main buffer, full-screen region only), as ED 22 does. Copies
// are made because the screen lines are cleared in place right afterwards.
func (s *Screen) moveIntoScrollback() {
	if s.onAlt || s.marginTop != 0 || s.marginBottom != s.rows-1 {
		return
	}
	lines := s.activeLines()
	for y := 0; y < s.rows; y++ {
		s.histPush(copyLine(lines[y]))
	}
}

// copyLine deep-copies a line for the scrollback.
func copyLine(l *Line) *Line {
	n := &Line{Cells: make([]Cell, len(l.Cells)), Prompt: l.Prompt, Wrapped: l.Wrapped, Timestamp: l.Timestamp}
	for i, c := range l.Cells {
		if len(c.Combining) > 0 {
			cc := make([]rune, len(c.Combining))
			copy(cc, c.Combining)
			c.Combining = cc
		}
		n.Cells[i] = c
	}
	return n
}

// clearScrollback empties the scrollback.
func (s *Screen) clearScrollback() {
	for i := 0; i < s.histCount; i++ {
		s.hist[(s.histStart+i)%s.histCap] = nil
	}
	s.histStart = 0
	s.histCount = 0
}

// ---------------------------------------------------------------------------
// Insert / delete
// ---------------------------------------------------------------------------

// insertCharsAt inserts count blank cells at x on line y, shifting right.
func (s *Screen) insertCharsAt(y, x, count int) {
	if x >= s.cols {
		return
	}
	n := s.cols - x
	if count > n {
		count = n
	}
	if count <= 0 {
		return
	}
	line := s.lineAt(y)
	for i := s.cols - 1; i >= x+count; i-- {
		line.Cells[i] = line.Cells[i-count]
	}
	for i := x; i < x+count; i++ {
		line.Cells[i] = Cell{}
	}
}

// deleteCharsAt deletes count cells at x on line y, shifting left.
func (s *Screen) deleteCharsAt(y, x, count int) {
	if x >= s.cols {
		return
	}
	n := s.cols - x
	if count > n {
		count = n
	}
	if count <= 0 {
		return
	}
	line := s.lineAt(y)
	for i := x; i < s.cols-count; i++ {
		line.Cells[i] = line.Cells[i+count]
	}
	for i := s.cols - count; i < s.cols; i++ {
		line.Cells[i] = Cell{}
	}
}

// insertLines inserts count blank lines at the cursor within the margins.
// The line pushed off the bottom of the region is blanked and reused.
func (s *Screen) insertLines(count int) {
	if count == 0 {
		count = 1
	}
	if s.cy < s.marginTop || s.cy > s.marginBottom {
		return
	}
	lines := s.activeLines()
	for n := 0; n < count; n++ {
		freed := lines[s.marginBottom]
		for i := s.marginBottom; i > s.cy; i-- {
			lines[i] = lines[i-1]
		}
		s.blankLine(freed)
		lines[s.cy] = freed
	}
	s.cx = 0
	s.bump()
}

// deleteLines deletes count lines starting at the cursor within the margins.
// Blank lines come in at the bottom, reusing the deleted line objects.
func (s *Screen) deleteLines(count int) {
	if count == 0 {
		count = 1
	}
	if s.cy < s.marginTop || s.cy > s.marginBottom {
		return
	}
	lines := s.activeLines()
	for n := 0; n < count; n++ {
		freed := lines[s.cy]
		for i := s.cy; i < s.marginBottom; i++ {
			lines[i] = lines[i+1]
		}
		s.blankLine(freed)
		lines[s.marginBottom] = freed
	}
	s.cx = 0
	s.bump()
}

// ---------------------------------------------------------------------------
// Tabs
// ---------------------------------------------------------------------------

// tab moves the cursor to the next tab stop, as kitty's screen_tab.
func (s *Screen) tab() {
	if s.cx >= s.cols {
		// Cursor in pending wrap state.
		if s.modes.decaum {
			s.setWrapped(s.cy)
			s.cx = 0
			s.index()
		} else if s.cols > 0 {
			s.cx = s.cols - 1
			s.tab()
		}
		return
	}
	found := 0
	stops := s.activeTabStops()
	for i := s.cx + 1; i < s.cols; i++ {
		if stops[i] {
			found = i
			break
		}
	}
	if found == 0 {
		found = s.cols - 1
	}
	if found != s.cx {
		line := s.lineAt(s.cy)
		ok := true
		for i := s.cx; i < found; i++ {
			c := &line.Cells[i]
			if c.Rune != 0 && c.Rune != ' ' {
				ok = false
				break
			}
		}
		if ok {
			for i := s.cx; i < found; i++ {
				c := &line.Cells[i]
				c.Rune = ' '
				c.Width = 1
				c.Attr = s.pen
				c.Hyperlink = 0
				c.Combining = nil
				c.Overline = s.penOverline
			}
		}
		s.cx = found
	}
	s.bump()
}

// tabn moves forward n tab stops.
func (s *Screen) tabn(count int) {
	if count == 0 {
		count = 1
	}
	for i := 0; i < count; i++ {
		x := s.cx
		s.tab()
		if s.cx == x {
			break
		}
	}
}

// backtab moves back n tab stops.
func (s *Screen) backtab(count int) {
	if count == 0 {
		count = 1
	}
	stops := s.activeTabStops()
	for count > 0 && s.cx > 0 {
		count--
		found := -1
		for i := s.cx - 1; i >= 0; i-- {
			if stops[i] {
				found = i
				break
			}
		}
		if found < 0 {
			s.cx = 0
		} else {
			s.cx = found
		}
	}
}

// setWrapped marks line y as soft-wrapped into the next line.
func (s *Screen) setWrapped(y int) {
	if y >= 0 && y < s.rows {
		s.activeLines()[y].Wrapped = true
	}
}

// ---------------------------------------------------------------------------
// Text drawing
// ---------------------------------------------------------------------------

// drawRune draws one (already charset-mapped, non-control) rune at the
// cursor, handling wide characters, combining characters, IRM and wrapping.
func (s *Screen) drawRune(ch rune) {
	if ch == 0x7F || (ch >= 0x80 && ch <= 0x9F) {
		return // DEL and C1 controls are ignored, as in kitty
	}
	ch = s.mapCharset(ch)
	if ch == 0 {
		return
	}
	w := runeWidth(ch)
	if w == 0 {
		s.addCombining(ch)
		return
	}
	if int(w) > s.cols {
		return // discard too wide character
	}
	if s.cx+int(w) > s.cols {
		if s.modes.decaum {
			s.setWrapped(s.cy)
			s.cx = 0
			s.index()
		} else {
			s.cx = s.cols - int(w)
		}
	}
	if s.modes.irm {
		s.insertCharsAt(s.cy, s.cx, int(w))
	}
	line := s.lineAt(s.cy)
	c := &line.Cells[s.cx]
	c.Rune = ch
	c.Width = uint8(w)
	c.Attr = s.pen
	c.Hyperlink = s.activeHyperlink
	c.Combining = nil
	c.Overline = s.penOverline
	if w == 2 && s.cx+1 < s.cols {
		t := &line.Cells[s.cx+1]
		t.Rune = 0
		t.Width = 0
		t.Attr = s.pen
		t.Hyperlink = s.activeHyperlink
		t.Combining = nil
		t.Overline = s.penOverline
	}
	s.lastGraphic = ch
	s.cx += int(w)
	s.bump()
}

// addCombining appends a zero-width rune to the cell it combines with.
func (s *Screen) addCombining(ch rune) {
	// The base cell is the cell left of the cursor; if that is the trailing
	// half of a wide character, use its leading half.
	bx, by := s.cx-1, s.cy
	if bx < 0 {
		if s.cy > 0 && s.activeLines()[s.cy-1].Wrapped {
			bx, by = s.cols-1, s.cy-1
		} else {
			return
		}
	}
	line := s.lineAt(by)
	c := &line.Cells[bx]
	if c.Rune == 0 && c.Width == 0 && bx > 0 {
		prev := &line.Cells[bx-1]
		if prev.Width == 2 && prev.Rune != 0 {
			c = prev
		} else {
			return
		}
	}
	if c.Rune == 0 {
		return // no base character: drop
	}
	c.Combining = append(c.Combining, ch)
	s.bump()
}

// repeatLast repeats the last graphic character count times (REP).
func (s *Screen) repeatLast(count int) {
	if s.lastGraphic == 0 {
		return
	}
	if count == 0 {
		count = 1
	}
	if count > 65535 {
		count = 65535
	}
	for i := 0; i < count; i++ {
		s.drawRune(s.lastGraphic)
	}
}

// align (ESC # 8): fill the screen with 'E', home the cursor.
func (s *Screen) align() {
	s.marginTop = 0
	s.marginBottom = s.rows - 1
	s.cursorPosition(1, 1)
	lines := s.activeLines()
	for y := 0; y < s.rows; y++ {
		line := lines[y]
		for i := range line.Cells {
			c := &line.Cells[i]
			*c = Cell{Rune: 'E', Width: 1}
		}
		line.Wrapped = false
	}
	s.bump()
}

// ---------------------------------------------------------------------------
// Save / restore cursor
// ---------------------------------------------------------------------------

func (s *Screen) saveCursor() {
	sp := &s.savepoint[s.bufIndex()]
	sp.valid = true
	sp.x, sp.y = s.cx, s.cy
	sp.pen = s.pen
	sp.penOver = s.penOverline
	sp.shape, sp.blink = s.cursorShape, s.cursorBlink
	sp.decom, sp.decaum = s.modes.decom, s.modes.decaum
	sp.charset[0], sp.charset[1] = s.g0, s.g1
	sp.active = s.activeSet
	s.bump()
}

func (s *Screen) restoreCursor() {
	sp := &s.savepoint[s.bufIndex()]
	if !sp.valid {
		s.cursorPosition(1, 1)
		s.modes.decom = false
		s.g0, s.g1, s.activeSet = csASCII, csASCII, 0
		s.bump()
		return
	}
	s.modes.decom = sp.decom
	s.modes.decaum = sp.decaum
	s.cx, s.cy = sp.x, sp.y
	if s.cx > s.cols {
		s.cx = s.cols
	}
	if s.cy > s.rows-1 {
		s.cy = s.rows - 1
	}
	s.pen = sp.pen
	s.penOverline = sp.penOver
	s.cursorShape, s.cursorBlink = sp.shape, sp.blink
	s.g0, s.g1 = sp.charset[0], sp.charset[1]
	s.activeSet = sp.active
	s.ensureBounds(false)
	s.bump()
}

// ---------------------------------------------------------------------------
// Resize and reset
// ---------------------------------------------------------------------------

// Resize changes the visible screen size. When the screen shrinks, the top
// lines are dropped (the most recent content stays visible) and the cursor
// and savepoints move with the content.
func (s *Screen) Resize(cols, rows int) {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	if cols == s.cols && rows == s.rows {
		return
	}
	drop := 0
	if s.rows > rows {
		drop = s.rows - rows
	}
	s.cols = cols
	s.rows = rows
	s.resizeBuffer(&s.mainLines, cols, rows, drop)
	s.resizeBuffer(&s.altLines, cols, rows, drop)
	s.tabStops[0] = newTabStops(cols)
	s.tabStops[1] = newTabStops(cols)
	s.marginTop = 0
	s.marginBottom = rows - 1
	if s.cx > cols-1 {
		s.cx = cols - 1
	}
	if drop > 0 {
		if s.cy >= drop {
			s.cy -= drop
		} else {
			s.cy = 0
		}
	}
	if s.cy > rows-1 {
		s.cy = rows - 1
	}
	for i := range s.savepoint {
		sp := &s.savepoint[i]
		if sp.valid {
			if sp.x > cols {
				sp.x = cols
			}
			if drop > 0 {
				if sp.y >= drop {
					sp.y -= drop
				} else {
					sp.y = 0
				}
			}
			if sp.y > rows-1 {
				sp.y = rows - 1
			}
		}
	}
	s.bump()
}

// resizeBuffer grows or shrinks one visible line buffer in place. When
// shrinking, the first drop lines are discarded.
func (s *Screen) resizeBuffer(buf *[]*Line, cols, rows, drop int) {
	lines := *buf
	if drop > 0 && len(lines) > drop {
		lines = lines[drop:]
	}
	for len(lines) < rows {
		lines = append(lines, newLine(cols))
	}
	if len(lines) > rows {
		lines = lines[len(lines)-rows:]
	}
	for y := range lines {
		line := lines[y]
		if len(line.Cells) < cols {
			nc := make([]Cell, cols)
			copy(nc, line.Cells)
			line.Cells = nc
		} else if len(line.Cells) > cols {
			line.Cells = line.Cells[:cols]
		}
	}
	*buf = lines
}

// hardReset performs RIS (ESC c): everything is cleared.
func (s *Screen) hardReset() {
	s.softResetCommon()
	// Clear both buffers and scrollback.
	for _, buf := range [...][]*Line{s.mainLines, s.altLines} {
		for y := range buf {
			s.blankLine(buf[y])
		}
	}
	s.clearScrollback()
	s.images = nil
	s.imageNumbers = nil
	s.gfx = gfxLoad{}
	s.hyperlinks = nil
	s.hyperlinkURLs = nil
	s.hyperlinkCount = 0
	s.activeHyperlink = 0
	s.lastGraphic = 0
	s.savepoint = [2]savepoint{}
	s.keyFlags = [2][8]uint8{}
	s.palette = s.configured
	s.cwd = ""
	s.p.reset()
	s.onAlt = false
	s.bump()
}

// softReset performs DECSTR (CSI ! p): modes, charsets, tabs, cursor and
// keyboard flags are reset, contents are kept.
func (s *Screen) softReset() {
	s.softResetCommon()
	s.lastGraphic = 0
	s.savepoint = [2]savepoint{}
	s.keyFlags = [2][8]uint8{}
	s.palette = s.configured
	s.bump()
}

func (s *Screen) softResetCommon() {
	s.modes = modesSet{decaum: true, dectcem: true, decarm: true}
	s.marginTop = 0
	s.marginBottom = s.rows - 1
	s.cursorPosition(1, 1)
	s.cursorShape = shapeNoShape
	s.cursorBlink = true
	s.pen = Attr{}
	s.penOverline = false
	s.g0, s.g1, s.activeSet = csASCII, csASCII, 0
	s.tabStops[0] = newTabStops(s.cols)
	s.tabStops[1] = newTabStops(s.cols)
	s.savedModes = modesSet{decaum: true, dectcem: true, decarm: true}
	s.cx = 0
	s.cy = 0
}
