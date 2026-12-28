package config

import (
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// maxIncludeDepth guards against runaway include recursion (the task spec
// requires depth > 10 to be refused; kitty itself only guards cycles).
const maxIncludeDepth = 10

// parser holds state for one Parse run. pass1 is a lightweight scan that
// only looks for kitty_mod and clear_all_shortcuts (recursing through
// includes) so default maps can be resolved before user maps are applied.
type parser struct {
	cfg      *Config
	seen     map[string]bool // absolute include paths already parsed (cycle guard)
	seenEnv  map[string]bool // envinclude variable names already parsed
	depth    int
	pass1    bool
	warnings []string
}

func (p *parser) warn(format string, args ...any) {
	if p.pass1 {
		// Warnings are re-emitted during the real pass; do not duplicate.
		return
	}
	p.warnings = append(p.warnings, fmt.Sprintf(format, args...))
}

// ParseFile reads and parses a kitty.conf file. A missing file is an error.
func ParseFile(filePath string) (*Config, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	return Parse(string(data), filePath)
}

// Parse parses kitty.conf text. path is only used for diagnostics and for
// resolving `include` statements (relative to the file's directory).
func Parse(text string, path string) (*Config, error) {
	cfg := Default()
	cfg.Path = path
	baseDir := "."
	if path != "" {
		baseDir = filepath.Dir(path)
	}

	// Pass 1: find kitty_mod and clear_all_shortcuts anywhere in the config
	// tree, so the default key bindings can be resolved with the right mod.
	p1 := &parser{cfg: cfg, seen: map[string]bool{}, seenEnv: map[string]bool{}, pass1: true}
	p1.parseText(text, baseDir)

	// At this point every map in cfg is a default (resolved against the
	// default ctrl+shift). Rebuild them if the user changed kitty_mod or
	// cleared all shortcuts.
	defMods, _ := parseKittyMod("ctrl+shift")
	curMods, _ := parseKittyMod(cfg.KittyMod)
	if cfg.ClearAllShortcuts {
		cfg.Maps = nil
	} else if curMods != defMods {
		cfg.Maps = nil
		cfg.addDefaultMaps(cfg.KittyMod)
	}

	// Pass 2: full parse; user options and maps come after the defaults so
	// they override them (last-wins in Lookup).
	p2 := &parser{cfg: cfg, seen: map[string]bool{}, seenEnv: map[string]bool{}}
	p2.parseText(text, baseDir)
	cfg.Warnings = append(cfg.Warnings, p2.warnings...)
	return cfg, nil
}

// parseText parses a chunk of config text, recursing into includes.
func (p *parser) parseText(text string, baseDir string) {
	for _, line := range logicalLines(text) {
		key, val, ok := splitDirective(line)
		if !ok {
			p.warn("Ignoring invalid config line: %q", line)
			continue
		}
		p.directive(key, val, baseDir)
	}
}

// logicalLines splits text into logical lines: it drops comments (a # that is
// the first non-whitespace character), joins continuation lines (a line whose
// first non-whitespace character is \) onto the previous line, and trims
// whitespace.
func logicalLines(text string) []string {
	var out []string
	var cur string
	flush := func() {
		s := strings.TrimSpace(cur)
		if s != "" && !strings.HasPrefix(s, "#") {
			out = append(out, s)
		}
		cur = ""
	}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r")
		t := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(t, "\\") {
			cur = strings.TrimRight(cur, " \t") + t[1:]
			continue
		}
		flush()
		cur = t
	}
	flush()
	return out
}

// splitDirective splits a logical line into `key value` (kitty's key_pat:
// an identifier followed by whitespace and a value).
func splitDirective(line string) (key, val string, ok bool) {
	i := 0
	for i < len(line) && isIdentChar(line[i]) {
		i++
	}
	if i == 0 || !isIdentStart(line[0]) {
		return "", "", false
	}
	key = line[:i]
	rest := line[i:]
	rest = strings.TrimLeft(rest, " \t")
	if rest == "" {
		return "", "", false
	}
	return key, rest, true
}

func isIdentStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isIdentChar(c byte) bool {
	return isIdentStart(c) || c >= '0' && c <= '9' || c == '_' || c == '-'
}

// directive dispatches one `key value` line.
func (p *parser) directive(key, val, baseDir string) {
	switch key {
	case "include", "globinclude", "envinclude", "geninclude":
		p.handleInclude(key, val, baseDir)
		return
	}
	if p.pass1 {
		switch key {
		case "kitty_mod":
			p.setKittyMod(val)
		case "clear_all_shortcuts":
			if b, ok := parseBool(val); ok {
				p.cfg.ClearAllShortcuts = b
			} else {
				p.warn("Invalid value for clear_all_shortcuts: %q", val)
			}
		}
		return
	}
	switch key {
	case "kitty_mod":
		p.setKittyMod(val)
		return
	case "map":
		p.handleMap(val)
		return
	case "symbol_map":
		p.handleSymbolMap(val)
		return
	case "action_alias":
		p.handleActionAlias(val)
		return
	case "env":
		p.handleEnv(val)
		return
	case "clear_all_shortcuts":
		if b, ok := parseBool(val); ok {
			p.cfg.ClearAllShortcuts = b
		} else {
			p.warn("Invalid value for clear_all_shortcuts: %q", val)
		}
		return
	}
	p.setOption(key, val)
}

func (p *parser) setKittyMod(val string) {
	mod, err := parseKittyMod(val)
	if err != nil {
		p.warn("%v", err)
		return
	}
	p.cfg.KittyMod = strings.TrimSpace(val)
	_ = mod
}

// handleInclude implements include/globinclude/envinclude/geninclude.
func (p *parser) handleInclude(key, val, baseDir string) {
	val = strings.TrimSpace(val)
	if val == "" {
		p.warn("%s with empty path", key)
		return
	}
	val = os.ExpandEnv(val)
	if val == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			val = home
		}
	} else if strings.HasPrefix(val, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			val = filepath.Join(home, val[2:])
		}
	}
	switch key {
	case "include":
		p.includeFile(val, baseDir)
	case "globinclude":
		pattern := val
		if !filepath.IsAbs(val) {
			pattern = filepath.Join(baseDir, val)
		}
		matches, err := filepath.Glob(pattern)
		if err != nil {
			p.warn("Invalid globinclude pattern %q: %v", val, err)
			return
		}
		sort.Strings(matches)
		for _, m := range matches {
			p.includeFile(m, filepath.Dir(m))
		}
	case "envinclude":
		env := os.Environ()
		names := make([]string, 0, len(env))
		byName := map[string]string{}
		for _, e := range env {
			name, value, _ := strings.Cut(e, "=")
			byName[name] = value
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			match, err := path.Match(val, name)
			if err != nil || !match {
				continue
			}
			if p.seenEnv[name] {
				continue
			}
			p.seenEnv[name] = true
			p.parseText(byName[name], baseDir)
		}
	case "geninclude":
		p.warn("geninclude is not supported, ignoring %q", val)
	}
}

// includeFile parses one included config file with cycle and depth guards.
func (p *parser) includeFile(filePath string, baseDir string) {
	if !filepath.IsAbs(filePath) {
		filePath = filepath.Join(baseDir, filePath)
	}
	filePath = filepath.Clean(filePath)
	if p.seen[filePath] {
		return // cycle or duplicate include
	}
	if p.depth >= maxIncludeDepth {
		p.warn("Include depth exceeded (%d) at %q, ignoring", maxIncludeDepth, filePath)
		return
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		p.warn("Could not read included config file %q: %v", filePath, err)
		return
	}
	p.seen[filePath] = true
	p.depth++
	p.parseText(string(data), filepath.Dir(filePath))
	p.depth--
}

// ---- option values ----

func parseBool(val string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "yes", "true", "y", "1":
		return true, true
	case "no", "false", "n", "0":
		return false, true
	}
	return false, false
}

