package ui

// rowWindow is the part of a list of n rows a picker draws when only maxRows
// fit: [start, end), with the selected row in the middle where it can be.
func rowWindow(index, n, maxRows int) (start, end int) {
	start = max(0, min(index-maxRows/2, n-maxRows))
	return start, min(start+maxRows, n)
}
