//go:build linux

// kittywin-bridge allocates a Linux pseudo terminal, runs a program on it and
// relays raw bytes between its own stdin/stdout and the pty. KittyWin runs
// this inside WSL to give Linux programs a real terminal that speaks the
// kitty protocols (including APC graphics which ConPTY cannot carry).
//
// Usage:
//
//	kittywin-bridge [--rows N] [--cols N] [--pxw N] [--pxh N] -- command args...
//
// Resizing is requested by the terminal with the kitty in-band resize sequence
//
//	CSI 48 ; rows ; cols ; height_px ; width_px t
//
// which the bridge consumes (the application never sees it) and applies with
// TIOCSWINSZ, which also delivers SIGWINCH to the program.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

type size struct{ rows, cols, pxw, pxh int }

func main() {
	rows, cols, pxw, pxh := 24, 80, 0, 0
	cdDir := ""
	args := os.Args[1:]
	i := 0
	for ; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			i++
			break
		}
		val := func() string {
			if j := strings.IndexByte(a, '='); j >= 0 {
				return a[j+1:]
			}
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch {
		case strings.HasPrefix(a, "--rows"):
			rows, _ = strconv.Atoi(val())
		case strings.HasPrefix(a, "--cols"):
			cols, _ = strconv.Atoi(val())
		case strings.HasPrefix(a, "--pxw"):
			pxw, _ = strconv.Atoi(val())
		case strings.HasPrefix(a, "--pxh"):
			pxh, _ = strconv.Atoi(val())
		case strings.HasPrefix(a, "--cd"):
			cdDir = val()
		default:
			// first non-option token starts the command
			goto havecmd
		}
	}
