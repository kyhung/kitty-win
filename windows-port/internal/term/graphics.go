package term

// The kitty graphics protocol: APC G <key=val,...>;<base64 payload> ST.
// Supports actions t/T (transmit), q (query), p (put/display), d (delete);
// formats f=32 (RGBA), f=24 (RGB), f=100 (PNG); transmission types t=d and
// t=f (file read, the payload being the base64-encoded path and the file
// containing raw image data); o=z zlib compression; m=1 chunked transfers;
// placement keys c/r/C/X/Y/z. Animations (a=f/a=a/a=c/a=r) answer
// ENOTSUPPORTED, as do the unsupported transmission types t=s/t=t.

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"os"
	"strconv"
	"strings"
)

const (
	gfxFileError = "EBADF:Failed to read image file"
	// maxGfxImageBytes bounds the size of a transmitted image.
	maxGfxImageBytes = 128 << 20 // 128 MiB
	// maxGfxImageDim bounds the width/height of a decoded image.
	maxGfxImageDim = 8192
	// maxGfxStoredBytes bounds the total memory used by stored images.
	maxGfxStoredBytes = 64 << 20
	// maxGfxFileBytes bounds the size of a file read via t=f.
	maxGfxFileBytes = 128 << 20
)

// gfxCommand holds the parsed control block of one graphics APC.
type gfxCommand struct {
	action      byte // 0 (default t), 't', 'T', 'q', 'p', 'd', 'f', 'a', 'c', 'r'
	transm      byte // 0 (default d), 'd', 'f', 't', 's'
	compressed  bool // o=z
	format      int  // 0 (default 32), 8, 16, 24, 32, 100
	more        int
	id          uint32
	imageNumber uint32
	placementID uint32
	quiet       int
	numCols     int // c
	numRows     int // r
	xOffset     int // x
	yOffset     int // y
	dataWidth   int // s
	dataHeight  int // v
	dataSz      int // S
	dataOffset  int // O
	cellXOffset int // X
	cellYOffset int // Y
	zIndex      int32
	cursorMove  int // C
	unicodePl   int // U
	sampling    int // k
	parentID    uint32
	parentPlace uint32
	hints       int  // N
	reportSup   byte // e=<action>: feature query
}

// gfxLoad tracks a chunked image transmission in progress.
type gfxLoad struct {
	active   bool
	cmd      gfxCommand // the start command (carries the full control set)
	fmt      int        // resolved format
	compress bool       // o=z
	buf      []byte     // decoded payload so far
	pend     string     // leftover base64 chars (< 4) carried between chunks
	quiet    int
}

// handleAPC dispatches a completed APC sequence.
func (s *Screen) handleAPC(payload []byte) {
	if len(payload) < 1 || payload[0] != 'G' {
		return // glyph protocol and others: ignored
	}
	s.parseGraphics(payload[1:])
}

// parseGraphics parses one graphics APC control block + payload and carries
// out the command.
func (s *Screen) parseGraphics(data []byte) {
	g, payload, ok := parseGfxCommand(data)
	if !ok {
		// Malformed control block: kitty drops the command silently.
		return
	}
	if g.id != 0 && g.imageNumber != 0 {
		s.gfxResponse(g, "EINVAL:Must not specify both image id and image number")
		return
	}
	action := g.action
	if action == 0 {
		action = 't'
	}
	switch action {
	case 't', 'T':
		s.gfxTransmit(g, payload)
	case 'q':
		s.gfxQuery(g, payload)
	case 'p':
		s.gfxPut(g)
	case 'd':
		s.gfxDelete(g)
	case 'f', 'a', 'c', 'r':
		// Animation control and frame data: not supported.
		if g.id != 0 || g.imageNumber != 0 {
			s.gfxResponse(g, "ENOTSUPPORTED")
		}
	}
}

