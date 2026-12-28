package term

// OSC handling: titles, colours, cwd, hyperlinks, clipboard, shell
// integration marks, user vars, notifications. Mirrors kitty's dispatch_osc
// and the related window.py / screen.c handlers.

import (
	"encoding/base64"
	"net/url"
	"strconv"
	"strings"
)

// base64StdEncode is the standard base64 encoding used for OSC 52 replies.
func base64StdEncode(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
}

// handleOSC dispatches a completed OSC sequence. payload is everything after
// "ESC ]", including the OSC number and its terminating ';'.
func (s *Screen) handleOSC(payload []byte) {
	// Parse the leading number (up to 5 digits) and the following ';'.
	i := 0
	for i < len(payload) && i < 5 && payload[i] >= '0' && payload[i] <= '9' {
		i++
	}
	if i == 0 {
		return
	}
	code, err := strconv.Atoi(string(payload[:i]))
	if err != nil {
		return
	}
	data := payload[i:]
	if len(data) > 0 && data[0] == ';' {
		data = data[1:]
	}
	str := string(data)

	switch code {
	case 0, 2:
		s.setTitle(str)
	case 1:
		// Icon name: not stored separately.
	case 4:
		s.osc4(str)
	case 7:
		s.setCwdFromOSC7(str)
	case 8:
		s.setHyperlink(str)
	case 9:
		s.osc9(str)
	case 10, 11, 12, 17, 19, 110, 111, 112, 117, 119:
		s.setDynamicColors(code, str)
	case 22:
		// Pointer shape: read-only store, not exposed; ignored.
	case 52:
		s.osc52(str)
	case 99, 777:
		s.desktopNotify(code, str)
	case 104:
		s.osc104(str)
	case 133:
		s.osc133(str)
	case 1337:
		s.osc1337(str)
	}
	// All other OSC codes are ignored, as in kitty.
}

// setTitle sets the window title (OSC 0/2) and fires OnTitle.
func (s *Screen) setTitle(title string) {
	if title == s.title {
		return
	}
	s.title = title
	s.bump()
	if s.events.OnTitle != nil {
		s.events.OnTitle(title)
	}
}

// ---------------------------------------------------------------------------
// OSC 4 / 104: colour table
// ---------------------------------------------------------------------------

// osc4 handles OSC 4: "idx;colour[;idx;colour]..." with '?' querying.
func (s *Screen) osc4(value string) {
	changed := false
	parts := strings.Split(value, ";")
	if len(parts)%2 != 0 {
		return
	}
	for i := 0; i+1 < len(parts); i += 2 {
		idx, err := strconv.Atoi(parts[i])
		if err != nil || idx < 0 || idx > 255 {
			continue
		}
		spec := parts[i+1]
		if spec == "?" {
			r, g, b := s.palette.resolveColor(s.palette.Colors[idx])
			s.answerColorQuery("4", itoa(idx), r, g, b)
			continue
		}
		if c, ok := parseColorSpec(spec); ok {
			s.palette.setTableColor(idx, c)
			changed = true
		}
	}
	if changed {
		s.bump()
		s.fireColorChange()
	}
}

// osc104 handles OSC 104: reset colours. Empty payload resets the whole
// table; otherwise the listed indices are reset. A '?' token answers a query
// (reply format matches the OSC 4 answer).
func (s *Screen) osc104(value string) {
	if strings.TrimSpace(value) == "" {
		dp := DefaultPalette()
		s.palette.Colors = dp.Colors
		s.bump()
		s.fireColorChange()
		return
	}
	changed := false
	for _, tok := range strings.Split(value, ";") {
		tok = strings.TrimSpace(tok)
		if tok == "?" {
			continue
		}
		idx, err := strconv.Atoi(tok)
		if err != nil || idx < 0 || idx > 255 {
			continue
		}
		dp := DefaultPalette()
		s.palette.Colors[idx] = dp.Colors[idx]
		changed = true
	}
	if changed {
		s.bump()
		s.fireColorChange()
	}
}

// answerColorQuery emits an OSC colour query reply:
// OSC <code>[;idx];rgb:<rrrr>/<gggg>/<bbbb> ST with 16-bit components.
func (s *Screen) answerColorQuery(code, idx string, r, g, b uint8) {
	r16, g16, b16 := uint16(r)|uint16(r)<<8, uint16(g)|uint16(g)<<8, uint16(b)|uint16(b)<<8
	payload := code
	if idx != "" {
		payload += ";" + idx
	}
	payload += ";rgb:" + hex4(r16) + "/" + hex4(g16) + "/" + hex4(b16)
	s.appendResp([]byte("\x1b]" + payload + "\x1b\\"))
}

