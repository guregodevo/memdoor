package gateway

import "testing"

// A log query returns a bounded page, never the whole events table: unset,
// unparsable, or non-positive limits fall back to the default, and huge
// ones clamp to the ceiling.
func TestLogQueryLimitIsBounded(t *testing.T) {
	for raw, want := range map[string]int{
		"":         defaultLogQueryLimit,
		"abc":      defaultLogQueryLimit,
		"0":        defaultLogQueryLimit,
		"-5":       defaultLogQueryLimit,
		"20":       20,
		"99999999": maxLogQueryLimit,
	} {
		if got := logQueryLimit(raw, defaultLogQueryLimit); got != want {
			t.Errorf("logQueryLimit(%q) = %d, want %d", raw, got, want)
		}
	}
	for raw, want := range map[string]int{"": defaultLogErrorsLimit, "0": defaultLogErrorsLimit, "7": 7, "99999999": maxLogQueryLimit} {
		if got := logQueryLimit(raw, defaultLogErrorsLimit); got != want {
			t.Errorf("errors: logQueryLimit(%q) = %d, want %d", raw, got, want)
		}
	}
}
