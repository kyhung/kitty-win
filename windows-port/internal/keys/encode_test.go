package keys

import (
	"bytes"
	"fmt"
	"testing"
)

func textKey(r, shifted rune, mods Mods, typ EventType) Key {
	return Key{Rune: r, Shifted: shifted, Mods: mods, Type: typ}
}

func funcKey(k uint32, mods Mods, typ EventType) Key {
	return Key{Special: k, Mods: mods, Type: typ}
}

type encTest struct {
	name  string
	key   Key
	flags uint32
	want  string
}

func runEncTests(t *testing.T, tests []encTest) {
	t.Helper()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(Encode(tc.key, tc.flags)); got != tc.want {
				t.Errorf("Encode(%+v, %d) = %q, want %q", tc.key, tc.flags, got, tc.want)
			}
		})
	}
}

// TestWorkedExamples covers the worked examples table of spec section 1.6.
// Two cells deviate from the spec table because the C source (the designated
// source of truth) and the keyboard-protocol note "the 1 is omitted if there
// are no modifiers" disagree with it: f1 with disambiguate serializes as
// CSI P (key 1 omitted, no other fields), and the ctrl+shift row showing
// code 105 is ctrl+shift+i, not ctrl+shift+a.
func TestWorkedExamples(t *testing.T) {
	runEncTests(t, []encTest{
		{"ctrl+up legacy", funcKey(KeyUp, Ctrl, Press), 0, "\x1b[1;5A"},
		{"ctrl+up disambiguate", funcKey(KeyUp, Ctrl, Press), 1, "\x1b[1;5A"},
		{"shift+up legacy", funcKey(KeyUp, Shift, Press), 0, "\x1b[1;2A"},
		{"shift+up disambiguate", funcKey(KeyUp, Shift, Press), 1, "\x1b[1;2A"},
		{"ctrl+shift+up legacy", funcKey(KeyUp, Ctrl|Shift, Press), 0, "\x1b[1;6A"},
		{"ctrl+shift+up disambiguate", funcKey(KeyUp, Ctrl|Shift, Press), 1, "\x1b[1;6A"},
		{"alt+up legacy", funcKey(KeyUp, Alt, Press), 0, "\x1b[1;3A"},
		{"alt+up disambiguate", funcKey(KeyUp, Alt, Press), 1, "\x1b[1;3A"},
		{"ctrl+shift+a legacy", textKey('a', 'A', Ctrl|Shift, Press), 0, "\x1b[97;6u"},
		{"ctrl+shift+a disambiguate", textKey('a', 'A', Ctrl|Shift, Press), 1, "\x1b[97;6u"},
		{"ctrl+shift+i legacy", textKey('i', 'I', Ctrl|Shift, Press), 0, "\x1b[105;6u"},
		{"ctrl+shift+i disambiguate", textKey('i', 'I', Ctrl|Shift, Press), 1, "\x1b[105;6u"},
		{"ctrl+a legacy", textKey('a', 'A', Ctrl, Press), 0, "\x01"},
		{"ctrl+a disambiguate", textKey('a', 'A', Ctrl, Press), 1, "\x1b[97;5u"},
		{"escape legacy", funcKey(KeyEscape, 0, Press), 0, "\x1b"},
		{"escape disambiguate", funcKey(KeyEscape, 0, Press), 1, "\x1b[27u"},
		{"f1 legacy", funcKey(KeyF1, 0, Press), 0, "\x1bOP"},
		{"f1 disambiguate", funcKey(KeyF1, 0, Press), 1, "\x1b[P"},
		{"ctrl+home legacy", funcKey(KeyHome, Ctrl, Press), 0, "\x1b[1;5H"},
		{"ctrl+home disambiguate", funcKey(KeyHome, Ctrl, Press), 1, "\x1b[1;5H"},
	})
}

