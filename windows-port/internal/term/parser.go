package term

// VT/ANSI parser: a byte-driven state machine modelled on kitty's
// vt-parser.c. It tolerates sequences split across Write calls, bounds its
// string buffers (strings longer than maxStrLen are dropped) and has a fast
// path for plain ASCII runs.

// Parser states.
const (
	stNormal = iota
	stEsc
	stCsi
	stOsc
	stDcs
	stSos
	stPm
	stApc
)

const (
	maxCsiParams = 256
	maxCsiDigits = 16
	// maxStrLen caps accumulated OSC/DCS/APC/PM/SOS payloads (~1 MiB, as in
	// kitty). Longer strings are dropped at their terminator.
	maxStrLen = 1024 * 1024
	// maxRespLen bounds the reply queue.
	maxRespLen = 1024 * 1024
)

// csiState accumulates one CSI sequence.
type csiState struct {
	primary   byte // private marker: '?', '>', '<', '=' ...
	secondary byte // intermediate byte after the params
	trailer   byte // final byte
	params    [maxCsiParams]int
	isSub     [maxCsiParams]bool
	nparams   int
	ndigits   int
	acc       uint64
	mult      int
}

func (c *csiState) reset() {
	*c = csiState{}
	c.mult = 1 // the zero value of mult must be 1, not 0
}

// commitParam stores the accumulated digits as a parameter. An empty param
// group (no digits) is not stored; callers decide whether an empty group
// means 0 (the ';' rule) or is dropped (the ':' rule and sequence end).
// Returns false when the sequence has too many parameters (it is dropped).
func (c *csiState) commitParam() bool {
	if c.ndigits == 0 {
		return true
	}
	if c.nparams >= maxCsiParams {
		return false
	}
	c.params[c.nparams] = c.mult * int(c.acc)
	c.nparams++
	c.ndigits = 0
	c.acc = 0
	c.mult = 1
	return true
}

func (c *csiState) addDigit(ch byte) {
	if c.ndigits >= maxCsiDigits {
		return
	}
	c.ndigits++
	c.acc = c.acc*10 + uint64(ch-'0')
}

// parser holds the incremental parse state of a Screen.
type parser struct {
	state   int
	escChar byte // first char of a two-char ESC sequence (e.g. '(' in "ESC ( 0")
	csi     csiState

	// string-mode payload accumulation (OSC/DCS/APC/PM/SOS)
	strBuf     []byte
	strOver    bool // payload exceeded maxStrLen; the sequence is dropped
	strEscPend bool // an ESC ended the previous input; a following '\\' completes ST
	tmuxPass   bool // DCS payload is a tmux passthrough ("tmux;..."): ESC is doubled

	// incremental UTF-8 decoding
	utf8Lead byte // the lead byte of the sequence in progress
	utf8Need int  // continuation bytes still required; 0 = at a boundary
	utf8CP   rune // code point accumulated so far
}

func (p *parser) reset() {
	p.state = stNormal
	p.escChar = 0
	p.csi.reset()
	p.strBuf = p.strBuf[:0]
	p.strOver = false
	p.strEscPend = false
	p.tmuxPass = false
	p.utf8Lead = 0
	p.utf8Need = 0
	p.utf8CP = 0
}

// Write feeds bytes received from the child program into the terminal.
func (s *Screen) Write(p []byte) { s.writeBytes(p) }

func (s *Screen) writeBytes(p []byte) {
	sp := &s.p
	i := 0
	for i < len(p) {
		switch sp.state {
		case stNormal:
			i = s.consumeNormal(p, i)
		case stEsc:
			i = s.consumeEsc(p, i)
		case stCsi:
			i = s.consumeCsi(p, i)
		default:
			i = s.consumeString(p, i)
		}
	}
}

// consumeNormal handles text and C0 controls, with a fast path for runs of
// printable ASCII.
func (s *Screen) consumeNormal(p []byte, i int) int {
	sp := &s.p
	for i < len(p) {
		b := p[i]
		if b == 0x1b {
			// ESC switches to escape state. A partial UTF-8 sequence is
			// dropped (kitty would keep decoding it afterwards; dropping is
			// deterministic and equivalent for all well-formed input).
			sp.utf8Need = 0
			sp.utf8CP = 0
			sp.state = stEsc
			sp.escChar = 0
			return i + 1
		}
		if sp.utf8Need > 0 {
			// Mid-sequence: always go through the decoder so that invalid
			// continuations produce U+FFFD.
			r, adv, done := s.decodeUTF8Byte(p, i)
			i += adv
			if done {
				s.drawRune(r)
			}
			continue
		}
		if b < 0x80 {
			// Fast path: process a whole run of ASCII bytes.
			j := i + 1
			for j < len(p) {
				c := p[j]
				if c >= 0x80 || c == 0x1b {
					break
				}
				j++
			}
			for ; i < j; i++ {
				s.controlOrText(p[i])
			}
			continue
		}
		// Non-ASCII: UTF-8 decode.
		r, adv, done := s.decodeUTF8Byte(p, i)
		i += adv
		if done {
			s.drawRune(r)
		}
	}
	return i
}