// parseGfxCommand parses "key=value[,key=value...];payload". A missing ';'
// is tolerated (kitty dispatches commands whose control block ended on a
// complete key=value even without a payload separator).
func parseGfxCommand(data []byte) (g gfxCommand, payload []byte, ok bool) {
	semi := -1
	for i := 0; i < len(data); i++ {
		if data[i] == ';' {
			semi = i
			break
		}
	}
	if semi < 0 {
		// No payload separator: the whole buffer is the control block.
		if len(data) > 0 && data[len(data)-1] == ',' {
			return g, nil, false
		}
		g2, ok := parseGfxCtrl(&g, data)
		if !ok {
			return g, nil, false
		}
		return g2, nil, true
	}
	payload = data[semi+1:]
	ctrl := data[:semi]
	// A bare ';' starts a payload-only command (chunk continuation).
	if len(ctrl) == 0 {
		return g, payload, true
	}
	g2, ok := parseGfxCtrl(new(gfxCommand), ctrl)
	if !ok {
		return g, nil, false
	}
	g = g2
	return g, payload, true
}

// parseGfxCtrl parses a comma-separated key=value control block.
func parseGfxCtrl(g *gfxCommand, ctrl []byte) (gfxCommand, bool) {
	for len(ctrl) > 0 {
		eq := bytes.IndexByte(ctrl, '=')
		if eq < 0 {
			return *g, false
		}
		key := ctrl[0]
		rest := ctrl[eq+1:]
		comma := bytes.IndexByte(rest, ',')
		var val string
		if comma < 0 {
			val = string(rest)
		} else {
			val = string(rest[:comma])
		}
		if err := gfxSetKey(g, key, val); err != nil {
			return *g, false
		}
		if comma < 0 {
			break
		}
		ctrl = rest[comma+1:]
	}
	return *g, true
}

// gfxSetKey sets one control key; an unknown key or bad value fails the whole
// command, as in kitty.
func gfxSetKey(g *gfxCommand, key byte, val string) error {
	uInt := func() int {
		n, err := strconv.Atoi(val)
		if err != nil || n < 0 {
			n = 0
		}
		return n
	}
	switch key {
	case 'a':
		if len(val) != 1 {
			return errGfx
		}
		switch val[0] {
		case 't', 'T', 'q', 'p', 'd', 'f', 'a', 'c', 'r':
			g.action = val[0]
		default:
			return errGfx
		}
	case 'd': // delete_action: only the default behaviour is modelled.
		if len(val) != 1 {
			return errGfx
		}
	case 't':
		if len(val) != 1 {
			return errGfx
		}
		switch val[0] {
		case 'd', 'f', 't', 's':
			g.transm = val[0]
		default:
			return errGfx
		}
	case 'o':
		if val != "z" {
			return errGfx
		}
		g.compressed = true
	case 'f':
		g.format = uInt()
	case 'm':
		g.more = uInt()
	case 'i':
		g.id = uint32(uInt())
	case 'I':
		g.imageNumber = uint32(uInt())
	case 'p':
		g.placementID = uint32(uInt())
	case 'q':
		g.quiet = uInt()
	case 'w':
		g.numCols = uInt()
	case 'h':
		g.numRows = uInt()
	case 'x':
		g.xOffset = uInt()
	case 'y':
		g.yOffset = uInt()
	case 'v':
		g.dataHeight = uInt()
	case 's':
		g.dataWidth = uInt()
	case 'S':
		g.dataSz = uInt()
	case 'O':
		g.dataOffset = uInt()
	case 'c':
		g.numCols = uInt()
	case 'r':
		g.numRows = uInt()
	case 'X':
		g.cellXOffset = uInt()
	case 'Y':
		g.cellYOffset = uInt()
	case 'z':
		n, err := strconv.Atoi(val)
		if err != nil {
			return errGfx
		}
		g.zIndex = int32(n)
	case 'C':
		g.cursorMove = uInt()
	case 'U':
		g.unicodePl = uInt()
	case 'k':
		g.sampling = uInt()
	case 'P':
		g.parentID = uint32(uInt())
	case 'Q':
		g.parentPlace = uint32(uInt())
	case 'N':
		g.hints = uInt()
	case 'e':
		if len(val) != 1 {
			return errGfx
		}
		g.reportSup = val[0]
	default:
		return errGfx
	}
	return nil
}