func TestLegacyFunctionalKeys(t *testing.T) {
	modsList := []Mods{0, Shift, Ctrl, Alt, Ctrl | Shift}
	rows := []struct {
		key  uint32
		want [5]string
	}{
		{KeyInsert, [5]string{"\x1b[2~", "\x1b[2;2~", "\x1b[2;5~", "\x1b[2;3~", "\x1b[2;6~"}},
		{KeyDelete, [5]string{"\x1b[3~", "\x1b[3;2~", "\x1b[3;5~", "\x1b[3;3~", "\x1b[3;6~"}},
		{KeyPageUp, [5]string{"\x1b[5~", "\x1b[5;2~", "\x1b[5;5~", "\x1b[5;3~", "\x1b[5;6~"}},
		{KeyPageDown, [5]string{"\x1b[6~", "\x1b[6;2~", "\x1b[6;5~", "\x1b[6;3~", "\x1b[6;6~"}},
		{KeyLeft, [5]string{"\x1b[D", "\x1b[1;2D", "\x1b[1;5D", "\x1b[1;3D", "\x1b[1;6D"}},
		{KeyRight, [5]string{"\x1b[C", "\x1b[1;2C", "\x1b[1;5C", "\x1b[1;3C", "\x1b[1;6C"}},
		{KeyUp, [5]string{"\x1b[A", "\x1b[1;2A", "\x1b[1;5A", "\x1b[1;3A", "\x1b[1;6A"}},
		{KeyDown, [5]string{"\x1b[B", "\x1b[1;2B", "\x1b[1;5B", "\x1b[1;3B", "\x1b[1;6B"}},
		{KeyHome, [5]string{"\x1b[H", "\x1b[1;2H", "\x1b[1;5H", "\x1b[1;3H", "\x1b[1;6H"}},
		{KeyEnd, [5]string{"\x1b[F", "\x1b[1;2F", "\x1b[1;5F", "\x1b[1;3F", "\x1b[1;6F"}},
		{KeyF1, [5]string{"\x1bOP", "\x1b[1;2P", "\x1b[1;5P", "\x1b[1;3P", "\x1b[1;6P"}},
		{KeyF2, [5]string{"\x1bOQ", "\x1b[1;2Q", "\x1b[1;5Q", "\x1b[1;3Q", "\x1b[1;6Q"}},
		{KeyF3, [5]string{"\x1bOR", "\x1b[13;2~", "\x1b[13;5~", "\x1b[13;3~", "\x1b[13;6~"}},
		{KeyF4, [5]string{"\x1bOS", "\x1b[1;2S", "\x1b[1;5S", "\x1b[1;3S", "\x1b[1;6S"}},
		{KeyF5, [5]string{"\x1b[15~", "\x1b[15;2~", "\x1b[15;5~", "\x1b[15;3~", "\x1b[15;6~"}},
		{KeyF6, [5]string{"\x1b[17~", "\x1b[17;2~", "\x1b[17;5~", "\x1b[17;3~", "\x1b[17;6~"}},
		{KeyF7, [5]string{"\x1b[18~", "\x1b[18;2~", "\x1b[18;5~", "\x1b[18;3~", "\x1b[18;6~"}},
		{KeyF8, [5]string{"\x1b[19~", "\x1b[19;2~", "\x1b[19;5~", "\x1b[19;3~", "\x1b[19;6~"}},
		{KeyF9, [5]string{"\x1b[20~", "\x1b[20;2~", "\x1b[20;5~", "\x1b[20;3~", "\x1b[20;6~"}},
		{KeyF10, [5]string{"\x1b[21~", "\x1b[21;2~", "\x1b[21;5~", "\x1b[21;3~", "\x1b[21;6~"}},
		{KeyF11, [5]string{"\x1b[23~", "\x1b[23;2~", "\x1b[23;5~", "\x1b[23;3~", "\x1b[23;6~"}},
		{KeyF12, [5]string{"\x1b[24~", "\x1b[24;2~", "\x1b[24;5~", "\x1b[24;3~", "\x1b[24;6~"}},
	}
	var list []encTest
	for _, row := range rows {
		for i, m := range modsList {
			list = append(list, encTest{
				name:  fmt.Sprintf("key %d mods %d", row.key, m),
				key:   funcKey(row.key, m, Press),
				flags: 0,
				want:  row.want[i],
			})
		}
	}
	runEncTests(t, list)
}

