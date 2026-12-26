package ui

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Diff rendering.
//
// An edit frame exists to answer one question: what changed? Foreground-only
// +/- lines force the reader to hunt for the sign character at the start of a
// line that is already indented by the code's own whitespace. So added and
// removed lines get a tinted background running the width of the frame, a
// gutter bar, and a header that says which file and how much moved — the shape
// every diff viewer converged on.

// A tinted band is the brightest thing in a transcript, and green-on-green /
// red-on-red at full chroma is what hurts after an hour of patches. The band
// stays — it is what makes a diff readable without hunting for the sign — but
// it is NEUTRAL now, and the hue that says added or removed sits in the text
// and the gutter instead of behind them.
const (
	diffAddBG = "236" // neutral dark grey, both sides
	diffDelBG = "236"
	diffAddFG = colOK  // sage
	diffDelFG = colErr // dusty rose
)

// fileEcho pulls the post-edit file out of an apply_patch result — the tool
// appends "<path> is now:\n<content>" so the model patches current text. It is
// also what lets the diff carry REAL line numbers instead of invented ones.
func fileEcho(output string) string {
	i := strings.Index(output, " is now:\n")
	if i < 0 {
		return ""
	}
	return output[i+len(" is now:\n"):]
}

// numberRows walks the patch against the file it produced and assigns each
// displayed row its line number in that file. A removed line has no line in the
// new file, so it takes the number of the position it occupied. Any row that
// cannot be located gets no number rather than a wrong one.
//
// Three shapes used to leave rows blank or misplaced, and each is answered by
// an anchor the patch itself carries:
//   - a hunk with NO context lines (a bare "@@\n+added\n") never matched, since
//     the walk started at line 1 — the "@@" section header names a line that IS
//     in the file, so the walk resumes there;
//   - a second hunk drifted, numbered from wherever the first one ended — each
//     hunk starts from its own header;
//   - a hunk of pure deletions resolved nothing at all — it numbers by position
//     from the line below the header (or below the last numbered row above).
//
// A header that names text the file does not contain ("@@ fix the bug" — a
// label, not an anchor) is ignored, never trusted.
func numberRows(body []string, newContent string) []int {
	nums := make([]int, len(body))
	if newContent == "" {
		return nums
	}
	newLines := strings.Split(strings.TrimRight(newContent, "\n"), "\n")
	at := 0 // how far into the new file we have matched
	same := func(a, b string) bool {
		return strings.TrimRight(a, " \t") == strings.TrimRight(b, " \t")
	}
	// The file usually continues where we left off, so check that position
	// FIRST and only search ahead when it doesn't match. Searching first breaks
	// on blank lines — every empty line matches every other one, so the pointer
	// leaps down the file and the rows after it lose their numbers.
	find := func(text string) int {
		if at < len(newLines) && same(newLines[at], text) {
			return at
		}
		for j := at + 1; j < len(newLines) && j < at+40; j++ {
			if same(newLines[j], text) {
				return j
			}
		}
		return -1
	}

	// First pass: rows that still exist in the file can be located directly.
	for i, line := range body {
		switch {
		case strings.HasPrefix(line, "@@"):
			// A header names a line that is in the file; resuming there is
			// right even when the same text recurs later, so search from the
			// pointer and take the nearest occurrence.
			hdr := strings.TrimSpace(strings.TrimPrefix(line, "@@"))
			if hdr != "" {
				if j := find(hdr); j >= 0 {
					at = j + 1
				}
			}
		case strings.HasPrefix(line, "-"):
			// resolved in the second pass / no line of its own
		case strings.HasPrefix(line, "+"):
			if j := find(strings.TrimPrefix(line, "+")); j >= 0 {
				nums[i] = j + 1
				at = j + 1
			}
		default:
			if j := find(strings.TrimPrefix(line, " ")); j >= 0 {
				nums[i] = j + 1
				at = j + 1
			}
		}
	}

	// Second pass: a removed line has no line in the new file, so it takes the
	// number of the line that replaced it — the next resolved row — which is
	// where a reader looking at the file would find the change. Only when
	// nothing follows does it fall back to the row before it.
	//
	// A hunk of pure deletions (every row "-") resolves nothing in pass 1, so
	// the anchor comes from the hunk header instead: the header names a line
	// that IS in the file, and the deletion starts right after it.
	for i, line := range body {
		if !strings.HasPrefix(line, "-") {
			continue
		}
		for j := i + 1; j < len(body); j++ {
			if nums[j] > 0 {
				nums[i] = nums[j]
				break
			}
		}
		if nums[i] == 0 {
			for j := i - 1; j >= 0; j-- {
				if nums[j] > 0 {
					nums[i] = nums[j] + 1
					break
				}
			}
		}
	}
	// Third pass: a hunk made of nothing but deletions had nothing pass 1 could
	// anchor, so its rows number by position from the line below the header.
	for i := 0; i < len(body); {
		if nums[i] > 0 {
			i++
			continue
		}
		j := i
		for j < len(body) && nums[j] == 0 {
			j++
		}
		run := body[i:j]
		if allRemoved(run) {
			if base := hunkBase(body, i, nums, newLines, same); base > 0 {
				for k := range run {
					nums[i+k] = base + k
				}
			}
		}
		i = j
	}
	return nums
}

