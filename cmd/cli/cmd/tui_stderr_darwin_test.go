package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// A descriptor pointed at a file sends the writes of this process and of a
// child that inherits it to the file, and the terminal's again once restored.
func TestPointFDAtKeepsWritesOffTheDescriptor(t *testing.T) {
	screen, tty, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer screen.Close()
	defer tty.Close()
	fd := int(tty.Fd())
	log := filepath.Join(t.TempDir(), "logs", "window-stderr.log")

	restore := pointFDAt(fd, log)
	if _, err := tty.WriteString("from the window\n"); err != nil {
		t.Fatal(err)
	}
	child := exec.Command("/bin/sh", "-c", "echo from a child >&"+strconv.Itoa(3))
	child.ExtraFiles = []*os.File{tty}
	if err := child.Run(); err != nil {
		t.Fatal(err)
	}
	restore()
	if _, err := tty.WriteString("after\n"); err != nil {
		t.Fatal(err)
	}
	tty.Close()

	kept, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(kept), "from the window\nfrom a child\n"; got != want {
		t.Errorf("the file holds %q, want %q", got, want)
	}
	buf := make([]byte, 64)
	n, _ := screen.Read(buf)
	if got, want := string(buf[:n]), "after\n"; got != want {
		t.Errorf("the descriptor received %q, want %q", got, want)
	}
}

func TestPointFDAtLeavesTheDescriptorWhenTheFileCannotBeOpened(t *testing.T) {
	screen, tty, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer screen.Close()
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	restore := pointFDAt(int(tty.Fd()), filepath.Join(blocker, "under", "a.log"))
	restore()
	if _, err := tty.WriteString("still here\n"); err != nil {
		t.Fatal(err)
	}
	tty.Close()
	buf := make([]byte, 64)
	n, _ := screen.Read(buf)
	if got, want := string(buf[:n]), "still here\n"; got != want {
		t.Errorf("the descriptor received %q, want %q", got, want)
	}
}
