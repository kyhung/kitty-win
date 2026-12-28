package term

// Kitty keyboard protocol state: per-screen-buffer flag stacks, modelled on
// kitty's main_key_encoding_flags / alt_key_encoding_flags arrays. Each stack
// entry uses bit 7 (0x80) as the "active/parent" marker and bits 0..5 as the
// flags (KEY_ENCODING_SUPPORTED_FLAGS = 0x3f).

const keyEncodingSupportedFlags = 0x3f
const keyFlagStackSize = 8

// currentKeyFlags returns the active flags: the flags of the topmost marked
// stack entry, or 0 when no entry is marked.
func (s *Screen) currentKeyFlags() uint32 {
	stack := &s.keyFlags[s.bufIndex()]
	for i := keyFlagStackSize - 1; i >= 0; i-- {
		if stack[i]&0x80 != 0 {
			return uint32(stack[i] & 0x7f)
		}
	}
	return 0
}

// topMarked returns the index of the topmost marked entry, or -1.
func topMarked(stack *[keyFlagStackSize]uint8) int {
	for i := keyFlagStackSize - 1; i >= 0; i-- {
		if stack[i]&0x80 != 0 {
			return i
		}
	}
	return -1
}

// setKeyEncodingFlags implements CSI = flags ; mode u. mode: 1 = replace,
// 2 = OR set, 3 = clear. The flags are applied to the current (topmost
// marked, else bottom) entry and that entry is marked.
func (s *Screen) setKeyEncodingFlags(val uint32, mode int) {
	stack := &s.keyFlags[s.bufIndex()]
	idx := topMarked(stack)
	if idx < 0 {
		idx = 0
	}
	q := uint8(val & keyEncodingSupportedFlags)
	switch mode {
	case 2:
		stack[idx] |= q
	case 3:
		stack[idx] &= ^q
	default:
		stack[idx] = q
	}
	stack[idx] |= 0x80
	s.bump()
}

// pushKeyEncodingFlags implements CSI > flags u.
func (s *Screen) pushKeyEncodingFlags(val uint32) {
	stack := &s.keyFlags[s.bufIndex()]
	q := uint8(val & keyEncodingSupportedFlags)
	currentIdx := topMarked(stack)
	if currentIdx < 0 {
		currentIdx = 0
	}
	if currentIdx == keyFlagStackSize-1 {
		// Stack full: evict the oldest entry (shift everything down).
		for i := 1; i < keyFlagStackSize; i++ {
			stack[i-1] = stack[i]
		}
	} else {
		stack[currentIdx] |= 0x80
		currentIdx++
	}
	stack[currentIdx] = 0x80 | q
	s.bump()
}

// popKeyEncodingFlags implements CSI < n u: pop n entries; an empty stack
// resets all flags.
func (s *Screen) popKeyEncodingFlags(num uint32) {
	stack := &s.keyFlags[s.bufIndex()]
	for num > 0 {
		idx := topMarked(stack)
		if idx < 0 {
			break
		}
		stack[idx] = 0
		num--
	}
	s.bump()
}

// reportKeyEncodingFlags implements CSI ? u: reply CSI ? flags u.
func (s *Screen) reportKeyEncodingFlags() {
	s.appendResp([]byte("\x1b[?" + itoa(int(s.currentKeyFlags())) + "u"))
}