func hex4(v uint16) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[v>>12], digits[(v>>8)&0xF], digits[(v>>4)&0xF], digits[v&0xF]})
}

// ---------------------------------------------------------------------------
// OSC 10/11/12 (+110/111/112): dynamic colours
// ---------------------------------------------------------------------------

// setDynamicColors handles OSC 10-12, 17, 19 and their reset codes 110-112,
// 117, 119. Multiple ';'-separated values apply to consecutive codes. Reset
// codes ignore their values. Queries ('?') are answered for codes < 100.
func (s *Screen) setDynamicColors(code int, value string) {
	changed := false
	for _, val := range strings.Split(value, ";") {
		w := dynamicColorCode(code)
		if w == 0 {
			code++
			continue
		}
		switch {
		case val == "?" && code < 100:
			r, g, b := s.palette.resolveColor(s.dynamicColor(w))
			s.answerColorQuery(itoa(code), "", r, g, b)
		case code >= 100 || val == "":
			// Reset codes ignore their values; an empty value resets too.
			s.setDynamicColor(w, s.configuredDynamicColor(w))
			changed = true
		default:
			if c, ok := parseColorSpec(val); ok {
				s.setDynamicColor(w, c)
				changed = true
			}
		}
		code++
	}
	if changed {
		s.bump()
		s.fireColorChange()
	}
}

// configuredDynamicColor returns the palette slot's base (configured) colour.
func (s *Screen) configuredDynamicColor(w int) Color {
	switch w {
	case 1:
		return s.configured.FG
	case 2:
		return s.configured.BG
	case 3:
		return s.configured.Cursor
	}
	return Color{}
}

// dynamicColorCode maps an OSC code to a palette slot: 1 = FG, 2 = BG,
// 3 = Cursor. Returns 0 for codes with no palette slot (17/19 selection
// colours are not in the Palette type).
func dynamicColorCode(code int) int {
	switch code {
	case 10, 110:
		return 1
	case 11, 111:
		return 2
	case 12, 112:
		return 3
	}
	return 0
}

func (s *Screen) dynamicColor(w int) Color {
	switch w {
	case 1:
		return s.palette.FG
	case 2:
		return s.palette.BG
	case 3:
		return s.palette.Cursor
	}
	return Color{}
}

func (s *Screen) setDynamicColor(w int, c Color) {
	switch w {
	case 1:
		s.palette.FG = c
	case 2:
		s.palette.BG = c
	case 3:
		s.palette.Cursor = c
	}
}

func (s *Screen) fireColorChange() {
	if s.events.OnColorChange != nil {
		s.events.OnColorChange()
	}
}

// ---------------------------------------------------------------------------
// Colour parsing
// ---------------------------------------------------------------------------

// parseColorSpec parses the colour formats kitty's to_color accepts (minus
// named colours): #rgb, #rrggbb, #rrrgggbbb, #rrrrggggbbbb, rgb:rr/gg/bb
// and rgb:rrrr/gggg/bbbb (4-digit components use the high byte).
func parseColorSpec(spec string) (Color, bool) {
	if len(spec) == 0 {
		return Color{}, false
	}
	if spec[0] == '#' {
		hex := spec[1:]
		switch len(hex) {
		case 3:
			r, ok1 := hexByte(hex[0], hex[0])
			g, ok2 := hexByte(hex[1], hex[1])
			b, ok3 := hexByte(hex[2], hex[2])
			if ok1 && ok2 && ok3 {
				return RGBColor(r, g, b), true
			}
		case 6:
			r, ok1 := hexByte(hex[0], hex[1])
			g, ok2 := hexByte(hex[2], hex[3])
			b, ok3 := hexByte(hex[4], hex[5])
			if ok1 && ok2 && ok3 {
				return RGBColor(r, g, b), true
			}
		case 9:
			r, _ := hexByte(hex[0], hex[1])
			g, _ := hexByte(hex[3], hex[4])
			b, _ := hexByte(hex[6], hex[7])
			return RGBColor(r, g, b), true
		case 12:
			r, _ := hexByte(hex[0], hex[1])
			g, _ := hexByte(hex[3], hex[4])
			b, _ := hexByte(hex[6], hex[7])
			return RGBColor(r, g, b), true
		}
		return Color{}, false
	}
	if strings.HasPrefix(spec, "rgb:") {
		rest := spec[4:]
		comps := strings.Split(rest, "/")
		if len(comps) != 3 {
			return Color{}, false
		}
		var vals [3]uint8
		for i, c := range comps {
			switch len(c) {
			case 2:
				v, ok := hexByte(c[0], c[1])
				if !ok {
					return Color{}, false
				}
				vals[i] = v
			case 4:
				v, _ := hexByte(c[0], c[1])
				vals[i] = v
			default:
				return Color{}, false
			}
		}
		return RGBColor(vals[0], vals[1], vals[2]), true
	}
	return Color{}, false
}