// parseFontSize handles the optional px suffix.
func parseFontSize(val string) (size float64, px bool, ok bool) {
	s := strings.TrimSpace(val)
	lower := strings.ToLower(s)
	if strings.HasSuffix(lower, "px") {
		px = true
		s = strings.TrimSpace(s[:len(s)-2])
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 {
		return 0, px, false
	}
	return f, px, true
}

// parseEdgeWidths parses 1-4 edge widths in CSS order (top right bottom
// left). Values are points; they are converted to pixels at 96 dpi.
func parseEdgeWidths(val string) ([4]int, bool) {
	var out [4]int
	parts := strings.Fields(val)
	if len(parts) == 0 || len(parts) > 4 {
		return out, false
	}
	vals := make([]float64, len(parts))
	for i, p := range parts {
		f, err := strconv.ParseFloat(p, 64)
		if err != nil || f < 0 {
			return out, false
		}
		vals[i] = f
	}
	var top, right, bottom, left float64
	switch len(vals) {
	case 1:
		top, right, bottom, left = vals[0], vals[0], vals[0], vals[0]
	case 2:
		top, bottom, right, left = vals[0], vals[0], vals[1], vals[1]
	case 3:
		top, right, bottom, left = vals[0], vals[1], vals[2], vals[1]
	case 4:
		top, right, bottom, left = vals[0], vals[1], vals[2], vals[3]
	}
	toPx := func(f float64) int { return int(math.Round(f * 96.0 / 72.0)) }
	out = [4]int{toPx(top), toPx(right), toPx(bottom), toPx(left)}
	return out, true
}

// parseWindowDimension handles initial_window_width/height values: an integer
// pixel count or `cN` cells.
func parseWindowDimension(val string) (n int, cells bool, ok bool) {
	s := strings.TrimSpace(val)
	if strings.HasPrefix(strings.ToLower(s), "c") {
		n, err := strconv.Atoi(strings.TrimSpace(s[1:]))
		if err != nil || n <= 0 {
			return 0, true, false
		}
		return n, true, true
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, false, false
	}
	return n, false, true
}

// parseCursorShape maps a cursor shape name to its Config index.
func parseCursorShape(val string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "block":
		return 0, true
	case "beam":
		return 1, true
	case "underline":
		return 2, true
	}
	return 0, false
}

// parseSymbolMap parses `U+xxxx[-U+yyyy][,U+...] Family Name...` and
// accumulates the ranges into cfg.SymbolMaps.
func (p *parser) handleSymbolMap(val string) {
	fields := strings.Fields(val)
	i := 0
	// Leading fields that consist entirely of comma-separated codepoint
	// ranges are ranges; the first field that is not is the font family.
	for i < len(fields) && allSymbolRanges(fields[i]) {
		i++
	}
	if i == 0 {
		p.warn("symbol_map: missing codepoint range in %q", val)
		return
	}
	family := strings.Join(fields[i:], " ")
	if family == "" {
		p.warn("symbol_map: missing font family in %q", val)
		return
	}
	for _, tok := range fields[:i] {
		for _, part := range strings.Split(tok, ",") {
			if part == "" {
				continue
			}
			start, end, ok := parseSymbolRange(part)
			if !ok {
				p.warn("symbol_map: invalid codepoint range %q", part)
				continue
			}
			p.cfg.SymbolMaps = append(p.cfg.SymbolMaps, SymbolMap{Start: start, End: end, Family: family})
		}
	}
}

// allSymbolRanges reports whether tok is a non-empty comma-separated list of
// valid codepoint ranges.
func allSymbolRanges(tok string) bool {
	parts := strings.Split(tok, ",")
	if len(parts) == 0 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		if _, _, ok := parseSymbolRange(part); !ok {
			return false
		}
	}
	return true
}

