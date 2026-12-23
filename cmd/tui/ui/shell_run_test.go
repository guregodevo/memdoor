package ui

import (
	"strings"
	"testing"

	"memdoor/tools"
)

// Consecutive shell calls that finished are one line of the transcript;
// their output is not drawn.
func TestFinishedShellCallsAreOneLine(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{
		say("before"),
		ranTool("bash", "out-one"),
		ranTool("Bash", "out-two"),
		ranTool("bash", "out-three"),
		say("after"),
	}
	got := stripANSI(m.renderMessages())
	if strings.Count(got, "Ran 3 shell commands") != 1 {
		t.Fatalf("three calls in a row are one line:\n%s", got)
	}
	for _, out := range []string{"out-one", "out-two", "out-three", "Bash("} {
		if strings.Contains(got, out) {
			t.Errorf("%q is drawn for a finished call:\n%s", out, got)
		}
	}
}

// ctrl+o draws each call with its command and its output.
func TestExpandedShellCallsShowTheirOutput(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{ranTool("bash", "out-one"), ranTool("bash", "out-two")}
	m.expandTools = true
	got := stripANSI(m.renderMessages())
	if strings.Contains(got, "shell command") || !strings.Contains(got, "out-one") || !strings.Contains(got, "out-two") || strings.Count(got, "Bash(") != 2 {
		t.Fatalf("expanded, each call is its own frame:\n%s", got)
	}
}

// A call that failed keeps its frame, and ends the run before it.
func TestAFailedShellCallKeepsItsFrame(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{
		ranTool("bash", "fine"),
		ranTool("bash", tools.CommandFailedPrefix+" exit 2\nboom"),
		{Role: "tool_call", ToolName: "bash", ToolInput: "{}", ToolError: "refused"},
		ranTool("bash", "fine again"),
	}
	got := stripANSI(m.renderMessages())
	if strings.Count(got, "Ran 1 shell command") != 2 || !strings.Contains(got, "boom") || !strings.Contains(got, "refused") {
		t.Fatalf("failures stay visible between two runs of one:\n%s", got)
	}
}

// Another tool between two shell calls ends the run.
func TestAnotherToolEndsTheRun(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{ranTool("bash", "a"), ranTool("read", "b"), ranTool("bash", "c")}
	if got := stripANSI(m.renderMessages()); strings.Count(got, "Ran 1 shell command") != 2 {
		t.Fatalf("two runs of one:\n%s", got)
	}
}

// A run that can still grow is not printed to scrollback: its count would be
// frozen there.
func TestAnOpenRunIsNotFlushed(t *testing.T) {
	m := scrollbackModel(t)
	for i := 0; i < 40; i++ {
		m.messages = append(m.messages, say("filler"))
	}
	m.messages = append(m.messages, ranTool("bash", "a"), ranTool("bash", "b"))
	run := len(m.messages) - 2

	m.turnRunning = true
	if _, through := m.nextFlush(); through > run {
		t.Fatalf("flushed through %d: the run at %d ends the transcript of a running turn", through, run)
	}

	// A shell call still running right after the run may join it.
	m.messages = append(m.messages, Message{Role: "tool_call", ToolName: "bash", ToolInput: "{}"})
	if _, through := m.nextFlush(); through > run {
		t.Fatalf("flushed through %d: the call after the run at %d is still running", through, run)
	}

	// It finishes and prose follows: the run is closed at three.
	m.messages[len(m.messages)-1].ToolDone = true
	m.messages = append(m.messages, say("done"))
	m.turnRunning = false
	for i := 0; i < 40; i++ {
		m.messages = append(m.messages, say("more"))
	}
	chunk, through := m.nextFlush()
	if through <= run+2 || strings.Count(stripANSI(chunk), "Ran 3 shell commands") != 1 {
		t.Fatalf("the closed run is printed once, as three (through %d):\n%s", through, stripANSI(chunk))
	}
}

// Calls printed to scrollback while expanded are frozen there: collapsed
// again, the calls after them are a run of their own, not lost.
func TestARunDoesNotReachIntoScrollback(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{ranTool("bash", "a"), ranTool("bash", "b"), ranTool("bash", "c"), say("after")}
	m.printedThrough = 1
	got := stripANSI(m.renderRange(m.printedThrough, len(m.messages)))
	if strings.Count(got, "Ran 2 shell commands") != 1 {
		t.Fatalf("the two calls still live are one line:\n%s", got)
	}
}