func TestLegacySpecialKeys(t *testing.T) {
	// Columns: none, ctrl, alt, shift, ctrl+shift, alt+shift, ctrl+alt.
	modsList := []Mods{0, Ctrl, Alt, Shift, Ctrl | Shift, Alt | Shift, Ctrl | Alt}
	rows := []struct {
		name string
		key  Key
		want [7]string
	}{
		{"Enter", funcKey(KeyEnter, 0, Press), [7]string{"\r", "\r", "\x1b\r", "\r", "\r", "\x1b\r", "\x1b\r"}},
		{"Escape", funcKey(KeyEscape, 0, Press), [7]string{"\x1b", "\x1b", "\x1b\x1b", "\x1b", "\x1b", "\x1b\x1b", "\x1b\x1b"}},
		{"Backspace", funcKey(KeyBackspace, 0, Press), [7]string{"\x7f", "\x08", "\x1b\x7f", "\x7f", "\x08", "\x1b\x7f", "\x1b\x08"}},
		{"Tab", funcKey(KeyTab, 0, Press), [7]string{"\t", "\t", "\x1b\t", "\x1b[Z", "\x1b[Z", "\x1b\x1b[Z", "\x1b\t"}},
		{"Space", textKey(' ', 0, 0, Press), [7]string{" ", "\x00", "\x1b ", " ", "\x00", "\x1b ", "\x1b\x00"}},
	}
	var list []encTest
	for _, row := range rows {
		for i, m := range modsList {
			k := row.key
			k.Mods = m
			list = append(list, encTest{
				name:  fmt.Sprintf("%s mods %d", row.name, m),
				key:   k,
				flags: 0,
				want:  row.want[i],
			})
		}
	}
	runEncTests(t, list)
}

func TestCtrlMapping(t *testing.T) {
	tests := []struct {
		r    rune
		want string
	}{
		{'a', "\x01"}, {'e', "\x05"}, {'i', "\t"}, {'m', "\r"}, {'z', "\x1a"},
		{' ', "\x00"}, {'/', "\x1f"}, {'0', "0"}, {'1', "1"}, {'2', "\x00"},
		{'3', "\x1b"}, {'4', "\x1c"}, {'5', "\x1d"}, {'6', "\x1e"}, {'7', "\x1f"},
		{'8', "\x7f"}, {'9', "9"}, {'?', "\x7f"}, {'@', "\x00"}, {'[', "\x1b"},
		{'\\', "\x1c"}, {']', "\x1d"}, {'^', "\x1e"}, {'_', "\x1f"}, {'~', "\x1e"},
		{'\'', "'"},
	}
	var list []encTest
	for _, tc := range tests {
		list = append(list, encTest{
			name:  fmt.Sprintf("ctrl+%q", tc.r),
			key:   textKey(tc.r, 0, Ctrl, Press),
			flags: 0,
			want:  tc.want,
		})
	}
	runEncTests(t, list)
}