// decodeUTF8Byte decodes one byte of a possibly in-progress UTF-8 sequence at
// p[i]. It returns the rune, bytes consumed, and whether a rune (or U+FFFD)
// was completed. Invalid bytes yield U+FFFD per rejected sequence, matching
// kitty's decoder; an invalid continuation byte is re-processed as a new lead
// byte (adv == 0).
func (s *Screen) decodeUTF8Byte(p []byte, i int) (r rune, adv int, done bool) {
	sp := &s.p
	b := p[i]
	if sp.utf8Need == 0 {
		switch {
		case b < 0x80:
			return rune(b), 1, true
		case b >= 0xC2 && b <= 0xDF:
			sp.utf8Lead, sp.utf8Need, sp.utf8CP = b, 1, rune(b&0x1F)
			return 0, 1, false
		case b >= 0xE0 && b <= 0xEF:
			sp.utf8Lead, sp.utf8Need, sp.utf8CP = b, 2, rune(b&0x0F)
			return 0, 1, false
		case b >= 0xF0 && b <= 0xF4:
			sp.utf8Lead, sp.utf8Need, sp.utf8CP = b, 3, rune(b&0x07)
			return 0, 1, false
		default:
			// Invalid lead byte (0x80..0xC1, 0xF5..0xFF).
			return 0xFFFD, 1, true
		}
	}
	// A continuation byte was expected.
	ok := b >= 0x80 && b <= 0xBF
	if ok && sp.utf8Need == utf8TotalNeed(sp.utf8Lead) {
		// First continuation byte: range checks prevent overlongs and
		// surrogates (see UTF-8 / DFA).
		switch sp.utf8Lead {
		case 0xE0:
			ok = b >= 0xA0
		case 0xED:
			ok = b <= 0x9F
		case 0xF0:
			ok = b >= 0x90
		case 0xF4:
			ok = b <= 0x8F
		}
	}
	if !ok {
		// Reject: U+FFFD for the partial sequence, then re-process this byte
		// as a fresh start byte.
		sp.utf8Need = 0
		sp.utf8CP = 0
		return 0xFFFD, 0, true
	}
	sp.utf8CP = sp.utf8CP<<6 | rune(b&0x3F)
	sp.utf8Need--
	if sp.utf8Need == 0 {
		cp := sp.utf8CP
		sp.utf8CP = 0
		if cp > 0x10FFFF || (cp >= 0xD800 && cp <= 0xDFFF) {
			return 0xFFFD, 1, true
		}
		return cp, 1, true
	}
	return 0, 1, false
}

// utf8TotalNeed returns the total number of continuation bytes for a lead.
func utf8TotalNeed(lead byte) int {
	switch {
	case lead >= 0xF0:
		return 3
	case lead >= 0xE0:
		return 2
	default:
		return 1
	}
}

// controlOrText handles one ASCII byte in normal state.
func (s *Screen) controlOrText(b byte) {
	switch b {
	case 0x07: // BEL
		if s.events.OnBell != nil {
			s.events.OnBell()
		}
	case 0x08: // BS
		s.cursorMove(1, -1, true)
		s.bump()
	case 0x09: // HT
		s.tab()
	case 0x0a, 0x0b, 0x0c: // LF VT FF
		s.linefeed()
	case 0x0d: // CR
		s.cx = 0
		s.bump()
	case 0x0e: // SO: activate G1
		s.activeSet = 1
		s.bump()
	case 0x0f: // SI: activate G0
		s.activeSet = 0
		s.bump()
	default:
		if b >= 0x20 {
			s.drawRune(rune(b))
		}
		// Other C0 controls (including DEL) are ignored, as in kitty.
	}
}