var errGfx = &gfxCmdError{}

type gfxCmdError struct{}

func (*gfxCmdError) Error() string { return "malformed graphics command" }

// ---------------------------------------------------------------------------
// Transmit (a=t / a=T), including chunking
// ---------------------------------------------------------------------------

func (s *Screen) gfxTransmit(g gfxCommand, payload []byte) {
	// A chunk of an in-progress direct transfer continues the active load.
	// Clients (e.g. kitten icat) repeat the action key (a=T) and other keys on
	// every chunk, so continuation is decided by an active load, not by the
	// absence of an action key (kitty: `tt == 'd' && currently_loading`).
	tt := g.transm
	if tt == 0 {
		tt = 'd'
	}
	if tt == 'd' && s.gfx.active && g.action != 'q' {
		s.gfxAddChunk(payload, g.quiet)
		if g.more != 1 {
			s.gfxFinishLoad()
		}
		return
	}
	load := &s.gfx
	load.active = true
	load.cmd = g
	load.fmt = g.format
	if load.fmt == 0 {
		load.fmt = 32
	}
	load.compress = g.compressed
	load.buf = load.buf[:0]
	load.pend = ""
	load.quiet = g.quiet
	// Validate the format before reading any data.
	switch load.fmt {
	case 24, 32, 100:
	default:
		s.gfxFailLoad("ENOTSUPPORTED")
		return
	}
	switch tt {
	case 's', 't':
		// Shared memory and temp file transmission: not supported.
		s.gfxFailLoad("ENOTSUPPORTED")
		return
	case 'f':
		s.gfxLoadFile(g, payload)
		return
	default: // 'd': direct transmission, payload is base64 image data.
	}
	s.gfxAddChunk(payload, g.quiet)
	if g.more != 1 {
		s.gfxFinishLoad()
	}
}

// gfxFailLoad aborts the active load with an error response.
func (s *Screen) gfxFailLoad(msg string) {
	g := s.gfx.cmd
	s.gfx = gfxLoad{}
	s.gfxResponse(g, msg)
}

// gfxLoadFile reads image data from the file named by the (base64-encoded)
// payload, as t=f does in kitty. The file contains raw image data.
func (s *Screen) gfxLoadFile(g gfxCommand, payload []byte) {
	pathBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(payload)))
	if err != nil {
		// kitty's APC parser would have rejected the payload already.
		s.gfxFailLoad("EILSEQ:Invalid base64 data")
		return
	}
	path := string(pathBytes)
	if path == "" || len(path) > 2048 {
		s.gfxFailLoad(gfxFileError)
		return
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		s.gfxFailLoad(gfxFileError)
		return
	}
	if fi.Size() > maxGfxFileBytes {
		s.gfxFailLoad(gfxFileError)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		s.gfxFailLoad(gfxFileError)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxGfxFileBytes))
	if err != nil {
		s.gfxFailLoad(gfxFileError)
		return
	}
	s.gfx.buf = append(s.gfx.buf[:0], data...)
	s.gfxFinishLoad()
}

// gfxAddChunk decodes one base64 chunk incrementally and appends it.
func (s *Screen) gfxAddChunk(payload []byte, quiet int) {
	if quiet > s.gfx.quiet {
		s.gfx.quiet = quiet
	}
	in := s.gfx.pend + string(payload)
	n := len(in) / 4 * 4
	if n > 0 {
		decoded, err := base64.StdEncoding.DecodeString(in[:n])
		if err != nil {
			s.gfxFailLoad("EILSEQ:Invalid base64 data")
			return
		}
		if len(s.gfx.buf)+len(decoded) > maxGfxImageBytes {
			s.gfxFailLoad("EINVAL:Image too large")
			return
		}
		s.gfx.buf = append(s.gfx.buf, decoded...)
	}
	s.gfx.pend = in[n:]
}

