// Package keys encodes keyboard events into the bytes a terminal must send to
// the child program, implementing both the legacy xterm encodings and the
// kitty keyboard protocol (https://sw.kovidgoyal.net/kitty/keyboard-protocol/).
//
// This package is PURE GO and platform independent (must compile with GOOS=linux).
//
// CONTRACT FILE: the exported types, constants and function signatures below
// are frozen. Implementations live in the other files of this package.
package keys

// Mods is a bitmask of keyboard modifiers.
type Mods uint8

const (
	Shift Mods = 1 << iota
	Alt
	Ctrl
	Super
	Hyper
	Meta
	CapsLock
	NumLock
)

// Special key codes from the kitty keyboard protocol (private use area) plus
// the three ASCII control keys that double as keysyms.
const (
	KeyNone        uint32 = 0
	KeyEscape      uint32 = 27
	KeyEnter       uint32 = 13
	KeyTab         uint32 = 9
	KeyBackspace   uint32 = 127
	KeyInsert      uint32 = 57348
	KeyDelete      uint32 = 57349
	KeyLeft        uint32 = 57350
	KeyRight       uint32 = 57351
	KeyUp          uint32 = 57352
	KeyDown        uint32 = 57353
	KeyPageUp      uint32 = 57354
	KeyPageDown    uint32 = 57355
	KeyHome        uint32 = 57356
	KeyEnd         uint32 = 57357
	KeyCapsLock    uint32 = 57358
	KeyScrollLock  uint32 = 57359
	KeyNumLock     uint32 = 57360
	KeyPrintScr    uint32 = 57361
	KeyPause       uint32 = 57362
	KeyMenu        uint32 = 57363
	KeyF1          uint32 = 57364
	KeyF2          uint32 = 57365
	KeyF3          uint32 = 57366
	KeyF4          uint32 = 57367
	KeyF5          uint32 = 57368
	KeyF6          uint32 = 57369
	KeyF7          uint32 = 57370
	KeyF8          uint32 = 57371
	KeyF9          uint32 = 57372
	KeyF10         uint32 = 57373
	KeyF11         uint32 = 57374
	KeyF12         uint32 = 57375
	KeyF13         uint32 = 57376
	KeyF14         uint32 = 57377
	KeyF15         uint32 = 57378
	KeyF16         uint32 = 57379
	KeyF17         uint32 = 57380
	KeyF18         uint32 = 57381
	KeyF19         uint32 = 57382
	KeyF20         uint32 = 57383
	KeyF21         uint32 = 57384
	KeyF22         uint32 = 57385
	KeyF23         uint32 = 57386
	KeyF24         uint32 = 57387
	KeyF25         uint32 = 57388
	KeyF26         uint32 = 57389
	KeyF27         uint32 = 57390
	KeyF28         uint32 = 57391
	KeyF29         uint32 = 57392
	KeyF30         uint32 = 57393
	KeyF31         uint32 = 57394
	KeyF32         uint32 = 57395
	KeyF33         uint32 = 57396
	KeyF34         uint32 = 57397
	KeyF35         uint32 = 57398
	KeyF36         uint32 = 57399
	KeyKP0         uint32 = 57400
	KeyKP1         uint32 = 57401
	KeyKP2         uint32 = 57402
	KeyKP3         uint32 = 57403
	KeyKP4         uint32 = 57404
	KeyKP5         uint32 = 57405
	KeyKP6         uint32 = 57406
	KeyKP7         uint32 = 57407
	KeyKP8         uint32 = 57408
	KeyKP9         uint32 = 57409
	KeyKPDecimal   uint32 = 57410
	KeyKPDivide    uint32 = 57411
	KeyKPMultiply  uint32 = 57412
	KeyKPSubtract  uint32 = 57413
	KeyKPAdd       uint32 = 57414
	KeyKPEnter     uint32 = 57415
	KeyKPEqual     uint32 = 57416
	KeyKPSeparator uint32 = 57417
	KeyKPLeft      uint32 = 57418
	KeyKPRight     uint32 = 57419
	KeyKPUp        uint32 = 57420
	KeyKPDown      uint32 = 57421
	KeyKPPageUp    uint32 = 57422
	KeyKPPageDown  uint32 = 57423
	KeyKPHome      uint32 = 57424
	KeyKPEnd       uint32 = 57425
	KeyKPInsert    uint32 = 57426
	KeyKPDelete    uint32 = 57427
	KeyKPBegin     uint32 = 57428
	KeyMediaPlay   uint32 = 57429
	KeyMediaPause  uint32 = 57430
	KeyMediaStop   uint32 = 57431
	KeyLeftShift   uint32 = 57441
	KeyLeftCtrl    uint32 = 57442
	KeyLeftAlt     uint32 = 57443
	KeyLeftSuper   uint32 = 57444
	KeyRightShift  uint32 = 57445
	KeyRightCtrl   uint32 = 57446
	KeyRightAlt    uint32 = 57447
	KeyRightSuper  uint32 = 57448
)

// EventType is the key event type (kitty protocol flag 2 makes repeat and
// release events visible to the application).
type EventType uint8

const (
	// Press is a key press (event type 1).
	Press EventType = 1
	// Repeat is an auto-repeat (event type 2).
	Repeat EventType = 2
	// Release is a key release (event type 3).
	Release EventType = 3
)

// Key is a decoded keyboard event.
type Key struct {
	// Special is the functional key code (one of the Key* constants above),
	// or KeyNone when the key is a text-producing key.
	Special uint32
	// Rune is the unshifted code point of a text key ('a' for shift+a).
	// Zero when the key has no text representation.
	Rune rune
	// Shifted is the shifted code point, when known ('A' for shift+a).
	Shifted rune
	// Base is the base-layout (PC-101) code point, when known.
	Base rune
	// Text is the text the key produces, used by flag 16 (report associated text).
	Text []rune
	// Mods is the modifier bitmask (Shift/Alt/Ctrl/Super/...).
	Mods Mods
	// Type is press/repeat/release.
	Type EventType
	// Serial is the event serial reported by flag 32 (0 = unset).
	Serial uint32

	// AppCursorKeys mirrors DECCKM (application cursor key mode) for legacy
	// encoding of arrows/Home/End.
	AppCursorKeys bool
	// AppKeypad mirrors DECKPAM for legacy keypad encoding.
	AppKeypad bool
	// NumLock means the event came from a keypad with numlock on.
	NumLock bool
}

// Encode returns the bytes to send to the child program for key k, given the
// active kitty keyboard protocol flags. With flags == 0 this is the legacy
// xterm encoding.
func Encode(k Key, flags uint32) []byte { return encode(k, flags) }

// EncodeLegacy is Encode(k, 0).
func EncodeLegacy(k Key) []byte { return encode(k, 0) }