havecmd:
	cmdArgs := args[i:]
	if len(cmdArgs) == 0 {
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/sh"
		}
		cmdArgs = []string{shell, "-l"}
	}

	master, slave, err := openPTY()
	if err != nil {
		fmt.Fprintf(os.Stderr, "kittywin-bridge: %v\n", err)
		os.Exit(111)
	}
	if err := setWinsize(master, size{rows, cols, pxw, pxh}); err != nil {
		fmt.Fprintf(os.Stderr, "kittywin-bridge: winsize: %v\n", err)
	}

	if cdDir != "" {
		if err := os.Chdir(cdDir); err != nil {
			fmt.Fprintf(os.Stderr, "kittywin-bridge: cd %s: %v\n", cdDir, err)
		}
	}
	cmd := exec.Command(cmdArgs[0], cmdArgs[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	// Make sure the program knows it is on kitty when the terminal did not tell us.
	if os.Getenv("TERM") == "" {
		cmd.Env = append(os.Environ(), "TERM=xterm-kitty")
	} else {
		cmd.Env = os.Environ()
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "kittywin-bridge: start %q: %v\n", cmdArgs[0], err)
		os.Exit(111)
	}
	_ = slave.Close()

	relayDone := make(chan struct{})

	// child exit: wait for the output relay to drain the pty, then exit with
	// the child's status. (Exiting before the drain would lose the last bytes
	// of fast commands like `echo`.)
	go func() {
		err := cmd.Wait()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok {
				if ws.Signaled() {
					code = 128 + int(ws.Signal())
				} else {
					code = ws.ExitStatus()
				}
			}
		} else if err != nil {
			code = 1
		}
		select {
		case <-relayDone:
		case <-time.After(2 * time.Second):
		}
		os.Exit(code)
	}()

	// pty -> our stdout (returns once the slave side is gone: EIO)
	go func() {
		defer close(relayDone)
		buf := make([]byte, 64*1024)
		for {
			n, err := master.Read(buf)
			if n > 0 {
				writeAll(os.Stdout, buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()

	// our stdin -> pty, consuming in-band resize requests
	buf := make([]byte, 64*1024)
	var pending []byte
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			pending = append(pending, buf[:n]...)
			pending = pump(master, pending)
			if len(pending) > 0 && pending[0] != 0x1b {
				// no partial escape queued, flush everything
				if len(pending) > 4096 {
					writeAll(master, pending)
					pending = pending[:0]
				}
			}
		}
		if err != nil {
			// stdin closed: forward what is left and let the child see EOF
			if len(pending) > 0 {
				writeAll(master, pending)
			}
			// stdin closed. If the child exits on its own (a script piped
			// through the bridge) we are done. Otherwise the terminal went
			// away: after a short grace period close the pty master, which
			// sends SIGHUP to the foreground job like closing a window.
			select {
			case <-relayDone:
			case <-time.After(1 * time.Second):
				_ = master.Close()
				<-relayDone
			}
			os.Exit(0)
		}
	}
}

// pump scans the buffered input for in-band resize sequences. Complete bytes
// (except a trailing partial escape sequence) are written to the pty. The
// returned slice holds the unconsumed partial sequence tail.
func pump(master *os.File, in []byte) []byte {
	const prefix = "\x1b[48;"
	out := make([]byte, 0, len(in))
	i := 0
	for i < len(in) {
		if in[i] != 0x1b {
			// fast path: copy up to the next ESC
			j := i
			for j < len(in) && in[j] != 0x1b {
				j++
			}
			out = append(out, in[i:j]...)
			i = j
			continue
		}
		// possible start of an in-band resize sequence
		rest := in[i:]
		if len(rest) < len(prefix) {
			if strings.HasPrefix(prefix, string(rest)) {
				break // wait for more bytes
			}
			out = append(out, rest[0])
			i++
			continue
		}
		if string(rest[:len(prefix)]) == prefix {
			// find the terminating 't'
			end := -1
			for j := len(prefix); j < len(rest); j++ {
				c := rest[j]
				if c == 't' {
					end = j
					break
				}
				if !(c >= '0' && c <= '9') && c != ';' && c != ' ' {
					break
				}
			}
			if end < 0 {
				if len(rest) < 64 {
					break // incomplete, wait for more
				}
				// malformed: emit the ESC and continue
				out = append(out, rest[0])
				i++
				continue
			}
			body := strings.TrimRight(string(rest[len(prefix):end]), " ")
			parts := strings.Split(body, ";")
			if len(parts) == 4 {
				rows, _ := strconv.Atoi(parts[0])
				cols, _ := strconv.Atoi(parts[1])
				pxh, _ := strconv.Atoi(parts[2])
				pxw, _ := strconv.Atoi(parts[3])
				if rows > 0 && cols > 0 {
					_ = setWinsize(master, size{rows, cols, pxw, pxh})
				}
				i += end + 1
				continue
			}
			// not our format: pass it through
			out = append(out, rest[:end+1]...)
			i += end + 1
			continue
		}
		out = append(out, rest[0])
		i++
	}
	if len(out) > 0 {
		writeAll(master, out)
	}
	if i < len(in) {
		tail := make([]byte, len(in)-i)
		copy(tail, in[i:])
		return tail
	}
	return nil
}

func writeAll(f *os.File, b []byte) {
	for len(b) > 0 {
		n, err := f.Write(b)
		if err != nil {
			return
		}
		b = b[n:]
	}
}

// openPTY allocates a pty master/slave pair using /dev/ptmx.
func openPTY() (*os.File, *os.File, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open /dev/ptmx: %w", err)
	}
	// unlock the slave
	var zero int32
	if err := ioctl(master.Fd(), unix.TIOCSPTLCK, unsafe.Pointer(&zero)); err != nil {
		master.Close()
		return nil, nil, fmt.Errorf("TIOCSPTLCK: %w", err)
	}
	var ptn uint32
	if err := ioctl(master.Fd(), unix.TIOCGPTN, unsafe.Pointer(&ptn)); err != nil {
		master.Close()
		return nil, nil, fmt.Errorf("TIOCGPTN: %w", err)
	}
	slavePath := "/dev/pts/" + strconv.Itoa(int(ptn))
	slave, err := os.OpenFile(slavePath, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, nil, fmt.Errorf("open %s: %w", slavePath, err)
	}
	return master, slave, nil
}

func ioctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

func setWinsize(f *os.File, s size) error {
	ws := &unix.Winsize{
		Row:    uint16(s.rows),
		Col:    uint16(s.cols),
		Xpixel: uint16(s.pxw),
		Ypixel: uint16(s.pxh),
	}
	return unix.IoctlSetWinsize(int(f.Fd()), unix.TIOCSWINSZ, ws)
}

func init() {
	// Ignore SIGHUP/SIGPIPE caused by the terminal going away; the child exit
	// path handles shutdown.
	signal.Ignore(syscall.SIGPIPE)
}