func TestLegacyTextKeys(t *testing.T) {
	runEncTests(t, []encTest{
		{"a plain", textKey('a', 'A', 0, Press), 0, "a"},
		{"a shift", textKey('a', 'A', Shift, Press), 0, "A"},
		{"a alt", textKey('a', 'A', Alt, Press), 0, "\x1ba"},
		{"a ctrl", textKey('a', 'A', Ctrl, Press), 0, "\x01"},
		{"a ctrl+alt", textKey('a', 'A', Ctrl|Alt, Press), 0, "\x1b\x01"},
		{"a shift+alt", textKey('a', 'A', Alt|Shift, Press), 0, "\x1bA"},
		{"a ctrl+shift", textKey('a', 'A', Ctrl|Shift, Press), 0, "\x1b[97;6u"},
		{"a ctrl+alt+shift", textKey('a', 'A', Ctrl|Alt|Shift, Press), 0, "\x1b[97;8u"},
		{"3 shift", textKey('3', '#', Shift, Press), 0, "#"},
		{"3 alt", textKey('3', '#', Alt, Press), 0, "\x1b3"},
		{"3 ctrl", textKey('3', '#', Ctrl, Press), 0, "\x1b"},
		{"3 shift+alt", textKey('3', '#', Alt|Shift, Press), 0, "\x1b#"},
		{"semicolon alt", textKey(';', ':', Alt, Press), 0, "\x1b;"},
		{"semicolon ctrl", textKey(';', ':', Ctrl, Press), 0, ";"},
		{"e-acute plain", textKey('é', 0, 0, Press), 0, "é"},
		{"e-acute alt", textKey('é', 0, Alt, Press), 0, "\x1b[233;3u"},
		{"e-acute ctrl", textKey('é', 0, Ctrl, Press), 0, "\x1b[233;5u"},
	})
}

func TestDECCKM(t *testing.T) {
	ckm := func(k uint32, mods Mods) Key {
		key := funcKey(k, mods, Press)
		key.AppCursorKeys = true
		return key
	}
	runEncTests(t, []encTest{
		{"up", ckm(KeyUp, 0), 0, "\x1bOA"},
		{"down", ckm(KeyDown, 0), 0, "\x1bOB"},
		{"right", ckm(KeyRight, 0), 0, "\x1bOC"},
		{"left", ckm(KeyLeft, 0), 0, "\x1bOD"},
		{"home", ckm(KeyHome, 0), 0, "\x1bOH"},
		{"end", ckm(KeyEnd, 0), 0, "\x1bOF"},
		{"kp begin", ckm(KeyKPBegin, 0), 0, "\x1bOE"},
		{"ctrl+up", ckm(KeyUp, Ctrl), 0, "\x1b[1;5A"},
		{"f1", ckm(KeyF1, 0), 0, "\x1bOP"},
		{"up disambiguate", ckm(KeyUp, 0), 1, "\x1b[A"},
		{"up all keys", ckm(KeyUp, 0), 8, "\x1b[A"},
		{"up no ckm", funcKey(KeyUp, 0, Press), 0, "\x1b[A"},
	})
}

func TestDisambiguate(t *testing.T) {
	aText := textKey('a', 'A', 0, Press)
	aText.Text = []rune("a")
	runEncTests(t, []encTest{
		{"escape", funcKey(KeyEscape, 0, Press), 1, "\x1b[27u"},
		{"ctrl+a", textKey('a', 'A', Ctrl, Press), 1, "\x1b[97;5u"},
		{"alt+a", textKey('a', 'A', Alt, Press), 1, "\x1b[97;3u"},
		{"ctrl+alt+a", textKey('a', 'A', Ctrl|Alt, Press), 1, "\x1b[97;7u"},
		{"shift+alt+a", textKey('a', 'A', Alt|Shift, Press), 1, "\x1b[97;4u"},
		{"ctrl+shift+a", textKey('a', 'A', Ctrl|Shift, Press), 1, "\x1b[97;6u"},
		{"plain a", textKey('a', 'A', 0, Press), 1, "a"},
		{"plain a with text", aText, 1, "a"},
		{"enter", funcKey(KeyEnter, 0, Press), 1, "\r"},
		{"ctrl+enter", funcKey(KeyEnter, Ctrl, Press), 1, "\x1b[13;5u"},
		{"tab", funcKey(KeyTab, 0, Press), 1, "\t"},
		{"shift+tab", funcKey(KeyTab, Shift, Press), 1, "\x1b[9;2u"},
		{"backspace", funcKey(KeyBackspace, 0, Press), 1, "\x7f"},
		{"ctrl+backspace", funcKey(KeyBackspace, Ctrl, Press), 1, "\x1b[127;5u"},
		{"f1", funcKey(KeyF1, 0, Press), 1, "\x1b[P"},
		{"f5", funcKey(KeyF5, 0, Press), 1, "\x1b[15~"},
		{"menu", funcKey(KeyMenu, 0, Press), 1, "\x1b[57363u"},
		{"up", funcKey(KeyUp, 0, Press), 1, "\x1b[A"},
		{"e-acute alt", textKey('é', 0, Alt, Press), 1, "\x1b[233;3u"},
	})
}

