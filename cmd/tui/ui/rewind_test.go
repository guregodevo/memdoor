package ui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// rewindModel is a window with a stub for the gateway's rewind endpoint that
// records what it was asked.
func rewindModel(t *testing.T, rewindErr error) (*Model, *[]int) {
	t.Helper()
	var asked []int
	m := NewModel("http://x", "ws", "chan", "", func(agent, w, text string) error { return nil })
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = nm.(Model)
	nm, _ = m.Update(websocketConnectedMsg{})
	m = nm.(Model)
	m.rewind = func(agent string, turns int) (RewoundFiles, error) {
		if agent != "coder" {
			t.Errorf("rewind asked for %q", agent)
		}
		asked = append(asked, turns)
		return RewoundFiles{Restored: []string{"main.go"}, Skipped: []string{"notes.md"}}, rewindErr
	}
	return &m, &asked
}

// turn sends text as a turn and ends it.
func turn(t *testing.T, m *Model, text string) {
	t.Helper()
	enter(t, m, text)
	nm, _ := m.Update(runCompleteMsg{})
	*m = nm.(Model)
}

// rewind types the command and hands the gateway's answer back to the model.
func rewind(t *testing.T, m *Model, typed string) {
	t.Helper()
	m.showAutocomplete = false // the dropdown a command typed before left open takes Enter
	cmd := enter(t, m, typed)
	// A batch or a sequence holds the command (runAll, cmux_test.go).
	var walk func(c tea.Cmd)
	walk = func(c tea.Cmd) {
		if c == nil {
			return
		}
		msg := c()
		if r, ok := msg.(rewoundMsg); ok {
			nm, _ := m.Update(r)
			*m = nm.(Model)
			return
		}
		v := reflect.ValueOf(msg)
		if v.Kind() != reflect.Slice || v.Type().Elem() != reflect.TypeOf(tea.Cmd(nil)) {
			return
		}
		for i := 0; i < v.Len(); i++ {
			walk(v.Index(i).Interface().(tea.Cmd))
		}
	}
	walk(cmd)
}

func lastNote(m *Model) string {
	for i := len(m.messages) - 1; i >= 0; i-- {
		if m.messages[i].Role == "system" {
			return m.messages[i].Content
		}
	}
	return ""
}

// /rewind drops the last turn and puts its prompt back in the box; a second
// one counts back from the turn before it.
func TestRewindPutsTheDroppedPromptBack(t *testing.T) {
	m, asked := rewindModel(t, nil)
	turn(t, m, "add a login page")
	turn(t, m, "make it blue")

	rewind(t, m, "/rewind")
	if len(*asked) != 1 || (*asked)[0] != 1 {
		t.Fatalf("the gateway was asked %v", *asked)
	}
	if got := m.input.Value(); got != "make it blue" {
		t.Fatalf("the box holds %q", got)
	}
	if !strings.Contains(lastNote(m), "no longer remembers the last turn") || !strings.Contains(lastNote(m), "Put back 1 file") {
		t.Fatalf("the note: %q", lastNote(m))
	}

	m.input.Reset()
	rewind(t, m, "/rewind")
	if got := m.input.Value(); got != "add a login page" {
		t.Fatalf("the second rewind put back %q", got)
	}
}

// /rewind N drops N turns and puts back the oldest of them.
func TestRewindSeveralTurns(t *testing.T) {
	m, asked := rewindModel(t, nil)
	turn(t, m, "one")
	turn(t, m, "two")
	turn(t, m, "three")
	rewind(t, m, "/rewind 2")
	if len(*asked) != 1 || (*asked)[0] != 2 || m.input.Value() != "two" {
		t.Fatalf("asked %v, the box holds %q", *asked, m.input.Value())
	}
	if !strings.Contains(lastNote(m), "the last 2 turns") {
		t.Fatalf("the note: %q", lastNote(m))
	}
}

// A running turn, a count that is not one, and a gateway that refuses: each
// says why in words, and none leaves a prompt in the box.
func TestRewindRefusals(t *testing.T) {
	m, asked := rewindModel(t, nil)
	turn(t, m, "one")
	enter(t, m, "two") // running
	rewind(t, m, "/rewind")
	if len(*asked) != 0 || !strings.Contains(lastNote(m), "press Esc") {
		t.Fatalf("under a running turn: asked %v, note %q", *asked, lastNote(m))
	}

	m, asked = rewindModel(t, nil)
	turn(t, m, "one")
	for _, typed := range []string{"/rewind x", "/rewind 0", "/rewind 1 2"} {
		rewind(t, m, typed)
		if len(*asked) != 0 || !strings.Contains(lastNote(m), "/rewind N drops the last N") {
			t.Fatalf("%s: asked %v, note %q", typed, *asked, lastNote(m))
		}
	}

	m, _ = rewindModel(t, errors.New("nothing to rewind: the agent has no turn in this conversation yet"))
	turn(t, m, "one")
	rewind(t, m, "/rewind")
	if m.input.Value() != "" || !strings.Contains(lastNote(m), "Not rewound: nothing to rewind") {
		t.Fatalf("a refused rewind: box %q, note %q", m.input.Value(), lastNote(m))
	}
}

// A slash command the window answers itself is not a turn: /rewind after
// /help puts back the prompt before it.
func TestRewindSkipsWhatWasNotATurn(t *testing.T) {
	m, _ := rewindModel(t, nil)
	turn(t, m, "add a login page")
	enter(t, m, "/help")
	rewind(t, m, "/rewind")
	if got := m.input.Value(); got != "add a login page" {
		t.Fatalf("the box holds %q", got)
	}
}

// The note says which files were put back and which were left alone.
func TestRewindNamesTheFiles(t *testing.T) {
	m, _ := rewindModel(t, nil)
	turn(t, m, "make it blue")
	rewind(t, m, "/rewind")
	note := lastNote(m)
	for _, want := range []string{"Put back 1 file: main.go.", "Left alone, changed since: notes.md."} {
		if !strings.Contains(note, want) {
			t.Fatalf("the note %q lacks %q", note, want)
		}
	}
	if got := (RewoundFiles{}).sentence(); !strings.Contains(got, "No file was put back") {
		t.Fatalf("nothing restored: %q", got)
	}
	many := RewoundFiles{Restored: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}}
	if got := many.sentence(); !strings.Contains(got, "Put back 10 files: 1, 2, 3, 4, 5, 6, 7, 8 and 2 more.") {
		t.Fatalf("ten files: %q", got)
	}
}
