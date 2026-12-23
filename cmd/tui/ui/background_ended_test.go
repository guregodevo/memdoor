package ui

import (
	"strings"
	"testing"
)

func TestBackgroundEndedLine(t *testing.T) {
	for _, c := range []struct{ input, how, want string }{
		{`{"command":"make build && make test","description":"Build and run the tests"}`, "exit 0",
			`Background command "Build and run the tests" completed (exit code 0)`},
		{`{"command":"make  build"}`, "exit 2", `Background command "make build" failed (exit code 2)`},
		{`{"command":"sleep 100"}`, "signal: killed", `Background command "sleep 100" ended (signal: killed)`},
	} {
		if got := backgroundEndedLine(c.input, c.how); got != c.want {
			t.Errorf("got  %s\nwant %s", got, c.want)
		}
	}
	long := backgroundEndedLine(`{"command":"`+strings.Repeat("x", 300)+`"}`, "exit 0")
	if len([]rune(long)) > 140 {
		t.Errorf("a long command is cut: %d characters", len([]rune(long)))
	}
}

// The window writes the line when the event arrives.
func TestABackgroundCommandThatEndedIsNoted(t *testing.T) {
	m := scrollbackModel(t)
	next, _ := m.Update(backgroundEndedMsg{input: `{"command":"make test"}`, how: "exit 0"})
	got := next.(Model).messages
	if len(got) == 0 || got[len(got)-1].Content != `Background command "make test" completed (exit code 0)` {
		t.Fatalf("messages: %+v", got)
	}
}
