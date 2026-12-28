// Package render draws the terminal with OpenGL 1.1 fixed-function pipeline
// and rasterises glyphs with GDI into a texture atlas.
package render

import (
	"errors"

	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Color is a straight-alpha RGBA colour.
type Color struct{ R, G, B, A uint8 }

func (c Color) rgba() (r, g, b, a uint8) {
	if c.A == 0 {
		return c.R, c.G, c.B, 255
	}
	return c.R, c.G, c.B, c.A
}

var (
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	opengl32 = windows.NewLazySystemDLL("opengl32.dll")

	pChoosePixelFormat = gdi32.NewProc("ChoosePixelFormat")
	pSetPixelFormat    = gdi32.NewProc("SetPixelFormat")
	pSwapBuffers       = gdi32.NewProc("SwapBuffers")
	pGetDC             = user32.NewProc("GetDC")

	pwglCreateContext  = opengl32.NewProc("wglCreateContext")
	pwglMakeCurrent    = opengl32.NewProc("wglMakeCurrent")
	pwglDeleteContext  = opengl32.NewProc("wglDeleteContext")
	pwglGetProcAddress = opengl32.NewProc("wglGetProcAddress")

	glClear              = opengl32.NewProc("glClear")
	glViewport           = opengl32.NewProc("glViewport")
	glMatrixMode         = opengl32.NewProc("glMatrixMode")
	glLoadIdentity       = opengl32.NewProc("glLoadIdentity")
	glLoadMatrixf        = opengl32.NewProc("glLoadMatrixf")
	glEnable             = opengl32.NewProc("glEnable")
	glDisableClientState = opengl32.NewProc("glDisableClientState")
	glEnableClientState  = opengl32.NewProc("glEnableClientState")
	glDisable            = opengl32.NewProc("glDisable")
	glBlendFunc          = opengl32.NewProc("glBlendFunc")
	glGenTextures        = opengl32.NewProc("glGenTextures")
	glBindTexture        = opengl32.NewProc("glBindTexture")
	glTexParameteri      = opengl32.NewProc("glTexParameteri")
	glTexImage2D         = opengl32.NewProc("glTexImage2D")
	glTexSubImage2D      = opengl32.NewProc("glTexSubImage2D")
	glPixelStorei        = opengl32.NewProc("glPixelStorei")
	glVertexPointer      = opengl32.NewProc("glVertexPointer")
	glColorPointer       = opengl32.NewProc("glColorPointer")
	glTexCoordPointer    = opengl32.NewProc("glTexCoordPointer")
	glDrawArrays         = opengl32.NewProc("glDrawArrays")
	glFinish             = opengl32.NewProc("glFinish")
	glGetString          = opengl32.NewProc("glGetString")
	glGetError           = opengl32.NewProc("glGetError")
	glScissor            = opengl32.NewProc("glScissor")
	glTexImage2D1        = opengl32.NewProc("glTexImage2D")
	glDeleteTextures     = opengl32.NewProc("glDeleteTextures")
	glReadPixels         = opengl32.NewProc("glReadPixels")
	glReadBuffer         = opengl32.NewProc("glReadBuffer")
	pReleaseDC           = user32.NewProc("ReleaseDC")
)

// GL constants (OpenGL 1.1)
const (
	glColorBit         = 0x00004000
	glQuads            = 0x0007
	glProjection       = 0x1701
	glModelview        = 0x1700
	glBlend            = 0x0BE2
	glSrcAlpha         = 0x0302
	glOneMinusSrca     = 0x0303
	glTexture2D        = 0x0DE1
	glRgba             = 0x1908
	glUnsignedByte     = 0x1401
	glTextureMinFilter = 0x2801
	glTextureMagFilter = 0x2800
	glNearest          = 0x2600
	glLinear           = 0x2601
	glTextureWrapS     = 0x2802
	glTextureWrapT     = 0x2803
	glClampToEdge      = 0x812F
	glTextureEnvMode   = 0x2200
	glModulate         = 0x2100
	glVertexArray      = 0x8074
	glColorArray       = 0x8076
	glTexCoordArray    = 0x8078
	glPackAlignment    = 0x0D05
	glUnpackAlignment  = 0x0CF5
	glDepthTest        = 0x0B71
	glCullFace         = 0x0B44
)

type pixelFormatDescriptor struct {
	nSize           uint16
	nVersion        uint16
	dwFlags         uint32
	iPixelType      byte
	cColorBits      byte
	cRedBits        byte
	cRedShift       byte
	cGreenBits      byte
	cGreenShift     byte
	cBlueBits       byte
	cBlueShift      byte
	cAlphaBits      byte
	cAlphaShift     byte
	cAccumBits      byte
	cAccumRedBits   byte
	cAccumGreenBits byte
	cAccumBlueBits  byte
	cAccumAlphaBits byte
	cDepthBits      byte
	cStencilBits    byte
	cAuxBuffers     byte
	iLayerType      byte
	bReserved       byte
	dwLayerMask     uint32
	dwVisibleMask   uint32
	dwDamageMask    uint32
}

// vert is the interleaved vertex format used for both batches.
type vert struct {
	X, Y       float32
	R, G, B, A uint8
	U, V       float32
}

const atlasSize = 1024

// Renderer holds the WGL context and all render state. Methods must be called
// from the thread that called Init.
type Renderer struct {
	hwnd          uintptr
	hdc           uintptr
	hrc           uintptr
	Width, Height int

	// texture atlas
	atlas              uint32
	nextX, nextY, rowH int

	// glyph cache
	glyph map[glyphKey]glyphSlot

	// batches
	colorVerts []vert
	texVerts   []vert

	// fonts
	fonts *FontSet

	// scratch buffers
	scratch []byte

	// debug frame capture: grab the back buffer before SwapBuffers
	wantCapture bool
	captureBuf  []byte
	captureW    int
	captureH    int

	// images (kitty graphics protocol): texture cache + pending quads
	imgTex     map[uint32]*imgTexture
	imgUsed    map[uint32]bool // image ids drawn in the current frame
	imgQuads   []imgQuad
	imgScissor [4]int32
}

type imgTexture struct {
	tex  uint32
	w, h int
	gen  uint64
}

type imgQuad struct {
	tex     uint32
	x, y    float32
	w, h    float32
	scissor [4]int32 // x, y (from top), w, h in window pixels; zero = no clip
}

type glyphKey struct {
	r     rune
	font  uint8 // index into FontSet.faces
	style uint8 // 0 regular 1 bold 2 italic 3 bold-italic
}

type glyphSlot struct {
	u0, v0, u1, v1 float32
	advance        float32
	w, h           float32
	spill          float32 // extra rows above the cell (see face.Spill)
	colored        bool    // colour emoji: draw with a white vertex colour
}

// Init creates the OpenGL context for hwnd. Caller must have called
// runtime.LockOSThread() and must keep this goroutine on the same thread.
func (r *Renderer) Init(hwnd uintptr) error {
	r.hwnd = hwnd
	hdc, _, _ := pGetDC.Call(hwnd)
	if hdc == 0 {
		return errors.New("render: GetDC failed")
	}
	r.hdc = hdc

	pfd := pixelFormatDescriptor{
		nSize:      40,
		nVersion:   1,
		dwFlags:    0x00000004 | 0x00000020 | 0x00000001, // DRAW_TO_WINDOW | SUPPORT_OPENGL | DOUBLEBUFFER
		iPixelType: 0,
		cColorBits: 32,
		cDepthBits: 0,
		iLayerType: 0,
	}
	pf, _, _ := pChoosePixelFormat.Call(hdc, uintptr(unsafe.Pointer(&pfd)))
	if pf == 0 {
		return errors.New("render: ChoosePixelFormat failed")
	}
	ok, _, _ := pSetPixelFormat.Call(hdc, pf, uintptr(unsafe.Pointer(&pfd)))
	if ok == 0 {
		return errors.New("render: SetPixelFormat failed")
	}
	hrc, _, _ := pwglCreateContext.Call(hdc)
	if hrc == 0 {
		return errors.New("render: wglCreateContext failed")
	}
	mc, _, _ := pwglMakeCurrent.Call(hdc, hrc)
	if mc == 0 {
		return errors.New("render: wglMakeCurrent failed")
	}
	r.hrc = hrc

	// Disable vsync: SwapBuffers with vsync blocks the UI thread for up to a
	// full refresh interval (measured 18-21 ms over RDP), which limits the
	// frame rate to ~30 fps and adds input latency. The message-loop timer
	// paces redraws instead.
	if addr, _, _ := pwglGetProcAddress.Call(ptr("wglSwapIntervalEXT")); addr != 0 {
		syscall.SyscallN(addr, 0)
	}

	r.glyph = make(map[glyphKey]glyphSlot, 512)
	r.imgTex = map[uint32]*imgTexture{}
	r.imgUsed = map[uint32]bool{}
	r.fonts = &FontSet{}

	// atlas texture: RGBA, white RGB + coverage in alpha
	var tex uint32
	glGenTextures.Call(1, uintptr(unsafe.Pointer(&tex)))
	r.atlas = tex
	glBindTexture.Call(glTexture2D, uintptr(r.atlas))
	glTexParameteri.Call(glTexture2D, glTextureMinFilter, glNearest)
	glTexParameteri.Call(glTexture2D, glTextureMagFilter, glNearest)
	glTexParameteri.Call(glTexture2D, glTextureWrapS, glClampToEdge)
	glTexParameteri.Call(glTexture2D, glTextureWrapT, glClampToEdge)
	buf := make([]byte, atlasSize*atlasSize*4)
	glTexImage2D.Call(glTexture2D, 0, glRgba, atlasSize, atlasSize, 0, glRgba, glUnsignedByte, uintptr(unsafe.Pointer(&buf[0])))
	glPixelStorei.Call(glPackAlignment, 1)
	glPixelStorei.Call(glUnpackAlignment, 1)
	r.nextX, r.nextY, r.rowH = 1, 1, 0

	glDisable.Call(glDepthTest)
	glDisable.Call(glCullFace)
	glEnable.Call(glBlend)
	glBlendFunc.Call(glSrcAlpha, glOneMinusSrca)
	glMatrixMode.Call(glProjection)
	glLoadIdentity.Call()
	glMatrixMode.Call(glModelview)
	glLoadIdentity.Call()

	// Three-byte colour arrays are not supported by GL 1.1 (must be 4-byte for
	// glColorPointer with GL_UNSIGNED_BYTE; Go structs pad to 4). Fine.
	return nil
}

func ptr(s string) uintptr {
	b, err := syscall.BytePtrFromString(s)
	if err != nil {
		return 0
	}
	return uintptr(unsafe.Pointer(b))
}

// Version returns the GL version string.
func (r *Renderer) Version() string {
	p, _, _ := glGetString.Call(0x1F02)
	if p == 0 {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Pointer(p + uintptr(n))) != 0 && n < 128 {
		n++
	}
	return string(unsafe.Slice((*byte)(unsafe.Pointer(p)), n))
}

// Begin starts a frame. NOTE: Win64 passes floating point arguments in XMM
// registers, which Go's syscall path cannot set, so every GL call used here
// takes only integer arguments or a pointer. The orthographic projection is
// therefore installed with glLoadMatrixf rather than glOrtho.
func (r *Renderer) Begin(w, h int) {
	r.Width, r.Height = w, h
	if w <= 0 || h <= 0 {
		return
	}
	glViewport.Call(0, 0, uintptr(w), uintptr(h))
	// ortho(0, w, h, 0, -1, 1) as a column-major 4x4 matrix
	m := [16]float32{
		2 / float32(w), 0, 0, 0,
		0, -2 / float32(h), 0, 0,
		0, 0, -1, 0,
		-1, 1, 0, 1,
	}
	glMatrixMode.Call(glProjection)
	glLoadMatrixf.Call(uintptr(unsafe.Pointer(&m[0])))
	glMatrixMode.Call(glModelview)
	glLoadIdentity.Call()
	r.colorVerts = r.colorVerts[:0]
	r.texVerts = r.texVerts[:0]
}

// Clear fills the whole window with c. (glClearColor takes floats, which we
// cannot pass through syscall on Win64, so the fill is done with a quad.)
func (r *Renderer) Clear(c Color) {
	glClear.Call(glColorBit)
	r.Rect(0, 0, float32(r.Width), float32(r.Height), c)
}

// Rect appends a solid rectangle.
func (r *Renderer) Rect(x, y, w, h float32, c Color) {
	if w <= 0 || h <= 0 {
		return
	}
	cr, cg, cb, ca := c.rgba()
	x1, y1 := x+w, y+h
	r.colorVerts = append(r.colorVerts,
		vert{X: x, Y: y, R: cr, G: cg, B: cb, A: ca},
		vert{X: x1, Y: y, R: cr, G: cg, B: cb, A: ca},
		vert{X: x1, Y: y1, R: cr, G: cg, B: cb, A: ca},
		vert{X: x, Y: y1, R: cr, G: cg, B: cb, A: ca},
	)
}

// Text draws the glyph for r at (x,y) (top-left of the cell) with the given
// style and colour. It returns the pen advance in pixels.
func (r *Renderer) Text(x, y float32, rune_ rune, bold, italic bool, c Color) float32 {
	if r.fonts == nil || len(r.fonts.faces) == 0 {
		return 0
	}
	slot, ok := r.glyphFor(rune_, bold, italic)
	cr, cg, cb, ca := c.rgba()
	if !ok {
		return slot.advance
	}
	if slot.colored {
		cr, cg, cb, ca = 255, 255, 255, 255
	}
	// Draw the glyph box; it starts `spill` rows above the cell top so
	// accents are not clipped.
	x0, y0 := x, y-slot.spill
	x1, y1 := x+slot.w, y+slot.h-slot.spill
	r.texVerts = append(r.texVerts,
		vert{X: x0, Y: y0, R: cr, G: cg, B: cb, A: ca, U: slot.u0, V: slot.v0},
		vert{X: x1, Y: y0, R: cr, G: cg, B: cb, A: ca, U: slot.u1, V: slot.v0},
		vert{X: x1, Y: y1, R: cr, G: cg, B: cb, A: ca, U: slot.u1, V: slot.v1},
		vert{X: x0, Y: y1, R: cr, G: cg, B: cb, A: ca, U: slot.u0, V: slot.v1},
	)
	return slot.advance
}

// GLError returns and clears the current GL error code (-1 = not available).
func (r *Renderer) GLError() int {
	e, _, _ := glGetError.Call()
	return int(e)
}

// End flushes both batches and swaps the buffers.
func (r *Renderer) End() {
	if r.Width <= 0 || r.Height <= 0 {
		return
	}
	glDisable.Call(glTexture2D)
	glDisableClientState.Call(glTexCoordArray)
	r.flush(r.colorVerts)

	if len(r.texVerts) > 0 {
		glEnable.Call(glTexture2D)
		glBindTexture.Call(glTexture2D, uintptr(r.atlas))
		glEnableClientState.Call(glTexCoordArray)
		r.flush(r.texVerts)
		glDisable.Call(glTexture2D)
		glDisableClientState.Call(glTexCoordArray)
	}
	r.flushImages()
	if r.wantCapture {
		r.wantCapture = false
		r.grabBackBuffer()
	}
	pSwapBuffers.Call(r.hdc)
}

// grabBackBuffer copies the freshly drawn back buffer into captureBuf
// (top-down RGBA). Must be called after all drawing and before SwapBuffers.
func (r *Renderer) grabBackBuffer() {
	if r.Width <= 0 || r.Height <= 0 {
		return
	}
	w, h := r.Width, r.Height
	buf := make([]byte, w*h*4)
	glPixelStorei.Call(glPackAlignment, 1)
	glReadBuffer.Call(0x0405) // GL_BACK
	glReadPixels.Call(0, 0, uintptr(w), uintptr(h), glRgba, glUnsignedByte, uintptr(unsafe.Pointer(&buf[0])))
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		copy(out[y*w*4:(y+1)*w*4], buf[(h-1-y)*w*4:(h-y)*w*4])
	}
	r.captureBuf, r.captureW, r.captureH = out, w, h
}

