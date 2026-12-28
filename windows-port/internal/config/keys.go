package config

import (
	"fmt"
	"strconv"
	"strings"

	"kittywin/internal/keys"
)

// modNames maps modifier spellings (lowercase) to their keys.Mods bit.
var modNames = map[string]keys.Mods{
	"ctrl":      keys.Ctrl,
	"control":   keys.Ctrl,
	"shift":     keys.Shift,
	"alt":       keys.Alt,
	"opt":       keys.Alt,
	"option":    keys.Alt,
	"super":     keys.Super,
	"cmd":       keys.Super,
	"command":   keys.Super,
	"hyper":     keys.Hyper,
	"meta":      keys.Meta,
	"caps_lock": keys.CapsLock,
	"capslock":  keys.CapsLock,
	"num_lock":  keys.NumLock,
	"numlock":   keys.NumLock,
	"⌃":         keys.Ctrl,
	"⇧":         keys.Shift,
	"⌥":         keys.Alt,
	"⌘":         keys.Super,
}

// charKeyNames maps key-name aliases (lowercase) to the literal rune they
// stand for. Mirrors kitty's character_key_name_aliases plus the extras
// kitty.conf documents.
var charKeyNames = map[string]rune{
	"spc":           ' ',
	"space":         ' ',
	"star":          '*',
	"asterisk":      '*',
	"multiply":      '*',
	"plus":          '+',
	"minus":         '-',
	"hyphen":        '-',
	"bar":           '|',
	"pipe":          '|',
	"equal":         '=',
	"equals":        '=',
	"underscore":    '_',
	"comma":         ',',
	"period":        '.',
	"dot":           '.',
	"slash":         '/',
	"backslash":     '\\',
	"tilde":         '~',
	"grave":         '`',
	"grave_accent":  '`',
	"apostrophe":    '\'',
	"semicolon":     ';',
	"colon":         ':',
	"left_bracket":  '[',
	"right_bracket": ']',
	"less":          '<',
	"greater":       '>',
	"question":      '?',
	"exclam":        '!',
	"at":            '@',
	"numbersign":    '#',
	"dollar":        '$',
	"percent":       '%',
	"asciicircum":   '^',
	"ampersand":     '&',
	"parenleft":     '(',
	"parenright":    ')',
	"braceleft":     '{',
	"braceright":    '}',
	"quotedbl":      '"',
	"backquote":     '`',
}

