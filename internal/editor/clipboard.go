package editor

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const clipboardTimeout = 2 * time.Second

// clipboardTools returns the copy and paste commands to try, best first.
func clipboardTools() (copyCmds, pasteCmds [][]string) {
	if runtime.GOOS == "darwin" {
		return [][]string{{"pbcopy"}}, [][]string{{"pbpaste"}}
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		copyCmds = append(copyCmds, []string{"wl-copy"})
		pasteCmds = append(pasteCmds, []string{"wl-paste", "--no-newline"})
	}
	copyCmds = append(copyCmds, []string{"xclip", "-selection", "clipboard"}, []string{"xsel", "--clipboard", "--input"})
	pasteCmds = append(pasteCmds, []string{"xclip", "-selection", "clipboard", "-o"}, []string{"xsel", "--clipboard", "--output"})
	return copyCmds, pasteCmds
}

// runClipboardTool runs a copy command with input on stdin (isCopy), or a
// paste command and returns its output.
func runClipboardTool(args []string, input string, isCopy bool) ([]byte, error) {
	if _, err := exec.LookPath(args[0]); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), clipboardTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, args[0], args[1:]...)
	if isCopy {
		c.Stdin = strings.NewReader(input)
		return nil, c.Run()
	}
	return c.Output()
}

// copy puts text on the system clipboard. Over SSH, or when no clipboard
// tool works, it also asks the terminal to do it (OSC 52), which reaches
// the clipboard of the computer the terminal runs on.
func (e *Editor) copy(text string) {
	e.clipboard = text
	copyCmds, _ := clipboardTools()
	copied := false
	for _, args := range copyCmds {
		if _, err := runClipboardTool(args, text, true); err == nil {
			copied = true
			break
		}
	}
	if !copied || os.Getenv("SSH_TTY") != "" || os.Getenv("SSH_CONNECTION") != "" {
		writeOSC52(text)
	}
}

// paste returns the system clipboard, or the editor's own copy when no
// clipboard tool is available.
func (e *Editor) paste() string {
	_, pasteCmds := clipboardTools()
	for _, args := range pasteCmds {
		if out, err := runClipboardTool(args, "", false); err == nil && len(out) > 0 {
			return string(out)
		}
	}
	return e.clipboard
}

// osc52 returns the escape sequence that asks the terminal to set its
// clipboard, wrapped for tmux when running inside it.
func osc52(text string) string {
	seq := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\a"
	if os.Getenv("TMUX") != "" {
		seq = "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
	}
	return seq
}

func writeOSC52(text string) {
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	defer tty.Close()
	tty.WriteString(osc52(text))
}