// RequestCapture asks the next End() to grab the frame.
func (r *Renderer) RequestCapture() { r.wantCapture = true }

// CapturedFrame returns the last grabbed frame (top-down RGBA) and its size.
func (r *Renderer) CapturedFrame() ([]byte, int, int) { return r.captureBuf, r.captureW, r.captureH }

// DrawImage queues a rectangle textured with an RGBA image (kitty graphics
// protocol placement). The image is uploaded once and cached by id.
// scissor is an optional pane clipping rectangle (x, y from top, w, h).
func (r *Renderer) DrawImage(id uint32, gen uint64, pix []byte, iw, ih int, x, y, w, h float32, scissor [4]int32) {
	if iw <= 0 || ih <= 0 || w <= 0 || h <= 0 || len(pix) < iw*ih*4 {
		return
	}
	r.imgUsed[id] = true
	t, ok := r.imgTex[id]
	if !ok || t.w != iw || t.h != ih || t.gen != gen {
		var tex uint32
		if ok {
			tex = t.tex // reuse the texture object, replace its contents
		} else {
			glGenTextures.Call(1, uintptr(unsafe.Pointer(&tex)))
		}
		glBindTexture.Call(glTexture2D, uintptr(tex))
		glTexParameteri.Call(glTexture2D, glTextureMinFilter, glLinear)
		glTexParameteri.Call(glTexture2D, glTextureMagFilter, glLinear)
		glTexParameteri.Call(glTexture2D, glTextureWrapS, glClampToEdge)
		glTexParameteri.Call(glTexture2D, glTextureWrapT, glClampToEdge)
		glTexImage2D.Call(glTexture2D, 0, glRgba, uintptr(iw), uintptr(ih), 0, glRgba, glUnsignedByte, uintptr(unsafe.Pointer(&pix[0])))
		t = &imgTexture{tex: tex, w: iw, h: ih, gen: gen}
		r.imgTex[id] = t
	}
	r.imgQuads = append(r.imgQuads, imgQuad{tex: t.tex, x: x, y: y, w: w, h: h, scissor: scissor})
}