func TestEventTypes(t *testing.T) {
	runEncTests(t, []encTest{
		{"a press", textKey('a', 'A', 0, Press), 2, "a"},
		{"a repeat", textKey('a', 'A', 0, Repeat), 2, "\x1b[97;1:2u"},
		{"a release", textKey('a', 'A', 0, Release), 2, "\x1b[97;1:3u"},
		{"shift+a release", textKey('a', 'A', Shift, Release), 2, "\x1b[97;2:3u"},
		{"ctrl+a repeat", textKey('a', 'A', Ctrl, Repeat), 2, "\x1b[97;5:2u"},
		{"ctrl+a release", textKey('a', 'A', Ctrl, Release), 2, "\x1b[97;5:3u"},
		{"enter repeat", funcKey(KeyEnter, 0, Repeat), 2, "\r"},
		{"enter release suppressed", funcKey(KeyEnter, 0, Release), 2, ""},
		{"tab release suppressed", funcKey(KeyTab, 0, Release), 2, ""},
		{"backspace repeat", funcKey(KeyBackspace, 0, Repeat), 2, "\x7f"},
		{"backspace release suppressed", funcKey(KeyBackspace, 0, Release), 2, ""},
		{"up repeat", funcKey(KeyUp, 0, Repeat), 2, "\x1b[1;1:2A"},
		{"up release", funcKey(KeyUp, 0, Release), 2, "\x1b[1;1:3A"},
	})
}

func TestAlternateKeys(t *testing.T) {
	both := textKey('a', 'A', Shift, Press)
	both.Base = 'q'
	ctrlBase := textKey('a', 'A', Ctrl, Press)
	ctrlBase.Base = 'q'
	baseKey := textKey('a', 0, 0, Press)
	baseKey.Base = 'q'
	runEncTests(t, []encTest{
		{"shift+a", textKey('a', 'A', Shift, Press), 4, "\x1b[97:65;2u"},
		{"base layout", baseKey, 4, "\x1b[97::113u"},
		{"shift+base", both, 4, "\x1b[97:65:113;2u"},
		{"plain a no alternates", textKey('a', 'A', 0, Press), 4, "a"},
		{"shift but no shifted", textKey('a', 0, Shift, Press), 4, "a"},
		{"ctrl+a no base", textKey('a', 'A', Ctrl, Press), 4, "\x01"},
		{"ctrl+a with base", ctrlBase, 4, "\x1b[97::113;5u"},
		{"functional key", funcKey(KeyUp, 0, Press), 4, "\x1b[A"},
	})
}