func hexByte(hi, lo byte) (uint8, bool) {
	h, okh := hexVal(hi)
	l, okl := hexVal(lo)
	if !okh || !okl {
		return 0, false
	}
	return h<<4 | l, true
}

func hexVal(b byte) (uint8, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	}
	return 0, false
}

// ---------------------------------------------------------------------------
// OSC 7 / 9;9: cwd
// ---------------------------------------------------------------------------

// setCwdFromOSC7 handles OSC 7 (a URI). The reported cwd is the parsed path,
// as kitty's path_from_osc7_url.
func (s *Screen) setCwdFromOSC7(uri string) {
	s.reportCwd(pathFromOSC7URL(uri))
}

// pathFromOSC7URL extracts the path from an OSC 7 URL, matching kitty's
// utils.path_from_osc7_url.
func pathFromOSC7URL(urlStr string) string {
	ans := ""
	if strings.HasPrefix(urlStr, "kitty-shell-cwd://") {
		parts := strings.SplitN(urlStr, "/", 4)
		if len(parts) == 4 {
			ans = "/" + parts[3]
		}
	}
	if strings.HasPrefix(urlStr, "file://") {
		rest := urlStr[len("file://"):]
		// Strip query/fragment.
		if j := strings.IndexAny(rest, "?#"); j >= 0 {
			rest = rest[:j]
		}
		// Strip the authority: file:///path -> /path, file://host/path -> /path.
		if !strings.HasPrefix(rest, "/") {
			if j := strings.Index(rest, "/"); j >= 0 {
				rest = rest[j:]
			} else {
				rest = ""
			}
		}
		if decoded, err := url.PathUnescape(rest); err == nil {
			ans = decoded
		} else {
			ans = rest
		}
	}
	return strings.ReplaceAll(ans, "\x00", "")
}

// reportCwd stores and reports a working directory change.
func (s *Screen) reportCwd(path string) {
	if path == s.cwd {
		return
	}
	s.cwd = path
	s.bump()
	if s.events.OnCwd != nil {
		s.events.OnCwd(path)
	}
}

// ---------------------------------------------------------------------------
// OSC 8: hyperlinks
// ---------------------------------------------------------------------------

// setHyperlink handles OSC 8: "params;uri". An empty uri deactivates the
// hyperlink. params may contain "id=<str>".
func (s *Screen) setHyperlink(payload string) {
	boundary := strings.Index(payload, ";")
	if boundary < 0 {
		return // malformed
	}
	params := payload[:boundary]
	uri := payload[boundary+1:]
	if uri == "" {
		s.activeHyperlink = 0
		return
	}
	id := ""
	for _, tok := range strings.Split(params, ":") {
		if len(tok) > 3 && strings.HasPrefix(tok, "id=") {
			id = tok[3:]
			break
		}
	}
	key := id + ":" + uri
	if hid, ok := s.hyperlinks[key]; ok {
		s.activeHyperlink = hid
		return
	}
	if s.hyperlinkCount >= 0xFFFFFFFE {
		s.activeHyperlink = 0
		return
	}
	if s.hyperlinks == nil {
		s.hyperlinks = make(map[string]uint32)
	}
	s.hyperlinkCount++
	s.hyperlinks[key] = s.hyperlinkCount
	for int(s.hyperlinkCount) > len(s.hyperlinkURLs) {
		s.hyperlinkURLs = append(s.hyperlinkURLs, "")
	}
	s.hyperlinkURLs[s.hyperlinkCount-1] = uri
	s.activeHyperlink = s.hyperlinkCount
}

