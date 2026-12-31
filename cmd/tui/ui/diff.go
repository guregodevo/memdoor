package ui

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"memdoor/pkg/shell"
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

// echoedRow is one numbered line of an apply_patch result: "44:<text>".
var echoedRow = regexp.MustCompile(`^(\d+):(.*)$`)

// echoedFile heads one file's part of the result. The whole-file form is what
// results stored before 2026-09-30 carry.
var echoedFile = regexp.MustCompile(`^(.+) (?:now \(\d+ lines\), around the change|is now):$`)

// echoedLines is each file's lines as an apply_patch result shows them, by path
// and line number: the changed lines ±3, or the whole file in an older result.
func echoedLines(output string) map[string]map[int]string {
	files := map[string]map[int]string{}
	var cur map[int]string
	whole := false
	for _, line := range strings.Split(strings.TrimRight(output, "\n"), "\n") {
		if whole {
			cur[len(cur)+1] = line
			continue
		}
		if m := echoedFile.FindStringSubmatch(line); m != nil {
			key := echoKey(m[1])
			if files[key] == nil {
				files[key] = map[int]string{}
			}
			cur = files[key]
			whole = strings.HasSuffix(line, " is now:")
			continue
		}
		if m := echoedRow.FindStringSubmatch(line); m != nil && cur != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				cur[n] = m[2]
			}
		}
	}
	return files
}

// echoKey is a patch's path as the tool answers with it: without the quotes and
// stars a model puts round it, a Git Bash drive path in its Windows form.
func echoKey(path string) string {
	return shell.NativePath(strings.Trim(path, "`'\"* \t"))
}

// numberPatch gives each line of a patch its line number in the file the patch
// produced, 0 where the result does not place it. first is the first changed
// line of each updated file, so the call line and the rows cannot disagree.
func numberPatch(lines []string, output string) (nums []int, first map[string]int) {
	nums, first = make([]int, len(lines)), map[string]int{}
	files := echoedLines(output)
	path, op := "", ""
	for i := 0; i < len(lines); {
		if p, o := patchTarget(lines[i]); p != "" {
			path, op = p, o
		}
		if isPatchControl(lines[i]) || strings.HasPrefix(lines[i], "@@") {
			i++
			continue
		}
		end := i
		for end < len(lines) && !isPatchControl(lines[end]) && (op == "Add" || !strings.HasPrefix(lines[end], "@@")) {
			end++
		}
		if op == "Add" {
			// An added file is numbered by construction.
			for k := i; k < end; k++ {
				nums[k] = k - i + 1
			}
		} else {
			header := ""
			if i > 0 && strings.HasPrefix(lines[i-1], "@@") {
				header = strings.TrimSpace(strings.TrimPrefix(lines[i-1], "@@"))
			}
			// The patch's last newline and a gap before the next file are not rows.
			last := end
			for last > i && lines[last-1] == "" {
				last--
			}
			numberHunk(lines[i:last], header, files[echoKey(path)], nums[i:last])
			for k := i; k < end; k++ {
				changed := strings.HasPrefix(lines[k], "+") || strings.HasPrefix(lines[k], "-")
				if changed && nums[k] > 0 && (first[path] == 0 || nums[k] < first[path]) {
					first[path] = nums[k]
				}
			}
		}
		i = end
	}
	return nums, first
}

func isPatchControl(line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), "*** ")
}

// numberHunk places a hunk as a whole. Its context and "+" rows are consecutive
// in the new file, so one start line numbers them all: the start where the most
// rows agree with the echo. Matching row by row cannot tell one blank line or
// "return nil" from the next. Two starts that agree equally leave the hunk
// blank, unless its "@@" header names a line above one of them.
//
// A removed row has no line in the new file: it takes the number of the row
// that follows it.
func numberHunk(hunk []string, header string, echo map[int]string, nums []int) {
	at := map[string][]int{}
	for n, text := range echo {
		text = strings.TrimRight(text, " \t")
		at[text] = append(at[text], n)
	}
	var rows []string // the hunk as the new file has it
	for _, line := range hunk {
		if strings.HasPrefix(line, "-") {
			continue
		}
		if line != "" && (line[0] == '+' || line[0] == ' ') {
			line = line[1:]
		}
		rows = append(rows, strings.TrimRight(line, " \t"))
	}

	agree := map[int]int{} // start line -> rows the echo confirms
	for k, text := range rows {
		for _, n := range at[text] {
			if n-k > 0 {
				agree[n-k]++
			}
		}
	}
	// holds: the echo has row k there; known: it shows that line at all.
	holds := func(start, k int) (holds, known bool) {
		if k < 0 || k >= len(rows) {
			return false, false
		}
		text, known := echo[start+k]
		return known && strings.TrimRight(text, " \t") == rows[k], known
	}
	best, starts := 0, []int(nil)
	for start, yes := range agree {
		score := 2 * yes // agreeing rows, less the ones the echo contradicts
		for k := range rows {
			if _, known := holds(start, k); known {
				score--
			}
		}
		switch {
		case starts == nil || score > best:
			best, starts = score, []int{start}
		case score == best:
			starts = append(starts, start)
		}
	}
	if len(starts) == 0 {
		return
	}
	start := starts[0]
	if len(starts) > 1 {
		above := at[header]
		if header == "" || len(above) != 1 {
			return
		}
		start = 0
		for _, s := range starts {
			if s > above[0] && (start == 0 || s < start) {
				start = s
			}
		}
		if start == 0 {
			return
		}
	}

	// A row the echo does not show is numbered by position only when nothing
	// in the hunk contradicts the start.
	clean := true
	for k := range rows {
		if ok, known := holds(start, k); known && !ok {
			clean = false
		}
	}
	k := 0
	for i, line := range hunk {
		here, _ := holds(start, k)
		if strings.HasPrefix(line, "-") {
			before, _ := holds(start, k-1)
			if clean || here || before {
				nums[i] = start + k
			}
			continue
		}
		if clean || here {
			nums[i] = start + k
		}
		k++
	}
}

