package tools

import (
	"errors"
	"strings"
	"testing"
)

// The model is told what to do with a failed command; the window is not.
func TestForThePersonLeavesOutTheAdviceToTheModel(t *testing.T) {
	failed := CommandFailedPrefix + "exit status 3): `sh -c 'exit 3'`\nOutput: boom" + commandFailedAdvice
	if !strings.Contains(failed, "fix IT") {
		t.Fatal("the model's copy carries the advice")
	}
	got := ForThePerson(failed)
	if strings.Contains(got, "fix IT") || !strings.HasSuffix(got, "Output: boom") {
		t.Fatalf("the person's copy: %q", got)
	}

	read := "(no output)\n\n(" + errors.New("exit status 1").Error() + commandReadNote
	if got := ForThePerson(read); got != "(no output)\n\n(exit status 1)" {
		t.Fatalf("a read-only command's exit: %q", got)
	}

	if got := ForThePerson("plain output"); got != "plain output" {
		t.Fatalf("other results are untouched: %q", got)
	}
}
