package ui

import (
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"kittywin/internal/config"
	"kittywin/internal/keys"
)

var (
	pMessageBeep           = user32.NewProc("MessageBeep")
	pGetKeyboardLayout     = user32.NewProc("GetKeyboardLayout")
	pGetKeyboardLayoutList = user32.NewProc("GetKeyboardLayoutList")
)

// currentMods reads the modifier state from the keyboard.
func (w *OSWindow) currentMods() keys.Mods {
	var m keys.Mods
	if getKeyState(vkShift) {
		m |= keys.Shift
	}
	if getKeyState(vkControl) {
		m |= keys.Ctrl
	}
	if getKeyState(vkMenu) {
		m |= keys.Alt
	}
	if getKeyState(vkLWin) || getKeyState(vkRWin) {
		m |= keys.Super
	}
	if getKeyStateRaw(vkCapital)&1 != 0 {
		m |= keys.CapsLock
	}
	if getKeyStateRaw(vkNumLock)&1 != 0 {
		m |= keys.NumLock
	}
	return m
}

// suppressTextForMods reports whether the OS-provided text of a key event must
// be discarded because the modifiers select a control/escape encoding.
func suppressTextForMods(mods keys.Mods) bool {
	return mods&(keys.Ctrl|keys.Alt) != 0
}

// vkToSpecial maps a Windows virtual key to a kitty keyboard protocol special
// key code (0 if the key produces text).
func vkToSpecial(vk int, extended bool) uint32 {
	switch vk {
	case vkEscape:
		return keys.KeyEscape
	case vkReturn:
		if extended {
			return keys.KeyKPEnter
		}
		return keys.KeyEnter
	case vkTab:
		return keys.KeyTab
	case vkBack:
		return keys.KeyBackspace
	case vkUp:
		return keys.KeyUp
	case vkDown:
		return keys.KeyDown
	case vkLeft:
		return keys.KeyLeft
	case vkRight:
		return keys.KeyRight
	case vkHome:
		return keys.KeyHome
	case vkEnd:
		return keys.KeyEnd
	case vkPrior:
		return keys.KeyPageUp
	case vkNext:
		return keys.KeyPageDown
	case vkInsert:
		return keys.KeyInsert
	case vkDelete:
		return keys.KeyDelete
	case vkCapital:
		return keys.KeyCapsLock
	case vkScroll:
		return keys.KeyScrollLock
	case vkNumLock:
		return keys.KeyNumLock
	case vkSnapshot:
		return keys.KeyPrintScr
	case vkPause:
		return keys.KeyPause
	case 0x5D: // VK_APPS (menu key)
		return keys.KeyMenu
	case vkNumPad0:
		return keys.KeyKP0
	case vkNumPad1:
		return keys.KeyKP1
	case vkNumPad2:
		return keys.KeyKP2
	case vkNumPad3:
		return keys.KeyKP3
	case vkNumPad4:
		return keys.KeyKP4
	case vkNumPad5:
		return keys.KeyKP5
	case vkNumPad6:
		return keys.KeyKP6
	case vkNumPad7:
		return keys.KeyKP7
	case vkNumPad8:
		return keys.KeyKP8
	case vkNumPad9:
		return keys.KeyKP9
	case vkMultiply:
		return keys.KeyKPMultiply
	case vkAdd:
		return keys.KeyKPAdd
	case vkSeparator:
		return keys.KeyKPSeparator
	case vkSubtract:
		return keys.KeyKPSubtract
	case vkDecimal:
		return keys.KeyKPDecimal
	case vkDivide:
		return keys.KeyKPDivide
	case 0x0C: // VK_CLEAR
		return keys.KeyKPBegin
	}
	if vk >= vkF1 && vk <= vkF24 {
		return keys.KeyF1 + uint32(vk-vkF1)
	}
	return 0
}