// functionalKeyNames maps functional key names (lowercase) to keys.Key* codes.
var functionalKeyNames = map[string]uint32{
	"enter":        keys.KeyEnter,
	"return":       keys.KeyEnter,
	"escape":       keys.KeyEscape,
	"esc":          keys.KeyEscape,
	"tab":          keys.KeyTab,
	"backspace":    keys.KeyBackspace,
	"up":           keys.KeyUp,
	"arrowup":      keys.KeyUp,
	"down":         keys.KeyDown,
	"arrowdown":    keys.KeyDown,
	"left":         keys.KeyLeft,
	"arrowleft":    keys.KeyLeft,
	"right":        keys.KeyRight,
	"arrowright":   keys.KeyRight,
	"home":         keys.KeyHome,
	"end":          keys.KeyEnd,
	"page_up":      keys.KeyPageUp,
	"pgup":         keys.KeyPageUp,
	"pageup":       keys.KeyPageUp,
	"page_down":    keys.KeyPageDown,
	"pgdn":         keys.KeyPageDown,
	"pagedown":     keys.KeyPageDown,
	"insert":       keys.KeyInsert,
	"delete":       keys.KeyDelete,
	"del":          keys.KeyDelete,
	"caps_lock":    keys.KeyCapsLock,
	"capslock":     keys.KeyCapsLock,
	"scroll_lock":  keys.KeyScrollLock,
	"scrolllock":   keys.KeyScrollLock,
	"num_lock":     keys.KeyNumLock,
	"numlock":      keys.KeyNumLock,
	"print_screen": keys.KeyPrintScr,
	"printscreen":  keys.KeyPrintScr,
	"printscr":     keys.KeyPrintScr,
	"pause":        keys.KeyPause,
	"menu":         keys.KeyMenu,

	"kp_0": keys.KeyKP0, "kp_1": keys.KeyKP1, "kp_2": keys.KeyKP2, "kp_3": keys.KeyKP3,
	"kp_4": keys.KeyKP4, "kp_5": keys.KeyKP5, "kp_6": keys.KeyKP6, "kp_7": keys.KeyKP7,
	"kp_8": keys.KeyKP8, "kp_9": keys.KeyKP9,
	"kp_decimal":   keys.KeyKPDecimal,
	"kp_divide":    keys.KeyKPDivide,
	"kp_multiply":  keys.KeyKPMultiply,
	"kp_subtract":  keys.KeyKPSubtract,
	"kp_minus":     keys.KeyKPSubtract,
	"kp_add":       keys.KeyKPAdd,
	"kp_plus":      keys.KeyKPAdd,
	"kp_enter":     keys.KeyKPEnter,
	"kp_equal":     keys.KeyKPEqual,
	"kp_separator": keys.KeyKPSeparator,
	"kp_left":      keys.KeyKPLeft,
	"kp_right":     keys.KeyKPRight,
	"kp_up":        keys.KeyKPUp,
	"kp_down":      keys.KeyKPDown,
	"kp_page_up":   keys.KeyKPPageUp,
	"kp_page_down": keys.KeyKPPageDown,
	"kp_home":      keys.KeyKPHome,
	"kp_end":       keys.KeyKPEnd,
	"kp_insert":    keys.KeyKPInsert,
	"kp_delete":    keys.KeyKPDelete,
	"kp_begin":     keys.KeyKPBegin,

	"media_play":  keys.KeyMediaPlay,
	"media_pause": keys.KeyMediaPause,
	"media_stop":  keys.KeyMediaStop,
	"play":        keys.KeyMediaPlay,
	"pause_media": keys.KeyMediaPause,
	"stop":        keys.KeyMediaStop,

	"left_shift":    keys.KeyLeftShift,
	"left_ctrl":     keys.KeyLeftCtrl,
	"left_control":  keys.KeyLeftCtrl,
	"left_alt":      keys.KeyLeftAlt,
	"left_opt":      keys.KeyLeftAlt,
	"left_super":    keys.KeyLeftSuper,
	"left_cmd":      keys.KeyLeftSuper,
	"right_shift":   keys.KeyRightShift,
	"right_ctrl":    keys.KeyRightCtrl,
	"right_control": keys.KeyRightCtrl,
	"right_alt":     keys.KeyRightAlt,
	"right_opt":     keys.KeyRightAlt,
	"right_super":   keys.KeyRightSuper,
	"right_cmd":     keys.KeyRightSuper,
}

func init() {
	for i := 1; i <= 36; i++ {
		functionalKeyNames[fmt.Sprintf("f%d", i)] = keys.KeyF1 + uint32(i-1)
	}
}

// parseKittyMod resolves a kitty_mod setting such as "ctrl+shift" into a Mods
// bitmask. Empty string means the default "ctrl+shift". Invalid values fall
// back to the default and return an error.
func parseKittyMod(spec string) (keys.Mods, error) {
	if strings.TrimSpace(spec) == "" {
		spec = "ctrl+shift"
	}
	mod, err := parseModifierList(spec)
	if err != nil {
		return keys.Ctrl | keys.Shift, fmt.Errorf("invalid kitty_mod %q: %w", spec, err)
	}
	return mod, nil
}

// parseModifierList parses "+/-" separated modifier names (no kitty_mod
// resolution here; callers handle the kitty_mod token).
func parseModifierList(spec string) (keys.Mods, error) {
	var mods keys.Mods
	parts := strings.Split(spec, "+")
	for _, p := range parts {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		m, ok := modNames[p]
		if !ok {
			return 0, fmt.Errorf("unknown modifier %q", p)
		}
		mods |= m
	}
	return mods, nil
}

// ParseKeyCombo parses a single kitty key combo such as "ctrl+shift+a",
// "kitty_mod+equal" (kitty_mod resolves to the default ctrl+shift) or
// "ctrl+0x61" (native code). Letters are lowercased; a bare key has no
// implicit shift.
func ParseKeyCombo(s string) (KeyCombo, error) {
	return parseKeyCombo(s, "ctrl+shift")
}

// symbolModNames maps the modifier symbol aliases to their modifier name.
var symbolModNames = map[rune]string{
	'⌃': "ctrl",
	'⇧': "shift",
	'⌥': "alt",
	'⌘': "super",
}

