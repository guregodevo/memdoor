package ui

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

// TopRows keeps the header on the first rows of the terminal (issue #456).
//
// The window is not on the alternate screen: settled messages scroll into the
// terminal's own history (scrollback.go). A header drawn as part of the frame
// therefore sits wherever the frame starts, and a scroll region below fixed
// rows is no answer either: most terminals keep the lines that leave a region
// only when the region starts on row 1.
//
// So the header rows are real rows, and they step aside for a scroll. A write
// that can scroll is sent as: delete the header rows (the transcript moves up
// under the cursor), the renderer's bytes (the terminal scrolls transcript
// lines into its history, never the header), then insert the rows again and
// draw the header. A write that cannot scroll, which is every frame of a
// steady repaint, goes through untouched.
type TopRows struct {
	mu     sync.Mutex
	tty    *os.File
	rows   []string // the header wanted
	shown  int      // header rows on the terminal's top now
	paused bool     // another program has the terminal
	closed bool
	w, h   int // the terminal's size at the last write
}

// HeaderPinned reports whether the window keeps its header on the top rows.
// MEMDOOR_HEADER=inline draws it with the frame, as before #456. Windows is
// left on the frame: this path has not been run there.
func HeaderPinned() bool {
	return runtime.GOOS != "windows" && os.Getenv("MEMDOOR_HEADER") != "inline"
}

// PinTopRows wraps the terminal the window renders to. Each write keeps the
// synchronized-output bracket (sync_writer.go).
func PinTopRows(tty *os.File) (io.Writer, *TopRows) {
	t := &TopRows{tty: tty}
	return topWriter{t: t}, t
}

type topWriter struct{ t *TopRows }

func (w topWriter) Write(p []byte) (int, error) { return w.t.write(p) }
func (w topWriter) Read(p []byte) (int, error)  { return w.t.tty.Read(p) }
func (w topWriter) Close() error                { return w.t.tty.Close() }
func (w topWriter) Fd() uintptr                 { return w.t.tty.Fd() }

// pinning reports whether the header is this type's to draw. It stays so
// while paused: a header drawn in the frame then would be left in the history.
func (t *TopRows) pinning() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return !t.closed
}

// Set gives the header to show. A header that changed while the frame did not
// is drawn at once: the renderer writes nothing for an unchanged frame.
func (t *TopRows) Set(rows []string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if sameRows(t.rows, rows) {
		return
	}
	t.rows = rows
	if t.paused || t.closed || t.shown == 0 || t.shown != len(rows) {
		return // the next write draws it
	}
	_ = t.send(saveCursor + t.draw() + restoreCursor)
}

// Pause takes the header off the screen while another program draws (the
// editor of the files panel). Resume lets the next write put it back.
func (t *TopRows) Pause() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.takeOff()
	t.paused = true
}

func (t *TopRows) Resume() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.paused = false
}

// Close takes the header off for good: what the shell prints after the window
// must not scroll it into the history.
func (t *TopRows) Close() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.takeOff()
	t.closed = true
}

func (t *TopRows) takeOff() {
	if t.shown > 0 {
		_ = t.send(aside(t.shown))
		t.shown = 0
	}
}

func (t *TopRows) write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.paused || t.closed {
		return bracketedWrite(t.tty, p)
	}
	// A resize reflows the screen: where the header rows went is the
	// terminal's choice, so they are drawn again and not deleted.
	if w, h, err := term.GetSize(int(t.tty.Fd())); err == nil {
		if (w != t.w || h != t.h) && t.w != 0 {
			t.shown = 0
		}
		t.w, t.h = w, h
	}
	if t.shown == len(t.rows) && !mayScroll(p) {
		return bracketedWrite(t.tty, p)
	}
	var b strings.Builder
	if t.shown > 0 {
		b.WriteString(aside(t.shown))
	}
	b.Write(p)
	b.WriteString(t.back())
	t.shown = len(t.rows)
	if err := t.send(b.String()); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (t *TopRows) send(s string) error {
	_, err := bracketedWrite(t.tty, []byte(s))
	return err
}

const (
	saveCursor    = "\x1b7"
	restoreCursor = "\x1b8"
)

// aside deletes n rows at the top: everything below moves up, and the cursor
// goes with the line it was on.
func aside(n int) string {
	return saveCursor + "\x1b[1;1H" + fmt.Sprintf("\x1b[%dM", n) + restoreCursor + fmt.Sprintf("\x1b[%dA", n)
}

// back makes room for the header and draws it. The line feeds leave as many
// empty rows under the frame as the header takes, scrolling the transcript
// into the history when the frame is at the bottom; the insert then moves
// everything down onto them.
func (t *TopRows) back() string {
	n := len(t.rows)
	if n == 0 {
		return ""
	}
	return strings.Repeat("\n", n) + saveCursor + fmt.Sprintf("\x1b[1;1H\x1b[%dL", n) + t.draw() + restoreCursor
}

func (t *TopRows) draw() string {
	var b strings.Builder
	for i, row := range t.rows {
		if t.w > 0 {
			row = ansi.Truncate(row, t.w, "")
		}
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[0m%s\x1b[0m\x1b[K", i+1, row)
	}
	return b.String()
}

// mayScroll reports whether the renderer's write can move the cursor below
// the row it started on. A frame is "cursor up k" then its lines; only more
// line feeds than k (a taller frame, or lines printed above it) can reach a
// new row, and only a new row can scroll the terminal.
func mayScroll(p []byte) bool {
	up := 0
	if rest, ok := bytes.CutPrefix(p, []byte("\x1b[")); ok {
		i := 0
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			up = up*10 + int(rest[i]-'0')
			i++
		}
		switch {
		case i >= len(rest) || rest[i] != 'A':
			up = 0
		case i == 0:
			up = 1
		}
	}
	return bytes.Count(p, []byte("\n")) > up
}

func sameRows(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