// gfxFinishLoad completes a transmission: decompress, convert, validate and
// store the image, answer, and place it for a=T.
func (s *Screen) gfxFinishLoad() {
	load := &s.gfx
	g := load.cmd
	data := load.buf
	if load.compress {
		zr, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			s.gfxFailLoad("EILSEQ:Invalid zlib data")
			return
		}
		out, err := io.ReadAll(io.LimitReader(zr, maxGfxImageBytes))
		zr.Close()
		if err != nil {
			s.gfxFailLoad("EILSEQ:Invalid zlib data")
			return
		}
		data = out
	}
	w, h := g.dataWidth, g.dataHeight
	var pix []byte
	switch load.fmt {
	case 32:
		if w <= 0 || h <= 0 || len(data) != 4*w*h {
			s.gfxFailLoad("EINVAL:Image dimensions do not match data size")
			return
		}
		pix = data
	case 24:
		if w <= 0 || h <= 0 || len(data) != 3*w*h {
			s.gfxFailLoad("EINVAL:Image dimensions do not match data size")
			return
		}
		pix = make([]byte, 4*w*h)
		for i := 0; i < w*h; i++ {
			pix[4*i] = data[3*i]
			pix[4*i+1] = data[3*i+1]
			pix[4*i+2] = data[3*i+2]
			pix[4*i+3] = 255
		}
	case 100:
		// Check the declared dimensions first so a crafted PNG cannot make the
		// decoder allocate an enormous bitmap.
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			s.gfxFailLoad("EILSEQ:Invalid PNG data")
			return
		}
		if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxGfxImageDim || cfg.Height > maxGfxImageDim {
			s.gfxFailLoad("EFBIG:Image dimensions too large")
			return
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			s.gfxFailLoad("EILSEQ:Invalid PNG data")
			return
		}
		w, h, pix = imageToRGBA(img)
	default:
		s.gfxFailLoad("ENOTSUPPORTED")
		return
	}
	// Store or replace the image.
	id := s.imageIDFor(g)
	img := &Image{ID: id, W: w, H: h, Pix: pix, Seq: s.imageSeq}
	s.imageSeq++
	if s.images == nil {
		s.images = make(map[uint32]*Image)
	}
	s.images[id] = img
	// Bound total stored image memory: evict the oldest images first.
	for len(s.images) > 1 {
		total, oldestID, oldestSeq := 0, uint32(0), ^uint64(0)
		for iid, im := range s.images {
			total += len(im.Pix)
			if im.Seq < oldestSeq {
				oldestSeq, oldestID = im.Seq, iid
			}
		}
		if total <= maxGfxStoredBytes {
			break
		}
		delete(s.images, oldestID)
	}
	s.bump()
	// Answer (only when the command carried an id or number).
	if (g.id != 0 || g.imageNumber != 0) && load.quiet < 1 {
		s.gfxResponseKeys(g, "OK")
	}
	s.gfx = gfxLoad{}
	// a=T: display the image at the cursor.
	if g.action == 'T' {
		s.gfxPlace(g, img)
	}
}

// imageIDFor resolves the client id for a command, assigning one when needed.
func (s *Screen) imageIDFor(g gfxCommand) uint32 {
	if g.id != 0 {
		if g.id >= s.nextImageID {
			s.nextImageID = g.id + 1
		}
		return g.id
	}
	if g.imageNumber != 0 {
		if id, ok := s.imageNumbers[g.imageNumber]; ok {
			return id
		}
		id := s.nextFreeImageID()
		if s.imageNumbers == nil {
			s.imageNumbers = make(map[uint32]uint32)
		}
		s.imageNumbers[g.imageNumber] = id
		return id
	}
	return s.nextFreeImageID()
}