// The newest call of a running turn keeps its command and its output on
// screen until something follows it or the turn ends.
func TestTheNewestCallOfARunningTurnIsShown(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{
		say("before"),
		ranTool("bash", "out-one"),
		ranTool("bash", "out-two"),
	}
	m.turnRunning = true
	got := stripANSI(m.renderMessages())
	if !strings.Contains(got, "Ran 1 shell command") || !strings.Contains(got, "Bash(") || !strings.Contains(got, "out-two") {
		t.Fatalf("the first call is a line and the newest keeps its frame:\n%s", got)
	}
	if strings.Contains(got, "out-one") {
		t.Fatalf("the earlier call's output is drawn:\n%s", got)
	}
	if _, through := m.nextFlush(); through > 1 {
		t.Fatalf("flushed through %d: the shown call will join the run at 1", through)
	}

	// Prose follows: the call joins the run.
	m.messages = append(m.messages, say("next"))
	got = stripANSI(m.renderMessages())
	if strings.Count(got, "Ran 2 shell commands") != 1 || strings.Contains(got, "out-two") {
		t.Fatalf("followed by prose, both calls are one line:\n%s", got)
	}

	// The turn ends on a call: it is a line too.
	m.messages = m.messages[:3]
	m.turnRunning = false
	got = stripANSI(m.renderMessages())
	if strings.Count(got, "Ran 2 shell commands") != 1 || strings.Contains(got, "Bash(") {
		t.Fatalf("after the turn, both calls are one line:\n%s", got)
	}
}

func looked(tool, input, out string) Message {
	msg := ranTool(tool, out)
	msg.ToolInput = input
	return msg
}

// Consecutive reads and searches that finished are one line: each file
// counted once, searches counted by call.
func TestFinishedReadsAndSearchesAreOneLine(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{
		say("before"),
		looked("read_file", `{"path":"a.go"}`, "body-a"),
		looked("read_file", `{"path":"a.go","offset":200}`, "body-a2"),
		looked("Read", `{"file_path":"b.go"}`, "body-b"),
		looked("grep", `{"pattern":"func main"}`, "hit-one"),
		looked("ls", `{"path":"cmd"}`, "entry"),
		say("after"),
	}
	got := stripANSI(m.renderMessages())
	if strings.Count(got, "Read 2 files, listed 1 directory, searched 1 pattern") != 1 {
		t.Fatalf("five calls in a row are one line:\n%s", got)
	}
	for _, out := range []string{"body-a", "hit-one", "entry", "Read(", "grep("} {
		if strings.Contains(got, out) {
			t.Errorf("%q is drawn for a finished call:\n%s", out, got)
		}
	}

	m.expandTools = true
	got = stripANSI(m.renderMessages())
	if strings.Contains(got, "Read 2 files") || !strings.Contains(got, "hit-one") || strings.Count(got, "Read(") != 3 {
		t.Fatalf("expanded, each call is its own frame:\n%s", got)
	}
}

// A shell call between reads ends their run; a failed read, a fetch and a
// judged read keep their frames.
func TestWhatEndsARunOfReads(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{
		looked("read_file", `{"path":"a.go"}`, "body-a"),
		ranTool("bash", "out"),
		looked("grep", `{"pattern":"x"}`, "hit"),
		{Role: "tool_call", ToolName: "read_file", ToolInput: `{"path":"gone.go"}`, ToolError: "no such file"},
		looked("fetch", `{"url":"https://example.com"}`, "page"),
		looked("jread", `{"path":"c.go"}`, "kept 1 of 3 hunks"),
	}
	got := stripANSI(m.renderMessages())
	for _, want := range []string{"Read 1 file", "Ran 1 shell command", "Searched 1 pattern", "no such file", "fetch(", "jread("} {
		if strings.Count(got, want) < 1 {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Read 1 files") {
		t.Errorf("one file is not plural:\n%s", got)
	}
}

// The newest read of a running turn keeps its frame until something follows.
func TestTheNewestReadOfARunningTurnIsShown(t *testing.T) {
	m := scrollbackModel(t)
	m.messages = []Message{
		looked("read_file", `{"path":"a.go"}`, "body-a"),
		looked("read_file", `{"path":"b.go"}`, "body-b"),
	}
	m.turnRunning = true
	got := stripANSI(m.renderMessages())
	if !strings.Contains(got, "Read 1 file") || !strings.Contains(got, "Read(b.go)") {
		t.Fatalf("the first read is a line and the newest keeps its frame:\n%s", got)
	}
	if _, through := m.nextFlush(); through > 0 {
		t.Fatalf("flushed through %d: the shown read will join the run at 0", through)
	}
	m.turnRunning = false
	if got = stripANSI(m.renderMessages()); strings.Count(got, "Read 2 files") != 1 {
		t.Fatalf("after the turn, both reads are one line:\n%s", got)
	}
}