func parseSymbolRange(tok string) (start, end rune, ok bool) {
	if !strings.HasPrefix(tok, "U+") && !strings.HasPrefix(tok, "u+") {
		return 0, 0, false
	}
	tok = tok[2:]
	dash := strings.IndexByte(tok, '-')
	var s, e string
	if dash < 0 {
		s, e = tok, tok
	} else {
		s, e = tok[:dash], tok[dash+1:]
		if strings.HasPrefix(strings.ToUpper(e), "U+") {
			e = e[2:]
		}
	}
	sv, err1 := strconv.ParseUint(s, 16, 32)
	ev, err2 := strconv.ParseUint(e, 16, 32)
	if err1 != nil || err2 != nil || sv == 0 || ev == 0 || sv > ev {
		return 0, 0, false
	}
	return rune(sv), rune(ev), true
}

// handleMap parses one `map` directive: optional --options, a key sequence,
// then an optional action. A map with no action unmaps the key.
func (p *parser) handleMap(val string) {
	fields := strings.Fields(val)
	// Strip leading map options (--allow-fallback=..., --timeout, --mode...).
	idx := 0
	for idx < len(fields) && strings.HasPrefix(fields[idx], "--") {
		opt := fields[idx]
		name := strings.TrimLeft(opt, "-")
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			name = name[:eq]
		}
		switch name {
		case "new_mode", "mode":
			p.warn("map key modes are not supported, ignoring %q", opt)
		}
		idx++
	}
	if idx >= len(fields) {
		p.warn("map: missing key sequence in %q", val)
		return
	}
	combo := fields[idx]
	rest := strings.Join(fields[idx+1:], " ")
	seq, err := ParseKeySeq(combo, p.cfg.KittyMod)
	if err != nil {
		p.warn("map: %v (ignoring %q)", err, val)
		return
	}
	km := KeyMap{Seq: seq, Action: "", Raw: val}
	if rest != "" {
		parts := strings.Fields(rest)
		km.Action = parts[0]
		if len(parts) > 1 {
			km.Args = parts[1:]
		}
	}
	p.cfg.Maps = append(p.cfg.Maps, km)
}

func (p *parser) handleActionAlias(val string) {
	fields := strings.Fields(val)
	if len(fields) == 0 {
		p.warn("action_alias: missing name in %q", val)
		return
	}
	aa := ActionAlias{Name: fields[0]}
	if len(fields) > 1 {
		aa.Args = fields[1:]
	}
	p.cfg.ActionAliases = append(p.cfg.ActionAliases, aa)
}

func (p *parser) handleEnv(val string) {
	name, value, ok := strings.Cut(val, "=")
	if !ok || strings.TrimSpace(name) == "" {
		p.warn("env: expected NAME=VALUE, got %q", val)
		return
	}
	if p.cfg.Env == nil {
		p.cfg.Env = map[string]string{}
	}
	p.cfg.Env[strings.TrimSpace(name)] = value
}

// knownIgnored lists valid kitty options that have no Config field and are
// accepted silently (or with a warning, per the task) instead of producing an
// "unknown option" warning.
var knownIgnored = map[string]bool{
	"modify_font":                     true,
	"box_drawing_scale":               true,
	"background_tint":                 true,
	"dim_opacity":                     true,
	"inactive_text_alpha":             true,
	"dynamic_background_opacity":      true,
	"allow_remote_control":            true,
	"startup_session":                 true,
	"shell_integration":               true,
	"open_url_with":                   true,
	"scrollback_pager":                true,
	"scrollback_pager_history_size":   true,
	"scrollback_fill_enlarged_window": true,
	"scrollbar_border":                true,
	"scrollbar_handle_width":          true,
	"scrollbar_handle_color":          true,
	"scrollbar_track_width":           true,
	"scrollbar_track_color":           true,
	"scrollbar_color":                 true,
	"tab_switch_strategy":             true,
	"tab_fade":                        true,
	"tab_bar_margin_color":            true,
	"window_resize_step_cells":        true,
	"window_resize_step_lines":        true,
	"resize_in_steps":                 true,
	"map_timeout":                     true,
	"mouse_map":                       true,
	"touch_scroll_multiplier":         true,
	"cursor_trail":                    true,
	"cursor_trail_start_threshold":    true,
	"cursor_trail_decay":              true,
	"background_image":                true,
	"background_image_layout":         true,
	"background_image_opacity":        true,
	"layout":                          true,
	"linear":                          true,
	"tint":                            true,
	"tint_gaps":                       true,
	"allow_suppress_split":            true,
	"allow_cloning":                   true,
	"clone_group_size":                true,
	"window_match_titlebar":           true,
	"x11_resize_border_width":         true,
}

