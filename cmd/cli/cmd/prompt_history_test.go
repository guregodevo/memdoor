package cmd

import (
	"fmt"
	"memdoor/internal/testenv"
	"reflect"
	"testing"
)

// The prompts are kept by directory, in the order sent, and are there for
// the next window.
func TestPromptHistoryIsKeptByDirectory(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	h := newPromptHistory()
	h.Add("/proj", "add a login page")
	h.Add("/other", "unrelated")
	h.Add("/proj", "line one\nline two")

	next := newPromptHistory()
	if got := next.Prompts("/proj"); !reflect.DeepEqual(got, []string{"add a login page", "line one\nline two"}) {
		t.Fatalf("/proj: %q", got)
	}
	if got := next.Prompts("/nowhere"); len(got) != 0 {
		t.Fatalf("a directory nothing was sent from: %q", got)
	}
}

// The file does not grow without end: at twice the limit the oldest half goes.
func TestPromptHistoryDropsTheOldest(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	h := newPromptHistory()
	for i := 0; i < 2*promptHistoryKeep+1; i++ {
		h.Add("/proj", fmt.Sprintf("prompt %d", i))
	}
	got := h.Prompts("/proj")
	if len(got) != promptHistoryKeep+1 || got[len(got)-1] != fmt.Sprintf("prompt %d", 2*promptHistoryKeep) || got[0] != fmt.Sprintf("prompt %d", promptHistoryKeep) {
		t.Fatalf("%d kept, first %q, last %q", len(got), got[0], got[len(got)-1])
	}
}