// flushImages draws the queued image quads (called from End after the text).
func (r *Renderer) flushImages() {
	if len(r.imgQuads) == 0 {
		return
	}
	glEnable.Call(glTexture2D)
	glBindTexture.Call(glTexture2D, 0)
	glEnableClientState.Call(glTexCoordArray)
	for _, q := range r.imgQuads {
		if q.scissor[2] > 0 && q.scissor[3] > 0 {
			// glScissor uses a bottom-left origin
			sx := q.scissor[0]
			sy := int32(r.Height) - (q.scissor[1] + q.scissor[3])
			glEnable.Call(0x0C11) // GL_SCISSOR_TEST
			glScissor.Call(uintptr(sx), uintptr(sy), uintptr(q.scissor[2]), uintptr(q.scissor[3]))
		} else {
			glDisable.Call(0x0C11)
		}
		glBindTexture.Call(glTexture2D, uintptr(q.tex))
		v := [4]vert{
			{X: q.x, Y: q.y, R: 255, G: 255, B: 255, A: 255, U: 0, V: 0},
			{X: q.x + q.w, Y: q.y, R: 255, G: 255, B: 255, A: 255, U: 1, V: 0},
			{X: q.x + q.w, Y: q.y + q.h, R: 255, G: 255, B: 255, A: 255, U: 1, V: 1},
			{X: q.x, Y: q.y + q.h, R: 255, G: 255, B: 255, A: 255, U: 0, V: 1},
		}
		glVertexPointer.Call(2, 0x1406, uintptr(unsafe.Sizeof(vert{})), uintptr(unsafe.Pointer(&v[0].X)))
		glColorPointer.Call(4, glUnsignedByte, uintptr(unsafe.Sizeof(vert{})), uintptr(unsafe.Pointer(&v[0].R)))
		glTexCoordPointer.Call(2, 0x1406, uintptr(unsafe.Sizeof(vert{})), uintptr(unsafe.Pointer(&v[0].U)))
		glDrawArrays.Call(glQuads, 0, 4)
	}
	glDisable.Call(0x0C11)
	glDisable.Call(glTexture2D)
	glDisableClientState.Call(glTexCoordArray)
	r.imgQuads = r.imgQuads[:0]
	// Free textures of images that were not drawn this frame: clients (yazi,
	// kitten icat) delete and replace preview images constantly, so keeping
	// every texture ever drawn would leak GPU memory while browsing.
	for id, t := range r.imgTex {
		if !r.imgUsed[id] {
			tex := t.tex
			glDeleteTextures.Call(1, uintptr(unsafe.Pointer(&tex)))
			delete(r.imgTex, id)
		}
	}
	for id := range r.imgUsed {
		delete(r.imgUsed, id)
	}
}

