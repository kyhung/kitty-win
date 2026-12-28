package config

import "strings"

// Default returns the built-in defaults matching kitty's. See the option
// table in the package spec; notable deviations for a portable Windows
// terminal: cursor_blink_interval defaults to 0 (no blink) instead of kitty's
// -1 (system default).
func Default() *Config {
	c := &Config{
		FontFamily:       "monospace",
		BoldFont:         "auto",
		ItalicFont:       "auto",
		BoldItalicFont:   "auto",
		FontSize:         11.0,
		LineHeight:       100,
		DisableLigatures: "never",

		Foreground:            Color{0xdd, 0xdd, 0xdd},
		Background:            Color{0, 0, 0},
		BackgroundOpacity:     1.0,
		Cursor:                Color{0xcc, 0xcc, 0xcc},
		CursorTextColor:       Color{0x11, 0x11, 0x11},
		SelectionForeground:   Color{0, 0, 0},
		SelectionBackground:   Color{0xff, 0xfa, 0xcd},
		ActiveBorderColor:     Color{0, 0xff, 0},
		InactiveBorderColor:   Color{0xcc, 0xcc, 0xcc},
		ActiveTabForeground:   Color{0, 0, 0},
		ActiveTabBackground:   Color{0xee, 0xee, 0xee},
		InactiveTabForeground: Color{0x44, 0x44, 0x44},
		InactiveTabBackground: Color{0x99, 0x99, 0x99},

		CursorShape:              0,
		CursorShapeUnfocused:     "hollow",
		CursorBlinkInterval:      0,
		CursorStopBlinkingAfter:  15.0,
		CursorBeamThickness:      1.5,
		CursorUnderlineThickness: 2.0,

		ScrollbackLines:       2000,
		Scrollbar:             "scrolled",
		ScrollbarWidth:        0.5,
		WheelScrollMultiplier: 5.0,
		WheelScrollMinLines:   1,

		WindowBorderWidth:      0.5,
		SingleWindowBorder:     true,
		HideWindowDecorations:  "no",
		RememberWindowSize:     true,
		RememberWindowPosition: true,
		InitialWindowWidth:     640,
		InitialWindowHeight:    400,
		ConfirmOSWindowClose:   -1,

		TabBarEdge:    "bottom",
		TabBarStyle:   "fade",
		TabBarAlign:   "start",
		TabBarMinTabs: 2,

		Term:                "xterm-kitty",
		KittyMod:            "ctrl+shift",
		EnabledLayouts:      []string{"*"},
		EnableAudioBell:     true,
		CopyOnSelect:        "no",
		URLStyle:            "curly",
		AllowHyperlinks:     true,
		MouseHideWait:       3.0,
		StripTrailingSpaces: "never",
		TabTitleMaxLength:   0,
	}
	c.Colors = defaultANSI256()
	c.addDefaultMaps(c.KittyMod)
	return c
}

// defaultMapSpec is one cross-platform default key binding: combo (with the
// kitty_mod token), action name and space-separated args.
type defaultMapSpec struct {
	combo  string
	action string
	args   string
}