// translateKey produces the text/base/shifted characters for a key with the
// currently active keyboard layout.
func (w *OSWindow) translateKey(vk int, scan int, mods keys.Mods) (text []rune, shifted rune, base rune, dead bool) {
	var state [256]byte
	pGetKeyboardState.Call(uintptr(unsafe.Pointer(&state[0])))
	// clear the modifier bits we manage ourselves
	state[vkShift] &^= 0x80
	state[vkControl] &^= 0x80
	state[vkMenu] &^= 0x80
	if mods&keys.Shift != 0 {
		state[vkShift] |= 0x80
	}
	if mods&keys.Ctrl != 0 {
		state[vkControl] |= 0x80
	}
	if mods&keys.Alt != 0 {
		state[vkMenu] |= 0x80
	}
	hkl, _, _ := pGetKeyboardLayout.Call(0) // current thread layout
	var buf [16]uint16
	n, _, _ := pToUnicodeEx.Call(uintptr(vk), uintptr(scan), uintptr(unsafe.Pointer(&state[0])), uintptr(unsafe.Pointer(&buf[0])), 16, 0, hkl)
	if int32(n) == -1 {
		return nil, 0, 0, true
	}
	if int32(n) > 0 {
		text = utf16.Decode(buf[:int(n)])
	}
	// base (no modifiers) and shifted variants. CapsLock (toggle bit 0x01 in
	// the high byte of the key state) must not change the base character or
	// key bindings break whenever CapsLock is on.
	saveState := state
	for _, v := range []byte{vkShift, vkControl, vkMenu} {
		state[v] &^= 0x80
	}
	state[vkCapital] &^= 0x01
	if n2, _, _ := pToUnicodeEx.Call(uintptr(vk), uintptr(scan), uintptr(unsafe.Pointer(&state[0])), uintptr(unsafe.Pointer(&buf[0])), 16, 0, hkl); int32(n2) > 0 {
		r := utf16.Decode(buf[:int(n2)])
		if len(r) > 0 {
			base = r[0]
		}
	}
	state = saveState
	state[vkShift] |= 0x80
	state[vkControl] &^= 0x80
	state[vkMenu] &^= 0x80
	state[vkCapital] &^= 0x01
	if n3, _, _ := pToUnicodeEx.Call(uintptr(vk), uintptr(scan), uintptr(unsafe.Pointer(&state[0])), uintptr(unsafe.Pointer(&buf[0])), 16, 0, hkl); int32(n3) > 0 {
		r := utf16.Decode(buf[:int(n3)])
		if len(r) > 0 {
			shifted = r[0]
		}
	}
	return text, shifted, base, false
}

// onKeyDown handles WM_KEYDOWN / WM_SYSKEYDOWN. It returns true when the
// event was consumed.
func (w *OSWindow) onKeyDown(wp, lp uintptr, sys bool) bool {
	return w.onKeyDownMods(wp, lp, sys, w.currentMods())
}

