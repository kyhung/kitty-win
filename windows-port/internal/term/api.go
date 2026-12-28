package term

// ---------------------------------------------------------------------------
// Screen: the public API of the terminal core.
//
// CONTRACT: the exported API declared in this file (and in types.go) is frozen;
// the UI package is written against it. The method implementations live in the
// other files of this package (screen.go, parser.go, ...); the declarations
// below are unchanged from the original contract, except that Screen gained
// private implementation fields, which the contract explicitly permits.
// ---------------------------------------------------------------------------

// Options configures a Screen.
type Options struct {
	// ScrollbackLines is the maximum number of lines kept in scrollback
	// (0 = no scrollback, negative = unlimited).
	ScrollbackLines int
}

// Screen is a terminal screen: a VT parser, a main and an alternate line
// buffer, scrollback, modes, palettes and all terminal-generated replies.
// It is NOT safe for concurrent use; the caller must serialise access.
type Screen struct {
	// --- geometry ---
	cols, rows int

	// --- line storage ---
	// Visible rows of each buffer. len(mainLines) == len(altLines) == rows.
	mainLines []*Line
	altLines  []*Line
	onAlt     bool

	// Scrollback ring of the main buffer (never used by the alt buffer).
	// hist holds *Line pointers; start is the ring index of the oldest
	// live line and count the number of live lines.
	hist      []*Line
	histStart int
	histCount int
	histCap   int
	histMax   int // maximum live lines; < 0 = unlimited

	// --- cursor ---
	cx, cy        int
	cursorVisible bool // DECTCEM
	// cursorShape: shapeBlock/shapeBeam/shapeUnderline/shapeNoShape
	cursorShape uint8
	cursorBlink bool

	// --- graphic rendition (the "pen") applied to newly drawn cells ---
	pen         Attr
	penOverline bool // SGR 53/55; Attr is frozen and has no overline field

	// --- modes ---
	modes modesSet

	// --- scroll region (0-based, inclusive) ---
	marginTop, marginBottom int

	// --- saved state, one savepoint per screen buffer ---
	savepoint  [2]savepoint
	savedModes modesSet

	// --- character sets ---
	// g0/g1 designations: csASCII or csDECGraphics. activeSet selects which
	// is used to translate printable input.
	g0, g1      uint8
	activeSet   uint8
	lastGraphic rune

	// --- tab stops, one set per screen buffer ---
	tabStops [2][]bool

	// --- kitty keyboard protocol: flag stacks per screen buffer ---
	keyFlags [2][8]uint8

	// --- palettes ---
	palette    Palette // mutable copy, changed by OSC 4/10/11/12
	configured Palette // the base installed by SetPalette; reset restores it

	// --- UI events ---
	events Events

	// --- replies to the child program ---
	respBuf []byte

	// --- hyperlinks ---
	hyperlinks      map[string]uint32 // "id:url" -> id
	hyperlinkURLs   []string          // id -> url (index id-1)
	hyperlinkCount  uint32
	activeHyperlink uint32

	// --- title / cwd ---
	title string
	cwd   string

	// --- graphics ---
	images          map[uint32]*Image // client id -> image
	imageSeq        uint64            // insertion counter for image LRU eviction
	imageNumbers    map[uint32]uint32 // image number (I=) -> client id
	nextImageID     uint32
	nextPlacementID uint32
	gfx             gfxLoad // chunked image load in progress

	// --- cell size in pixels used for graphics placement and CSI 14/16 t ---
	cellW, cellH int

	// --- redraw counter ---
	version uint64

	// --- VT parser state ---
	p parser
}

// New creates a Screen with cols columns and rows visible rows.
func New(cols, rows int, opts Options) *Screen {
	return newScreen(cols, rows, opts)
}