// defaultMaps are the cross-platform default key bindings from kitty's
// definition.py (the macOS-only cmd/opt bindings are omitted).
var defaultMaps = []defaultMapSpec{
	{"kitty_mod+c", "copy_to_clipboard", ""},
	{"kitty_mod+v", "paste_from_clipboard", ""},
	{"kitty_mod+s", "paste_from_selection", ""},
	{"shift+insert", "paste_from_selection", ""},
	{"kitty_mod+o", "pass_selection_to_program", ""},
	{"kitty_mod+up", "scroll_line_up", "smooth"},
	{"kitty_mod+k", "scroll_line_up", "smooth"},
	{"kitty_mod+down", "scroll_line_down", "smooth"},
	{"kitty_mod+j", "scroll_line_down", "smooth"},
	{"kitty_mod+page_up", "scroll_page_up", ""},
	{"kitty_mod+page_down", "scroll_page_down", ""},
	{"kitty_mod+home", "scroll_home", ""},
	{"kitty_mod+end", "scroll_end", ""},
	{"kitty_mod+z", "scroll_to_prompt", "-1"},
	{"kitty_mod+x", "scroll_to_prompt", "1"},
	{"kitty_mod+h", "show_scrollback", ""},
	{"kitty_mod+g", "show_last_command_output", ""},
	{"kitty_mod+slash", "search_scrollback", ""},
	{"kitty_mod+enter", "new_window", ""},
	{"kitty_mod+n", "new_os_window", ""},
	{"kitty_mod+w", "close_window", ""},
	{"kitty_mod+right_bracket", "next_window", ""},
	{"kitty_mod+left_bracket", "previous_window", ""},
	{"kitty_mod+f", "move_window_forward", ""},
	{"kitty_mod+b", "move_window_backward", ""},
	{"kitty_mod+grave", "move_window_to_top", ""},
	{"kitty_mod+r", "start_resizing_window", ""},
	{"kitty_mod+1", "first_window", ""},
	{"kitty_mod+2", "second_window", ""},
	{"kitty_mod+3", "third_window", ""},
	{"kitty_mod+4", "fourth_window", ""},
	{"kitty_mod+5", "fifth_window", ""},
	{"kitty_mod+6", "sixth_window", ""},
	{"kitty_mod+7", "seventh_window", ""},
	{"kitty_mod+8", "eighth_window", ""},
	{"kitty_mod+9", "ninth_window", ""},
	{"kitty_mod+0", "tenth_window", ""},
	{"kitty_mod+f7", "focus_visible_window", ""},
	{"kitty_mod+f8", "swap_with_window", ""},
	{"kitty_mod+right", "next_tab", ""},
	{"ctrl+tab", "next_tab", ""},
	{"kitty_mod+left", "previous_tab", ""},
	{"ctrl+shift+tab", "previous_tab", ""},
	{"kitty_mod+t", "new_tab", ""},
	{"kitty_mod+q", "close_tab", ""},
	{"kitty_mod+period", "move_tab_forward", ""},
	{"kitty_mod+comma", "move_tab_backward", ""},
	{"kitty_mod+alt+t", "set_tab_title", ""},
	{"kitty_mod+l", "next_layout", ""},
	{"kitty_mod+equal", "change_font_size", "all +2.0"},
	{"kitty_mod+plus", "change_font_size", "all +2.0"},
	{"kitty_mod+kp_add", "change_font_size", "all +2.0"},
	{"kitty_mod+minus", "change_font_size", "all -2.0"},
	{"kitty_mod+kp_subtract", "change_font_size", "all -2.0"},
	{"kitty_mod+backspace", "change_font_size", "all 0"},
	{"kitty_mod+e", "open_url_with_hints", ""},
	{"kitty_mod+p>f", "kitten", "hints --type path --program -"},
	{"kitty_mod+p>shift+f", "kitten", "hints --type path"},
	{"kitty_mod+p>c", "kitten", "choose-files"},
	{"kitty_mod+p>d", "kitten", "choose-files --mode=dir"},
	{"kitty_mod+p>l", "kitten", "hints --type line --program -"},
	{"kitty_mod+p>w", "kitten", "hints --type word --program -"},
	{"kitty_mod+p>h", "kitten", "hints --type hash --program -"},
	{"kitty_mod+p>n", "kitten", "hints --type linenum"},
	{"kitty_mod+p>y", "kitten", "hints --type hyperlink"},
	{"kitty_mod+f1", "show_kitty_doc", "overview"},
	{"kitty_mod+f2", "edit_config_file", ""},
	{"kitty_mod+f3", "command_palette", ""},
	{"kitty_mod+f5", "load_config_file", ""},
	{"kitty_mod+f6", "debug_config", ""},
	{"kitty_mod+f10", "toggle_maximized", ""},
	{"kitty_mod+f11", "toggle_fullscreen", ""},
	{"kitty_mod+escape", "kitty_shell", "window"},
	{"kitty_mod+u", "kitten", "unicode_input"},
	{"kitty_mod+a>m", "set_background_opacity", "+0.1"},
	{"kitty_mod+a>l", "set_background_opacity", "-0.1"},
	{"kitty_mod+a>1", "set_background_opacity", "1"},
	{"kitty_mod+a>d", "set_background_opacity", "default"},
	{"kitty_mod+delete", "clear_terminal", "reset active"},
}

// addDefaultMaps resolves each default binding against kittyMod and appends
// it to c.Maps.
func (c *Config) addDefaultMaps(kittyMod string) {
	for _, d := range defaultMaps {
		seq, err := ParseKeySeq(d.combo, kittyMod)
		if err != nil {
			// Should not happen: the table is fixed and kittyMod is validated.
			continue
		}
		km := KeyMap{Seq: seq, Action: d.action, Raw: d.combo + " " + d.action + " " + d.args}
		if d.args != "" {
			km.Args = splitArgs(d.args)
		}
		c.Maps = append(c.Maps, km)
	}
}

// splitArgs splits action argument text on whitespace, respecting nothing
// fancy (kitty itself uses shlex for some actions; plain splitting is enough
// for defaults and the common case).
func splitArgs(s string) []string {
	var out []string
	for _, f := range strings.Fields(s) {
		out = append(out, f)
	}
	return out
}