// ---------------------------------------------------------------------------
// OSC 9 / 99 / 777: notifications
// ---------------------------------------------------------------------------

func (s *Screen) osc9(payload string) {
	if strings.HasPrefix(payload, "9;") {
		// ConEmu cwd reporting: OSC 9;9;path
		path := payload[2:]
		if len(path) >= 2 && path[0] == '"' && path[len(path)-1] == '"' {
			path = path[1 : len(path)-1]
		}
		if len(path) > 0 && path[0] == '/' {
			s.reportCwd(path)
		}
		return
	}
	// ConEmu OSC 9 notification: the payload is the title.
	if s.events.OnNotification != nil {
		s.events.OnNotification("", payload)
	}
}

func (s *Screen) desktopNotify(code int, payload string) {
	switch code {
	case 777:
		if !strings.HasPrefix(payload, "notify;") {
			return
		}
		payload = payload[len("notify;"):]
		title, body, _ := strings.Cut(payload, ";")
		if s.events.OnNotification != nil {
			s.events.OnNotification(title, body)
		}
	case 99:
		// iTerm2 style: "params;base64payload". Best-effort: the base64
		// payload is the last ';'-separated token; extract title/body from
		// the plist-ish content.
		parts := strings.Split(payload, ";")
		if len(parts) < 2 {
			return
		}
		b64 := parts[len(parts)-1]
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
		if err != nil {
			return
		}
		title := extractXMLTag(string(data), "title")
		body := extractXMLTag(string(data), "body")
		if s.events.OnNotification != nil {
			s.events.OnNotification(title, body)
		}
	}
}

// extractXMLTag extracts the content of <tag>...</tag> (best effort).
func extractXMLTag(s, tag string) string {
	open := "<" + tag + ">"
	close := "</" + tag + ">"
	i := strings.Index(s, open)
	if i < 0 {
		return ""
	}
	i += len(open)
	j := strings.Index(s[i:], close)
	if j < 0 {
		return ""
	}
	return s[i : i+j]
}

// ---------------------------------------------------------------------------
// OSC 52: clipboard
// ---------------------------------------------------------------------------

// osc52 handles OSC 52: "sel;data" where data is base64 or "?" (query).
func (s *Screen) osc52(payload string) {
	idx := strings.Index(payload, ";")
	var where, data string
	if idx >= 0 {
		where = payload[:idx]
		data = payload[idx+1:]
	} else {
		where = payload
	}
	if s.events.OnClipboard == nil {
		return
	}
	if data == "?" {
		s.events.OnClipboard(where, nil, true)
		return
	}
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		// Invalid base64: kitty discards the request silently.
		return
	}
	s.events.OnClipboard(where, decoded, false)
}

// ---------------------------------------------------------------------------
// OSC 133: shell integration marks
// ---------------------------------------------------------------------------

// osc133 handles shell prompt marking: A (prompt start), A;k=s (secondary),
// C (output start), D (command finished). Unknown sub-commands are ignored.
func (s *Screen) osc133(payload string) {
	if len(payload) == 0 || s.cy >= s.rows {
		return
	}
	line := s.lineAt(s.cy)
	switch payload[0] {
	case 'A':
		pk := PromptStart
		for _, tok := range strings.Split(payload[1:], ";") {
			if tok == "k=s" {
				pk = PromptSecondary
			}
			// redraw=0, special_key=1, click_events=1/2: not needed.
		}
		line.Prompt = pk
		s.bump()
	case 'C':
		line.Prompt = PromptOutputStart
		s.bump()
	case 'D':
		// Command finished: no visible state.
	}
}

// ---------------------------------------------------------------------------
// OSC 1337: user vars
// ---------------------------------------------------------------------------

// osc1337 handles OSC 1337;SetUserVar=key=<base64>.
func (s *Screen) osc1337(payload string) {
	for _, record := range strings.Split(payload, ";") {
		key, val, hasVal := strings.Cut(record, "=")
		if key != "SetUserVar" || !hasVal {
			continue
		}
		ukey, uval, hasEqual := strings.Cut(val, "=")
		if !hasEqual {
			// Deletion: report with an empty value (the frozen callback
			// signature cannot express deletion).
			if s.events.OnUserVar != nil {
				s.events.OnUserVar(ukey, "")
			}
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(uval)
		if err != nil {
			continue
		}
		if s.events.OnUserVar != nil {
			s.events.OnUserVar(ukey, string(decoded))
		}
	}
}