func (s *Screen) nextFreeImageID() uint32 {
	id := s.nextImageID
	if id == 0 {
		id = 1
	}
	s.nextImageID = id + 1
	return id
}

// findImage resolves i= or I= to a live image.
func (s *Screen) findImage(g gfxCommand) *Image {
	if g.id != 0 {
		return s.images[g.id]
	}
	if g.imageNumber != 0 {
		if id, ok := s.imageNumbers[g.imageNumber]; ok {
			return s.images[id]
		}
	}
	return nil
}

// gfxPut implements a=p: display a previously transmitted image.
func (s *Screen) gfxPut(g gfxCommand) {
	if g.id == 0 && g.imageNumber == 0 {
		s.gfxResponse(g, "ENOENT:Put graphics command without image id or number")
		return
	}
	img := s.findImage(g)
	if img == nil {
		s.gfxResponse(g, "ENOENT:Put command refers to non-existent image with id: "+itoa(int(g.id))+" and number: "+itoa(int(g.imageNumber)))
		return
	}
	s.gfxPlace(g, img)
	if g.quiet < 1 {
		s.gfxResponseKeys(g, "OK")
	}
}

// gfxPlace creates or updates a placement of img at the cursor and moves the
// cursor per the C= policy.
func (s *Screen) gfxPlace(g gfxCommand, img *Image) {
	// An existing placement with the same p= is updated in place.
	if g.placementID != 0 {
		for i := range img.Placements {
			p := &img.Placements[i]
			if p.ID == g.placementID {
				s.applyPlacement(g, img, p)
				s.bump()
				return
			}
		}
	}
	if g.unicodePl != 0 {
		img.Placeholder = true
	}
	s.nextPlacementID++
	p := Placement{ID: s.nextPlacementID}
	if g.placementID != 0 {
		p.ID = g.placementID
		if g.placementID >= s.nextPlacementID {
			s.nextPlacementID = g.placementID + 1
		}
	}
	s.applyPlacement(g, img, &p)
	img.Placements = append(img.Placements, p)
	// Cursor movement policy: C=0 (default) moves the cursor past the image.
	if g.cursorMove != 1 && g.unicodePl == 0 {
		s.cx += p.Cols
		s.cy += p.Rows - 1
		s.ensureBounds(false)
		if s.cy > s.marginBottom {
			s.scrollRegionUp(s.cy - s.marginBottom)
			s.cy = s.marginBottom
			s.ensureBounds(false)
		}
	}
	s.bump()
}

// applyPlacement fills in a placement from the command's placement keys.
func (s *Screen) applyPlacement(g gfxCommand, img *Image, p *Placement) {
	p.Col = s.cx
	p.Row = s.cy
	p.XPx = g.cellXOffset
	p.YPx = g.cellYOffset
	p.Z = g.zIndex
	cols, rows := g.numCols, g.numRows
	if cols == 0 && rows == 0 {
		// Natural size in cells.
		cols = (img.W + s.cellW - 1) / s.cellW
		if cols < 1 {
			cols = 1
		}
		rows = (img.H + s.cellH - 1) / s.cellH
		if rows < 1 {
			rows = 1
		}
	} else if cols == 0 {
		// Derive cols from the aspect ratio.
		heightPx := rows*s.cellH + p.YPx
		widthPx := heightPx * img.W / max(1, img.H)
		cols = (widthPx + s.cellW - 1) / s.cellW
		if cols < 1 {
			cols = 1
		}
	} else if rows == 0 {
		widthPx := cols*s.cellW + p.XPx
		heightPx := widthPx * img.H / max(1, img.W)
		rows = (heightPx + s.cellH - 1) / s.cellH
		if rows < 1 {
			rows = 1
		}
	}
	p.Cols = cols
	p.Rows = rows
}

