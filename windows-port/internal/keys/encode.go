package keys

import (
	"strconv"
	"unicode/utf8"
)

// Progressive enhancement flag bits of the kitty keyboard protocol.
const (
	flagDisambiguate        uint32 = 1
	flagReportEventTypes    uint32 = 2
	flagReportAlternateKeys uint32 = 4
	flagReportAllKeys       uint32 = 8
	flagReportText          uint32 = 16
	flagReportSerials       uint32 = 32
)

// Lock modifiers are reported only by the enhancements that change the
// encoding of keys (alternate keys and serials); every other flag combination
// strips them.
const lockModifierMask = Mods(CapsLock | NumLock)

// The functional key code range is the kitty protocol private use area
// (GLFW_FKEY_FIRST..GLFW_FKEY_LAST in upstream kitty).
const (
	firstFunctionalKeyCode = 57344 // GLFW_FKEY_ESCAPE
	lastFunctionalKeyCode  = 57454 // GLFW_FKEY_ISO_LEVEL5_SHIFT
)

// lastModifierKeyCode is GLFW_FKEY_ISO_LEVEL5_SHIFT, the highest modifier key
// code; upstream treats the whole KeyLeftShift..it range as modifier keys.
const lastModifierKeyCode = 57454

// encode implements the Encode contract from types.go. It is a faithful port
// of upstream kitty's encode_glfw_key_event/encode_key (key_encoding.c).
func encode(k Key, flags uint32) []byte {
	if k.Type == 0 {
		// The zero value of EventType is not a valid event type; treat an
		// unset Type as a press so malformed sub-fields like ";:0" are never
		// emitted.
		k.Type = Press
	}
	var buf [128]byte
	out := buf[:0]
	out = appendKeyBytes(out, k, flags)
	if len(out) == 0 {
		return nil
	}
	return out
}

// appendKeyBytes ports encode_glfw_key_event.
func appendKeyBytes(out []byte, k Key, flags uint32) []byte {
	disambiguate := flags&flagDisambiguate != 0
	reportEventTypes := flags&flagReportEventTypes != 0
	reportAlternates := flags&flagReportAlternateKeys != 0
	reportAllKeys := flags&flagReportAllKeys != 0
	embedText := flags&flagReportText != 0
	reportSerials := flags&flagReportSerials != 0

	// Modifier key events are not reported unless all keys are reported as
	// escape codes.
	if !reportAllKeys && isModifierKey(k.Special) {
		return out
	}
	// Text that starts with a control code is not treated as text.
	hasText := len(k.Text) > 0 && !isASCIIControlRune(k.Text[0])
	key := k.Special
	if key == KeyNone {
		key = uint32(k.Rune)
	}
	if key == 0 && !hasText {
		return out
	}
	// In legacy mode keypad keys are encoded as their non-keypad equivalents.
	if !disambiguate && !reportAllKeys && key >= KeyKP0 && key <= KeyKPBegin {
		key = convertKPKeyToNormalKey(key)
	}
	// Without report-all-keys, text producing key events are sent as raw text.
	if !reportAllKeys && hasText && (k.Type == Press || k.Type == Repeat) {
		return append(out, string(k.Text)...)
	}
	mods := k.Mods
	if (flags & ^(flagReportAlternateKeys | flagReportSerials)) == 0 {
		mods &^= lockModifierMask
	}
	e := encodeEvent{
		k:                k,
		modValue:         int(mods),
		disambiguate:     disambiguate,
		reportEventTypes: reportEventTypes,
		reportAlternates: reportAlternates,
		reportAllKeys:    reportAllKeys,
		embedText:        embedText,
		reportSerials:    reportSerials,
	}
	// Release events are only reported with the report-event-types flag.
	if !reportEventTypes && k.Type == Release {
		return out
	}
	if isFunctionalKey(key) {
		return e.appendFunctionKey(out, key)
	}
	return e.appendTextKey(out, key)
}

// encodeEvent carries the decoded event state through the encoding pipeline,
// mirroring the KeyEvent/EncodingData pair of key_encoding.c.
type encodeEvent struct {
	k                Key
	modValue         int // modifier bitmask, locks possibly stripped
	disambiguate     bool
	reportEventTypes bool
	reportAlternates bool
	reportAllKeys    bool
	embedText        bool
	reportSerials    bool
}

func (e *encodeEvent) legacyMode() bool {
	return !e.reportEventTypes && !e.disambiguate && !e.reportAllKeys
}

