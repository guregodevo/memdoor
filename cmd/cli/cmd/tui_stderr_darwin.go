package cmd

import (
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/term"
)

// windowStderrLog is where the window's stderr goes while it draws.
func windowStderrLog() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".memdoor", "logs", "window-stderr.log")
}

// stderrOffTheScreen points fd 2 at a file while the window draws, and returns
// what puts it back. The window draws on stdout; anything written to the
// terminal through stderr lands under the renderer, scrolls the screen by a
// line and leaves stale rows behind. macOS libmalloc does that from a child
// between fork and exec, which still holds the window's stderr ("memdoor(pid)
// MallocStackLogging: can't turn off malloc stack logging because it was not
// enabled.", issue #450). A stderr the person already redirected is left alone.
func stderrOffTheScreen() (restore func()) {
	const stderrFD = 2
	path := windowStderrLog()
	if path == "" || !term.IsTerminal(stderrFD) {
		return func() {}
	}
	return pointFDAt(stderrFD, path)
}

// pointFDAt makes fd write to the file at path, appending, and returns what
// makes it the descriptor it was again. On any failure fd is left as it is.
func pointFDAt(fd int, path string) (restore func()) {
	restore = func() {}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return restore
	}
	log, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return restore
	}
	defer log.Close()
	was, err := syscall.Dup(fd)
	if err != nil {
		return restore
	}
	syscall.CloseOnExec(was)
	if err := syscall.Dup2(int(log.Fd()), fd); err != nil {
		_ = syscall.Close(was)
		return restore
	}
	return func() {
		_ = syscall.Dup2(was, fd)
		_ = syscall.Close(was)
	}
}
