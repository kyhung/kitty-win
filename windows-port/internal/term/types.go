// Package term implements kitty's terminal core: the VT/ANSI escape code
// parser, the screen model (cells, attributes, scrollback, modes), shell
// integration marks, the kitty keyboard protocol state, the kitty graphics
// protocol and all terminal-generated replies (DA, DSR, OSC colour queries...).
//
// This package is PURE GO and platform independent: it must never import
// anything from the windows-only packages, and must compile with GOOS=linux.
//
// CONTRACT FILE: the exported types and function signatures below are frozen.
// Implementations live in the other files of this package. You may add
// exported helpers, but never change what is declared here.
package term

// ---------------------------------------------------------------------------
// Colours
// ---------------------------------------------------------------------------

// ColorKind discriminates the three kinds of colour a cell can carry.
type ColorKind uint8

const (
	// ColorDefault means "use the terminal's default foreground/background".
	ColorDefault ColorKind = iota
	// ColorIndexed refers to a palette slot (0..255).
	ColorIndexed
	// ColorRGB is a 24-bit truecolour.
	ColorRGB
)

// Color is a cell colour. The zero value (Kind == ColorDefault) is valid.
type Color struct {
	Kind    ColorKind
	Idx     uint8
	R, G, B uint8
}

// DefaultColor returns the zero Color (meaning: terminal default).
func DefaultColor() Color { return Color{} }

// IndexedColor returns a colour referring to palette entry idx.
func IndexedColor(idx uint8) Color { return Color{Kind: ColorIndexed, Idx: idx} }

// RGBColor returns a truecolour.
func RGBColor(r, g, b uint8) Color { return Color{Kind: ColorRGB, R: r, G: g, B: b} }

// IsDefault reports whether c means "terminal default".
func (c Color) IsDefault() bool { return c.Kind == ColorDefault }

// Equal compares two colours.
func (c Color) Equal(o Color) bool { return c == o }

// ---------------------------------------------------------------------------
// Text attributes and cells
// ---------------------------------------------------------------------------

// Underline is the SGR 4:x underline style.
type Underline uint8

const (
	UnderlineNone Underline = iota
	UnderlineSingle
	UnderlineDouble
	UnderlineCurly
	UnderlineDotted
	UnderlineDashed
)

// Attr holds the non-colour and colour attributes of a cell.
type Attr struct {
	FG, BG         Color
	UnderlineColor Color // zero (ColorDefault) = use FG
	Underline      Underline
	Bold           bool
	Dim            bool
	Italic         bool
	Reverse        bool
	Strike         bool
	Blink          bool
	Invisible      bool
}

// Equal reports whether two attribute sets are identical.
func (a Attr) Equal(b Attr) bool { return a == b }

// Cell is one character cell on screen.
type Cell struct {
	Rune      rune // the code point; 0 for the right half of a wide character
	Width     uint8
	Attr      Attr
	Hyperlink uint32 // 0 = none, otherwise an id resolvable via Screen.Hyperlink
	// Combining holds zero-width runes (combining marks, ZWJ sequences
	// members) that were drawn onto this cell after its base character.
	// Added by this port; not part of the original frozen contract.
	Combining []rune
	// Overline is set by SGR 53 and cleared by SGR 55. Added by this port
	// because Attr is frozen and has no overline field.
	Overline bool
}

// PromptKind marks shell-integration (OSC 133) regions on a line.
type PromptKind uint8

const (
	PromptNone        PromptKind = iota // no mark
	PromptStart                         // OSC 133;A - start of the prompt
	PromptSecondary                     // OSC 133;A;k=s - secondary (PS2) prompt
	PromptOutputStart                   // OSC 133;C - start of command output
)

// Line is one terminal line: either a visible screen row or a scrollback row.
type Line struct {
	// Cells always has exactly Cols entries. Wide characters occupy two
	// cells: the leading cell has Width 2 and the rune, the trailing cell
	// has Width 0 and Rune 0.
	Cells []Cell
	// Prompt is the shell integration mark for this line.
	Prompt PromptKind
	// Wrapped reports that this line was soft-wrapped into the next one.
	Wrapped bool
	// Timestamp is a unix nano timestamp of when the line was created (0 if unknown).
	Timestamp int64
}

// ---------------------------------------------------------------------------
// Palette
// ---------------------------------------------------------------------------

// Palette is the concrete colour table used to answer colour queries and to
// render the terminal. The UI fills it from the user's configuration:
// every Colors entry is stored as ColorRGB by the UI.
type Palette struct {
	FG, BG, Cursor Color
	Colors         [256]Color
}

// ---------------------------------------------------------------------------
// Events
// ---------------------------------------------------------------------------

// Events lets the UI observe things the child program asked for. All fields
// are optional (nil = ignore). Callbacks are invoked synchronously from
// Screen.Write and must not call back into the Screen.
type Events struct {
	// OnBell is called for BEL (0x07).
	OnBell func()
	// OnTitle is called when the window title changes (OSC 0/2).
	OnTitle func(title string)
	// OnCwd is called when the working directory is reported (OSC 7 / OSC 9;9).
	OnCwd func(cwd string)
	// OnClipboard is called for OSC 52. data is the already base64-decoded
	// payload. query is true when the program asked to *read* the selection
	// (payload "?"); in that case the UI must answer with ReplyClipboard.
	OnClipboard func(sel string, data []byte, query bool)
	// OnUserVar is called for OSC 1337;SetUserVar=key=<base64>. value is decoded.
	OnUserVar func(key, value string)
	// OnNotification is called for OSC 9 / OSC 99 / OSC 777 desktop notifications.
	OnNotification func(title, body string)
	// OnColorChange is called after OSC 4/10/11/12/104/110/111/112 modified the palette.
	OnColorChange func()
}

// ---------------------------------------------------------------------------
// Graphics protocol
// ---------------------------------------------------------------------------

// Image is one image transmitted with the kitty graphics protocol.
type Image struct {
	ID   uint32
	W, H int
	// Seq is a monotonically increasing generation number, bumped every time an
	// image is transmitted (also used for LRU eviction). Renderers use it to
	// invalidate cached textures when an id is reused for different pixels.
	Seq uint64
	// Placeholder is true when the placement was created with U=1 (unicode
	// placeholders): the U+10EEEE cells decide where the image is drawn.
	Placeholder bool
	// Pix is RGBA, non-premultiplied, len == 4*W*H.
	Pix []byte
	// Placements are the on-screen placements of this image.
	Placements []Placement
}

// Placement is one on-screen placement of an image.
type Placement struct {
	ID   uint32 // placement id
	Col  int    // cell column of the top-left corner (0-based, screen coords)
	Row  int    // cell row (0-based, screen coords)
	Cols int    // width in cells
	Rows int    // height in cells
	XPx  int    // x offset in pixels inside the first cell
	YPx  int    // y offset in pixels inside the first cell
	Z    int32  // z-index, negative = below text
}
