package ui

// CursorRow is not asked on Windows: the window learns where its block is
// when the block first reaches the terminal's last row (screen_rows.go).
func CursorRow() (row int, ok bool) { return 0, false }
