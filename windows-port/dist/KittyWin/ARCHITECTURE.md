# KittyWin architecture

KittyWin is a Windows port of the kitty terminal written in Go. It has no cgo
and no external runtime: a single static `.exe` (about 2.8 MB) plus a
`kitty.conf` next to it.

## Why a reimplementation instead of compiling kitty?

Upstream kitty (0.51.1) is ~104k lines of C plus ~190k lines of Python and
its vendored GLFW contains only the X11, Wayland and Cocoa backends. The core
assumes POSIX throughout: `forkpty`, `termios`, `poll()` on file descriptors,
Unix sockets, `mmap`, and signals. There is no Windows code path to build on.

So the port keeps kitty's *behaviour* (protocols, config syntax, defaults,
keyboard model) and rebuilds the platform layers:

| kitty (POSIX)                     | KittyWin (Windows)                             |
|-----------------------------------|------------------------------------------------|
| GLFW + OpenGL 3.x shaders         | Win32 window + WGL, OpenGL 1.1 fixed function  |
| FreeType + HarfBuzz               | GDI glyph rasterisation into an OpenGL atlas    |
| `forkpty` + `poll()` event loop   | ConPTY (`CreatePseudoConsole`) + Win32 message loop |
| X11/Wayland clipboard, OSC 52     | Win32 clipboard (`CF_UNICODETEXT`)              |
| kitty.conf / options definition   | `internal/config` parser (same syntax/defaults) |
| `key_encoding.c`                  | `internal/keys` (port of the encoder)           |
| `vt-parser.c` + `screen.c`        | `internal/term` (parser + screen model)         |

## Packages

    main.go               CLI (--config/--override/-d/-T/--hold/--version/--help)
    internal/term         VT/ANSI parser, screen model, scrollback, SGR, charsets,
                          OSC/DCS/APC handlers, kitty keyboard flag stacks,
                          kitty graphics protocol, terminal replies.  Pure Go.
    internal/keys         Keyboard event -> bytes: legacy xterm and the kitty
                          keyboard protocol (flags 1,2,4,8,16,32).  Pure Go.
    internal/config       kitty.conf parser: defaults, colours, keymaps, includes.
                          Pure Go.
    internal/pty          ConPTY process hosting, resize, exit detection.
    internal/render       WGL context, vertex-array batcher, glyph atlas (GDI),
                          image textures.
    internal/ui           OS window + message loop, tabs and layouts, panes,
                          input mapping, actions, mouse selection, clipboard,
                          and the per-frame renderer.
    tests/                End-to-end verification driven from WSL (PowerShell
                          helpers + pixel assertions on screenshots).

`internal/term`, `internal/keys` and `internal/config` are platform
independent and unit tested on any OS. The Windows-only packages (`ui`, `pty`,
`render`) have their own unit tests too: they are cross-compiled into test
binaries and executed on Windows.

    tests/unit.sh    all unit tests (native + Windows-executed), with coverage
    tests/verify.sh  end-to-end: launches the built exe on the Windows desktop,
                     drives it with SendKeys and asserts on rendered pixels

Test surface: 88 test functions (term 37, config 19, keys 17, ui 8, pty 4,
render 3). Statement coverage: term 81%, keys 95%, config 74%, pty 76%,
render 35%, ui 11% (the ui package is mostly Win32 window plumbing exercised by
the end-to-end harness instead).

## Threading model

* The **UI thread** is the process main goroutine, pinned with
  `runtime.LockOSThread()`. It owns the window, the WGL context, all GDI
  handles and every `term.Screen`. Rendering happens on a 15 ms timer (and on
  `WM_PAINT`) and only when something is dirty, so an idle window uses no CPU.
* Each pane has one **reader goroutine** that blocks on the ConPTY output pipe
  and pushes byte chunks (prefixed with the pane id) into an app-wide queue
  with backpressure at 8 MiB. It never touches the `Screen`.
* The UI thread drains that queue, parses into the `Screen`, and writes any
  terminal replies back to the pseudo console.
* Child exit is detected by polling the process handle (`ExitCode`) rather
  than by pipe EOF, because ConPTY keeps the output pipe open.

## Rendering

OpenGL 1.1 fixed function with client-side vertex arrays, two batches per
frame: solid colour quads (backgrounds, cursor, underlines, borders, tab bar)
and one textured batch for glyphs sampled from a 1024x1024 RGBA atlas
(white RGB, alpha = coverage, `GL_MODULATE` so the vertex colour tints the
glyph). Glyphs are rasterised on demand with `ExtTextOutW` into a top-down
32bpp DIB section and uploaded with `glTexSubImage2D`.

A Win64 ABI constraint shaped this design: Go's `syscall` passes arguments in
integer registers, so GL entry points that take `float` parameters
(`glOrtho`, `glClearColor`, `glVertex2f`) cannot be called directly. The
projection matrix is installed with `glLoadMatrixf` (a pointer argument) and
all geometry goes through vertex arrays.

## Not implemented / known gaps

* ConPTY strips APC, so kitty graphics images are parsed and stored but never
  reach the renderer in practice.
* No remote control (`kitty @`), no kittens, no ligatures, no background
  images/transparency, no scrollback pager, no URL hints overlay.
* Combining marks render one per cell without full grapheme cluster shaping.
* Colour emoji are composited from Segoe UI Emoji's COLR v0/CPAL layers
  (GDI has no colour-font rasterisation); COLR v1 gradients/paint tables and
  emoji ZWJ sequences are not supported.
* The `splits` layout falls back to `tall`.