func TestAllKeys(t *testing.T) {
	aText := textKey('a', 'A', 0, Press)
	aText.Text = []rune("a")
	spaceText := textKey(' ', 0, 0, Press)
	spaceText.Text = []rune{' '}
	runEncTests(t, []encTest{
		{"a", textKey('a', 'A', 0, Press), 8, "\x1b[97u"},
		{"a repeat", textKey('a', 'A', 0, Repeat), 8, "\x1b[97u"},
		{"a with text", aText, 8, "\x1b[97u"},
		{"ctrl+a", textKey('a', 'A', Ctrl, Press), 8, "\x1b[97;5u"},
		{"enter", funcKey(KeyEnter, 0, Press), 8, "\x1b[13u"},
		{"ctrl+enter", funcKey(KeyEnter, Ctrl, Press), 8, "\x1b[13;5u"},
		{"tab", funcKey(KeyTab, 0, Press), 8, "\x1b[9u"},
		{"shift+tab", funcKey(KeyTab, Shift, Press), 8, "\x1b[9;2u"},
		{"backspace", funcKey(KeyBackspace, 0, Press), 8, "\x1b[127u"},
		{"left shift", funcKey(KeyLeftShift, 0, Press), 8, "\x1b[57441u"},
		{"caps lock", funcKey(KeyCapsLock, 0, Press), 8, "\x1b[57358u"},
		{"num lock", funcKey(KeyNumLock, 0, Press), 8, "\x1b[57360u"},
		{"up", funcKey(KeyUp, 0, Press), 8, "\x1b[A"},
		{"f1", funcKey(KeyF1, 0, Press), 8, "\x1b[P"},
		{"space with text", spaceText, 8, "\x1b[32u"},
	})
}

func TestReportText(t *testing.T) {
	// Flag 16 is an enhancement of flag 8 and is undefined without it, so it
	// is always tested combined with 8.
	a := textKey('a', 'A', 0, Press)
	a.Text = []rune("a")
	shiftA := textKey('a', 'A', Shift, Press)
	shiftA.Text = []rune("A")
	multi := textKey('a', 'A', 0, Press)
	multi.Text = []rune("AB")
	ctrlA := textKey('a', 'A', Ctrl, Press)
	ctrlA.Text = []rune("a")
	// Upstream adds the text field without a control-code check, so even
	// control text is embedded when flag 16 is set.
	enterCR := funcKey(KeyEnter, 0, Press)
	enterCR.Text = []rune{'\r'}
	runEncTests(t, []encTest{
		{"a with text", a, 8 | 16, "\x1b[97;;97u"},
		{"shift+a with text", shiftA, 8 | 16, "\x1b[97;2;65u"},
		{"multi rune text", multi, 8 | 16, "\x1b[97;;65:66u"},
		{"a without text", textKey('a', 'A', 0, Press), 8 | 16, "\x1b[97u"},
		{"ctrl+a with text", ctrlA, 8 | 16, "\x1b[97;5;97u"},
		{"enter with control text", enterCR, 8 | 16, "\x1b[13;;13u"},
	})
}

func TestSerials(t *testing.T) {
	withSerial := func(k Key, s uint32) Key { k.Serial = s; return k }
	ckmUp := funcKey(KeyUp, 0, Press)
	ckmUp.Serial = 4711
	ckmUp.AppCursorKeys = true
	textA := textKey('a', 'A', 0, Press)
	textA.Serial = 4711
	textA.Text = []rune("a")
	runEncTests(t, []encTest{
		{"ctrl+a disambiguate+serial", withSerial(textKey('a', 'A', Ctrl, Press), 4711), 33, "\x1b[97;5;;4711u"},
		{"up disambiguate+serial", withSerial(funcKey(KeyUp, 0, Press), 4711), 33, "\x1b[1;1;;4711A"},
		{"escape disambiguate+serial", withSerial(funcKey(KeyEscape, 0, Press), 4711), 33, "\x1b[27;1;;4711u"},
		{"f1 disambiguate+serial", withSerial(funcKey(KeyF1, 0, Press), 4711), 33, "\x1b[1;1;;4711P"},
		{"shift+pageup disambiguate+serial", withSerial(funcKey(KeyPageUp, Shift, Press), 4711), 33, "\x1b[5;2;;4711~"},
		{"ctrl+a release eventtypes+serial", withSerial(textKey('a', 'A', Ctrl, Release), 4711), 35, "\x1b[97;5:3;;4711u"},
		{"plain a serial only", textKey('a', 'A', 0, Press), 32, "a"},
		{"ctrl+a serial only", withSerial(textKey('a', 'A', Ctrl, Press), 4711), 32, "\x01"},
		{"up serial only", withSerial(funcKey(KeyUp, 0, Press), 4711), 32, "\x1b[1;1;;4711A"},
		{"up serial only cursor mode", ckmUp, 32, "\x1bOA"},
		{"enter disambiguate+serial", withSerial(funcKey(KeyEnter, 0, Press), 4711), 33, "\r"},
		{"text a allkeys+text+serial", textA, 32 | 8 | 16, "\x1b[97;1;97;4711u"},
	})
}

