package ui

import (
	"io"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// topRowsOnAPipe gives the rows a file for a terminal and a way to read what
// reached it since the last call.
func topRowsOnAPipe(t *testing.T) (io.Writer, *TopRows, func() string) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "tty")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	out, top := PinTopRows(f)
	sent := func() string {
		got, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(0); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		return string(got)
	}
	return out, top, sent
}

func TestMayScroll(t *testing.T) {
	for _, c := range []struct {
		name string
		p    string
		want bool
	}{
		{"a first frame of three lines", "a\r\nb\r\nc", true},
		{"a repaint of the same three lines", "\x1b[2Aa\r\nb\r\nc\r", false},
		{"a repaint that skips unchanged lines", "\x1b[2A\n\nc\r", false},
		{"a frame one line taller", "\x1b[2Aa\r\nb\r\nc\r\nd\r", true},
		{"a line printed above a two-line frame", "\x1b[Ap\r\na\r\nb\r", true},
		{"a two-line frame repainted", "\x1b[Aa\r\nb\r", false},
		{"a control sequence with no line", "\x1b[?25l", false},
		{"a colour first, then two lines", "\x1b[2mx\r\ny", true},
	} {
		if got := mayScroll([]byte(c.p)); got != c.want {
			t.Errorf("%s: mayScroll = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestTheHeaderStepsAsideOnlyForAWriteThatCanScroll(t *testing.T) {
	out, top, sent := topRowsOnAPipe(t)
	top.Set([]string{"strip", "header", "rule"})

	// The first write puts the header on: room under the frame, three rows
	// inserted at the top, the rows drawn, the cursor back on its line.
	if _, err := out.Write([]byte("a\r\nb")); err != nil {
		t.Fatal(err)
	}
	first := sent()
	want := beginSync + "a\r\nb" + "\n\n\n" + saveCursor + "\x1b[1;1H\x1b[3L" +
		"\x1b[1;1H\x1b[0mstrip\x1b[0m\x1b[K\x1b[2;1H\x1b[0mheader\x1b[0m\x1b[K\x1b[3;1H\x1b[0mrule\x1b[0m\x1b[K" +
		restoreCursor + endSync
	if first != want {
		t.Fatalf("first write\n got %q\nwant %q", first, want)
	}

	// A repaint in place cannot scroll: the bytes go through as they are.
	repaint := "\x1b[Aa\r\nc\r"
	out.Write([]byte(repaint))
	if got := sent(); got != beginSync+repaint+endSync {
		t.Fatalf("repaint in place was changed: %q", got)
	}

	// A line printed above the frame can scroll: the rows are deleted first
	// and put back after, so the terminal's history gets transcript lines.
	grow := "\x1b[Aprinted\r\na\r\nc\r"
	out.Write([]byte(grow))
	got := sent()
	if !strings.HasPrefix(got, beginSync+saveCursor+"\x1b[1;1H\x1b[3M"+restoreCursor+"\x1b[3A"+grow+"\n\n\n") {
		t.Fatalf("a scrolling write did not take the header off first: %q", got)
	}
	if !strings.Contains(got, "\x1b[3L") || !strings.Contains(got, "header") {
		t.Fatalf("a scrolling write did not put the header back: %q", got)
	}
}

func TestAChangedHeaderIsDrawnWithoutAFrame(t *testing.T) {
	out, top, sent := topRowsOnAPipe(t)
	top.Set([]string{"one"})
	out.Write([]byte("a\r\nb"))
	sent()

	top.Set([]string{"two"})
	got := sent()
	if want := beginSync + saveCursor + "\x1b[1;1H\x1b[0mtwo\x1b[0m\x1b[K" + restoreCursor + endSync; got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	top.Set([]string{"two"})
	if got := sent(); got != "" {
		t.Fatalf("the same header was drawn again: %q", got)
	}
}

func TestPauseAndCloseTakeTheHeaderOff(t *testing.T) {
	out, top, sent := topRowsOnAPipe(t)
	top.Set([]string{"one", "two"})
	out.Write([]byte("a\r\nb"))
	sent()

	top.Pause()
	if got, want := sent(), beginSync+aside(2)+endSync; got != want {
		t.Fatalf("pause: got %q want %q", got, want)
	}
	// The editor's time: writes pass, no header.
	out.Write([]byte("x\r\ny\r\nz"))
	if got := sent(); got != beginSync+"x\r\ny\r\nz"+endSync {
		t.Fatalf("a write while paused was changed: %q", got)
	}
	top.Resume()
	out.Write([]byte("\x1b[?25l"))
	if got := sent(); !strings.Contains(got, "\x1b[2L") {
		t.Fatalf("the first write after resume did not put the header back: %q", got)
	}

	top.Close()
	if got, want := sent(), beginSync+aside(2)+endSync; got != want {
		t.Fatalf("close: got %q want %q", got, want)
	}
	out.Write([]byte("bye\r\nnow"))
	if got := sent(); got != beginSync+"bye\r\nnow"+endSync {
		t.Fatalf("a write after close was changed: %q", got)
	}
}

func TestTheFrameHasNoHeaderWhenItIsOnTheTopRows(t *testing.T) {
	newPage := func(string, int) (Model, error) { return Model{}, nil }
	sized := func(a App) App {
		var m tea.Model = a
		m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		return m.(App)
	}

	inFrame := sized(NewApp(NewPage(PageConfig{Agent: "coder", Paged: true}), newPage))
	if v := inFrame.View(); !strings.Contains(v, "new session") {
		t.Fatalf("with no top rows the header is part of the frame:\n%s", v)
	}

	_, top, sent := topRowsOnAPipe(t)
	pinned := sized(NewApp(NewPage(PageConfig{Agent: "coder", Paged: true}), newPage).WithTopRows(top))
	v := pinned.View()
	if strings.Contains(v, "new session") {
		t.Fatalf("the header is on the top rows and in the frame:\n%s", v)
	}
	if len(top.rows) != 3 || !strings.Contains(top.rows[0], "coder") || !strings.Contains(top.rows[1], "new session") {
		t.Fatalf("the top rows are not the strip, the header and its rule: %q", top.rows)
	}
	if got := sent(); got != "" {
		t.Fatalf("the header was drawn before the first frame: %q", got)
	}
}

func TestTheFrameIsEmptyWhileTheEditorHasTheTerminal(t *testing.T) {
	var m tea.Model = NewPage(PageConfig{Agent: "coder", Paged: true})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	page := m.(Model)
	if page.View() == "" {
		t.Fatal("a ready page draws a frame")
	}
	page.editing = true
	if v := page.View(); v != "" {
		t.Fatalf("the frame while the editor runs: %q", v)
	}
}
