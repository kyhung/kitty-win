package keys

import "strings"

// Mouse event encoding, following kitty's mouse.c (encode_mouse_event_impl).
//
// level is the mouse tracking level: 0 off, 1 button (1000), 2 drag (1002),
// 3 any-event (1003). proto is the reporting protocol: 0 default (X10),
// 1 UTF8 (1005), 2 SGR (1006), 3 urxvt (1015), 4 SGR pixels (1016).
// col, row are 0-based cell coordinates; px, py are 0-based pixel coordinates
// inside the pane (used by proto 4). button is 0 left, 1 middle, 2 right,
// 3 no button (motion), 64 wheel up, 65 wheel down.

// MouseReportable reports whether a mouse event should be sent to the child.
func MouseReportable(level uint8, motion bool, button int) bool {
	if level == 0 {
		return false
	}
	if motion {
		// Any-event tracking reports all motion; drag tracking only while a
		// button is held.
		return level >= 3 || (level == 2 && button >= 0)
	}
	return true
}

// EncodeMouse encodes a mouse event, returning the escape sequence and
// whether the event should be reported.
func EncodeMouse(level, proto uint8, col, row, px, py, button int, release, motion bool, mods Mods) (string, bool) {
	if !MouseReportable(level, motion, button) {
		return "", false
	}
	btn := button
	if motion && btn < 0 {
		btn = 3 // motion without a button
	}
	sgr := proto == 2 || proto == 4
	if release && !sgr {
		btn = 3 // legacy protocols report release as button 3
	}
	if btn < 0 {
		return "", false
	}
	b := btn
	if mods&Shift != 0 {
		b |= 4
	}
	if mods&Alt != 0 {
		b |= 8
	}
	if mods&Ctrl != 0 {
		b |= 16
	}
	if motion {
		b |= 32
	}
	x, y := col+1, row+1
	if proto == 4 {
		x, y = px+1, py+1
	}
	var sb strings.Builder
	switch proto {
	case 2, 4: // SGR (1006) and SGR pixels (1016)
		sb.WriteString("\x1b[<")
		sb.WriteString(itoa(b))
		sb.WriteByte(';')
		sb.WriteString(itoa(x))
		sb.WriteByte(';')
		sb.WriteString(itoa(y))
		if release {
			sb.WriteByte('m')
		} else {
			sb.WriteByte('M')
		}
	case 3: // urxvt (1015)
		sb.WriteString("\x1b[")
		sb.WriteString(itoa(b + 32))
		sb.WriteByte(';')
		sb.WriteString(itoa(x))
		sb.WriteByte(';')
		sb.WriteString(itoa(y))
		sb.WriteByte('M')
	default: // X10 (0) and UTF8 (1005)
		clamp := func(v int) int {
			if v > 222 {
				return 222
			}
			return v
		}
		sb.WriteString("\x1b[M")
		sb.WriteByte(byte(32 + b))
		if proto == 1 {
			sb.WriteString(string(rune(32 + clamp(x))))
			sb.WriteString(string(rune(32 + clamp(y))))
		} else {
			sb.WriteByte(byte(32 + clamp(x)))
			sb.WriteByte(byte(32 + clamp(y)))
		}
	}
	return sb.String(), true
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
