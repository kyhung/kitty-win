// Package pty hosts a child shell inside a Windows pseudo console (ConPTY)
// and exposes it as a byte stream, the way a POSIX terminal would expose a
// pty master.
package pty

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	noEnv                  = false
	kernel32               = windows.NewLazySystemDLL("kernel32.dll")
	procCreateProcessW     = kernel32.NewProc("CreateProcessW")
	procGetExitCodeProcess = kernel32.NewProc("GetExitCodeProcess")
)

// Config describes how to start the shell process.
type Config struct {
	// CommandLine is a Windows command line, e.g. `powershell.exe -NoLogo`.
	CommandLine string
	// Dir is the working directory ("" = inherit).
	Dir string
	// Env holds extra environment variables in KEY=VALUE form; they are
	// added on top of the current process environment.
	Env []string
	// Cols, Rows are the initial pseudo console size in character cells.
	Cols, Rows int
}

// Proc is a running child process attached to a pseudo console.
type Proc struct {
	hpc   windows.Handle
	pipes bool     // raw pipe transport (no pseudo console)
	in    *os.File // we write here -> child stdin
	out   *os.File // child stdout/stderr -> we read here

	pi   windows.ProcessInformation
	pid  int
	cols int
	rows int

	closeOnce sync.Once
	mu        sync.Mutex
	closed    bool
	exited    bool
	cellW     int // cell size in pixels, used for in-band resize notifications
	cellH     int
	waitOnce  sync.Once
	exitCode  uint32
	waitCh    chan struct{}
}

// Start launches the command inside a new pseudo console.
func Start(cfg Config) (*Proc, error) {
	if cfg.Cols <= 0 {
		cfg.Cols = 80
	}
	if cfg.Rows <= 0 {
		cfg.Rows = 25
	}
	if cfg.CommandLine == "" {
		cfg.CommandLine = "cmd.exe"
	}

	var inRead, inWrite, outRead, outWrite windows.Handle
	if err := windows.CreatePipe(&inRead, &inWrite, nil, 0); err != nil {
		return nil, fmt.Errorf("create input pipe: %w", err)
	}
	if err := windows.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		windows.CloseHandle(inRead)
		windows.CloseHandle(inWrite)
		return nil, fmt.Errorf("create output pipe: %w", err)
	}

	var hpc windows.Handle
	size := windows.Coord{X: int16(cfg.Cols), Y: int16(cfg.Rows)}
	if err := windows.CreatePseudoConsole(size, inRead, outWrite, 0, &hpc); err != nil {
		windows.CloseHandle(inRead)
		windows.CloseHandle(inWrite)
		windows.CloseHandle(outRead)
		windows.CloseHandle(outWrite)
		return nil, fmt.Errorf("CreatePseudoConsole: %w", err)
	}
	// The pseudoconsole owns the child ends of both pipes now.
	_ = windows.CloseHandle(inRead)
	_ = windows.CloseHandle(outWrite)

	attrList, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		windows.ClosePseudoConsole(hpc)
		return nil, fmt.Errorf("NewProcThreadAttributeList: %w", err)
	}
	if err := attrList.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, unsafe.Pointer(hpc), unsafe.Sizeof(hpc)); err != nil {
		attrList.Delete()
		windows.ClosePseudoConsole(hpc)
		return nil, fmt.Errorf("UpdateProcThreadAttribute: %w", err)
	}

	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.ProcThreadAttributeList = attrList.List()
	// The child must not inherit our own std handles (which point at whatever
	// the parent process was launched with, e.g. NUL): request explicit
	// (null) handles so it uses the pseudoconsole console instead. Without
	// this cmd.exe/powershell see EOF on stdin and exit immediately.
	si.Flags = windows.STARTF_USESTDHANDLES

	cmdLinePtr, err := syscall.UTF16PtrFromString(cfg.CommandLine)
	if err != nil {
		attrList.Delete()
		windows.ClosePseudoConsole(hpc)
		return nil, err
	}
	var dirPtr *uint16
	if cfg.Dir != "" {
		if dirPtr, err = syscall.UTF16PtrFromString(cfg.Dir); err != nil {
			attrList.Delete()
			windows.ClosePseudoConsole(hpc)
			return nil, err
		}
	}

	envBlock, err := buildEnvBlock(cfg.Env)
	if err != nil {
		attrList.Delete()
		windows.ClosePseudoConsole(hpc)
		return nil, err
	}

	var pi windows.ProcessInformation
	const flags = windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT
	r, _, lastErr := procCreateProcessW.Call(
		0,
		uintptr(unsafe.Pointer(cmdLinePtr)),
		0, 0,
		0, // do not inherit handles: ConPTY passes the pseudoconsole attr
		uintptr(flags),
		func() uintptr {
			if noEnv {
				return 0
			}
			return uintptr(unsafe.Pointer(&envBlock[0]))
		}(),
		uintptr(unsafe.Pointer(dirPtr)),
		uintptr(unsafe.Pointer(&si)),
		uintptr(unsafe.Pointer(&pi)),
	)
	attrList.Delete()
	if r == 0 {
		windows.ClosePseudoConsole(hpc)
		windows.CloseHandle(outRead)
		windows.CloseHandle(inWrite)
		if lastErr == nil {
			lastErr = errors.New("CreateProcessW failed")
		}
		return nil, fmt.Errorf("CreateProcessW: %w", lastErr)
	}

	p := &Proc{
		hpc:    hpc,
		in:     os.NewFile(uintptr(inWrite), "conpty-in"),
		out:    os.NewFile(uintptr(outRead), "conpty-out"),
		pi:     pi,
		pid:    int(pi.ProcessId),
		cols:   cfg.Cols,
		rows:   cfg.Rows,
		waitCh: make(chan struct{}),
	}
	go p.waitLoop()
	return p, nil
}