// onKeyDownMods is the real key handler with the modifier mask supplied by the
// caller (the message loop reads it from GetKeyState; the debug key injector
// supplies it explicitly so key bindings can be tested without a desktop).
func (w *OSWindow) onKeyDownMods(wp, lp uintptr, sys bool, mods keys.Mods) bool {
	vk := int(wp)
	if vk == vkProcessKey {
		return false // let the IME compose; WM_CHAR will deliver text
	}
	p := w.pane()
	if p == nil {
		return false
	}
	// Expire a pending multi-key chord that timed out and flush its keys.
	if len(w.chord) > 0 && time.Now().After(w.chordUntil) {
		w.flushChord(p)
	}
	// Leave the Windows system key combinations alone (Alt+F4, Alt+Space,
	// Alt+Tab, Alt+Enter activation, ...) unless the user bound them.
	if sys && getKeyState(vkMenu) {
		specialAlt := vkToSpecial(vk, lp&(1<<24) != 0)
		altCombo := config.KeyCombo{Mods: mods &^ (keys.CapsLock | keys.NumLock), Special: specialAlt}
		if specialAlt == 0 {
			if _, _, b, _ := w.translateKey(vk, int((lp>>16)&0xFF), mods); b != 0 {
				altCombo.Rune = b
			}
		}
		if !w.hasBinding(altCombo) {
			return false // let DefWindowProc handle it
		}
	}
	scan := int((lp >> 16) & 0xFF)
	extended := lp&(1<<24) != 0
	repeat := lp&(1<<30) != 0

	special := vkToSpecial(vk, extended)
	if special != 0 && (vk == vkNumLock || vk == vkCapital || vk == vkScroll) {
		return false // handled by Windows
	}
	var text []rune
	var shifted, base rune
	dead := false
	if special == 0 {
		text, shifted, base, dead = w.translateKey(vk, scan, mods)
		if dead {
			return false
		}
	}

	// TranslateMessage will produce one WM_CHAR per UTF-16 unit of the OS text
	// for this key press. Remember how many so onChar can swallow the copies
	// that our own encoding already covers (otherwise Ctrl+Space would send
	// "\x00 " and Alt+a "\x1ba a").
	charCount := 0
	if special == 0 && len(text) > 0 {
		charCount = len(utf16.Encode(text))
	} else if special != 0 && isKeypadKey(special) {
		// Keypad keys are encoded as special keys, but Windows still produces
		// a WM_CHAR for their character when NumLock is on (VK_MULTIPLY ->
		// '*', VK_NUMPAD5 -> '5'). The encoder already covers the character
		// (legacy mode) or sends a kitty escape sequence, so swallow the
		// WM_CHAR copy rather than emitting the character twice.
		if t2, _, _, _ := w.translateKey(vk, scan, mods); len(t2) > 0 {
			charCount = len(utf16.Encode(t2))
		}
	}
	// AltGr produces ctrl+alt with a real character: treat as text
	if mods&keys.Ctrl != 0 && mods&keys.Alt != 0 && len(text) > 0 && special == 0 {
		mods &^= keys.Ctrl | keys.Alt
	}
	// Windows' ToUnicodeEx keeps returning the printable character when Ctrl or
	// Alt is held (Ctrl+Space -> " "), while kitty's platform layers report no
	// text for those combos. Drop the text so the legacy Ctrl/Alt mappings run
	// (Ctrl+Space -> NUL, Alt+a -> ESC a) instead of sending the raw character.
	if special == 0 && suppressTextForMods(mods) {
		text = nil
	}

	evType := keys.Press
	if repeat {
		evType = keys.Repeat
	}
	k := keys.Key{
		Special:       special,
		Rune:          base,
		Shifted:       shifted,
		Base:          base,
		Text:          text,
		Mods:          mods,
		Type:          evType,
		AppCursorKeys: p.scr.ModeApplicationCursorKeys(),
		AppKeypad:     p.scr.ModeApplicationKeypad(),
		NumLock:       mods&keys.NumLock != 0,
	}

	// keybinding lookup
	combo := config.KeyCombo{Mods: mods &^ (keys.CapsLock | keys.NumLock), Special: special}
	if special == 0 {
		if base != 0 {
			combo.Rune = base
		} else if len(text) > 0 {
			combo.Rune = text[0]
		}
	}
	if w.tryBinding(p, combo) {
		w.swallowChars = charCount
		return true
	}

	out := keys.Encode(k, p.scr.KeyFlags())
	if len(out) > 0 {
		p.write(out)
	}
	if evType == keys.Press {
		w.keyDown[uint32(vk)] = true
	}
	// swallow the WM_CHAR copy of this key press
	w.swallowChars = charCount
	return true
}

// hasBinding reports whether a single combo is bound or starts a chord.
func (w *OSWindow) hasBinding(combo config.KeyCombo) bool {
	seq := append(append([]config.KeyCombo{}, w.chord...), combo)
	isPrefix, exact := w.app.cfg.LookupPrefix(seq)
	return isPrefix || exact != nil
}