// expandSymbolMods rewrites symbol modifier prefixes into name+form, e.g.
// "⌃x" -> "ctrl+x" and "⌃⌘x" -> "ctrl+super+x".
func expandSymbolMods(s string) string {
	if !strings.ContainsRune(s, '⌃') && !strings.ContainsRune(s, '⇧') &&
		!strings.ContainsRune(s, '⌥') && !strings.ContainsRune(s, '⌘') {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if name, ok := symbolModNames[r]; ok {
			b.WriteString(name)
			b.WriteByte('+')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func parseKeyCombo(s string, kittyMod string) (KeyCombo, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return KeyCombo{}, fmt.Errorf("empty key combo")
	}
	s = expandSymbolMods(s)
	// Trailing "+" means the plus key itself (kitty: "ctrl++" -> ctrl+plus).
	if strings.HasSuffix(s, "+") && len(s) > 1 {
		s = s[:len(s)-1] + "plus"
	}
	parts := strings.Split(s, "+")
	var mods keys.Mods
	keyToken := parts[len(parts)-1]
	modTokens := parts[:len(parts)-1]
	if len(modTokens) > 0 || isModifierName(strings.ToLower(keyToken)) {
		// A lone modifier name with no key is invalid unless it is the whole
		// combo meaning the modifier key itself (e.g. "shift" alone is not a
		// key combo in kitty; treat as error).
		for _, t := range modTokens {
			tl := strings.ToLower(strings.TrimSpace(t))
			if tl == "" || tl == "none" {
				continue
			}
			if tl == "kitty_mod" || tl == "kittymod" {
				m, err := parseKittyMod(kittyMod)
				if err != nil {
					return KeyCombo{}, err
				}
				mods |= m
				continue
			}
			m, ok := modNames[tl]
			if !ok {
				return KeyCombo{}, fmt.Errorf("unknown modifier %q in %q", t, s)
			}
			mods |= m
		}
		if len(modTokens) == 0 {
			// The whole string was a modifier name, e.g. "shift" — not a key.
			return KeyCombo{}, fmt.Errorf("%q is a modifier, not a key", s)
		}
		if keyToken == "" {
			return KeyCombo{}, fmt.Errorf("missing key in %q", s)
		}
	}
	key, err := parseKeyName(keyToken)
	if err != nil {
		return KeyCombo{}, fmt.Errorf("%q: %w", s, err)
	}
	if key.Special != keys.KeyNone {
		// Functional key: no rune.
		return KeyCombo{Mods: mods, Special: key.Special}, nil
	}
	r := key.Rune
	// kitty treats an uppercase letter key as the shifted key: "A" is
	// equivalent to shift+a. Normalize to Shift + lowercase rune.
	if r >= 'A' && r <= 'Z' && mods&keys.Shift == 0 {
		mods |= keys.Shift
	}
	if isLetter(r) {
		r = lowerRune(r)
	}
	return KeyCombo{Mods: mods, Rune: r}, nil
}

func isLetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r > 127
}

func lowerRune(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + 32
	}
	return r
}

func isModifierName(name string) bool {
	_, ok := modNames[name]
	return ok || name == "kitty_mod" || name == "kittymod" || name == "none"
}

// parseKeyName resolves one key token: raw 0xNN code, character alias,
// functional name, or a literal single character.
func parseKeyName(tok string) (KeyCombo, error) {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return KeyCombo{}, fmt.Errorf("empty key")
	}
	lower := strings.ToLower(tok)
	if strings.HasPrefix(lower, "0x") {
		v, err := strconv.ParseUint(lower[2:], 16, 32)
		if err != nil || v == 0 {
			return KeyCombo{}, fmt.Errorf("invalid native key code %q", tok)
		}
		// Native codes in the functional range map to the functional key.
		if v >= 57344 && v <= 63743 {
			return KeyCombo{Special: uint32(v)}, nil
		}
		return KeyCombo{Rune: rune(v)}, nil
	}
	if r, ok := charKeyNames[lower]; ok {
		return KeyCombo{Rune: r}, nil
	}
	if code, ok := functionalKeyNames[lower]; ok {
		return KeyCombo{Special: code}, nil
	}
	// Single literal character.
	rs := []rune(tok)
	if len(rs) == 1 {
		return KeyCombo{Rune: rs[0]}, nil
	}
	return KeyCombo{}, fmt.Errorf("unknown key %q", tok)
}

// ParseKeySeq parses a key sequence such as "kitty_mod+p>f" or "ctrl+a".
// When kittyMod is empty the default "ctrl+shift" is used. The kitty_mod
// token inside the sequence resolves to kittyMod.
func ParseKeySeq(s string, kittyMod string) (KeySeq, error) {
	if strings.TrimSpace(kittyMod) == "" {
		kittyMod = "ctrl+shift"
	}
	parts := strings.Split(s, ">")
	seq := make(KeySeq, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil, fmt.Errorf("empty key in sequence %q", s)
		}
		c, err := parseKeyCombo(p, kittyMod)
		if err != nil {
			return nil, err
		}
		seq = append(seq, c)
	}
	return seq, nil
}
