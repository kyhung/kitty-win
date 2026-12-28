package ui

import (
	"bytes"
	"crypto/md5"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// bridgeBinary is the Linux pty relay installed into WSL on demand. It is
// produced by build.sh (GOOS=linux go build ./bridge) and embedded here so
// KittyWin remains a single portable executable.
//
//go:embed kittywin-bridge-linux-amd64
var bridgeBinary []byte

const bridgeLinuxPath = "$HOME/.local/lib/kittywin/kittywin-bridge"

// wslExe locates wsl.exe.
func wslExe() string {
	if p, err := exec.LookPath("wsl.exe"); err == nil {
		return p
	}
	for _, c := range []string{`C:\Windows\System32\wsl.exe`, `C:\Windows\Sysnative\wsl.exe`} {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return "wsl.exe"
}

// runWSL builds a wsl.exe command that never allocates a console window (this
// is a GUI process, so a console child would otherwise pop up a Windows
// Terminal tab/window).
func runWSL(args ...string) *exec.Cmd {
	cmd := exec.Command(wslExe(), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

// defaultWSLDistro returns the first installed distribution, or "".
func defaultWSLDistro() string {
	out, err := runWSL("-l", "-q").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\x00", ""), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return ""
}

// wslBridgePath asks the distribution for its home directory and returns the
// absolute path of the bridge inside it.
func wslBridgePath(distro string) (string, error) {
	home, _, err := wslProbe(distro)
	if err != nil {
		return "", err
	}
	return home + "/.local/lib/kittywin/kittywin-bridge", nil
}

// wslProbe asks the distribution for $HOME and the md5 of the installed bridge
// in a single wsl.exe call (each call costs ~0.5s of startup).
func wslProbe(distro string) (home string, bridgeSum string, err error) {
	const script = `printf '%s\n%s\n' "$HOME" "$(md5sum < "$HOME/.local/lib/kittywin/kittywin-bridge" 2>/dev/null | cut -d' ' -f1 || echo none)"`
	cmd := runWSL("-d", distro, "--exec", "sh", "-c", script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("wsl %s: %v: %s", distro, err, strings.TrimSpace(stderr.String()))
	}
	lines := strings.Split(strings.ReplaceAll(stdout.String(), "\x00", ""), "\n")
	home = strings.TrimSpace(lines[0])
	if len(lines) > 1 {
		bridgeSum = strings.TrimSpace(lines[1])
	}
	if home == "" || !strings.HasPrefix(home, "/") {
		return "", "", fmt.Errorf("unexpected WSL home %q", home)
	}
	return home, bridgeSum, nil
}

// ensureWSLBridge makes sure the bridge binary inside the distribution matches
// the one embedded in this executable, installing it if needed.
// Returns the absolute Linux path of the bridge.
func ensureWSLBridge(distro string) (string, error) {
	if len(bridgeBinary) == 0 {
		return "", fmt.Errorf("this build has no embedded WSL bridge (run build.sh)")
	}
	home, have, err := wslProbe(distro)
	if err != nil {
		return "", err
	}
	path := home + "/.local/lib/kittywin/kittywin-bridge"
	sum := md5.Sum(bridgeBinary)
	if have == hex.EncodeToString(sum[:]) {
		return path, nil
	}
	// Install: stream the embedded binary to the file inside WSL.
	// Install atomically: write a temp file and rename over the old one, so a
	// running bridge ("text file busy") can still be replaced.
	cmd := runWSL("-d", distro, "--exec", "sh", "-c",
		fmt.Sprintf(`mkdir -p %q && cat > %q.new && chmod +x %q.new && mv -f %q.new %q`, dirOf(path), path, path, path, path))
	cmd.Stdin = bytes.NewReader(bridgeBinary)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("install bridge: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	dbg("installed WSL bridge at %s (%d bytes)", path, len(bridgeBinary))
	return path, nil
}

func dirOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i > 0 {
		return p[:i]
	}
	return "/"
}

// wslPaneCommand builds the command line that runs a shell inside WSL through
// the bridge. TERM is set to xterm-kitty so programs enable the kitty
// protocols (keyboard, graphics, in-band resize).
func wslPaneCommand(distro, bridgePath, cd string, rows, cols int, shellCmd string) string {
	prog := ""
	if shellCmd != "" && shellCmd != "." {
		// login + interactive bash so ~/.profile, ~/.bashrc and ~/.bash_aliases
		// (nv, vd, ...) are all available to the command
		prog = "bash -lic " + quoteCmd(shellCmd)
	} else {
		prog = "bash -l"
	}
	env := "TERM=xterm-kitty COLORTERM=truecolor TERM_PROGRAM=kitty TERM_PROGRAM_VERSION=0.1.0 KITTY_WINDOW_ID=1 KITTY_OS=windows"
	cdOpt := ""
	if cd != "" {
		cdOpt = "--cd " + quoteCmd(cd)
	}
	return fmt.Sprintf(`%s -d %s --exec env %s %s --rows %d --cols %d %s -- %s`,
		quoteCmd(wslExe()), distro, env, bridgePath, rows, cols, cdOpt, prog)
}

// quoteCmd quotes a single command line argument for CreateProcess.
func quoteCmd(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\"") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}