// buildEnvBlock makes a sorted, double-NUL terminated UTF-16 environment block
// from the current process environment plus extra overrides.
func buildEnvBlock(extra []string) ([]uint16, error) {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if i := indexByte(kv, '='); i > 0 {
			env[stringsUpper(kv[:i])] = kv[i+1:]
		}
	}
	// Keep the original casing for the keys we add, but de-dupe case-insensitively.
	for _, kv := range extra {
		i := indexByte(kv, '=')
		if i <= 0 {
			continue
		}
		k := kv[:i]
		env[stringsUpper(k)] = kv[i+1:]
	}
	// Recover key casing: re-scan os.Environ and extra for display names.
	names := map[string]string{}
	for _, kv := range append(os.Environ(), extra...) {
		if i := indexByte(kv, '='); i > 0 {
			names[stringsUpper(kv[:i])] = kv[:i]
		}
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []uint16
	for _, k := range keys {
		name := names[k]
		if name == "" {
			name = k
		}
		line := name + "=" + env[k]
		out = append(out, utf16.Encode([]rune(line))...)
		out = append(out, 0)
	}
	if len(out) == 0 {
		out = append(out, 0)
	}
	out = append(out, 0)
	return out, nil
}

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

func stringsUpper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 32
		}
	}
	return string(b)
}

func (p *Proc) waitLoop() {
	_, _ = windows.WaitForSingleObject(p.pi.Process, windows.INFINITE)
	var code uint32
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	r, _, _ := procGetExitCodeProcess.Call(uintptr(p.pi.Process), uintptr(unsafe.Pointer(&code)))
	p.mu.Lock()
	if r != 0 && !closed {
		p.exitCode = code
		p.exited = true
	}
	p.mu.Unlock()
	p.waitOnce.Do(func() { close(p.waitCh) })
}

// Read reads output produced by the child process.
func (p *Proc) Read(b []byte) (int, error) { return p.out.Read(b) }

// Write sends input to the child process.
func (p *Proc) Write(b []byte) (int, error) { return p.in.Write(b) }

// WriteString is a convenience wrapper around Write.
func (p *Proc) WriteString(s string) (int, error) { return p.in.Write([]byte(s)) }

// Pid returns the process id of the child.
func (p *Proc) Pid() int { return p.pid }