// allRemoved reports whether every row of a run is a deletion: a hunk with no
// context and no additions has nothing pass 1 could anchor.
func allRemoved(run []string) bool {
	if len(run) == 0 {
		return false
	}
	for _, l := range run {
		if !strings.HasPrefix(l, "-") {
			return false
		}
	}
	return true
}

// hunkBase is the line a pure-deletion run starts at: the line after its "@@"
// section header when the file holds that header line, or the line after the
// nearest numbered row above the run. 0 when nothing anchors it — a guess is
// worse than a blank.
func hunkBase(body []string, runStart int, nums []int, newLines []string, same func(a, b string) bool) int {
	for k := runStart - 1; k >= 0; k-- {
		if strings.HasPrefix(body[k], "@@") {
			hdr := strings.TrimSpace(strings.TrimPrefix(body[k], "@@"))
			// The header names the line ABOVE the deletion, so its occurrence
			// nearest the rows already numbered above the run is the right one.
			from := 0
			for m := runStart - 1; m >= 0; m-- {
				if nums[m] > 0 {
					from = nums[m]
					break
				}
			}
			for j := from; j < len(newLines); j++ {
				if same(newLines[j], hdr) {
					return j + 2 // the line after the header line
				}
			}
			break
		}
	}
	for k := runStart - 1; k >= 0; k-- {
		if nums[k] > 0 {
			return nums[k] + 1
		}
	}
	return 0
}

// renderDiff draws an apply_patch body with line numbers from the file the
// patch produced. Capped unless the frame is expanded (ctrl+o), and the cap is
// announced rather than silent.
//
// The line numbers come from whichever echo the result carries:
//   - the numbered echo an apply_patch result has today — "44:<text>" rows
//     around the change, read by echoLines. This is what a live session sends,
//     so an edit frame in a transcript is numbered from THIS;
//   - the older whole-file echo ("<path> is now:\n<content>"), which tests and
//     any older result still carry, numbered by walking the file.
//
// output is the tool's result verbatim.
func renderDiff(patch, output string, expand, failed bool) string {
	newContent := fileEcho(output)
	echoRows, echoNums, echoTotal := echoLines(output)
	return renderDiffBody(patch, newContent, echoRows, echoNums, echoTotal, expand, failed)
}