func (r *Renderer) flush(v []vert) {
	if len(v) == 0 {
		return
	}
	glEnableClientState.Call(glVertexArray)
	glEnableClientState.Call(glColorArray)
	glVertexPointer.Call(2, 0x1406, uintptr(unsafe.Sizeof(vert{})), uintptr(unsafe.Pointer(&v[0].X))) // GL_FLOAT
	glColorPointer.Call(4, glUnsignedByte, uintptr(unsafe.Sizeof(vert{})), uintptr(unsafe.Pointer(&v[0].R)))
	if len(r.texVerts) > 0 {
		glTexCoordPointer.Call(2, 0x1406, uintptr(unsafe.Sizeof(vert{})), uintptr(unsafe.Pointer(&v[0].U)))
	}
	glDrawArrays.Call(glQuads, 0, uintptr(len(v)))
}

// glyphFor returns the atlas slot for a rune, rasterising it on demand.
func (r *Renderer) glyphFor(ch rune, bold, italic bool) (glyphSlot, bool) {
	if r.fonts != nil {
		if bold && r.fonts.boldDisabled {
			bold = false
		}
		if italic && r.fonts.italicDisabled {
			italic = false
		}
	}
	style := uint8(0)
	if bold {
		style |= 1
	}
	if italic {
		style |= 2
	}
	faceIdx := r.fonts.faceFor(ch)
	key := glyphKey{r: ch, font: faceIdx, style: style}
	if slot, ok := r.glyph[key]; ok {
		return slot, slot.w > 0
	}

	face := r.fonts.faces[faceIdx]
	hfont := face.fonts[style]
	if hfont == 0 {
		hfont = face.fonts[0]
	}
	// slot geometry always comes from the primary text face, so fallback
	// glyphs (emoji, CJK, symbols) occupy exactly the same cell box and sit on
	// the same baseline
	cw, chh, primSpill, _ := r.fonts.PrimaryMetrics()
	if chh <= 0 {
		chh = 16
	}
	if cw <= 0 {
		cw = 8
	}
	wide := isWide(ch)
	adv := cw // pen advance in pixels for this glyph
	if wide {
		adv = cw * 2
	}
	slotW := adv
	if italic {
		// GDI's synthetic oblique shears the glyph to the right; give the slot
		// room for the overhang so the top-right of italic glyphs is not cut
		slotW += r.fonts.italicOverhang
	}
	// Render into a scratch bitmap of slotW x ch
	spill := primSpill
	if spill < 0 {
		spill = 0
	}
	slotH := chh + spill
	yOff := r.fonts.GlyphYOff(face, spill)
	n := slotW * slotH * 4
	if cap(r.scratch) < n {
		r.scratch = make([]byte, n)
	}
	bmp := r.scratch[:n]
	for i := range bmp {
		bmp[i] = 0
	}
	colored := false
	var colorPix []byte
	if isEmojiRune(ch) && r.fonts.emojiFace != nil && face == r.fonts.emojiFace {
		if pix, ok := r.fonts.ColorGlyph(ch, slotW, slotH, yOff); ok {
			colorPix = pix
			colored = true
		}
	}
	if !colored && !r.fonts.rasterize(hfont, ch, slotW, slotH, yOff, bmp) {
		slot := glyphSlot{advance: float32(slotW)}
		r.glyph[key] = slot
		return slot, false
	}
	// upload as RGBA: white + coverage in alpha for normal glyphs, or the
	// colour emoji pixels as-is (drawn with a white vertex colour)
	upload := make([]byte, n)
	if colored {
		copy(upload, colorPix)
	} else {
		for i := 0; i < slotW*slotH; i++ {
			upload[i*4+0] = 255
			upload[i*4+1] = 255
			upload[i*4+2] = 255
			upload[i*4+3] = bmp[i*4] // blue channel holds the coverage
		}
	}
	// atlas packing
	if r.nextX+slotW >= atlasSize {
		r.nextX = 1
		r.nextY += r.rowH + 1
		r.rowH = 0
	}
	if r.nextY+slotH >= atlasSize {
		// atlas full: wipe and restart (rare; glyph cache keeps stale UVs,
		// so clear it too)
		r.glyph = make(map[glyphKey]glyphSlot, 512)
		r.nextX, r.nextY, r.rowH = 1, 1, 0
	}
	ax, ay := r.nextX, r.nextY
	glBindTexture.Call(glTexture2D, uintptr(r.atlas))
	glTexSubImage2D.Call(glTexture2D, 0, uintptr(ax), uintptr(ay), uintptr(slotW), uintptr(slotH), glRgba, glUnsignedByte, uintptr(unsafe.Pointer(&upload[0])))
	r.nextX += slotW + 1
	if slotH > r.rowH {
		r.rowH = slotH
	}

	slot := glyphSlot{
		u0:      float32(ax) / atlasSize,
		v0:      float32(ay) / atlasSize,
		u1:      float32(ax+slotW) / atlasSize,
		v1:      float32(ay+slotH) / atlasSize,
		advance: float32(adv),
		w:       float32(slotW),
		h:       float32(slotH),
		spill:   float32(spill),
		colored: colored,
	}
	r.glyph[key] = slot
	return slot, true
}