// ExitCode returns the exit code once the process has exited on its own, and
// whether it has exited yet. A process killed by Close is not reported as a
// normal exit.
func (p *Proc) ExitCode() (uint32, bool) {
	select {
	case <-p.waitCh:
		p.mu.Lock()
		defer p.mu.Unlock()
		if !p.exited {
			return 0, false
		}
		return p.exitCode, true
	default:
		return 0, false
	}
}

// SetCellPixels records the size of one character cell in pixels so resize
// notifications can carry pixel dimensions.
func (p *Proc) SetCellPixels(pxw, pxh int) {
	p.mu.Lock()
	p.cellW, p.cellH = pxw, pxh
	p.mu.Unlock()
}

// Resize changes the terminal dimensions. With a pseudo console this calls
// ResizePseudoConsole; with the raw pipe transport it sends the kitty in-band
// resize notification that kittywin-bridge applies to the Linux pty.
func (p *Proc) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errors.New("pty: closed")
	}
	if cols == p.cols && rows == p.rows {
		p.mu.Unlock()
		return nil
	}
	p.cols, p.rows = cols, rows
	isPipes := p.pipes
	pxw, pxh := p.cellW*cols, p.cellH*rows
	cw, ch := p.cellW, p.cellH
	p.mu.Unlock()

	if !isPipes {
		return windows.ResizePseudoConsole(p.hpc, windows.Coord{X: int16(cols), Y: int16(rows)})
	}
	if cw == 0 || ch == 0 {
		pxw, pxh = 0, 0
	}
	// CSI 48 ; rows ; cols ; height_px ; width_px t
	seq := fmt.Sprintf("\x1b[48;%d;%d;%d;%d"+"t", rows, cols, pxh, pxw)
	_, err := p.in.Write([]byte(seq))
	return err
}

// Close terminates the pseudo console and releases all resources. The child
// process is terminated first so waitLoop can complete before the process
// handle is closed (closing it under a blocked WaitForSingleObject would fail
// or hit a recycled handle).
func (p *Proc) Close() {
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.mu.Unlock()

		_ = windows.TerminateProcess(p.pi.Process, 1)
		if p.hpc != 0 {
			windows.ClosePseudoConsole(p.hpc)
		}
		_ = p.in.Close()
		_ = p.out.Close()

		// give waitLoop a chance to observe the exit before we drop the handle
		select {
		case <-p.waitCh:
		case <-time.After(2 * time.Second):
		}
		if p.pi.Thread != 0 {
			_ = windows.CloseHandle(p.pi.Thread)
		}
		if p.pi.Process != 0 {
			_ = windows.CloseHandle(p.pi.Process)
		}
	})
}

// Terminate kills the child process immediately.
func (p *Proc) Terminate() {
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed {
		return
	}
	_ = windows.TerminateProcess(p.pi.Process, 1)
}

// DefaultShell returns the command line to use for a new terminal when the
// user has not configured one. Prefers PowerShell 7 (pwsh), then Windows
// PowerShell, then cmd.exe.
func DefaultShell() string {
	for _, candidate := range []string{
		`pwsh.exe -NoLogo`,
		`powershell.exe -NoLogo`,
	} {
		exe := candidate
		if i := indexByte(exe, ' '); i > 0 {
			exe = exe[:i]
		}
		if p, err := lookPath(exe); err == nil && p != "" {
			return candidate
		}
	}
	return `cmd.exe`
}

func lookPath(file string) (string, error) {
	if p, err := os.Stat(file); err == nil && !p.IsDir() {
		return file, nil
	}
	path := os.Getenv("PATH")
	for i := 0; i < len(path); i++ {
		j := i
		for j < len(path) && path[j] != ';' {
			j++
		}
		dir := path[i:j]
		if dir == "" {
			dir = "."
		}
		cand := dir + `\` + file
		if p, err := os.Stat(cand); err == nil && !p.IsDir() {
			return cand, nil
		}
		i = j
	}
	return "", fmt.Errorf("%s not found", file)
}