// consumeEsc handles the ESC state.
func (s *Screen) consumeEsc(p []byte, i int) int {
	sp := &s.p
	if i >= len(p) {
		return i
	}
	ch := p[i]
	i++
	if sp.escChar == 0 {
		switch ch {
		case '[':
			sp.state = stCsi
			sp.csi.reset()
			return i
		case ']', 'P', '_', '^', 'X':
			switch ch {
			case ']':
				sp.state = stOsc
			case 'P':
				sp.state = stDcs
			case '_':
				sp.state = stApc
			case '^':
				sp.state = stPm
			case 'X':
				sp.state = stSos
			}
			sp.strBuf = sp.strBuf[:0]
			sp.strOver = false
			sp.strEscPend = false
			sp.tmuxPass = false
			return i
		case 'c': // RIS
			s.hardReset()
			sp.state = stNormal
			return i
		case 'D': // IND
			s.index()
			sp.state = stNormal
			return i
		case 'E': // NEL
			s.cx = 0
			s.index()
			sp.state = stNormal
			return i
		case 'M': // RI
			s.reverseIndex()
			sp.state = stNormal
			return i
		case 'H': // HTS
			if s.cx < s.cols {
				s.activeTabStops()[s.cx] = true
				s.bump()
			}
			sp.state = stNormal
			return i
		case '7': // DECSC
			s.saveCursor()
			sp.state = stNormal
			return i
		case '8': // DECRC
			s.restoreCursor()
			sp.state = stNormal
			return i
		case '>': // DECKPNM
			s.modes.deckpam = false
			s.bump()
			sp.state = stNormal
			return i
		case '=': // DECKPAM
			s.modes.deckpam = true
			s.bump()
			sp.state = stNormal
			return i
		case '%', '(', ')', '*', '+', '-', '.', '/', ' ', '#':
			sp.escChar = ch
			return i
		default:
			sp.state = stNormal
			return i
		}
	}
	// Second char of an escaped (intermediate) sequence.
	prev := sp.escChar
	sp.escChar = 0
	sp.state = stNormal
	switch prev {
	case '#':
		if ch == '8' {
			s.align()
		}
	case '(', ')':
		s.designateCharset(prev == ')', ch)
	}
	// '%', '*', '+', '-', '.', '/', ' ' sequences: ignored (encoding and
	// other ISO 2022 designations, bidi direction).
	return i
}

// designateCharset maps ESC ( / ESC ) <char>. Only '0' (DEC special graphics)
// has a non-identity translation; A, B, U, V are ASCII-like.
func (s *Screen) designateCharset(isG1 bool, ch byte) {
	var cs uint8
	if ch == '0' {
		cs = csDECGraphics
	}
	if isG1 {
		s.g1 = cs
	} else {
		s.g0 = cs
	}
	s.bump()
}

// mapCharset translates a printable code point through the active G set.
func (s *Screen) mapCharset(ch rune) rune {
	set := s.g0
	if s.activeSet == 1 {
		set = s.g1
	}
	if set == csDECGraphics && ch < 0x100 {
		return decGraphicsTable[ch]
	}
	return ch
}

// isCsiSecondary reports whether ch is a CSI intermediate byte.
func isCsiSecondary(ch byte) bool {
	return ch >= 0x20 && ch <= 0x2F
}

// isCsiTrailer reports whether ch is a CSI final byte.
func isCsiTrailer(ch byte) bool {
	return ch >= 0x40 && ch <= 0x7E
}

// isCsiEmbedding reports whether ch is a C0 control that kitty executes even
// in the middle of a CSI sequence.
func isCsiEmbedding(ch byte) bool {
	switch ch {
	case 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f:
		return true
	}
	return false
}