// flushChord re-sends the keys of an abandoned chord to the child.
func (w *OSWindow) flushChord(cur *Pane) {
	if len(w.chord) == 0 {
		return
	}
	chord := w.chord
	w.chord = nil
	p := cur
	if p == nil {
		p = w.pane()
	}
	if p == nil {
		return
	}
	for _, c := range chord {
		k := keys.Key{Special: c.Special, Mods: c.Mods, Type: keys.Press,
			AppCursorKeys: p.scr.ModeApplicationCursorKeys()}
		if c.Special == 0 {
			k.Rune = c.Rune
			if c.Mods&keys.Shift != 0 {
				k.Shifted = c.Rune
			}
		}
		if out := keys.Encode(k, p.scr.KeyFlags()); len(out) > 0 {
			p.write(out)
		}
	}
}

// tryBinding checks for a key binding (including multi-key chords).
func (w *OSWindow) tryBinding(p *Pane, combo config.KeyCombo) bool {
	cfg := w.app.cfg
	seq := append(append([]config.KeyCombo{}, w.chord...), combo)
	isPrefix, exact := cfg.LookupPrefix(seq)
	if exact != nil && exact.Action != "" {
		w.chord = nil
		action, args := cfg.ResolveAlias(exact.Action, exact.Args)
		w.executeAction(p, action, args)
		return true
	}
	if isPrefix {
		w.chord = seq
		w.chordUntil = time.Now().Add(2 * time.Second)
		return true
	}
	if len(w.chord) > 0 {
		// chord failed: send the buffered keys to the child
		w.flushChord(p)
	}
	return false
}

// onKeyUp sends a release event when the child asked for event types.
func (w *OSWindow) onKeyUp(wp, lp uintptr) {
	p := w.pane()
	if p == nil {
		return
	}
	vk := int(wp)
	wasDown := w.keyDown[uint32(vk)]
	delete(w.keyDown, uint32(vk))
	if !wasDown {
		return
	}
	flags := p.scr.KeyFlags()
	if flags&2 == 0 {
		return
	}
	scan := int((lp >> 16) & 0xFF)
	extended := lp&(1<<24) != 0
	mods := w.currentMods()
	special := vkToSpecial(vk, extended)
	k := keys.Key{
		Special:       special,
		Mods:          mods,
		Type:          keys.Release,
		AppCursorKeys: p.scr.ModeApplicationCursorKeys(),
		AppKeypad:     p.scr.ModeApplicationKeypad(),
	}
	if special == 0 {
		_, shifted, base, _ := w.translateKey(vk, scan, mods)
		k.Rune = base
		k.Shifted = shifted
		k.Base = base
		if base != 0 {
			k.Text = []rune{base}
		}
	}
	out := keys.Encode(k, flags)
	if len(out) > 0 {
		p.write(out)
	}
}

// onChar handles WM_CHAR (text from the IME, dead keys, pastes).
func (w *OSWindow) onChar(r rune) {
	p := w.pane()
	if p == nil {
		return
	}
	// TranslateMessage also produces WM_CHAR for the keys that our
	// WM_KEYDOWN handler already encoded (Enter, Tab, Backspace). Ignore those
	// so they are not sent twice.
	switch r {
	case '\r', '\t', '\b', 0:
		return
	}
	var buf [4]byte
	n := utf8.EncodeRune(buf[:], r)
	p.write(buf[:n])
}

// onFocusChange sends focus in/out reports.
func (w *OSWindow) onFocusChange(focused bool) {
	if w.chord != nil {
		w.chord = nil
	}
	p := w.pane()
	if p == nil {
		return
	}
	if p.scr.ModeFocusReporting() {
		if focused {
			p.writeString("\x1b[I")
		} else {
			p.writeString("\x1b[O")
		}
	}
}

// paneAt finds the pane and pane rect under a client coordinate.
func (w *OSWindow) paneAt(x, y int) (*Pane, paneRect, bool) {
	t := w.tab()
	if t == nil {
		return nil, paneRect{}, false
	}
	for _, p := range t.wins {
		r, ok := w.paneRects[p.id]
		if !ok {
			continue
		}
		if x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H {
			return p, r, true
		}
	}
	return nil, paneRect{}, false
}

