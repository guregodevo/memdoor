//go:build !darwin

package cmd

// stderrOffTheScreen does nothing off macOS: the write it keeps off the
// screen is macOS libmalloc's (tui_stderr_darwin.go).
func stderrOffTheScreen() (restore func()) { return func() {} }

func windowStderrLog() string { return "" }