// appendFunctionKey ports encode_function_key.
func (e *encodeEvent) appendFunctionKey(out []byte, key uint32) []byte {
	legacy := e.legacyMode()
	// In cursor key mode (DECCKM) the unmodified navigation keys use SS3.
	if e.k.AppCursorKeys && legacy && e.modValue == 0 {
		switch key {
		case KeyUp:
			return appendSS3(out, 'A')
		case KeyDown:
			return appendSS3(out, 'B')
		case KeyRight:
			return appendSS3(out, 'C')
		case KeyLeft:
			return appendSS3(out, 'D')
		case KeyKPBegin:
			return appendSS3(out, 'E')
		case KeyEnd:
			return appendSS3(out, 'F')
		case KeyHome:
			return appendSS3(out, 'H')
		}
	}
	if e.modValue == 0 {
		if !e.disambiguate && !e.reportAllKeys && key == KeyEscape {
			return append(out, 0x1b)
		}
		if legacy {
			switch key {
			case KeyF1:
				return appendSS3(out, 'P')
			case KeyF2:
				return appendSS3(out, 'Q')
			case KeyF3:
				return appendSS3(out, 'R')
			case KeyF4:
				return appendSS3(out, 'S')
			}
		}
		if !e.reportAllKeys {
			// Enter, Tab and Backspace keep their legacy bytes unless all keys
			// are reported, so typed commands survive a crashed program.
			switch key {
			case KeyEnter:
				if e.k.Type == Release {
					return out
				}
				return append(out, '\r')
			case KeyBackspace:
				if e.k.Type == Release {
					return out
				}
				return append(out, 0x7f)
			case KeyTab:
				if e.k.Type == Release {
					return out
				}
				return append(out, '\t')
			}
		}
	} else if legacy {
		if n, ok := e.appendLegacyFunctionalWithModifiers(out, key); ok {
			return n
		}
	}
	// With only lock modifiers active the keys are still sent as plain bytes.
	if e.modValue&^int(CapsLock|NumLock) == 0 && !e.reportAllKeys {
		switch key {
		case KeyEnter:
			if e.k.Type == Release {
				return out
			}
			return append(out, '\r')
		case KeyBackspace:
			if e.k.Type == Release {
				return out
			}
			return append(out, 0x7f)
		case KeyTab:
			if e.k.Type == Release {
				return out
			}
			return append(out, '\t')
		}
	}
	trailer := byte('u')
	switch key {
	// The contract already uses the ASCII codes for these keys; upstream
	// remaps them from its GLFW key range.
	case KeyEscape:
		key = 27
	case KeyEnter:
		key = 13
	case KeyTab:
		key = 9
	case KeyBackspace:
		key = 127
	case KeyInsert:
		key, trailer = 2, '~'
	case KeyDelete:
		key, trailer = 3, '~'
	case KeyLeft:
		key, trailer = 1, 'D'
	case KeyRight:
		key, trailer = 1, 'C'
	case KeyUp:
		key, trailer = 1, 'A'
	case KeyDown:
		key, trailer = 1, 'B'
	case KeyPageUp:
		key, trailer = 5, '~'
	case KeyPageDown:
		key, trailer = 6, '~'
	case KeyHome:
		key, trailer = 1, 'H'
	case KeyEnd:
		key, trailer = 1, 'F'
	case KeyF1:
		key, trailer = 1, 'P'
	case KeyF2:
		key, trailer = 1, 'Q'
	case KeyF3:
		key, trailer = 13, '~'
	case KeyF4:
		key, trailer = 1, 'S'
	case KeyF5:
		key, trailer = 15, '~'
	case KeyF6:
		key, trailer = 17, '~'
	case KeyF7:
		key, trailer = 18, '~'
	case KeyF8:
		key, trailer = 19, '~'
	case KeyF9:
		key, trailer = 20, '~'
	case KeyF10:
		key, trailer = 21, '~'
	case KeyF11:
		key, trailer = 23, '~'
	case KeyF12:
		key, trailer = 24, '~'
	case KeyKPBegin:
		key, trailer = 1, 'E'
	case KeyMenu:
		// xterm sends Menu as F16 in legacy mode.
		if legacy {
			key, trailer = 29, '~'
		}
	}
	return e.appendSerialize(out, key, trailer, false, 0, 0)
}

// appendLegacyFunctionalWithModifiers ports
// legacy_functional_key_encoding_with_modifiers: the keys with a legacy
// control-byte encoding when modifiers are present. ok is false for keys
// without a legacy encoding.
func (e *encodeEvent) appendLegacyFunctionalWithModifiers(out []byte, key uint32) ([]byte, bool) {
	prefix := ""
	if e.modValue&int(Alt) != 0 {
		prefix = "\x1b"
	}
	var main string
	switch key {
	case KeyEnter:
		main = "\r"
	case KeyEscape:
		main = "\x1b"
	case KeyBackspace:
		if e.modValue&int(Ctrl) != 0 {
			main = "\x08"
		} else {
			main = "\x7f"
		}
	case KeyTab:
		if e.modValue&int(Shift) != 0 {
			if e.modValue&int(Alt) != 0 {
				prefix = "\x1b\x1b"
			} else {
				prefix = "\x1b"
			}
			main = "[Z"
		} else {
			main = "\t"
		}
	default:
		return out, false
	}
	return append(append(out, prefix...), main...), true
}

