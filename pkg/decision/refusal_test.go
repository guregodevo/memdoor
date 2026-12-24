package decision

import (
	"strings"
	"testing"
)

// A refusal carries the provider's own words: they say what to do.
func TestRefusalWhy(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"an error object", `{"error":{"message":"Free tier users do not have access to this model. Buy credit.","type":"forbidden"}}`, "HTTP 403: Free tier users do not have access to this model. Buy credit."},
		{"an error string", `{"error":"please check the model you provided"}`, "HTTP 403: please check the model you provided"},
		{"a message", `{"message":"invalid key"}`, "HTTP 403: invalid key"},
		{"plain text over two lines", "Forbidden\n  no access", "HTTP 403: Forbidden no access"},
		{"nothing", "", "HTTP 403"},
	} {
		if got := RefusalWhy(403, []byte(tc.raw)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	long := RefusalWhy(403, []byte(strings.Repeat("é", 400)))
	if len([]rune(long)) > refusalWhyMax+20 || !strings.HasSuffix(long, "…") || strings.ContainsRune(long, '\uFFFD') {
		t.Errorf("a long body is clipped on a rune boundary: %d runes", len([]rune(long)))
	}
}
