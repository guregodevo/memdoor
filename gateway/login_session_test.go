package gateway

import "testing"

// `id -un` prints the uid itself, and exits 0, when the lookup fails.
func TestAUidWithoutANameIsALostSession(t *testing.T) {
	for _, c := range []struct {
		out  string
		lost bool
	}{{"501\n", true}, {"ana\n", false}, {"502\n", false}, {"", false}} {
		if got := uidHasNoName(c.out, 501); got != c.lost {
			t.Errorf("uidHasNoName(%q) = %v, want %v", c.out, got, c.lost)
		}
	}
}