// consumeCsi handles the CSI state.
func (s *Screen) consumeCsi(p []byte, i int) int {
	sp := &s.p
	c := &sp.csi
	for i < len(p) {
		ch := p[i]
		i++
		if isCsiEmbedding(ch) {
			// Kitty executes the control and keeps parsing the sequence.
			if ch == 0x07 {
				if s.events.OnBell != nil {
					s.events.OnBell()
				}
			} else {
				s.controlOrText(ch)
			}
			continue
		}
		if ch >= 0x30 && ch <= 0x39 {
			c.addDigit(ch)
			// consume a digit run
			for i < len(p) && p[i] >= 0x30 && p[i] <= 0x39 {
				c.addDigit(p[i])
				i++
			}
			continue
		}
		switch {
		case ch == ';':
			// An empty param group before ';' means 0.
			if c.ndigits == 0 {
				c.ndigits++
			}
			if !c.commitParam() {
				sp.state = stNormal
				return i
			}
			if c.nparams < maxCsiParams {
				c.isSub[c.nparams] = false
			}
		case ch == ':':
			if !c.commitParam() {
				sp.state = stNormal
				return i
			}
			if c.nparams < maxCsiParams {
				c.isSub[c.nparams] = true
			}
		case ch == '-' && c.ndigits == 0 && c.nparams == 0 && c.secondary == 0 && c.primary == 0:
			c.mult = -1
		case ch == '?' || ch == '>' || ch == '<' || ch == '=':
			if c.primary == 0 && c.nparams == 0 && c.ndigits == 0 {
				c.primary = ch
			} else {
				// Invalid position: drop the sequence.
				sp.state = stNormal
				return i
			}
		case isCsiSecondary(ch):
			if !c.commitParam() {
				sp.state = stNormal
				return i
			}
			c.secondary = ch
		case isCsiTrailer(ch):
			if !c.commitParam() {
				sp.state = stNormal
				return i
			}
			c.trailer = ch
			sp.state = stNormal
			s.dispatchCSI()
			return i
		default:
			// Invalid byte in CSI (including 0x18/0x1a CAN/SUB which kitty
			// also ignores mid-sequence): drop the sequence.
			sp.state = stNormal
			return i
		}
	}
	return i
}

// consumeString accumulates an OSC/DCS/APC/PM/SOS payload until ST (ESC \)
// or BEL, then dispatches it.
func (s *Screen) consumeString(p []byte, i int) int {
	sp := &s.p
	for i < len(p) {
		b := p[i]
		if sp.strEscPend {
			sp.strEscPend = false
			if b == '\\' {
				// The ESC of the previous input plus this '\\' form ST.
				s.dispatchString()
				sp.state = stNormal
				return i + 1
			}
			if sp.tmuxPass && b == 0x1b {
				// tmux passthrough: pending ESC + this ESC = one literal ESC.
				if !sp.strOver && len(sp.strBuf) < maxStrLen {
					sp.strBuf = append(sp.strBuf, 0x1b)
				} else {
					sp.strOver = true
				}
				i++
				continue
			}
			// The pending ESC was payload after all.
			if !sp.strOver && len(sp.strBuf) < maxStrLen {
				sp.strBuf = append(sp.strBuf, 0x1b)
			} else {
				sp.strOver = true
			}
			// Fall through to process b normally.
		}
		if b == 0x07 {
			s.dispatchString()
			sp.state = stNormal
			return i + 1
		}
		if b == 0x1b {
			if i+1 < len(p) && p[i+1] == '\\' {
				s.dispatchString()
				sp.state = stNormal
				return i + 2
			}
			if sp.tmuxPass && i+1 < len(p) && p[i+1] == 0x1b {
				// tmux passthrough escapes ESC as ESC ESC: store one ESC.
				if !sp.strOver && len(sp.strBuf) < maxStrLen {
					sp.strBuf = append(sp.strBuf, 0x1b)
				} else {
					sp.strOver = true
				}
				i += 2
				continue
			}
			if i+1 == len(p) {
				// ESC at the very end: it may be the start of an ST that
				// arrives with the next input.
				sp.strEscPend = true
				i++
				continue
			}
			// ESC that is not the start of ST is payload.
			if !sp.strOver && len(sp.strBuf) < maxStrLen {
				sp.strBuf = append(sp.strBuf, b)
			} else {
				sp.strOver = true
			}
			i++
			continue
		}
		if !sp.strOver {
			if len(sp.strBuf) < maxStrLen {
				sp.strBuf = append(sp.strBuf, b)
			} else {
				sp.strOver = true
			}
		}
		// A DCS whose payload begins with "tmux;" is a tmux passthrough: the
		// inner escape sequence is wrapped with every ESC doubled.
		if sp.state == stDcs && len(sp.strBuf) == 5 && string(sp.strBuf) == "tmux;" {
			sp.tmuxPass = true
		}
		i++
	}
	return i
}

// dispatchString handles a completed string sequence. The payload is
// everything after the introducer, excluding the terminator. Handlers must
// treat it as read-only and must not retain it beyond the call.
func (s *Screen) dispatchString() {
	sp := &s.p
	kind := sp.state
	payload := sp.strBuf
	over := sp.strOver
	sp.state = stNormal
	sp.strBuf = sp.strBuf[:0]
	sp.strOver = false
	sp.tmuxPass = false
	if over {
		return
	}
	switch kind {
	case stOsc:
		s.handleOSC(payload)
	case stDcs:
		s.handleDCS(payload)
	case stApc:
		s.handleAPC(payload)
	}
	// PM and SOS payloads are ignored.
}
