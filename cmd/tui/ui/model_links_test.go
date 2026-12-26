package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Paths and URLs become OSC 8 links; slash commands, root fragments and text
// already inside a link do not.
func TestLinkifyLine(t *testing.T) {
	t.Setenv("TMUX", "") // plain OSC 8, not the tmux passthrough wrapper
	home, _ := os.UserHomeDir()

	linked := func(href, text string) string {
		return "\x1b]8;;" + href + "\x1b\\" + text + "\x1b]8;;\x1b\\"
	}
	cases := map[string]string{
		"/Users/g/app/main.go: 66.00s":    linked("file:///Users/g/app/main.go", "/Users/g/app/main.go") + ": 66.00s",
		"saved to ~/notes/a.txt.":         "saved to " + linked(fileHref(home, "notes/a.txt"), "~/notes/a.txt") + ".",
		"see https://memdoor.ai/docs, ok": "see " + linked("https://memdoor.ai/docs", "https://memdoor.ai/docs") + ", ok",
		"(in /tmp/x/y.png)":               "(in " + linked("file:///tmp/x/y.png", "/tmp/x/y.png") + ")",
		// Styled text: the escape before the path is not part of it.
		"\x1b[1m/a/b/c.go\x1b[0m": "\x1b[1m" + linked("file:///a/b/c.go", "/a/b/c.go") + "\x1b[0m",
		// Terminal styling must not become part of the URL's target.
		"\x1b[1mhttps://memdoor.ai/docs\x1b[0m": "\x1b[1m" + linked("https://memdoor.ai/docs", "https://memdoor.ai/docs") + "\x1b[0m",
		// Left alone.
		"run /model to see it": "run /model to see it",
		"a/b relative":         "a/b relative",
		"just / slash":         "just / slash",
		"no paths here":        "no paths here",
	}
	for in, want := range cases {
		if got := linkifyLine(in); got != want {
			t.Errorf("linkifyLine(%q)\n got %q\nwant %q", in, got, want)
		}
	}

	// A line that already carries a link is untouched, even with a path in it.
	already := linked("https://x.y/p", "cite") + " /Users/g/a/b.txt"
	if got := linkifyLine(already); got != already {
		t.Errorf("re-linked a line that already had a link:\n%q", got)
	}
	if strings.Contains(linkifyLine("/exit"), "\x1b]8;;") {
		t.Error("a slash command became a link")
	}
}

// Under tmux a path link must stay a plain OSC 8: the DCS passthrough the
// citation helper uses moves the text out of tmux's screen grid, and the
// path vanished from the line (live 2026-09-02).
func TestLinkifyLineNoPassthroughUnderTmux(t *testing.T) {
	t.Setenv("TMUX", "/tmp/tmux-501/default,1,0")
	got := linkifyLine("saved /Users/g/a/b.go ok")
	if strings.Contains(got, "\x1bPtmux;") {
		t.Fatalf("path link used tmux passthrough: %q", got)
	}
	if !strings.Contains(got, "\x1b]8;;file:///Users/g/a/b.go\x1b\\/Users/g/a/b.go\x1b]8;;\x1b\\") {
		t.Errorf("expected a plain OSC 8 around the path, got %q", got)
	}
}