// appendTextKey ports the text-key path of encode_key.
func (e *encodeEvent) appendTextKey(out []byte, key uint32) []byte {
	addActions := e.reportEventTypes && e.k.Type != Press
	hasMods := e.modValue != 0
	shifted, alternate := uint32(e.k.Shifted), uint32(e.k.Base)
	addAlternates := e.reportAlternates && ((shifted > 0 && e.k.Mods&Shift != 0) || alternate > 0)
	outShifted := uint32(0)
	if addAlternates && e.k.Mods&Shift != 0 {
		outShifted = shifted
	}
	addText := e.embedText && len(e.k.Text) > 0
	simpleEncodingOK := !addActions && !addAlternates && !addText

	if simpleEncodingOK {
		if !hasMods {
			if e.reportAllKeys {
				return e.appendSerialize(out, key, 'u', false, 0, 0)
			}
			return utf8.AppendRune(out, rune(key))
		}
		if !e.disambiguate && !e.reportAllKeys {
			if isLegacyASCIIKey(key) || (shifted > 0 && isLegacyASCIIKey(shifted)) {
				if n, ok := e.appendPrintableASCIILegacy(out, key, shifted); ok {
					return n
				}
			}
			// ctrl/alt/ctrl+alt on a key without a legacy encoding but with a
			// legacy ASCII alternate (base layout) key uses the alternate.
			if (e.modValue == int(Ctrl) || e.modValue == int(Alt) || e.modValue == int(Ctrl|Alt)) &&
				alternate > 0 && !isLegacyASCIIKey(key) && isLegacyASCIIKey(alternate) {
				if n, ok := e.appendPrintableASCIILegacy(out, alternate, 0); ok {
					return n
				}
			}
		}
	}
	return e.appendSerialize(out, key, 'u', addAlternates, outShifted, alternate)
}

// appendPrintableASCIILegacy ports encode_printable_ascii_key_legacy. ok is
// false when the modifier combination has no legacy encoding. The key and
// shifted code points are truncated to bytes as upstream does ((char) cast);
// only legacy ASCII keys reach this function.
func (e *encodeEvent) appendPrintableASCIILegacy(out []byte, key, shifted uint32) ([]byte, bool) {
	mods := e.modValue
	if mods == 0 {
		return append(out, byte(key)), true
	}
	if mods&int(Shift) != 0 && shifted != 0 && shifted != key &&
		(mods&int(Ctrl) == 0 || key < 'a' || key > 'z') {
		key = shifted
		mods &^= int(Shift)
	}
	switch {
	case e.modValue == int(Shift):
		return append(out, byte(key)), true
	case mods == int(Alt):
		return append(append(out, 0x1b), byte(key)), true
	case mods == int(Ctrl):
		return append(out, ctrledKey(byte(key))), true
	case mods == int(Ctrl|Alt):
		return append(append(out, 0x1b), ctrledKey(byte(key))), true
	case key == ' ':
		switch mods {
		case int(Ctrl | Shift):
			return append(out, ctrledKey(' ')), true
		case int(Alt | Shift):
			return append(append(out, 0x1b), ' '), true
		}
	}
	return out, false
}

// appendSerialize ports serialize(): it writes
// CSI key[:shifted[:base]];mods[:event-type][;text[:text...]][;serial]trailer.
func (e *encodeEvent) appendSerialize(out []byte, key uint32, trailer byte, addAlternates bool, shifted, alternate uint32) []byte {
	addActions := e.reportEventTypes && e.k.Type != Press
	addText := e.embedText && len(e.k.Text) > 0
	secondFieldNotEmpty := e.modValue != 0 || addActions
	thirdFieldNotEmpty := addText
	out = append(out, 0x1b, '[')
	// The key code 1 is the default and is omitted when no other field is
	// present, so the bare arrow keys are CSI A rather than CSI 1 A.
	if key != 1 || addAlternates || secondFieldNotEmpty || thirdFieldNotEmpty || e.reportSerials {
		out = strconv.AppendUint(out, uint64(key), 10)
	}
	if addAlternates {
		out = append(out, ':')
		if shifted != 0 {
			out = strconv.AppendUint(out, uint64(shifted), 10)
		}
		if alternate != 0 {
			out = strconv.AppendUint(append(out, ':'), uint64(alternate), 10)
		}
	}
	if secondFieldNotEmpty || thirdFieldNotEmpty || e.reportSerials {
		out = append(out, ';')
		if secondFieldNotEmpty {
			out = strconv.AppendUint(out, uint64(e.modValue+1), 10)
		} else if e.reportSerials {
			// The modifiers field is always present when a serial is reported.
			out = append(out, '1')
		}
		if addActions {
			// EventType values are already 1-based (Press=1, Repeat=2,
			// Release=3), matching the wire format.
			out = strconv.AppendUint(append(out, ':'), uint64(e.k.Type), 10)
		}
	}
	thirdFieldWritten := false
	if thirdFieldNotEmpty {
		for i, r := range e.k.Text {
			if i == 0 {
				out = append(out, ';')
			} else {
				out = append(out, ':')
			}
			out = strconv.AppendUint(out, uint64(r), 10)
			thirdFieldWritten = true
		}
	}
	if e.reportSerials {
		// The serial is the fourth field; an absent text field is written as
		// empty to keep the field positions.
		if !thirdFieldWritten {
			out = append(out, ';')
		}
		out = strconv.AppendUint(append(out, ';'), uint64(e.k.Serial), 10)
	}
	return append(out, trailer)
}