// InitDone reports whether a GL context has been created.
func (r *Renderer) InitDone() bool { return r.hrc != 0 }

// Destroy releases the GL context, the atlas texture and the DC.
func (r *Renderer) Destroy() {
	if r.atlas != 0 {
		var t uint32 = r.atlas
		glDeleteTextures.Call(1, uintptr(unsafe.Pointer(&t)))
		r.atlas = 0
	}
	for _, it := range r.imgTex {
		t := it.tex
		glDeleteTextures.Call(1, uintptr(unsafe.Pointer(&t)))
	}
	r.imgTex = map[uint32]*imgTexture{}
	if r.hrc != 0 {
		pwglMakeCurrent.Call(0, 0)
		pwglDeleteContext.Call(r.hrc)
		r.hrc = 0
	}
	if r.fonts != nil {
		r.fonts.destroy()
		r.fonts = nil
	}
	if r.hdc != 0 {
		pReleaseDC.Call(r.hwnd, r.hdc)
		r.hdc = 0
	}
}

// CellSize returns the current cell dimensions in pixels.
func (r *Renderer) CellSize() (w, h, ascent int) {
	if r.fonts == nil || len(r.fonts.faces) == 0 {
		return 8, 16, 12
	}
	f := r.fonts.faces[0]
	return f.CellW, f.CellH, f.Ascent
}

// Invalidates the glyph cache (call after changing font size/family).
func (r *Renderer) ResetFont() {
	// glyph cache holds slots that are still valid in the atlas, but the
	// metrics changed, so drop everything.
	r.glyph = make(map[glyphKey]glyphSlot, 512)
}

// SetFont (re)creates the glyph atlas font.
func (r *Renderer) SetFont(family, boldFamily, italicFamily, boldItalicFamily string, px, dpi int, linePercent float64, symbols []SymbolMap) error {
	if r.fonts != nil {
		r.fonts.destroy()
	}
	fs := &FontSet{}
	if err := fs.Init(family, boldFamily, italicFamily, boldItalicFamily, px, dpi, linePercent, symbols); err != nil {
		return err
	}
	r.fonts = fs
	r.glyph = make(map[glyphKey]glyphSlot, 512)
	// the atlas is reused; bump the packing cursor so new glyphs don't
	// collide with stale UVs (we cleared the cache, so start over)
	if r.nextY+fs.faces[0].CellH >= atlasSize {
		r.nextX, r.nextY, r.rowH = 1, 1, 0
	}
	return nil
}