func TestCombinedFlags(t *testing.T) {
	all := textKey('a', 'A', Shift, Press)
	all.Base = 'q'
	all.Text = []rune("A")
	all.Serial = 4711
	runEncTests(t, []encTest{
		{"all flags shift+a", all, 63, "\x1b[97:65:113;2;65;4711u"},
		{"eventtypes+allkeys up release", funcKey(KeyUp, 0, Release), 2 | 8, "\x1b[1;1:3A"},
		{"alternatekeys+allkeys", textKey('a', 'A', Shift, Press), 4 | 8, "\x1b[97:65;2u"},
		{"text+eventtypes+a release", func() Key {
			k := textKey('a', 'A', 0, Release)
			k.Text = []rune("a")
			return k
		}(), 8 | 16 | 2, "\x1b[97;1:3;97u"},
	})
}

func TestKeypadLegacy(t *testing.T) {
	runEncTests(t, []encTest{
		{"kp0", funcKey(KeyKP0, 0, Press), 0, "0"},
		{"kp5 alt", funcKey(KeyKP5, Alt, Press), 0, "\x1b5"},
		{"kp3 ctrl", funcKey(KeyKP3, Ctrl, Press), 0, "\x1b"},
		{"kp8 ctrl", funcKey(KeyKP8, Ctrl, Press), 0, "\x7f"},
		{"kp enter", funcKey(KeyKPEnter, 0, Press), 0, "\r"},
		{"kp add", funcKey(KeyKPAdd, 0, Press), 0, "+"},
		{"kp decimal", funcKey(KeyKPDecimal, 0, Press), 0, "."},
		{"kp divide", funcKey(KeyKPDivide, 0, Press), 0, "/"},
		{"kp multiply", funcKey(KeyKPMultiply, 0, Press), 0, "*"},
		{"kp subtract", funcKey(KeyKPSubtract, 0, Press), 0, "-"},
		{"kp equal", funcKey(KeyKPEqual, 0, Press), 0, "="},
		{"kp home", funcKey(KeyKPHome, 0, Press), 0, "\x1b[H"},
		{"kp pageup", funcKey(KeyKPPageUp, 0, Press), 0, "\x1b[5~"},
		{"kp begin", funcKey(KeyKPBegin, 0, Press), 0, "\x1b[E"},
		{"kp0 disambiguate", funcKey(KeyKP0, 0, Press), 1, "\x1b[57400u"},
		{"kp pageup ctrl disambiguate", funcKey(KeyKPPageUp, Ctrl, Press), 1, "\x1b[57422;5u"},
		{"kp enter all keys", funcKey(KeyKPEnter, 0, Press), 8, "\x1b[57415u"},
	})
}

func TestModifierKeySuppression(t *testing.T) {
	modKeys := []uint32{KeyLeftShift, KeyRightSuper, KeyLeftCtrl, KeyCapsLock, KeyScrollLock, KeyNumLock}
	var list []encTest
	for _, k := range modKeys {
		for _, flags := range []uint32{0, 1, 2, 4} {
			list = append(list, encTest{
				name:  fmt.Sprintf("key %d flags %d", k, flags),
				key:   funcKey(k, 0, Press),
				flags: flags,
				want:  "",
			})
		}
	}
	runEncTests(t, list)
	runEncTests(t, []encTest{
		{"left shift all keys", funcKey(KeyLeftShift, 0, Press), 8, "\x1b[57441u"},
		{"right super all keys", funcKey(KeyRightSuper, 0, Press), 8, "\x1b[57448u"},
		{"caps lock all keys", funcKey(KeyCapsLock, 0, Press), 8, "\x1b[57358u"},
	})
}

