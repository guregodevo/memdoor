package ui

import (
	"errors"
	"strings"
	"testing"
)

// /btw asks the gateway beside the conversation: the question goes to the
// window's agent, the answer comes back as a note, and a turn that is
// running does not stop it.
func TestSlashBtwAnswersBesideARunningTurn(t *testing.T) {
	var gotAgent, gotQuestion string
	m := Model{codeAgent: "coder", turnRunning: true}
	m.sideAnswer = func(agent, question string) (string, error) {
		gotAgent, gotQuestion = agent, question
		return "It is on engine_batch.go.", nil
	}
	if !isNetworkCmd("/btw which file?") {
		t.Fatal("/btw must run off the event loop, not be sent as a turn")
	}
	cmd := m.runNetworkCmd(strings.Fields("/btw which file is it on?"))
	if cmd == nil {
		t.Fatal("/btw with a question starts a call")
	}
	res, ok := cmd().(noteResultMsg)
	if !ok || res.err != nil {
		t.Fatalf("%#v", res)
	}
	if gotAgent != "coder" || gotQuestion != "which file is it on?" {
		t.Errorf("asked %q %q", gotAgent, gotQuestion)
	}
	if !strings.Contains(res.summary, "It is on engine_batch.go.") || !strings.Contains(res.summary, "not kept in the conversation") {
		t.Errorf("the note is %q", res.summary)
	}
}

func TestSlashBtwWithoutAQuestionAsksNothing(t *testing.T) {
	called := false
	m := Model{codeAgent: "coder"}
	m.sideAnswer = func(string, string) (string, error) { called = true; return "", nil }
	if cmd := m.runNetworkCmd([]string{"/btw"}); cmd != nil || called {
		t.Fatal("a bare /btw asks nothing")
	}
	if last := m.messages[len(m.messages)-1].Content; !strings.Contains(last, "/btw <question>") {
		t.Errorf("a bare /btw says how to use it, got %q", last)
	}
}

func TestSlashBtwSaysWhenThereIsNoAnswer(t *testing.T) {
	m := Model{codeAgent: "coder"}
	m.sideAnswer = func(string, string) (string, error) { return "", errors.New("no model client") }
	res := m.runNetworkCmd(strings.Fields("/btw why?"))().(noteResultMsg)
	if res.err == nil || !strings.Contains(res.err.Error(), "no answer") || !strings.Contains(res.err.Error(), "no model client") {
		t.Errorf("%v", res.err)
	}
}