func renderDiffBody(patch, newContent string, echoRows []string, echoNums []int, echoTotal int, expand, failed bool) string {
	lines := strings.Split(strings.TrimRight(patch, "\n"), "\n")

	added, removed := 0, 0
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++"):
			added++
		case strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "---"):
			removed++
		}
	}

	path, op := patchTarget(patch)
	if path == "" {
		path = "(patch)"
	}
	if op == "" {
		op = "Edit"
	}

	var (
		head    = lipgloss.NewStyle().Foreground(lipgloss.Color(colWrite)).Bold(true)
		plus    = lipgloss.NewStyle().Foreground(lipgloss.Color(colOK)).Bold(true)
		minus   = lipgloss.NewStyle().Foreground(lipgloss.Color(colErr)).Bold(true)
		dim     = lipgloss.NewStyle().Foreground(lipgloss.Color(colDim))
		addLine = lipgloss.NewStyle().Foreground(lipgloss.Color(diffAddFG)).Background(lipgloss.Color(diffAddBG))
		delLine = lipgloss.NewStyle().Foreground(lipgloss.Color(diffDelFG)).Background(lipgloss.Color(diffDelBG))
		ctxLine = lipgloss.NewStyle().Foreground(lipgloss.Color(colDim))
		gutter  = lipgloss.NewStyle().Foreground(lipgloss.Color(colRule))
		lineNo  = lipgloss.NewStyle().Foreground(lipgloss.Color(colFaint))
	)

	var b strings.Builder
	if failed {
		// Say so in the header, where the eye lands, not only in the error line
		// below the hunk.
		b.WriteString("  " + frameConnector + " " +
			lipgloss.NewStyle().Foreground(lipgloss.Color(colErr)).Bold(true).Render(op+" "+path+" — not applied"))
	} else {
		b.WriteString("  " + frameConnector + " " + head.Render(op+" "+path))
		if added > 0 || removed > 0 {
			b.WriteString("  " + plus.Render(fmt.Sprintf("+%d", added)) + " " + minus.Render(fmt.Sprintf("−%d", removed)))
		}
	}

	// The body is everything but the `*** …` control lines, which the header
	// already said.
	var body []string
	for _, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "*** ") {
			body = append(body, line)
		}
	}
	// A leading or trailing empty row is a gutter bar with nothing beside it.
	for len(body) > 0 && strings.TrimSpace(body[0]) == "" {
		body = body[1:]
	}
	for len(body) > 0 && strings.TrimSpace(body[len(body)-1]) == "" {
		body = body[:len(body)-1]
	}
	// An added file is numbered by construction; an update is numbered against
	// the file the patch produced.
	if newContent == "" && op == "Add" {
		newContent = strings.Join(strippedAdds(body), "\n")
	}
	// The tool's numbered echo names each changed line outright, so it numbers
	// the rows directly — and it is what a live session sends. The whole-file
	// form is only what older results and the tests carry.
	nums := numberRows(body, newContent)
	if len(echoRows) > 0 {
		nums = numberEchoedRows(body, echoRows, echoNums, echoTotal)
	}

	max := 14
	if expand {
		max = 400
	}
	shown := 0
	for i, line := range body {
		if shown >= max {
			break
		}
		shown++
		num := "    "
		if nums[i] > 0 {
			num = fmt.Sprintf("%4d", nums[i])
		}
		b.WriteString("\n  " + gutter.Render("▏") + lineNo.Render(num) + " ")
		switch {
		case strings.HasPrefix(line, "+"):
			b.WriteString(addLine.Render(line))
		case strings.HasPrefix(line, "-"):
			b.WriteString(delLine.Render(line))
		default:
			b.WriteString(ctxLine.Render(line))
		}
	}

	if len(body) > shown {
		b.WriteString("\n  " + dim.Render(fmt.Sprintf("… +%d lines (ctrl+o)", len(body)-shown)))
	}
	return b.String()
}

// strippedAdds is the content an "Add File" patch creates — every line is new,
// so the file it produces is the patch body with the + markers removed.
func strippedAdds(body []string) []string {
	out := make([]string, 0, len(body))
	for _, l := range body {
		out = append(out, strings.TrimPrefix(l, "+"))
	}
	return out
}

