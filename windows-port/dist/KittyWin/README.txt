KittyWin - the fast, GPU based kitty terminal, ported to Windows (portable)
=========================================================================

KittyWin is a native Windows port of the kitty terminal emulator's protocols
and user interface. It is a "green" application:

  * no installation - just run kitty.exe
  * no administrator rights required
  * nothing is written to the registry or to Program Files
  * all settings live in kitty.conf next to kitty.exe
  * delete the folder to uninstall

Contents
--------
  kitty.exe                  the terminal (single self-contained executable)
  kitty.conf                 configuration (kitty.conf compatible subset)
  shell-integration/         PowerShell prompt marks (OSC 133) script
  README.txt                 this file

Running
-------
Double-click kitty.exe, or run it from a prompt:

  kitty.exe                        start the default shell (PowerShell 7 if
                                   installed, else Windows PowerShell, else cmd)
  kitty.exe --config my.conf       use a different configuration file
  kitty.exe --override font_size=14
  kitty.exe -d C:\work             start in a directory
  kitty.exe -T "My title"
  kitty.exe powershell -NoLogo     run a specific program instead of the shell
  kitty.exe --version | --help

Configuration
-------------
kitty.conf next to kitty.exe is read at start-up (also ./config/kitty.conf,
or %APPDATA%\kitty\kitty.conf if no local file exists). In the file, use the
usual kitty syntax:

  font_family   Cascadia Mono
  font_size     12.0
  background    #101010
  foreground    #e0e0e0
  color1        #cc0403
  map ctrl+shift+t new_tab
  map ctrl+shift+enter new_window

Supported options include font_*, bold_font/italic_font, font_size, line_height,
symbol_map, cursor_shape, cursor_blink_interval, scrollback_lines, scrollbar,
wheel_scroll_multiplier, background/foreground/cursor/selection colours,
color0..color255, active/inactive border and tab colours, window_padding_width,
window_margin_width, window_border_width, tab_bar_* (edge/style/min_tabs/colours),
shell, editor, term, kitty_mod, enabled_layouts, clear_all_shortcuts,
enable_audio_bell, visual_bell_duration, copy_on_select, url_style,
kitty_mod and map/action_alias. Unknown options produce a warning, never an error.

Keyboard
--------
The kitty keyboard protocol is implemented (all 5 progressive enhancement
flags, including event types and associated text), so modern programs such as
neovim, helix, and kitty's own kittens get full key information. Otherwise the
legacy xterm encodings are used.

Default shortcuts (kitty_mod = ctrl+shift):
  ctrl+shift+c / v        copy / paste
  ctrl+shift+t / q        new tab / close tab
  ctrl+shift+left/right   previous / next tab
  ctrl+shift+enter        new window (split)
  ctrl+shift+w            close window
  ctrl+shift+up/down/k/j  scroll one line
  ctrl+shift+page_up/dn   scroll one page
  ctrl+shift+home/end     scroll to top / bottom
  ctrl+shift+z / x        jump to previous / next shell prompt (OSC 133)
  ctrl+shift+equal/minus  increase / decrease font size
  ctrl+shift+backspace    reset font size
  ctrl+shift+l            next layout
  ctrl+shift+n            new OS window
  ctrl+shift+f1..         see kitty documentation for the full list

Mouse
-----
Click-drag selects, double click selects a word, triple click selects a line.
Right-drag extends, middle click pastes the selection. The wheel scrolls the
scrollback; applications that request mouse reporting receive the events
(including SGR 1006 encoding).

Terminal features
-----------------
  * full VT/ANSI parser: SGR (16/256/truecolour, underline styles), scroll
    regions, alternate screen (1049/47/1047), tabs, charsets incl. DEC line
    drawing, wide and combining characters, DECSC/DECRC, soft reset
  * scrollback with soft-wrap markers and shell prompt marks (OSC 133)
  * titles (OSC 0/1/2), cwd reporting (OSC 7), hyperlinks (OSC 8),
    clipboard (OSC 52), colour queries/setting (OSC 4/10/11/12),
    notifications (OSC 9/777), SetUserVar (OSC 1337)
  * kitty graphics protocol: transmit + display PNG/RGB/RGBA images,
    chunked transfer, zlib compression, placement and deletion
  * kitty keyboard protocol
  * tabs and splits: tall, fat, grid, vertical, horizontal, stack layouts
  * powerline/nerd-font symbols via the primary font or symbol_map

Notes and limitations
---------------------
  * This is an independent Go reimplementation of kitty's terminal behaviour
    for Windows (kitty itself does not run on Windows, and its GLFW is
    POSIX-only). Protocols, config syntax and defaults follow kitty 0.51.1.
  * Programs are hosted in a Windows pseudo console (ConPTY). ConPTY rewrites
    the child's output, which has consequences that no Windows terminal can
    avoid: the kitty graphics protocol (APC sequences) is stripped before it
    reaches the terminal, and ConPTY has its own idea of cursor/erase state.
    The graphics protocol is implemented in the terminal core (parsing,
    chunking, PNG/zlib decoding, placement and deletion) and is ready for a
    non-ConPTY transport, but images are not displayed under ConPTY.
  * No remote-control socket (kitty @), no kittens, no ligatures, no
    background images or transparency.
  * Colour emoji are rendered from the font's COLR/CPAL layers (Segoe UI
    Emoji), so status-bar icons and emoji show their real colours.
  * Text rendering and colours come from GDI glyph atlases uploaded to an
    OpenGL texture, drawn with the OpenGL 1.1 fixed-function pipeline.

Licence
-------
The terminal behaviour follows kitty (GPLv3) by Kovid Goyal. This Windows port
is provided under the GPLv3 as well. See LICENSE for details.
