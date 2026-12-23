package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// The banner names the running version (#90) with the agent and the project.
// It is printed once above the transcript; the frame holds no header.
func TestTheBannerNamesTheVersion(t *testing.T) {
	m := NewModel("http://x", "ws/demo", "chan", "", func(a, w, tx, mode string) error { return nil })
	m.connected, m.width = true, 80
	m.status.Version = "v1.794.0"
	banner := stripANSI(m.renderBanner())
	if !strings.Contains(banner, "v1.794.0") || !strings.Contains(banner, m.codeAgent) {
		t.Fatalf("banner %q", banner)
	}
	if strings.Contains(m.status.line(), "v1.794.0") {
		t.Fatal("the version is in the banner, not again in the footer")
	}
	for _, line := range strings.Split(banner, "\n") {
		if w := len([]rune(line)); w > 80 {
			t.Fatalf("a banner line is %d wide in an 80-column window: %q", w, line)
		}
	}
}

// The header is printed once, on the first size, and is not in the frame.
func TestTheHeaderIsPrintedOnceAndNotInTheFrame(t *testing.T) {
	var m tea.Model = NewApp(NewPage(PageConfig{Agent: "coder", Paged: true}), func(string, int) (Model, error) { return Model{}, nil })
	m, first := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if first == nil || !m.(App).bannered {
		t.Fatal("the first size prints the banner")
	}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	frame := stripANSI(m.(App).View())
	if strings.Contains(frame, "new session") || strings.Contains(frame, "live") {
		t.Fatalf("the frame holds a header:\n%s", frame)
	}
	if strings.HasPrefix(strings.TrimSpace(frame), "coder") {
		t.Fatalf("with one agent the frame holds no strip:\n%s", frame)
	}
}

// A gateway that went away is said on the status row.
func TestOfflineIsOnTheStatusRow(t *testing.T) {
	m := NewModel("", "", "", "", nil)
	m.width = 100
	m.everConnected, m.connected = true, false
	if got := stripANSI(m.renderFooter()); !strings.Contains(got, "offline") {
		t.Fatalf("footer %q", got)
	}
	m.connected = true
	if got := stripANSI(m.renderFooter()); strings.Contains(got, "offline") {
		t.Fatalf("connected, and the footer says offline: %q", got)
	}
}

// While the files panel's editor has the terminal the frame is empty, so the
// window is redrawn in place when it returns.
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