// unwrapPatch digs the patch text out of however the model wrapped it: one or
// more JSON envelopes ({"input":…}, {"name","arguments":{"input":…}}), a
// trailing brace remnant, or a half-escaped single line of literal \n.
func unwrapPatch(raw string) string {
	patch := raw
	for range [3]int{} {
		var env struct {
			Input     string `json:"input"`
			Arguments *struct {
				Input string `json:"input"`
			} `json:"arguments"`
		}
		if err := json.Unmarshal([]byte(patch), &env); err != nil {
			break
		}
		switch {
		case env.Arguments != nil && env.Arguments.Input != "":
			patch = env.Arguments.Input
		case env.Input != "":
			patch = env.Input
		default:
		}
		if strings.HasPrefix(strings.TrimSpace(patch), "*** ") {
			break
		}
	}
	if i := strings.Index(patch, "*** "); i > 0 {
		patch = patch[i:]
	}
	// Shed a trailing JSON wrapper so its real newlines don't mask the patch's
	// own literal \n escapes.
	if k := strings.LastIndex(patch, "\""); k >= 0 {
		if tail := strings.TrimSpace(patch[k+1:]); tail != "" && strings.Trim(tail, "}] \t\r\n") == "" {
			patch = strings.TrimRight(patch[:k], " \t\r\n")
		}
	}
	if strings.Count(patch, "\n") < 2 && strings.Contains(patch, "\\n") {
		patch = strings.ReplaceAll(patch, "\\n", "\n")
		patch = strings.ReplaceAll(patch, "\\t", "\t")
		patch = strings.ReplaceAll(patch, "\\\"", "\"")
	}
	return patch
}

// renderEditResult draws an edit_file RESULT — the tool's own line-numbered
// hunk, whose first line is a "Updated <path>" summary.
func renderEditResult(out string) string {
	var (
		head    = lipgloss.NewStyle().Foreground(lipgloss.Color(colWrite)).Bold(true)
		addLine = lipgloss.NewStyle().Foreground(lipgloss.Color(diffAddFG)).Background(lipgloss.Color(diffAddBG))
		delLine = lipgloss.NewStyle().Foreground(lipgloss.Color(diffDelFG)).Background(lipgloss.Color(diffDelBG))
		ctxLine = lipgloss.NewStyle().Foreground(lipgloss.Color(colDim))
		gutter  = lipgloss.NewStyle().Foreground(lipgloss.Color(colRule))
	)

	var b strings.Builder
	for i, line := range strings.Split(out, "\n") {
		if i == 0 {
			b.WriteString("  " + head.Render(line))
			continue
		}
		b.WriteString("\n  " + gutter.Render("▏"))
		switch {
		case strings.HasPrefix(line, "+"):
			b.WriteString(addLine.Render(" " + line))
		case strings.HasPrefix(line, "-"):
			b.WriteString(delLine.Render(" " + line))
		default:
			b.WriteString(ctxLine.Render(" " + line))
		}
	}
	return b.String()
}

// echoLines is the numbered echo an apply_patch result carries today:
//
//	cmd/tui/ui/diff.go now (396 lines), around the change:
//	44:	// startFor finds where a hunk begins
//	45://   - a hunk with NO context lines
//	…
//	88:	}
//
// The tool echoes only the changed lines ±3, numbered `N:text`, with a bare
// "…" between regions — the whole file was a third of the new content entering
// a coder conversation. fileEcho (the old "path is now:" whole-file form) saw
// none of it, so an edit frame in a live session showed NO line numbers at
// all: the diff had no file to number against. The numbers are already in the
// echo, so they are read, not recomputed.
//
// The rows are returned as they are in the file: text only, with the number
// each one carries, plus the file's last line number so a row the echo did not
// cover can be placed relative to the end instead of being left blank.
func echoLines(output string) (rows []string, nums []int, total int) {
	const marker = " now ("
	i := strings.Index(output, marker)
	if i < 0 {
		return nil, nil, 0
	}
	// "<path> now (396 lines), around the change:\n"
	head := output[i:]
	if nl := strings.Index(head, "\n"); nl >= 0 {
		head = head[:nl]
	}
	if d := strings.Index(head, "("); d >= 0 {
		if sp := strings.Index(head[d:], " lines)"); sp >= 0 {
			fmt.Sscanf(head[d+1:d+sp], "%d", &total)
		}
	}
	nl := strings.Index(output[i:], "\n")
	if nl < 0 {
		return nil, nil, total
	}
	for _, line := range strings.Split(output[i+nl+1:], "\n") {
		if line == "" || line == "…" {
			continue
		}
		// "44:\t..." — a bare colon is not a numbered row
		k := strings.Index(line, ":")
		if k <= 0 {
			continue
		}
		n, err := strconv.Atoi(line[:k])
		if err != nil || n <= 0 {
			continue
		}
		rows = append(rows, line[k+1:])
		nums = append(nums, n)
	}
	return rows, nums, total
}

