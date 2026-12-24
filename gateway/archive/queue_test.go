package archive

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// A save hands its records to the writer and returns; a search straight
// after finds them, in the order they were handed over (#479).
func TestEnqueuedRecordsAreFoundByTheNextSearch(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "a.sqlite"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().Unix()
	for i := 0; i < 200; i++ {
		s.Enqueue([]TurnRecord{{Session: "s", Project: "/p", Time: now + int64(i), Role: RoleUser, ExitStatus: ExitUnknown, Text: fmt.Sprintf("needle number %d", i)}})
	}
	if n, err := s.Count(); err != nil || n != 200 {
		t.Fatalf("count after the queue: %d %v, want 200", n, err)
	}
	hits, err := s.Search(Query{Text: "needle", Project: "/p", Limit: 1})
	if err != nil || len(hits.Records) != 1 {
		t.Fatalf("search: %v %v", hits, err)
	}
}

// A tool call and its result, handed over in two saves, are one row: the
// queue keeps their order.
func TestTheQueueKeepsACallBeforeItsResult(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "a.sqlite"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().Unix()
	s.Enqueue([]TurnRecord{{Session: "s", Project: "/p", Time: now, Role: RoleTool, Tool: "bash", Command: "make deploy", ExitStatus: ExitUnknown, ToolUseID: "u1"}})
	s.Enqueue([]TurnRecord{{Session: "s", Project: "/p", Time: now + 1, Role: RoleToolResult, ExitStatus: 0, Text: "deployed", ToolUseID: "u1"}})
	if n, _ := s.Count(); n != 1 {
		t.Fatalf("a call and its result are one row, got %d", n)
	}
}

// Close writes out what is queued; a save after it is dropped, not a panic.
func TestCloseWritesTheQueueOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.sqlite")
	s, err := Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		s.Enqueue([]TurnRecord{{Session: "s", Project: "/p", Time: int64(1000 + i), Role: RoleUser, ExitStatus: ExitUnknown, Text: fmt.Sprintf("kept %d", i)}})
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s.Enqueue([]TurnRecord{{Session: "s", Role: RoleUser, Text: "after close"}})
	s.Flush()
	again, err := Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if n, _ := again.Count(); n != 50 {
		t.Fatalf("after reopen: %d rows, want 50", n)
	}
}
