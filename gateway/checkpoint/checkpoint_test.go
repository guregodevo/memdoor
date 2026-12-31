package checkpoint

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func project(t *testing.T) (Store, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on this host")
	}
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "--quiet").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	s := NewStore(t.TempDir())
	root, err := s.Root(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

func write(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if os.IsNotExist(err) {
		return "<gone>"
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func snap(t *testing.T, s Store, root string) Tree {
	t.Helper()
	tree, err := s.Snapshot(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// A turn changed one file, created one and deleted one: all three go back.
// A file the turn did not touch, edited afterwards, stays as edited.
func TestRestorePutsBackWhatTheTurnChanged(t *testing.T) {
	s, root := project(t)
	write(t, root, "kept.txt", "kept\r\n")
	write(t, root, "sub/changed file.txt", "before\r\n")
	write(t, root, "deleted.txt", "was here")
	write(t, root, "mine.txt", "mine")
	before := snap(t, s, root)

	write(t, root, "sub/changed file.txt", "after")
	write(t, root, "created.txt", "new")
	if err := os.Remove(filepath.Join(root, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	after := snap(t, s, root)

	write(t, root, "mine.txt", "mine, edited after the turn")

	got, err := s.Restore(context.Background(), root, before, after)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got.Files)
	if want := []string{"created.txt", "deleted.txt", "sub/changed file.txt"}; !reflect.DeepEqual(got.Files, want) || len(got.Skipped) != 0 {
		t.Fatalf("restored %q, skipped %q", got.Files, got.Skipped)
	}
	for name, want := range map[string]string{
		"sub/changed file.txt": "before\r\n", "created.txt": "<gone>", "deleted.txt": "was here",
		"kept.txt": "kept\r\n", "mine.txt": "mine, edited after the turn",
	} {
		if c := read(t, root, name); c != want {
			t.Errorf("%s: %q, want %q", name, c, want)
		}
	}
}

// A file the turn changed and the person changed again is left alone and named.
func TestRestoreSkipsAFileEditedSince(t *testing.T) {
	s, root := project(t)
	write(t, root, "a.txt", "before")
	write(t, root, "b.txt", "before")
	before := snap(t, s, root)
	write(t, root, "a.txt", "the turn's")
	write(t, root, "b.txt", "the turn's")
	after := snap(t, s, root)
	write(t, root, "a.txt", "the person's")

	got, err := s.Restore(context.Background(), root, before, after)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Files, []string{"b.txt"}) || !reflect.DeepEqual(got.Skipped, []string{"a.txt"}) {
		t.Fatalf("restored %q, skipped %q", got.Files, got.Skipped)
	}
	if a, b := read(t, root, "a.txt"), read(t, root, "b.txt"); a != "the person's" || b != "before" {
		t.Fatalf("a %q, b %q", a, b)
	}
}

// The project's repository is not written: its index and refs are as before,
// and an ignored file is in no snapshot.
func TestTheProjectsRepositoryIsLeftAlone(t *testing.T) {
	s, root := project(t)
	write(t, root, ".gitignore", "build/\n")
	write(t, root, "build/out.bin", "ignored")
	write(t, root, "a.txt", "before")
	status := func() string {
		out, err := exec.Command("git", "-C", root, "status", "--porcelain").Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	was := status()
	before := snap(t, s, root)
	write(t, root, "a.txt", "after")
	write(t, root, "build/out.bin", "ignored, rebuilt")
	after := snap(t, s, root)
	if _, err := s.Restore(context.Background(), root, before, after); err != nil {
		t.Fatal(err)
	}
	if now := status(); now != was {
		t.Fatalf("git status changed:\n%s\nwas:\n%s", now, was)
	}
	if c := read(t, root, "build/out.bin"); c != "ignored, rebuilt" {
		t.Fatalf("an ignored file was restored: %q", c)
	}
	if _, err := os.Stat(filepath.Join(root, ".git", "refs", "stash")); err == nil {
		t.Fatal("a stash was made in the project's repository")
	}
}

func TestADirectoryInNoRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on this host")
	}
	if _, err := NewStore(t.TempDir()).Root(context.Background(), t.TempDir()); err != ErrNoRepository {
		t.Fatalf("err %v", err)
	}
}
