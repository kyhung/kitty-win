package keys

import "testing"

func TestEncodeMouse(t *testing.T) {
	cases := []struct {
		name         string
		level, proto uint8
		col, row     int
		px, py       int
		button       int
		release      bool
		motion       bool
		mods         Mods
		want         string
		wantReport   bool
	}{
		{name: "no tracking", level: 0, proto: 2, col: 5, row: 7, button: 0, wantReport: false},
		{name: "sgr press", level: 1, proto: 2, col: 5, row: 7, button: 0, want: "\x1b[<0;6;8M", wantReport: true},
		{name: "sgr release", level: 1, proto: 2, col: 5, row: 7, button: 0, release: true, want: "\x1b[<0;6;8m", wantReport: true},
		{name: "sgr wheel up", level: 1, proto: 2, col: 1, row: 2, button: 64, want: "\x1b[<64;2;3M", wantReport: true},
		{name: "sgr wheel down", level: 1, proto: 2, col: 1, row: 2, button: 65, want: "\x1b[<65;2;3M", wantReport: true},
		{name: "sgr ctrl click", level: 1, proto: 2, col: 0, row: 0, button: 2, mods: Ctrl, want: "\x1b[<18;1;1M", wantReport: true},
		// any-event tracking (1003) reports hover motion: 3 + 32 = 35
		{name: "1003 hover motion", level: 3, proto: 2, col: 5, row: 7, button: -1, motion: true, want: "\x1b[<35;6;8M", wantReport: true},
		// drag tracking (1002): motion without a button is not reported
		{name: "1002 hover not reported", level: 2, proto: 2, col: 5, row: 7, button: -1, motion: true, wantReport: false},
		// drag tracking with the left button held: 0 + 32 = 32
		{name: "1002 drag with left", level: 2, proto: 2, col: 5, row: 7, button: 0, motion: true, want: "\x1b[<32;6;8M", wantReport: true},
		// right-button drag: 2 + 32 = 34
		{name: "1002 drag with right", level: 2, proto: 2, col: 5, row: 7, button: 2, motion: true, want: "\x1b[<34;6;8M", wantReport: true},
		// button tracking (1000) never reports motion
		{name: "1000 motion not reported", level: 1, proto: 2, col: 5, row: 7, button: 0, motion: true, wantReport: false},
		// legacy X10: release is button 3, coordinates offset by 32
		{name: "x10 press", level: 1, proto: 0, col: 0, row: 0, button: 0, want: "\x1b[M !!", wantReport: true},
		{name: "x10 release", level: 1, proto: 0, col: 0, row: 0, button: 0, release: true, want: "\x1b[M#!!", wantReport: true},
		// urxvt (1015): CSI cb+32;x;yM
		{name: "urxvt press", level: 1, proto: 3, col: 5, row: 7, button: 0, want: "\x1b[32;6;8M", wantReport: true},
		// SGR pixels (1016) uses pixel coordinates
		{name: "sgr pixels", level: 1, proto: 4, col: 5, row: 7, px: 100, py: 200, button: 0, want: "\x1b[<0;101;201M", wantReport: true},
		// UTF8 (1005)
		{name: "utf8 press", level: 1, proto: 1, col: 0, row: 0, button: 0, want: "\x1b[M !!", wantReport: true},
	}
	for _, c := range cases {
		got, ok := EncodeMouse(c.level, c.proto, c.col, c.row, c.px, c.py, c.button, c.release, c.motion, c.mods)
		if ok != c.wantReport {
			t.Errorf("%s: reported=%v want %v", c.name, ok, c.wantReport)
			continue
		}
		if c.wantReport && got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}
