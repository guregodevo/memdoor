package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// WHICH CALL A CLICK IS ON. The window is not a screen: it is a block drawn
// under lines already printed to the terminal's scrollback, so a click's row
// means nothing until the block's own top row is known. screenRows follows it
// the way the terminal moves it: printed lines push the block down, a block
// that would pass the last row scrolls the terminal, and a block that shrinks
// keeps its top. The row the window starts on is asked of the terminal at
// launch (CursorRow). Where nothing answered, and after a resize, the top is
// not known until the block next reaches the last row; a click before that
// expands nothing.

// rowOwner is whose line a printed row is: a page and one of its messages;
// msg is noOwner for a row that opens nothing.
type rowOwner struct{ page, msg int }

const noOwner = -1

// printedRowsKept is how many printed rows stay clickable: more than any
// terminal shows.
const printedRowsKept = 400

type screenRows struct {
	width, height int
	top           int  // the block's first row
	known         bool // the block has reached the last row since the last resize
	viewHeight    int  // the block as last drawn
	// The transcript inside the block: the rows it is drawn on start at
	// liveRow of the block, and its first line shown is liveOffset.
	liveRow, liveRows, liveOffset int
	printed                       []rowOwner // newest last
}

func (s *screenRows) resize(width, height int) {
	if s == nil || (s.width == width && s.height == height) {
		return
	}
	if s.width == 0 && s.height == 0 {
		// The first size: the window has drawn nothing yet, and the row it
		// starts on stands.
		s.width, s.height = width, height
		return
	}
	// The terminal reflows what it holds: nothing above is where it was.
	s.width, s.height, s.top, s.known, s.printed = width, height, 0, false, nil
}

// settle moves the block up when it would pass the last row.
func (s *screenRows) settle() {
	if s.height > 0 && s.top+s.viewHeight >= s.height {
		s.top, s.known = max(s.height-s.viewHeight, 0), true
	}
}

// print records lines handed to the scrollback: text as tea.Println takes it,
// and the owner of each of its lines (nil when none has one).
func (s *screenRows) print(page int, text string, owners []int) {
	if s == nil {
		return
	}
	for i, line := range strings.Split(text, "\n") {
		owner := rowOwner{page, noOwner}
		if i < len(owners) {
			owner.msg = owners[i]
		}
		rows := 1
		if w := ansi.StringWidth(line); s.width > 0 && w > s.width {
			rows = (w + s.width - 1) / s.width
		}
		for ; rows > 0; rows-- {
			s.printed = append(s.printed, owner)
			s.top++
		}
	}
	if n := len(s.printed) - printedRowsKept; n > 0 {
		s.printed = s.printed[n:]
	}
	s.settle()
}

// drew records the block as drawn.
func (s *screenRows) drew(viewHeight int) {
	if s == nil {
		return
	}
	s.viewHeight = viewHeight
	s.settle()
}

// showsLive records where the transcript sits in the block.
func (s *screenRows) showsLive(row, rows, offset int) {
	if s == nil {
		return
	}
	s.liveRow, s.liveRows, s.liveOffset = row, rows, offset
}

// at resolves a screen row: a line of the live transcript, or a printed row's
// owner. ok is false for a row that is neither, or while the top is unknown.
func (s *screenRows) at(row int) (liveLine int, printed rowOwner, live, ok bool) {
	if s == nil || !s.known {
		return 0, rowOwner{}, false, false
	}
	if in := row - s.top; in >= 0 {
		if in -= s.liveRow; in >= 0 && in < s.liveRows {
			return s.liveOffset + in, rowOwner{}, true, true
		}
		return 0, rowOwner{}, false, false
	}
	if i := len(s.printed) - (s.top - row); i >= 0 {
		return 0, s.printed[i], false, s.printed[i].msg != noOwner
	}
	return 0, rowOwner{}, false, false
}
