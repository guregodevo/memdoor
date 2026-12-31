//go:build !windows

package ui

import (
	"bytes"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// cursorReplyWait is how long the terminal has to say where its cursor is.
const cursorReplyWait = 200 // milliseconds

// CursorRow asks the terminal which row its cursor is on, counted from 0. It
// is called once, before the window draws: that row is where the window's
// block starts (screen_rows.go). ok is false when nothing answers in time, or
// when the input or the output is not a terminal.
func CursorRow() (row int, ok bool) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return 0, false
	}
	old, err := term.MakeRaw(fd)
	if err != nil {
		return 0, false
	}
	defer func() { _ = term.Restore(fd, old) }()
	if _, err := os.Stdout.WriteString("\x1b[6n"); err != nil {
		return 0, false
	}
	var reply []byte
	one := make([]byte, 1)
	for len(reply) < 64 {
		ready := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		if n, err := unix.Poll(ready, cursorReplyWait); err != nil || n == 0 {
			return 0, false
		}
		if n, err := unix.Read(fd, one); err != nil || n == 0 {
			return 0, false
		}
		reply = append(reply, one[0])
		if one[0] == 'R' {
			break
		}
	}
	at := bytes.LastIndex(reply, []byte("\x1b["))
	if at < 0 {
		return 0, false
	}
	var line, column int
	if _, err := fmt.Sscanf(string(reply[at:]), "\x1b[%d;%dR", &line, &column); err != nil || line < 1 {
		return 0, false
	}
	return line - 1, true
}