// setOption applies a normal option (last-wins). Unknown options produce a
// warning, never an error.
func (p *parser) setOption(key, val string) {
	cfg := p.cfg
	color := func(name string, dst *Color) {
		if strings.EqualFold(val, "none") {
			return
		}
		c, ok := parseColor(val)
		if !ok {
			p.warn("Invalid color for %s: %q", name, val)
			return
		}
		*dst = c
	}
	floatOpt := func(name string, dst *float64) {
		f, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
		if err != nil {
			p.warn("Invalid value for %s: %q", name, val)
			return
		}
		*dst = f
	}
	switch key {
	// fonts
	case "font_family":
		cfg.FontFamily = strings.TrimSpace(val)
	case "bold_font":
		cfg.BoldFont = strings.TrimSpace(val)
	case "italic_font":
		cfg.ItalicFont = strings.TrimSpace(val)
	case "bold_italic_font":
		cfg.BoldItalicFont = strings.TrimSpace(val)
	case "font_size":
		f, px, ok := parseFontSize(val)
		if !ok {
			p.warn("Invalid value for font_size: %q", val)
			return
		}
		cfg.FontSize = f
		if px {
			cfg.FontSizePx = f
		}
	case "line_height":
		f, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
		if err != nil || f <= 0 {
			p.warn("Invalid value for line_height: %q", val)
			return
		}
		cfg.LineHeight = f
	case "disable_ligatures":
		switch strings.ToLower(strings.TrimSpace(val)) {
		case "never", "always", "cursor":
			cfg.DisableLigatures = strings.ToLower(strings.TrimSpace(val))
		default:
			p.warn("Invalid value for disable_ligatures: %q", val)
		}
	case "modify_font":
		p.warn("modify_font is not supported, ignoring %q", val)

	// colours
	case "foreground":
		color(key, &cfg.Foreground)
	case "background":
		color(key, &cfg.Background)
	case "background_opacity":
		f, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
		if err != nil || f < 0 || f > 1 {
			p.warn("Invalid value for background_opacity: %q", val)
			return
		}
		cfg.BackgroundOpacity = f
	case "cursor":
		color(key, &cfg.Cursor)
	case "cursor_text_color":
		if strings.EqualFold(strings.TrimSpace(val), "background") {
			cfg.CursorTextColor = cfg.Background
			return
		}
		color(key, &cfg.CursorTextColor)
	case "selection_foreground":
		color(key, &cfg.SelectionForeground)
	case "selection_background":
		color(key, &cfg.SelectionBackground)
	case "active_border_color":
		color(key, &cfg.ActiveBorderColor)
	case "inactive_border_color":
		color(key, &cfg.InactiveBorderColor)
	case "active_tab_foreground":
		color(key, &cfg.ActiveTabForeground)
	case "active_tab_background":
		color(key, &cfg.ActiveTabBackground)
	case "inactive_tab_foreground":
		color(key, &cfg.InactiveTabForeground)
	case "inactive_tab_background":
		color(key, &cfg.InactiveTabBackground)
	case "tab_bar_background":
		color(key, &cfg.TabBarBackground)

	// cursor
	case "cursor_shape":
		n, ok := parseCursorShape(val)
		if !ok {
			p.warn("Invalid value for cursor_shape: %q", val)
			return
		}
		cfg.CursorShape = n
	case "cursor_shape_unfocused":
		cfg.CursorShapeUnfocused = strings.ToLower(strings.TrimSpace(val))
	case "cursor_blink_interval":
		floatOpt(key, &cfg.CursorBlinkInterval)
	case "cursor_stop_blinking_after":
		floatOpt(key, &cfg.CursorStopBlinkingAfter)
	case "cursor_beam_thickness":
		floatOpt(key, &cfg.CursorBeamThickness)
	case "cursor_underline_thickness":
		floatOpt(key, &cfg.CursorUnderlineThickness)

	// scrolling
	case "scrollback_lines":
		n, err := strconv.Atoi(strings.TrimSpace(val))
		if err != nil {
			p.warn("Invalid value for scrollback_lines: %q", val)
			return
		}
		cfg.ScrollbackLines = n // negative passes through (unlimited)
	case "scrollbar":
		cfg.Scrollbar = strings.ToLower(strings.TrimSpace(val))
	case "scrollbar_width":
		floatOpt(key, &cfg.ScrollbarWidth)
	case "wheel_scroll_multiplier":
		floatOpt(key, &cfg.WheelScrollMultiplier)
	case "wheel_scroll_min_lines":
		n, err := strconv.Atoi(strings.TrimSpace(val))
		if err != nil {
			p.warn("Invalid value for wheel_scroll_min_lines: %q", val)
			return
		}
		cfg.WheelScrollMinLines = n
	case "mouse_hide_wait":
		floatOpt(key, &cfg.MouseHideWait)

	// window
	case "window_padding_width":
		edges, ok := parseEdgeWidths(val)
		if !ok {
			p.warn("Invalid value for window_padding_width: %q", val)
			return
		}
		cfg.WindowPaddingWidth = edges
	case "window_margin_width":
		edges, ok := parseEdgeWidths(val)
		if !ok {
			p.warn("Invalid value for window_margin_width: %q", val)
			return
		}
		cfg.WindowMarginWidth = edges
	case "wsl_distro":
		cfg.WSLDistro = strings.TrimSpace(val)
	case "single_window_border":
		if b, ok := parseBool(val); ok {
			cfg.SingleWindowBorder = b
		}
	case "window_border_width":
		floatOpt(key, &cfg.WindowBorderWidth)
	case "window_border_radius":
		floatOpt(key, &cfg.WindowBorderRadius)
	case "hide_window_decorations":
		cfg.HideWindowDecorations = strings.ToLower(strings.TrimSpace(val))
	case "remember_window_size":
		b, ok := parseBool(val)
		if !ok {
			p.warn("Invalid value for remember_window_size: %q", val)
			return
		}
		cfg.RememberWindowSize = b
	case "remember_window_position":
		b, ok := parseBool(val)
		if !ok {
			p.warn("Invalid value for remember_window_position: %q", val)
			return
		}
		cfg.RememberWindowPosition = b
	case "initial_window_width":
		n, cells, ok := parseWindowDimension(val)
		if !ok {
			p.warn("Invalid value for initial_window_width: %q", val)
			return
		}
		cfg.InitialWindowWidth = n
		cfg.InitialWindowWidthCells = cells
	case "initial_window_height":
		n, cells, ok := parseWindowDimension(val)
		if !ok {
			p.warn("Invalid value for initial_window_height: %q", val)
			return
		}
		cfg.InitialWindowHeight = n
		cfg.InitialWindowHeightCells = cells
	case "placement_strategy":
		cfg.PlacementStrategy = strings.TrimSpace(val)
	case "confirm_os_window_close":
		n, err := strconv.Atoi(strings.TrimSpace(val))
		if err != nil {
			p.warn("Invalid value for confirm_os_window_close: %q", val)
			return
		}
		cfg.ConfirmOSWindowClose = n
	case "background_blur":
		n, err := strconv.Atoi(strings.TrimSpace(val))
		if err != nil {
			p.warn("Invalid value for background_blur: %q", val)
			return
		}
		cfg.BackgroundBlur = n

	// tab bar
	case "tab_bar_edge":
		cfg.TabBarEdge = strings.ToLower(strings.TrimSpace(val))
	case "tab_bar_style":
		cfg.TabBarStyle = strings.ToLower(strings.TrimSpace(val))
	case "tab_bar_align":
		cfg.TabBarAlign = strings.ToLower(strings.TrimSpace(val))
	case "tab_bar_min_tabs":
		n, err := strconv.Atoi(strings.TrimSpace(val))
		if err != nil {
			p.warn("Invalid value for tab_bar_min_tabs: %q", val)
			return
		}
		cfg.TabBarMinTabs = n
	case "tab_bar_margin_width":
		floatOpt(key, &cfg.TabBarMarginWidth)
	case "tab_bar_margin_height":
		parts := strings.Fields(val)
		if len(parts) != 2 {
			p.warn("Invalid value for tab_bar_margin_height: %q (want two numbers)", val)
			return
		}
		a, err1 := strconv.ParseFloat(parts[0], 64)
		b, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 != nil || err2 != nil {
			p.warn("Invalid value for tab_bar_margin_height: %q", val)
			return
		}
		cfg.TabBarMarginHeight = [2]float64{a, b}
	case "tab_title_template":
		cfg.TabTitleTemplate = val
	case "tab_title_max_length":
		n, err := strconv.Atoi(strings.TrimSpace(val))
		if err != nil {
			p.warn("Invalid value for tab_title_max_length: %q", val)
			return
		}
		cfg.TabTitleMaxLength = n
	case "tab_activity_symbol":
		cfg.TabActivitySymbol = val
	case "tab_powerline_style":
		cfg.TabPowerlineStyle = strings.ToLower(strings.TrimSpace(val))
	case "tab_separator":
		cfg.TabSeparator = val

	// behaviour
	case "shell":
		cfg.Shell = strings.TrimSpace(val)
	case "editor":
		cfg.Editor = strings.TrimSpace(val)
	case "term":
		cfg.Term = strings.TrimSpace(val)
	case "enabled_layouts":
		cfg.EnabledLayouts = strings.Fields(val)
	case "enable_audio_bell":
		b, ok := parseBool(val)
		if !ok {
			p.warn("Invalid value for enable_audio_bell: %q", val)
			return
		}
		cfg.EnableAudioBell = b
	case "visual_bell_duration":
		floatOpt(key, &cfg.VisualBellDuration)
	case "copy_on_select":
		cfg.CopyOnSelect = strings.ToLower(strings.TrimSpace(val))
	case "url_style":
		cfg.URLStyle = strings.ToLower(strings.TrimSpace(val))
	case "allow_hyperlinks":
		b, ok := parseBool(val)
		if !ok {
			p.warn("Invalid value for allow_hyperlinks: %q", val)
			return
		}
		cfg.AllowHyperlinks = b
	case "strip_trailing_spaces":
		cfg.StripTrailingSpaces = strings.ToLower(strings.TrimSpace(val))
	case "sync_to_monitor":
		b, ok := parseBool(val)
		if !ok {
			p.warn("Invalid value for sync_to_monitor: %q", val)
			return
		}
		cfg.SyncToMonitor = b
	case "render_interval":
		s := strings.ToLower(strings.TrimSpace(val))
		if s == "monitor" {
			cfg.RenderIntervalMs = 0
			return
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			p.warn("Invalid value for render_interval: %q", val)
			return
		}
		cfg.RenderIntervalMs = n

	default:
		if strings.HasPrefix(key, "color") && len(key) > 5 {
			if idx, err := strconv.Atoi(key[5:]); err == nil && idx >= 0 && idx <= 255 {
				c, ok := parseColor(val)
				if !ok {
					p.warn("Invalid color for %s: %q", key, val)
					return
				}
				cfg.Colors[idx] = c
				cfg.ColorSet[idx] = true
				return
			}
		}
		if knownIgnored[key] {
			return
		}
		p.warn("Unknown option: %s", key)
	}
}