const (
	// diffLead is the columns before a diff row's text: the indent, the
	// gutter bar and a space. diffNumberedLead has the line number as well.
	diffLead         = 4
	diffNumberedLead = diffLead + 4
	// diffMinRoom keeps a row readable in a window narrower than its lead.
	diffMinRoom = 20
	// diffTab is a tab in a diff row. A terminal draws a tab to its next
	// stop, which no width can be measured from.
	diffTab = "    "
)

// diffRows is one line of a diff as the rows it takes in the window: wrapped
// at room columns, between words where it can. A line written whole and wider than the
// window is wrapped by the terminal, and what comes under it is drawn over
// the part that wrapped (live 2026-12-31: a table row of 230 columns in a
// refused patch, its end under the error's first line). room <= 0 is a width
// not known: the line is left whole.
func diffRows(line string, room int) []string {
	if room <= 0 {
		return []string{line}
	}
	line = strings.ReplaceAll(line, "\t", diffTab)
	room = max(room, diffMinRoom)
	if ansi.StringWidth(line) <= room {
		return []string{line}
	}
	return strings.Split(ansi.Wrap(line, room, ""), "\n")
}

// diffHead is a diff's header cut to one row of room columns.
func diffHead(text string, room int) string {
	if room <= 0 {
		return text
	}
	return ansi.Truncate(text, max(room, diffMinRoom), "…")
}

// renderDiff draws an apply_patch body with the line numbers the tool's result
// gives. Capped unless the frame is expanded (ctrl+o), and the cap is
// announced rather than silent.
func renderDiff(patch, output string, expand, failed bool, width int) string {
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
			lipgloss.NewStyle().Foreground(lipgloss.Color(colErr)).Bold(true).Render(diffHead(op+" "+path+" — not applied", width-diffLead)))
	} else {
		counts := ""
		if added > 0 || removed > 0 {
			counts = "  " + plus.Render(fmt.Sprintf("+%d", added)) + " " + minus.Render(fmt.Sprintf("−%d", removed))
		}
		room := width
		if width > 0 {
			room = max(width-diffLead-ansi.StringWidth(counts), 1)
		}
		b.WriteString("  " + frameConnector + " " + head.Render(diffHead(op+" "+path, room)) + counts)
	}

	// The body is everything but the `*** …` control lines, which the header
	// already said.
	var body []string
	var nums []int
	all, _ := numberPatch(lines, output)
	for i, line := range lines {
		if !isPatchControl(line) {
			body, nums = append(body, line), append(nums, all[i])
		}
	}
	// A leading or trailing empty row is a gutter bar with nothing beside it.
	for len(body) > 0 && strings.TrimSpace(body[0]) == "" {
		body, nums = body[1:], nums[1:]
	}
	for len(body) > 0 && strings.TrimSpace(body[len(body)-1]) == "" {
		body, nums = body[:len(body)-1], nums[:len(nums)-1]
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
		style := ctxLine
		switch {
		case strings.HasPrefix(line, "+"):
			style = addLine
		case strings.HasPrefix(line, "-"):
			style = delLine
		}
		for j, row := range diffRows(line, width-diffNumberedLead) {
			if j > 0 {
				num = "    "
			}
			b.WriteString("\n  " + gutter.Render("▏") + lineNo.Render(num) + " " + style.Render(row))
		}
	}

	if len(body) > shown {
		b.WriteString("\n  " + dim.Render(fmt.Sprintf("… +%d lines (ctrl+o)", len(body)-shown)))
	}
	return b.String()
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
func renderEditResult(out string, width int) string {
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
			b.WriteString("  " + head.Render(diffHead(line, width-len("  "))))
			continue
		}
		style := ctxLine
		switch {
		case strings.HasPrefix(line, "+"):
			style = addLine
		case strings.HasPrefix(line, "-"):
			style = delLine
		}
		for _, row := range diffRows(line, width-diffLead) {
			b.WriteString("\n  " + gutter.Render("▏") + style.Render(" "+row))
		}
	}
	return b.String()
}