// gfxQuery implements a=q. As in kitty, a query with an image id loads and
// validates the transmitted data, answers OK (or an error) and then discards
// the image. This is what clients (e.g. kitten icat) use to detect graphics
// protocol support. A query carrying e=<action> is a feature query: the
// terminal echoes the keys it supports for that action.
func (s *Screen) gfxQuery(g gfxCommand, payload []byte) {
	if g.id == 0 && g.imageNumber == 0 {
		s.gfxResponse(g, "EINVAL:Query graphics command without image id")
		return
	}
	if g.reportSup != 0 {
		s.gfxFeatureQuery(g)
		return
	}
	// Remember what (if anything) the query's id refers to: a query must
	// neither store a new image nor replace an existing one.
	prev := s.findImage(g)
	prevID := uint32(0)
	if prev != nil {
		prevID = prev.ID
	}
	s.gfxTransmit(g, payload) // loads the data, answers OK or an error
	if prev != nil {
		s.images[prevID] = prev
		if g.imageNumber != 0 {
			s.imageNumbers[g.imageNumber] = prevID
		}
	} else if g.id != 0 {
		delete(s.images, g.id)
	} else if id, ok := s.imageNumbers[g.imageNumber]; ok {
		delete(s.images, id)
		delete(s.imageNumbers, g.imageNumber)
	}
	s.bump()
}

// gfxFeatureQuery implements the e=<action> feature query added in kitty 0.51:
// reply i=<id>,e=<action>[,supported keys];OK, echoing the non-default keys of
// the query that this terminal supports for the given action.
func (s *Screen) gfxFeatureQuery(g gfxCommand) {
	act := g.reportSup
	if !strings.ContainsRune("tTqpdfacr", rune(act)) {
		s.gfxResponseKeys(g, "OK")
		return
	}
	var k strings.Builder
	k.WriteString(",e=")
	k.WriteByte(act)
	echo := func(key byte, v int) {
		if v != 0 {
			k.WriteByte(',')
			k.WriteByte(key)
			k.WriteByte('=')
			k.WriteString(itoa(v))
		}
	}
	switch act {
	case 't', 'T', 'q', 'f':
		if g.transm != 0 {
			k.WriteString(",t=")
			k.WriteByte(g.transm)
		}
		if g.compressed {
			k.WriteString(",o=z")
		}
		echo('f', g.format)
		echo('s', g.dataWidth)
		echo('v', g.dataHeight)
		echo('S', g.dataSz)
		echo('O', g.dataOffset)
		echo('N', g.hints)
		if act == 'T' || act == 'f' {
			if act == 'T' {
				echo('p', int(g.placementID))
				echo('x', g.xOffset)
				echo('y', g.yOffset)
				echo('w', g.numCols)
				echo('h', g.numRows)
				echo('X', g.cellXOffset)
				echo('Y', g.cellYOffset)
				echo('c', g.numCols)
				echo('r', g.numRows)
				echo('z', int(g.zIndex))
				echo('C', g.cursorMove)
				echo('U', g.unicodePl)
				echo('k', g.sampling)
				echo('P', int(g.parentID))
				echo('Q', int(g.parentPlace))
			}
		}
	case 'p':
		echo('p', int(g.placementID))
		echo('x', g.xOffset)
		echo('y', g.yOffset)
		echo('w', g.numCols)
		echo('h', g.numRows)
		echo('X', g.cellXOffset)
		echo('Y', g.cellYOffset)
		echo('c', g.numCols)
		echo('r', g.numRows)
		echo('C', g.cursorMove)
		echo('U', g.unicodePl)
		echo('k', g.sampling)
		echo('z', int(g.zIndex))
		echo('P', int(g.parentID))
		echo('Q', int(g.parentPlace))
	case 'd':
		echo('p', int(g.placementID))
		echo('x', g.xOffset)
		echo('y', g.yOffset)
		echo('z', int(g.zIndex))
	}
	s.gfxResponseKeysExtra(g, "OK", k.String())
}

