//go:build windows

package pty

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// StartPipes launches the command with plain anonymous pipes instead of a
// pseudo console. Nothing interprets the byte stream: whatever the program
// writes to stdout (including APC sequences such as the kitty graphics
// protocol) reaches the terminal verbatim, and whatever we write to stdin
// reaches the program. Used for WSL, where kittywin-bridge provides the real
// pty on the Linux side.
func StartPipes(cfg Config) (*Proc, error) {
	if cfg.CommandLine == "" {
		return nil, errors.New("pty: empty command line")
	}
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, fmt.Errorf("create stdin pipe: %w", err)
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		windows.CloseHandle(inR)
		windows.CloseHandle(inW)
		return nil, fmt.Errorf("create stdout pipe: %w", err)
	}
	// the child ends must be inheritable
	const inherit = windows.HANDLE_FLAG_INHERIT
	if err := windows.SetHandleInformation(inR, inherit, inherit); err != nil {
		return nil, err
	}
	if err := windows.SetHandleInformation(outW, inherit, inherit); err != nil {
		return nil, err
	}

	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput = inR
	si.StdOutput = outW
	si.StdErr = outW

	cmdLinePtr, err := syscall.UTF16PtrFromString(cfg.CommandLine)
	if err != nil {
		return nil, err
	}
	var dirPtr *uint16
	if cfg.Dir != "" {
		if dirPtr, err = syscall.UTF16PtrFromString(cfg.Dir); err != nil {
			return nil, err
		}
	}
	envBlock, err := buildEnvBlock(cfg.Env)
	if err != nil {
		return nil, err
	}

	var pi windows.ProcessInformation
	// CREATE_NO_WINDOW: our process is a GUI-subsystem app with no console, so
	// without this flag every console child (wsl.exe) gets a new console window
	// — which Windows 11 hands to Windows Terminal as a popup tab.
	const flags = windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NO_WINDOW
	r, _, lastErr := procCreateProcessW.Call(
		0,
		uintptr(unsafe.Pointer(cmdLinePtr)),
		0, 0,
		1, // inherit handles: the child ends of the pipes
		uintptr(flags),
		uintptr(unsafe.Pointer(&envBlock[0])),
		uintptr(unsafe.Pointer(dirPtr)),
		uintptr(unsafe.Pointer(&si)),
		uintptr(unsafe.Pointer(&pi)),
	)
	// our copies of the child ends are no longer needed
	_ = windows.CloseHandle(inR)
	_ = windows.CloseHandle(outW)
	if r == 0 {
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		if lastErr == nil {
			lastErr = errors.New("CreateProcessW failed")
		}
		return nil, fmt.Errorf("CreateProcessW: %w", lastErr)
	}

	p := &Proc{
		in:     os.NewFile(uintptr(inW), "pipe-in"),
		out:    os.NewFile(uintptr(outR), "pipe-out"),
		pi:     pi,
		pid:    int(pi.ProcessId),
		pipes:  true,
		cols:   cfg.Cols,
		rows:   cfg.Rows,
		waitCh: make(chan struct{}),
	}
	go p.waitLoop()
	return p, nil
}