// numberEchoedRows maps each diff row to the line number it has in the file,
// using the numbered echo. The echo carries the changed lines ±3 and marks
// each with its number, so a row is placed by its own number, not by walking:
// a second hunk is right because its text is in the echo at its own line.
//
// Hunks in a patch do not always arrive in file order (a model may write the
// bottom one first), so the anchor is the last number THIS HUNK placed: a row
// matches the echo row with its text nearest to it. Starting from the previous
// hunk's number would number a bottom-first hunk relative to the hunk above it
// and land a whole region off. The first row of a hunk takes the first echo
// row with its text — the echo runs down the file, so that is its own region.
//
// A row the echo does not contain gets no number — except a "-" row, which has
// no line in the new file and takes the number of the "+" row that replaced it
// (or of the row after it), the same rule numberRows uses.
func numberEchoedRows(body, echoRows []string, echoNums []int, total int) []int {
	nums := make([]int, len(body))
	same := func(a, b string) bool {
		return strings.TrimRight(a, " \t") == strings.TrimRight(b, " \t")
	}
	lastNum := 0 // the number most recently placed in THIS hunk
	find := func(text string) int {
		if lastNum == 0 {
			// the first row of a hunk: the echo's own order is the file's
			for j, r := range echoRows {
				if same(r, text) {
					return j
				}
			}
			return -1
		}
		best, bestDist := -1, 0
		for j, r := range echoRows {
			if !same(r, text) {
				continue
			}
			d := echoNums[j] - lastNum
			if d < 0 {
				d = -d
			}
			// the nearest number wins; the first one on a tie
			if best < 0 || d < bestDist {
				best, bestDist = j, d
			}
			if d == 0 {
				break
			}
		}
		return best
	}
	for i, line := range body {
		switch {
		case strings.HasPrefix(line, "@@"):
			lastNum = 0 // a new hunk starts its own anchor
		case strings.HasPrefix(line, "-"):
			// a header has no line of its own; a deletion is resolved below
		case strings.HasPrefix(line, "+"):
			if j := find(strings.TrimPrefix(line, "+")); j >= 0 {
				nums[i] = echoNums[j]
				lastNum = echoNums[j]
			}
		default:
			if j := find(strings.TrimPrefix(line, " ")); j >= 0 {
				nums[i] = echoNums[j]
				lastNum = echoNums[j]
			}
		}
	}
	// A deletion has no line in the new file: it takes the number of the line
	// that replaced it, or the one after it; last comes the row before it.
	// The "+" row of its OWN hunk is the one that replaced it — the next
	// numbered row can be in another hunk, whose number comes from a different
	// region (a bottom-first patch would take the hunk above's number).
	for i, line := range body {
		if !strings.HasPrefix(line, "-") {
			continue
		}
		for j := i + 1; j < len(body); j++ {
			if strings.HasPrefix(body[j], "@@") {
				break // left this hunk
			}
			if nums[j] > 0 {
				nums[i] = nums[j]
				break
			}
		}
		if nums[i] == 0 {
			for j := i - 1; j >= 0; j-- {
				if strings.HasPrefix(body[j], "@@") {
					break // left this hunk the other way
				}
				if nums[j] > 0 {
					nums[i] = nums[j] + 1
					break
				}
			}
		}
	}
	_ = total
	return nums
}