func TestSuppressedEvents(t *testing.T) {
	releaseText := textKey('a', 'A', 0, Release)
	releaseText.Text = []rune("a")
	controlText := Key{Type: Press}
	controlText.Text = []rune{'\r'}
	runEncTests(t, []encTest{
		{"release flags 0", textKey('a', 'A', 0, Release), 0, ""},
		{"release flags 1", textKey('a', 'A', 0, Release), 1, ""},
		{"release flags 4", textKey('a', 'A', 0, Release), 4, ""},
		{"release flags 8", textKey('a', 'A', 0, Release), 8, ""},
		{"release with text flags 0", releaseText, 0, ""},
		{"no key no text", Key{Type: Press}, 0, ""},
		{"no key control text", controlText, 0, ""},
	})
}

func TestEncodeLegacyEquivalence(t *testing.T) {
	// Spot checks that EncodeLegacy really is the legacy encoding.
	spot := []encTest{
		{"f1", funcKey(KeyF1, 0, Press), 0, "\x1bOP"},
		{"insert", funcKey(KeyInsert, 0, Press), 0, "\x1b[2~"},
		{"escape", funcKey(KeyEscape, 0, Press), 0, "\x1b"},
		{"ctrl+a", textKey('a', 'A', Ctrl, Press), 0, "\x01"},
		{"ctrl+shift+a", textKey('a', 'A', Ctrl|Shift, Press), 0, "\x1b[97;6u"},
		{"a", textKey('a', 'A', 0, Press), 0, "a"},
	}
	for _, tc := range spot {
		if got := string(EncodeLegacy(tc.key)); got != tc.want {
			t.Errorf("EncodeLegacy(%+v) = %q, want %q", tc.key, got, tc.want)
		}
	}

	modsList := []Mods{0, Shift, Ctrl, Alt, Ctrl | Shift, Ctrl | Alt, Alt | Shift}
	textRunes := []rune{'a', 'z', '0', '9', ' ', '[', ';', '\'', 'é'}
	for key := uint32(KeyInsert); key <= KeyRightSuper; key++ {
		for _, m := range modsList {
			k := funcKey(key, m, Press)
			if got, want := Encode(k, 0), EncodeLegacy(k); !bytes.Equal(got, want) {
				t.Errorf("Encode(funcKey(%d, %d), 0) = %q, EncodeLegacy = %q", key, m, got, want)
			}
		}
		k := funcKey(key, 0, Release)
		if got, want := Encode(k, 0), EncodeLegacy(k); !bytes.Equal(got, want) {
			t.Errorf("Encode(release key %d, 0) = %q, EncodeLegacy = %q", key, got, want)
		}
	}
	for _, r := range textRunes {
		for _, m := range modsList {
			k := textKey(r, 0, m, Press)
			if got, want := Encode(k, 0), EncodeLegacy(k); !bytes.Equal(got, want) {
				t.Errorf("Encode(textKey(%q, %d), 0) = %q, EncodeLegacy = %q", r, m, got, want)
			}
		}
	}
	for _, k := range []uint32{KeyUp, KeyHome, KeyEnd} {
		key := funcKey(k, Ctrl, Press)
		key.AppCursorKeys = true
		if got, want := Encode(key, 0), EncodeLegacy(key); !bytes.Equal(got, want) {
			t.Errorf("Encode(ckm key %d, 0) = %q, EncodeLegacy = %q", k, got, want)
		}
	}
}
