package ui

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// model_links: every path and URL the TUI shows is clickable.
//
// The maintainer, 2026-09-02: "the links are always clickable, the path as well". A
// person reads "/Users/…/main.go:42" in a tool frame and wants to open it,
// not retype it. OSC 8 hyperlinks make that a cmd-click in Ghostty, kitty,
// WezTerm, iTerm2; terminals that ignore OSC 8 show the plain text. The
// escapes are applied AFTER wrapping, so a wrap can never split one.

// linkTargets finds http(s) URLs and filesystem paths. A path starts with "~/"
// or "/" and — for "/" — carries at least one more slash, so a slash command
// ("/model", "/exit") stays plain text. A relative path (".memdoor/runs/a.md")
// is matched whole, so its tail is never taken for a path from the root. A
// colour escape is matched to be stepped over: its "m" is not a folder.
var linkTargets = linkPattern(runtime.GOOS == "windows")

// linkPattern is linkTargets' expression. On Windows a path may also use
// backslashes and start at a drive (C:\Users\g\a.md, C:/Users/g/a.md).
func linkPattern(windows bool) *regexp.Regexp {
	const escape, url = `\x1b\[[0-9;]*m`, `(https?://[^\s\x00-\x1f\x7f<>"')\]]+)`
	if windows {
		return regexp.MustCompile(escape + `|` + url +
			`|(\b[A-Za-z]:[\\/][\w.\-+@%~\\/]+)|((?:~|/)[\w.\-+@%\\/]+)|([\w.][\w.\-+@%]*[\\/][\w.\-+@%\\/]*)`)
	}
	return regexp.MustCompile(escape + `|` + url +
		`|((?:~|/)[\w.\-+@%/]+)|([\w.][\w.\-+@%]*/[\w.\-+@%/]*)`)
}

// resultsIn is a finished run's line when its files share a folder
// (gateway/workflow_runs.go resultsLine): the folder once, then the names.
var resultsIn = regexp.MustCompile(`results in (.+?)/: (.+)$`)

// bareFiles finds a file name the model wrote without a directory —
// "REVIEW.md", "notes.txt", "out.json" — when it is not
// already part of a path (the character before it is not "/" or "~"). An
// agent names its outputs relative to the session directory (the maintainer,
// 2026-09-03: "the files should be clickable"); such a name links only when
// the file exists there, so "app.js" in prose about code stays plain.
var bareFiles = regexp.MustCompile(`(^|[\s(\[{"'` + "`" + `,;:])([\w][\w.\-]*\.(?:gif|jpg|jpeg|png|webp|txt|json|md|csv|pdf))\b`)

// linkifyLine wraps each URL and path in an OSC 8 hyperlink, then each bare
// file name that exists in the session directory. A line already carrying a
// link (a markdown citation) is left alone: re-linking text inside a link
// corrupts it.
func linkifyLine(line string) string {
	if strings.Contains(line, "\x1b]8;;") {
		return line
	}
	if strings.ContainsAny(line, `/~\`) {
		line = linkifyPaths(line)
	}
	return linkifyBareFiles(line)
}

// linkifyBareFiles links file names relative to the process directory —
// the session's directory, which /dir re-roots — when they exist.
func linkifyBareFiles(line string) string {
	if !strings.Contains(line, ".") || RemoteDir() {
		// A file on another machine is not a file:// link on this one.
		return line
	}
	cwd, err := os.Getwd()
	if err != nil {
		return line
	}
	return bareFiles.ReplaceAllStringFunc(line, func(match string) string {
		sub := bareFiles.FindStringSubmatch(match)
		prefix, name := sub[1], sub[2]
		full := filepath.Join(cwd, name)
		if st, err := os.Stat(full); err != nil || st.IsDir() {
			return match
		}
		return prefix + hyperlink(fileURL(full), name)
	})
}

// linkifyResults links each file a finished run names after its folder, drawn
// as a link so it is seen as one. line is the text before wrapping, which has
// the folder and every name; wrapped is what the window shows.
func linkifyResults(line, wrapped string) string {
	sub := resultsIn.FindStringSubmatch(line)
	if sub == nil {
		return wrapped
	}
	style := lipgloss.NewStyle().Foreground(lipgloss.Color(colRead)).Underline(true)
	at := strings.Index(wrapped, "results")
	if at < 0 {
		return wrapped
	}
	out, rest := wrapped[:at], wrapped[at:]
	for _, name := range strings.Split(sub[2], " · ") {
		href := sessionFile(filepath.Join(sub[1], name))
		i := strings.Index(rest, name)
		if href == "" || i < 0 {
			continue
		}
		out += rest[:i] + hyperlink(href, style.Render(name))
		rest = rest[i+len(name):]
	}
	return out + rest
}

// sessionFile is the href of a path relative to the session's directory, or ""
// when nothing is there or the project is on another host.
func sessionFile(rel string) string {
	if RemoteDir() {
		return ""
	}
	full, err := filepath.Abs(rel)
	if err != nil {
		return ""
	}
	if _, err := os.Stat(full); err != nil {
		return ""
	}
	return fileURL(full)
}

func linkifyPaths(line string) string {
	return linkTargets.ReplaceAllStringFunc(line, func(match string) string {
		if strings.HasPrefix(match, "\x1b") {
			return match
		}
		// Trailing punctuation belongs to the sentence, not the target.
		trimmed := strings.TrimRight(match, ".,;:)]'\"")
		tail := match[len(trimmed):]
		href := linkHref(trimmed)
		if href == "" {
			return match
		}
		return hyperlink(href, trimmed) + tail
	})
}

// hyperlink is a PLAIN OSC 8 — never the tmux DCS passthrough osc8 uses for
// citations. Passthrough hands the bytes to the outer terminal, out of tmux's
// own screen grid: live 2026-09-02, "Session directory is now  —" rendered
// with the path missing. tmux ≥ 3.4 draws plain OSC 8 as a hyperlink itself;
// older tmux drops the escape and keeps the text. Either way the path shows.
func hyperlink(url, text string) string {
	return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}

// fileURL is a file's href, in slashes with the empty authority a URL needs:
// file:///C:/… on Windows, where "file://C:\…" is not a URL at all and a
// terminal cannot open it. A space or an accent in a folder is escaped.
func fileURL(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// linkHref turns a match into a URL, or "" when it is not worth linking.
func linkHref(target string) string {
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		return target
	}
	if strings.HasPrefix(target, "~/") || strings.HasPrefix(target, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		return fileURL(filepath.Join(home, target[2:]))
	}
	if filepath.VolumeName(target) != "" {
		return fileURL(target)
	}
	if !strings.HasPrefix(target, "/") {
		return sessionFile(target)
	}
	// "/x" alone is a slash command or a bare root segment; a path has depth.
	if strings.Count(target, "/") < 2 || strings.Trim(target, "/") == "" {
		return ""
	}
	return "file://" + target
}
