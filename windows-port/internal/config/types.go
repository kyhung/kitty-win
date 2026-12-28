// Package config parses kitty.conf-compatible configuration files.
//
// This package is PURE GO and platform independent (must compile with GOOS=linux).
// It may import kittywin/internal/keys.
//
// CONTRACT FILE: the exported types, constants and function signatures below
// are frozen. Implementations live in the other files of this package.
package config

import "kittywin/internal/keys"

// Color is a 24-bit RGB colour as written in kitty.conf (#rrggbb).
type Color struct {
	R, G, B uint8
}

// Hex renders the colour as "#rrggbb".
func (c Color) Hex() string { return "#" + hex2(c.R) + hex2(c.G) + hex2(c.B) }

func hex2(v uint8) string {
	const d = "0123456789abcdef"
	return string([]byte{d[v>>4], d[v&0xf]})
}

// KeyCombo is one parsed key combination, e.g. ctrl+shift+a.
type KeyCombo struct {
	// Mods holds the modifiers.
	Mods keys.Mods
	// Special is the functional key code (keys.KeyUp, keys.KeyF1, ...), or
	// keys.KeyNone for a literal character key.
	Special uint32
	// Rune is the literal (unshifted) character for non-special keys.
	Rune rune
}

// KeySeq is a (possibly multi-key) key sequence such as ctrl+shift+a or
// kitty_mod+p>f. A single combo is a sequence of length 1.
type KeySeq []KeyCombo

// KeyMap is one `map` directive.
type KeyMap struct {
	Seq    KeySeq
	Action string   // action name, e.g. "new_tab"
	Args   []string // action arguments
	Raw    string   // original text for diagnostics
}

// ActionAlias is one `action_alias` directive.
type ActionAlias struct {
	Name string
	Args []string
}

// SymbolMap is one `symbol_map` directive (range -> font family).
type SymbolMap struct {
	Start, End rune // inclusive code point range
	Family     string
}

// Config is the fully parsed configuration. The zero value is not valid; use
// Default().
type Config struct {
	// ---- fonts ----
	FontFamily       string // font_family
	BoldFont         string // bold_font ("auto" or "" = use FontFamily)
	ItalicFont       string
	BoldItalicFont   string
	FontSize         float64 // font_size in points
	FontSizePx       float64 // >0 when font_size was given with the px suffix
	LineHeight       float64 // line_height percentage (100 = default)
	SymbolMaps       []SymbolMap
	DisableLigatures string // never|always|cursor

	// ---- colours (defaults from kitty) ----
	Foreground            Color
	Background            Color
	BackgroundOpacity     float64
	Cursor                Color
	CursorTextColor       Color
	SelectionForeground   Color
	SelectionBackground   Color
	ActiveBorderColor     Color
	InactiveBorderColor   Color
	ActiveTabForeground   Color
	ActiveTabBackground   Color
	InactiveTabForeground Color
	InactiveTabBackground Color
	TabBarBackground      Color
	// Colors holds color0..color255. The first 16 have kitty defaults;
	// ColorSet[i] reports whether the user explicitly set entry i.
	Colors   [256]Color
	ColorSet [256]bool

	// ---- cursor ----
	CursorShape              int     // 0 block, 1 beam, 2 underline
	CursorShapeUnfocused     string  // hollow|solid|block|beam|underline
	CursorBlinkInterval      float64 // seconds, 0 = never
	CursorStopBlinkingAfter  float64
	CursorBeamThickness      float64
	CursorUnderlineThickness float64

	// ---- scrolling / scrollback ----
	ScrollbackLines       int
	Scrollbar             string // scrolled|always|never|hovered|...
	ScrollbarWidth        float64
	WheelScrollMultiplier float64
	WheelScrollMinLines   int

	// ---- window ----
	WindowPaddingWidth       [4]int // css order: top right bottom left, in px (points converted at 96dpi)
	WindowMarginWidth        [4]int
	WindowBorderWidth        float64
	SingleWindowBorder       bool // draw a border even with a single pane
	WindowBorderRadius       float64
	HideWindowDecorations    string
	RememberWindowSize       bool
	RememberWindowPosition   bool
	InitialWindowWidth       int // px, or cells when ...Cells is true
	InitialWindowHeight      int
	InitialWindowWidthCells  bool
	InitialWindowHeightCells bool
	PlacementStrategy        string
	ConfirmOSWindowClose     int // -1 = always confirm, 0 = never, N = confirm when > N

	// ---- tab bar ----
	TabBarEdge         string // top|bottom|left|right
	TabBarStyle        string // fade|hidden|powerline|separator|slant|custom
	TabBarAlign        string // start|center|end
	TabBarMinTabs      int
	TabBarMarginWidth  float64
	TabBarMarginHeight [2]float64
	TabTitleTemplate   string
	TabTitleMaxLength  int
	TabActivitySymbol  string
	TabPowerlineStyle  string
	TabSeparator       string

	// ---- behaviour ----
	Shell string // "" = auto-detect
	// WSLDistro selects the WSL transport: "" or "off" = Windows shell via
	// ConPTY; "auto" = default distribution; else the distribution name.
	// In WSL mode panes run inside WSL through a Linux pty bridge, so the
	// byte stream is raw and kitty graphics work.
	WSLDistro         string
	Editor            string
	Term              string // $TERM value, default xterm-kitty
	KittyMod          string // default "ctrl+shift"
	EnabledLayouts    []string
	ClearAllShortcuts bool
	Maps              []KeyMap
	ActionAliases     []ActionAlias
	// Env holds `env NAME=VALUE` directives (accumulated, last-wins).
	Env                 map[string]string
	EnableAudioBell     bool
	VisualBellDuration  float64
	CopyOnSelect        string // no|clipboard|primary|clipboard+primary
	URLStyle            string // curly|straight
	AllowHyperlinks     bool
	BackgroundBlur      int
	MouseHideWait       float64
	StripTrailingSpaces string
	SyncToMonitor       bool
	RenderIntervalMs    int // 0 = render on monitor refresh (treated as 16ms)

	// ---- diagnostics ----
	Path     string   // file the config was read from ("" if none)
	Warnings []string // non-fatal parse problems
}
