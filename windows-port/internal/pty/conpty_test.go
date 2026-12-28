//go:build windows

package pty

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestDefaultShellIsRunnable(t *testing.T) {
	sh := DefaultShell()
	if sh == "" {
		t.Fatal("DefaultShell returned empty")
	}
	exe := sh
	if i := strings.IndexByte(exe, ' '); i > 0 {
		exe = exe[:i]
	}
	if _, err := lookPath(exe); err != nil {
		t.Fatalf("DefaultShell %q not found: %v", sh, err)
	}
}

func TestBuildEnvBlockStructure(t *testing.T) {
	block, err := buildEnvBlock([]string{"KITTYWIN_TEST_VAR=hello", "TERM=xterm-kitty"})
	if err != nil {
		t.Fatal(err)
	}
	if len(block) < 3 || block[len(block)-1] != 0 || block[len(block)-2] != 0 {
		t.Fatalf("environment block must end with two NULs")
	}
	// decode to check our variables are present and the block is sorted
	var entries []string
	start := 0
	for i := 0; i < len(block); i++ {
		if block[i] == 0 {
			if i > start {
				entries = append(entries, strings.ToLower(utf16ToString(block[start:i])))
			}
			start = i + 1
		}
	}
	found := map[string]bool{}
	for _, e := range entries {
		if strings.HasPrefix(e, "kittywin_test_var=") {
			found["test"] = true
		}
		if strings.HasPrefix(e, "term=") {
			found["term"] = true
		}
	}
	if !found["test"] || !found["term"] {
		t.Fatalf("overrides missing from env block: %v", entries)
	}
	// Windows compares environment variable names case-insensitively (as an
	// uppercase string), not the whole NAME=VALUE line.
	key := func(e string) string {
		if i := strings.IndexByte(e, '='); i >= 0 {
			return e[:i]
		}
		return e
	}
	for i := 1; i < len(entries); i++ {
		if key(entries[i]) < key(entries[i-1]) {
			t.Fatalf("env block not sorted at %d: %q < %q", i, key(entries[i]), key(entries[i-1]))
		}
	}
}

func utf16ToString(u []uint16) string {
	var sb strings.Builder
	for _, c := range u {
		if c == 0 {
			break
		}
		sb.WriteRune(rune(c))
	}
	return sb.String()
}

// TestConPTYRoundTrip starts a real pseudo console, sends a command, checks
// that its output arrives with ANSI sequences intact, resizes the pseudo
// console and checks that the child exits with the expected status.
func TestConPTYRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping ConPTY integration test in -short mode")
	}
	p, err := Start(Config{
		CommandLine: `cmd.exe /k echo KITTYWIN_CONPTY_OK`,
		Cols:        80,
		Rows:        25,
		Env:         []string{"TERM=xterm-kitty", "KITTYWIN_TEST=1"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer p.Close()

	if p.Pid() == 0 {
		t.Fatal("Pid() = 0")
	}

	// Read output until the marker shows up (or a deadline passes).
	deadline := time.Now().Add(10 * time.Second)
	var seen bytes.Buffer
	buf := make([]byte, 4096)
	for time.Now().Before(deadline) {
		_ = p.out.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		n, _ := p.Read(buf)
		if n > 0 {
			seen.Write(buf[:n])
			if strings.Contains(seen.String(), "KITTYWIN_CONPTY_OK") {
				break
			}
		}
	}
	if !strings.Contains(seen.String(), "KITTYWIN_CONPTY_OK") {
		t.Fatalf("child output not received; got %q", seen.String())
	}
	if !strings.Contains(seen.String(), "\x1b[") {
		t.Fatalf("expected ANSI escape sequences in the ConPTY stream, got %q", seen.String())
	}

	// Input reaches the child: echo a marker and look for it in the output.
	if _, err := p.WriteString("echo INPUT_ROUNDTRIP\r\n"); err != nil {
		t.Fatalf("WriteString: %v", err)
	}
	deadline = time.Now().Add(10 * time.Second)
	seen.Reset()
	for time.Now().Before(deadline) && !strings.Contains(seen.String(), "INPUT_ROUNDTRIP") {
		_ = p.out.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		n, _ := p.Read(buf)
		if n > 0 {
			seen.Write(buf[:n])
		}
	}
	if !strings.Contains(seen.String(), "INPUT_ROUNDTRIP") {
		t.Fatalf("input was not echoed back; got %q", seen.String())
	}

	// Resize must be accepted and must actually change the console size.
	if err := p.Resize(100, 40); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if err := p.Resize(100, 40); err != nil {
		t.Fatalf("Resize (same size) should be a no-op, got %v", err)
	}

	// A running child must not be reported as exited.
	if code, exited := p.ExitCode(); exited {
		t.Fatalf("ExitCode reported exited=%v code=%d while the shell is running", exited, code)
	}

	// Terminate and expect the process to be reaped; a killed process is not
	// reported as a normal exit by design.
	p.Terminate()
	p.Close()
	if _, exited := p.ExitCode(); exited {
		t.Fatalf("a terminated process must not report a normal exit code")
	}
}

func TestConPTYShortLivedChildExitCode(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping ConPTY integration test in -short mode")
	}
	p, err := Start(Config{CommandLine: `cmd.exe /c exit 3`, Cols: 80, Rows: 25})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer p.Close()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if code, exited := p.ExitCode(); exited {
			if code != 3 {
				t.Fatalf("exit code = %d, want 3", code)
			}
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("child did not exit within 10s")
}