// gfxDelete implements a=d: delete an image and its placements.
func (s *Screen) gfxDelete(g gfxCommand) {
	img := s.findImage(g)
	if img == nil {
		return
	}
	delete(s.images, img.ID)
	for num, id := range s.imageNumbers {
		if id == img.ID {
			delete(s.imageNumbers, num)
		}
	}
	s.bump()
	// No response for deletes (kitty).
}

// gfxResponse sends an error response for a command, honouring q=.
func (s *Screen) gfxResponse(g gfxCommand, msg string) {
	if g.id == 0 && g.imageNumber == 0 {
		return
	}
	if g.quiet >= 2 {
		return
	}
	if g.quiet >= 1 && msg == "OK" {
		return
	}
	s.gfxResponseKeys(g, msg)
}

// gfxResponseKeys builds "ESC _ G i=..,I=..,p=..;msg ESC \".
func (s *Screen) gfxResponseKeys(g gfxCommand, msg string) {
	s.gfxResponseKeysExtra(g, msg, "")
}

// gfxResponseKeysExtra is gfxResponseKeys with extra keys (e.g. ",e=t,...")
// appended before the ";msg" part.
func (s *Screen) gfxResponseKeysExtra(g gfxCommand, msg, extra string) {
	var b strings.Builder
	b.WriteString("\x1b_G")
	if g.id != 0 {
		b.WriteString("i=")
		b.WriteString(itoa(int(g.id)))
	}
	if g.imageNumber != 0 {
		if g.id != 0 {
			b.WriteByte(',')
		}
		b.WriteString("I=")
		b.WriteString(itoa(int(g.imageNumber)))
	}
	if g.placementID != 0 {
		if g.id != 0 || g.imageNumber != 0 {
			b.WriteByte(',')
		}
		b.WriteString("p=")
		b.WriteString(itoa(int(g.placementID)))
	}
	b.WriteString(extra)
	b.WriteByte(';')
	b.WriteString(msg)
	b.WriteString("\x1b\\")
	s.appendResp([]byte(b.String()))
}

// ---------------------------------------------------------------------------
// Placement lifecycle: scrolling and erasing
// ---------------------------------------------------------------------------

// gfxScrollImages adjusts placements when the region [top, bottom] scrolls:
// placements whose top row is inside the region move by amt (-1 up, +1 down).
// Placements that end up entirely above the top of the screen are removed.
func (s *Screen) gfxScrollImages(top, bottom, amt int) {
	if len(s.images) == 0 {
		return
	}
	for _, img := range s.images {
		kept := img.Placements[:0]
		for _, p := range img.Placements {
			if p.Row >= top && p.Row <= bottom {
				p.Row += amt
				if amt < 0 && p.Row+p.Rows <= 0 {
					continue // scrolled off the top: remove
				}
			}
			kept = append(kept, p)
		}
		img.Placements = kept
	}
	s.bump()
}

// removePlacementsInRows removes placements intersecting rows [lo, hi].
func (s *Screen) removePlacementsInRows(lo, hi int) {
	if len(s.images) == 0 || lo > hi {
		return
	}
	for _, img := range s.images {
		kept := img.Placements[:0]
		for _, p := range img.Placements {
			if p.Row <= hi && p.Row+p.Rows-1 >= lo {
				continue
			}
			kept = append(kept, p)
		}
		img.Placements = kept
	}
}

// removePlacementAtRow removes placements anchored at a single row.
func (s *Screen) removePlacementAtRow(row int) {
	if len(s.images) == 0 {
		return
	}
	for _, img := range s.images {
		kept := img.Placements[:0]
		for _, p := range img.Placements {
			if p.Row == row {
				continue
			}
			kept = append(kept, p)
		}
		img.Placements = kept
	}
}

// removeAllPlacements removes every placement (ED 3 / RIS).
func (s *Screen) removeAllPlacements() {
	for _, img := range s.images {
		img.Placements = nil
	}
}