func appendSS3(out []byte, trailer byte) []byte {
	return append(out, 0x1b, 'O', trailer)
}

// isASCIIControlRune reports whether r is a C0 control code or DEL, the
// condition under which upstream treats a key event as having no text.
func isASCIIControlRune(r rune) bool { return r < 32 || r == 127 }

// isFunctionalKey reports whether key is a functional key: one of the ASCII
// control keys that double as keysyms, or a code in the protocol private use
// area.
func isFunctionalKey(key uint32) bool {
	switch key {
	case KeyEscape, KeyEnter, KeyTab, KeyBackspace:
		return true
	}
	return key >= firstFunctionalKeyCode && key <= lastFunctionalKeyCode
}

// isModifierKey ports is_modifier_key: modifier and lock keys are not
// reported unless all keys are reported as escape codes.
func isModifierKey(key uint32) bool {
	switch key {
	case KeyCapsLock, KeyScrollLock, KeyNumLock:
		return true
	}
	return key >= KeyLeftShift && key <= lastModifierKeyCode
}

// convertKPKeyToNormalKey ports convert_kp_key_to_normal_key: in legacy mode
// keypad keys are encoded as their non-keypad equivalents.
func convertKPKeyToNormalKey(key uint32) uint32 {
	switch key {
	case KeyKPEnter:
		return KeyEnter
	case KeyKPHome:
		return KeyHome
	case KeyKPEnd:
		return KeyEnd
	case KeyKPInsert:
		return KeyInsert
	case KeyKPDelete:
		return KeyDelete
	case KeyKPPageUp:
		return KeyPageUp
	case KeyKPPageDown:
		return KeyPageDown
	case KeyKPUp:
		return KeyUp
	case KeyKPDown:
		return KeyDown
	case KeyKPLeft:
		return KeyLeft
	case KeyKPRight:
		return KeyRight
	case KeyKPDecimal:
		return '.'
	case KeyKPDivide:
		return '/'
	case KeyKPMultiply:
		return '*'
	case KeyKPSubtract:
		return '-'
	case KeyKPAdd:
		return '+'
	case KeyKPEqual:
		return '='
	}
	if key >= KeyKP0 && key <= KeyKP9 {
		return uint32('0') + (key - KeyKP0)
	}
	return key
}

// ctrledKey ports ctrled_key: the legacy ctrl mapping of ASCII keys to C0
// control codes. Keys without a mapping are returned unchanged.
func ctrledKey(key byte) byte {
	switch key {
	case ' ':
		return 0
	case '/':
		return 31
	case '0':
		return 48
	case '1':
		return 49
	case '2':
		return 0
	case '3':
		return 27
	case '4':
		return 28
	case '5':
		return 29
	case '6':
		return 30
	case '7':
		return 31
	case '8':
		return 127
	case '9':
		return 57
	case '?':
		return 127
	case '@':
		return 0
	case '[':
		return 27
	case '\\':
		return 28
	case ']':
		return 29
	case '^':
		return 30
	case '_':
		return 31
	case '~':
		return 30
	}
	if key >= 'a' && key <= 'z' {
		return key - 'a' + 1
	}
	return key
}

// isLegacyASCIIKey ports is_legacy_ascii_key.
func isLegacyASCIIKey(key uint32) bool {
	if (key >= 'a' && key <= 'z') || (key >= '0' && key <= '9') {
		return true
	}
	switch rune(key) {
	case '!', '@', '#', '$', '%', '^', '&', '*', '(', ')', '`', '~', '-', '_', '=', '+',
		'[', '{', ']', '}', '\\', '|', ';', ':', '\'', '"', ',', '<', '.', '>', '/', '?', ' ':
		return true
	}
	return false
}
