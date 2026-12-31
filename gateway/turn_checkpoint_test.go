package gateway

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"memdoor/gateway/checkpoint"
	"memdoor/internal/testenv"
)

// turnOf plays a turn on the project: the pair is kept as checkpointTurn
// keeps it, for a transcript that held turnsBefore turns.
func turnOf(t *testing.T, store checkpoint.Store, transcript, root string, turnsBefore int, change func()) {
	t.Helper()
	before, err := store.Snapshot(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	change()
	after, err := store.Snapshot(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	pairs, _ := splitTurnCheckpoints(readTurnCheckpoints(transcript), turnsBefore)
	if err := writeTurnCheckpoints(transcript, append(pairs, turnCheckpoint{TurnsBefore: turnsBefore, Root: root, Before: before, After: after})); err != nil {
		t.Fatal(err)
	}
}

func checkpointProject(t *testing.T) (checkpoint.Store, string, func(name, content string), func(name string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on this host")
	}
	testenv.SetHome(t, t.TempDir())
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "--quiet").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	store := turnFileStore()
	root, err := store.Root(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			return "<gone>"
		}
		return string(b)
	}
	return store, root, write, read
}

// Three turns changed the same file. Rewinding to one turn puts it back to
// what the first turn left, through the third and the second; rewinding the
// rest puts back the original, and the pairs are forgotten.
func TestRewindRestoresTheFilesOfTheDroppedTurns(t *testing.T) {
	store, root, write, read := checkpointProject(t)
	const transcript = "workspace:w:channel:c:agent:coder"
	write("a.txt", "original")
	turnOf(t, store, transcript, root, 0, func() { write("a.txt", "one") })
	turnOf(t, store, transcript, root, 1, func() { write("a.txt", "two"); write("new.txt", "made by turn two") })
	turnOf(t, store, transcript, root, 2, func() { write("a.txt", "three") })

	got := restoreTurnFiles(store, transcript, 1)
	if got.Error != "" || !reflect.DeepEqual(got.Restored, []string{"a.txt", "new.txt"}) || len(got.Skipped) != 0 {
		t.Fatalf("to one turn: %+v", got)
	}
	if a, n := read("a.txt"), read("new.txt"); a != "one" || n != "<gone>" {
		t.Fatalf("a.txt %q, new.txt %q", a, n)
	}
	if left := readTurnCheckpoints(transcript); len(left) != 1 || left[0].TurnsBefore != 0 {
		t.Fatalf("pairs left: %+v", left)
	}

	if got := restoreTurnFiles(store, transcript, 0); got.Error != "" || read("a.txt") != "original" {
		t.Fatalf("to no turn: %+v, a.txt %q", got, read("a.txt"))
	}
	if _, err := os.Stat(turnCheckpointsPath(transcript)); !os.IsNotExist(err) {
		t.Fatalf("the pairs file is still there: %v", err)
	}
	if got := restoreTurnFiles(store, transcript, 0); got.Error != "" || len(got.Restored) != 0 {
		t.Fatalf("a rewind with no pair: %+v", got)
	}
}

// A file the person edited after the turn is not put back, and is named.
func TestRewindLeavesAFileEditedSinceTheTurn(t *testing.T) {
	store, root, write, read := checkpointProject(t)
	const transcript = "workspace:w:channel:c:agent:coder"
	write("a.txt", "original")
	write("b.txt", "original")
	turnOf(t, store, transcript, root, 0, func() { write("a.txt", "the turn's"); write("b.txt", "the turn's") })
	write("a.txt", "the person's")

	got := restoreTurnFiles(store, transcript, 0)
	if got.Error != "" || !reflect.DeepEqual(got.Restored, []string{"b.txt"}) || !reflect.DeepEqual(got.Skipped, []string{"a.txt"}) {
		t.Fatalf("%+v", got)
	}
	if a, b := read("a.txt"), read("b.txt"); a != "the person's" || b != "original" {
		t.Fatalf("a.txt %q, b.txt %q", a, b)
	}
}

// A conversation cleared and started again counts its turns from zero: the
// pairs of the turns it held before are replaced, not restored later.
func TestAPairOfAClearedConversationIsReplaced(t *testing.T) {
	store, root, write, read := checkpointProject(t)
	const transcript = "workspace:w:channel:c:agent:coder"
	write("a.txt", "original")
	turnOf(t, store, transcript, root, 0, func() { write("a.txt", "one") })
	turnOf(t, store, transcript, root, 1, func() { write("a.txt", "two") })
	// /clear, then a first turn again.
	turnOf(t, store, transcript, root, 0, func() { write("a.txt", "after the clear") })

	if left := readTurnCheckpoints(transcript); len(left) != 1 {
		t.Fatalf("pairs: %+v", left)
	}
	if got := restoreTurnFiles(store, transcript, 0); got.Error != "" || read("a.txt") != "two" {
		t.Fatalf("%+v, a.txt %q", got, read("a.txt"))
	}
}