// imageToRGBA converts a decoded image to straight-alpha RGBA bytes (the
// format the renderer uploads), using the concrete image type's Pix slice when
// possible to avoid a per-pixel At()/RGBA() call.
func imageToRGBA(img image.Image) (w, h int, pix []byte) {
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	pix = make([]byte, 4*w*h)
	switch im := img.(type) {
	case *image.NRGBA: // what png.Decode returns for RGBA PNGs (already straight alpha)
		for y := 0; y < h; y++ {
			off := (y+b.Min.Y-im.Rect.Min.Y)*im.Stride + (b.Min.X-im.Rect.Min.X)*4
			copy(pix[y*4*w:(y+1)*4*w], im.Pix[off:off+4*w])
		}
		return
	case *image.RGBA: // premultiplied: un-premultiply to straight alpha
		for y := 0; y < h; y++ {
			off := (y+b.Min.Y-im.Rect.Min.Y)*im.Stride + (b.Min.X-im.Rect.Min.X)*4
			row := im.Pix[off : off+4*w]
			dst := pix[y*4*w : (y+1)*4*w]
			for x := 0; x < w; x++ {
				a := row[4*x+3]
				if a == 255 {
					dst[4*x] = row[4*x]
					dst[4*x+1] = row[4*x+1]
					dst[4*x+2] = row[4*x+2]
				} else if a == 0 {
					dst[4*x], dst[4*x+1], dst[4*x+2] = 0, 0, 0
				} else {
					aa := uint32(a)
					dst[4*x] = uint8(uint32(row[4*x]) * 255 / aa)
					dst[4*x+1] = uint8(uint32(row[4*x+1]) * 255 / aa)
					dst[4*x+2] = uint8(uint32(row[4*x+2]) * 255 / aa)
				}
				dst[4*x+3] = a
			}
		}
		return
	case *image.Paletted:
		pal := make([][4]uint8, len(im.Palette))
		for i, c := range im.Palette {
			r, g, bb, a := c.RGBA()
			if a == 255 {
				pal[i] = [4]uint8{uint8(r), uint8(g), uint8(bb), 255}
			} else if a == 0 {
				pal[i] = [4]uint8{0, 0, 0, 0}
			} else {
				pal[i] = [4]uint8{uint8(r * 255 / a), uint8(g * 255 / a), uint8(bb * 255 / a), uint8(a)}
			}
		}
		for y := 0; y < h; y++ {
			row := im.Pix[(y+b.Min.Y-im.Rect.Min.Y)*im.Stride+(b.Min.X-im.Rect.Min.X):]
			dst := pix[y*4*w : (y+1)*4*w]
			for x := 0; x < w; x++ {
				c := pal[row[x]]
				dst[4*x] = c[0]
				dst[4*x+1] = c[1]
				dst[4*x+2] = c[2]
				dst[4*x+3] = c[3]
			}
		}
		return
	case *image.Gray:
		for y := 0; y < h; y++ {
			row := im.Pix[(y+b.Min.Y-im.Rect.Min.Y)*im.Stride+(b.Min.X-im.Rect.Min.X):]
			dst := pix[y*4*w : (y+1)*4*w]
			for x := 0; x < w; x++ {
				v := row[x]
				dst[4*x], dst[4*x+1], dst[4*x+2], dst[4*x+3] = v, v, v, 255
			}
		}
		return
	}
	// generic fallback (16-bit, etc.)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bb, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			i := 4 * (y*w + x)
			if a == 65535 {
				pix[i], pix[i+1], pix[i+2], pix[i+3] = uint8(r>>8), uint8(g>>8), uint8(bb>>8), 255
			} else if a == 0 {
				pix[i], pix[i+1], pix[i+2], pix[i+3] = 0, 0, 0, 0
			} else {
				pix[i] = uint8(r * 65535 / a >> 8)
				pix[i+1] = uint8(g * 65535 / a >> 8)
				pix[i+2] = uint8(bb * 65535 / a >> 8)
				pix[i+3] = uint8(a >> 8)
			}
		}
	}
	return
}