// A file name the model wrote without a directory links when the file
// exists in the session directory, and stays plain when it does not.
func TestLinkifyBareFilesInSessionDir(t *testing.T) {
	t.Setenv("TMUX", "")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "report.md"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "talk.transcript.txt"), []byte("x"), 0o644)
	t.Chdir(dir)
	linked := func(name string) string {
		return "\x1b]8;;" + fileHref(dir, name) + "\x1b\\" + name + "\x1b]8;;\x1b\\"
	}
	cases := map[string]string{
		"1. report.md (30s)":             "1. " + linked("report.md") + " (30s)",
		"cached at talk.transcript.txt.": "cached at " + linked("talk.transcript.txt") + ".",
		"see `report.md` now":            "see `" + linked("report.md") + "` now",
		"missing.md is not there":        "missing.md is not there",
		"edit app.js and main.go":        "edit app.js and main.go",
		"/Users/g/x/report.md: 30.00s":   "\x1b]8;;file:///Users/g/x/report.md\x1b\\/Users/g/x/report.md\x1b]8;;\x1b\\: 30.00s",
	}
	for in, want := range cases {
		if got := linkifyLine(in); got != want {
			t.Errorf("linkifyLine(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// fileHref is the href a clicked file gets: a file:// URL in slashes, with the
// empty authority a URL needs (file:///C:/… on Windows).
func fileHref(dir, name string) string {
	return "file:///" + strings.ReplaceAll(strings.TrimPrefix(filepath.ToSlash(filepath.Join(dir, name)), "/"), " ", "%20")
}

// A finished run's files link to where they are, one link per name, also when
// the line wraps; the folder's tail is never a path from the root.
func TestARunsResultFilesAreLinks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my project")
	runs := filepath.Join(dir, ".memdoor", "runs")
	if err := os.MkdirAll(runs, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"SWEEP-1.md", "a.md"} {
		if err := os.WriteFile(filepath.Join(runs, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	cwd, _ := os.Getwd()
	for _, width := range []int{100, 48} {
		m := Model{width: width}
		got := m.formatNote("■ sweep done — results in .memdoor/runs/: SWEEP-1.md · a.md · gone.md")
		for _, f := range []string{"SWEEP-1.md", "a.md"} {
			if !strings.Contains(got, "\x1b]8;;"+fileHref(cwd, ".memdoor/runs/"+f)+"\x1b\\") {
				t.Errorf("width %d: %s is not a link: %q", width, f, got)
			}
		}
		if n := strings.Count(got, "\x1b]8;;file:"); n != 2 {
			t.Errorf("width %d: %d links, want 2: %q", width, n, got)
		}
	}
	for in, linked := range map[string]bool{
		"… 9 more lines in .memdoor/runs/a.md": true,
		".memdoor/runs/a.md:":                  true,
		"see .memdoor/runs/gone.md":            false,
		"either and/or/both":                   false,
	} {
		got := linkifyLine(in)
		if strings.Contains(got, "\x1b]8;;") != linked {
			t.Errorf("%q: link %v, want %v: %q", in, !linked, linked, got)
		}
		if linked && !strings.Contains(got, fileHref(cwd, ".memdoor/runs/a.md")) {
			t.Errorf("%q links elsewhere: %q", in, got)
		}
	}
}

// What the Windows pattern takes for a path, checked on every system.
func TestTheWindowsLinkPattern(t *testing.T) {
	re := linkPattern(true)
	for in, want := range map[string]string{
		`saved C:\Users\g\a.md ok`:             `C:\Users\g\a.md`,
		`saved C:/Users/g/a.md ok`:             `C:/Users/g/a.md`,
		`C:\Users\RUNNER~1\a.md`:               `C:\Users\RUNNER~1\a.md`,
		`more lines in .memdoor\runs\a.md`:     `.memdoor\runs\a.md`,
		`more lines in .memdoor/runs/a.md`:     `.memdoor/runs/a.md`,
		`https://memdoor.ai/docs`:              `https://memdoor.ai/docs`,
		`run /model to see it, no paths here.`: `/model`,
	} {
		if got := re.FindString(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// On Windows a path written with backslashes or from a drive opens the file.
func TestWindowsPathsAreLinks(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("drive paths are Windows'")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "runs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runs", "a.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	cwd, _ := os.Getwd()
	for _, in := range []string{`runs\a.md`, `runs/a.md`, filepath.Join(cwd, "runs", "a.md"), filepath.ToSlash(filepath.Join(cwd, "runs", "a.md"))} {
		if got, want := linkifyLine("see "+in), "see "+hyperlink(fileHref(cwd, "runs/a.md"), in); got != want {
			t.Errorf("%s:\n got %q\nwant %q", in, got, want)
		}
	}
}