// cellAt converts client coordinates to pane-local cell coordinates.
func (w *OSWindow) cellAt(p *Pane, r paneRect, x, y int) (col, row int, ok bool) {
	cw, ch, _ := w.ren.CellSize()
	if cw <= 0 || ch <= 0 {
		return 0, 0, false
	}
	col = (x - r.X) / cw
	row = (y - r.Y) / ch
	if col < 0 || row < 0 || col >= p.scr.Cols() || row >= p.scr.Rows() {
		return 0, 0, false
	}
	return col, row, true
}

// mouseReport encodes a mouse event for the child if mouse reporting is on.
// px, py are the pixel coordinates inside the pane (used by the SGR-pixels
// protocol, 1016); button is -1 for motion without a button.
func (w *OSWindow) mouseReport(p *Pane, col, row, px, py, button int, release bool, motion bool, mods keys.Mods) bool {
	level, proto := p.scr.MouseTracking()
	seq, ok := keys.EncodeMouse(level, proto, col, row, px, py, button, release, motion, mods)
	if !ok {
		return false
	}
	p.writeString(seq)
	return true
}

func (w *OSWindow) onMouseDown(x, y int, button int, wp uintptr) {
	p, r, ok := w.paneAt(x, y)
	if !ok {
		return
	}
	w.setActivePane(p)
	col, row, ok := w.cellAt(p, r, x, y)
	if !ok {
		return
	}
	mods := w.currentMods()
	if button < 3 && w.mouseReport(p, col, row, x-r.X, y-r.Y, button, false, false, mods) {
		w.mouseDown = true
		w.mouseBtn = button
		pSetCapture.Call(w.hwnd)
		return
	}
	if button != 0 {
		return
	}
	// selection
	now := time.Now()
	if now.Sub(w.lastClickAt) < 500*time.Millisecond &&
		abs(x-int(w.lastClickPt.x)) < 5 && abs(y-int(w.lastClickPt.y)) < 5 {
		w.clickCount++
	} else {
		w.clickCount = 1
	}
	w.lastClickAt = now
	w.lastClickPt = point{int32(x), int32(y)}
	line, col2, ok := p.globalAt(row, col)
	if !ok {
		return
	}
	switch w.clickCount % 3 {
	case 0:
		p.selectLine(line)
	case 2:
		p.selectWord(line, col2)
	default:
		p.sel = selection{active: true, startLine: line, startCol: col2, endLine: line, endCol: col2, dragging: true}
		p.clearSelection()
		p.sel = selection{active: true, startLine: line, startCol: col2, endLine: line, endCol: col2, dragging: true}
	}
	w.mouseDown = true
	w.mouseBtn = 0
	pSetCapture.Call(w.hwnd)
	w.markDirty()
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (w *OSWindow) onMouseMove(x, y int, wp uintptr) {
	p, r, ok := w.paneAt(x, y)
	if !ok {
		w.mouseCell[0], w.mouseCell[1] = -1, -1
		return
	}
	col, row, ok := w.cellAt(p, r, x, y)
	if !ok {
		return
	}
	mods := w.currentMods()
	level, proto := p.scr.MouseTracking()
	btn := -1
	if w.mouseDown {
		btn = w.mouseBtn
	}
	// Any-event tracking (1003) reports motion even without a button; drag
	// tracking (1002) only while a button is held. Report when the cell
	// changed (or always for the SGR-pixels protocol), as kitty does.
	if level >= 3 || (level == 2 && btn >= 0) {
		if col != w.mouseCell[0] || row != w.mouseCell[1] || proto == 4 {
			w.mouseCell[0], w.mouseCell[1] = col, row
			if w.mouseReport(p, col, row, x-r.X, y-r.Y, btn, false, true, mods) {
				return
			}
		}
	} else {
		w.mouseCell[0], w.mouseCell[1] = col, row
	}
	if !w.mouseDown {
		return
	}
	if p.sel.active && p.sel.dragging {
		if line, col2, ok := p.globalAt(row, col); ok {
			p.sel.endLine = line
			p.sel.endCol = col2
			w.markDirty()
		}
	}
}

func (w *OSWindow) onMouseUp(x, y int, button int, wp uintptr) {
	w.mouseDown = false
	w.mouseBtn = -1
	p, r, ok := w.paneAt(x, y)
	if !ok {
		pReleaseCapture.Call()
		return
	}
	col, row, ok := w.cellAt(p, r, x, y)
	if ok && button < 3 {
		mods := w.currentMods()
		if w.mouseReport(p, col, row, x-r.X, y-r.Y, button, true, false, mods) {
			pReleaseCapture.Call()
			return
		}
	}
	if button == 0 && p.sel.active {
		p.sel.dragging = false
		switch w.app.cfg.CopyOnSelect {
		case "clipboard", "clipboard+primary":
			if txt := p.selectionText(); txt != "" {
				clipboardWrite(txt)
			}
		}
	}
	if button == 1 { // middle click pastes the selection
		if txt := p.selectionText(); txt != "" {
			w.pasteText(p, txt)
		}
	}
	pReleaseCapture.Call()
	w.markDirty()
}

func (w *OSWindow) onMouseWheel(x, y int, delta int) {
	p, r, ok := w.paneAt(x, y)
	if !ok {
		return
	}
	col, row, okc := w.cellAt(p, r, x, y)
	mods := w.currentMods()
	steps := delta / 120
	if steps == 0 {
		if delta < 0 {
			steps = -1
		} else {
			steps = 1
		}
	}
	level, _ := p.scr.MouseTracking()
	if okc && level > 0 {
		btn := 64
		if steps < 0 {
			btn = 65
		}
		for i := 0; i < abs(steps); i++ {
			w.mouseReport(p, col, row, x-r.X, y-r.Y, btn, false, false, mods)
		}
		return
	}
	lines := int(float64(steps) * w.app.cfg.WheelScrollMultiplier)
	if lines == 0 {
		lines = steps
	}
	// wheel up (positive delta) scrolls into the past
	p.scroll(lines)
	w.markDirty()
}

func (w *OSWindow) onSetCursor(x, y int) {
	if _, _, ok := w.paneAt(x, y); ok {
		hc, _, _ := pLoadCursorW.Call(0, 32513) // IDC_IBEAM
		pSetCursor.Call(hc)
		return
	}
	hc, _, _ := pLoadCursorW.Call(0, 32512)
	pSetCursor.Call(hc)
}

// setActivePane focuses a specific pane within the active tab.
func (w *OSWindow) setActivePane(p *Pane) {
	t := w.tab()
	if t == nil {
		return
	}
	for i, wp := range t.wins {
		if wp == p {
			if t.active != i {
				t.active = i
				w.markDirty()
			}
			return
		}
	}
}

// pasteText sends text to the pane respecting bracketed paste mode.
func (w *OSWindow) pasteText(p *Pane, text string) {
	if text == "" {
		return
	}
	text = strings.ReplaceAll(text, "\r\n", "\r")
	text = strings.ReplaceAll(text, "\n", "\r")
	if p.scr.ModeBracketedPaste() {
		p.writeString("\x1b[200~")
		p.writeString(text)
		p.writeString("\x1b[201~")
	} else {
		p.writeString(text)
	}
}

// isKeypadKey reports whether a special key is a numeric keypad key that
// Windows may also translate into a character (WM_CHAR).
func isKeypadKey(special uint32) bool {
	switch special {
	case keys.KeyKP0, keys.KeyKP1, keys.KeyKP2, keys.KeyKP3, keys.KeyKP4,
		keys.KeyKP5, keys.KeyKP6, keys.KeyKP7, keys.KeyKP8, keys.KeyKP9,
		keys.KeyKPDecimal, keys.KeyKPDivide, keys.KeyKPMultiply,
		keys.KeyKPSubtract, keys.KeyKPAdd, keys.KeyKPEnter,
		keys.KeyKPSeparator:
		return true
	}
	return false
}
