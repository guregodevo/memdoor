package gateway

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestByokBandThresholds(t *testing.T) {
	// The argument is OpenRouter's per-token price, as the API gives it.
	for _, tc := range []struct {
		perToken float64
		want     string
	}{
		{0, "free"},
		{0.04 / 1e6, "$"},
		{0.38 / 1e6, "$$"},
		{3 / 1e6, "$$$"},
	} {
		if got := byokBand(tc.perToken); got != tc.want {
			t.Errorf("byokBand(%g) = %s, want %s", tc.perToken, got, tc.want)
		}
	}
}

// Without an OpenRouter key the catalogue is not asked for — on a company's
// vendor key nothing may be (providers/vendor.go).
func TestCatalogueIsNotFetchedWithoutAKey(t *testing.T) {
	var c byokCatalog
	if _, err := c.models(""); err == nil || !strings.Contains(err.Error(), "no OpenRouter key") {
		t.Fatalf("empty key must not fetch: %v", err)
	}
}

type cannedReply string

func (c cannedReply) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(c))), Request: r}, nil
}

// The cache-write price says which Qwen models need a cache breakpoint
// (providers/prompt_cache.go).
func TestTheCatalogueKeepsTheCacheWritePrice(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = cannedReply(`{"data":[
		{"id":"qwen/a","supported_parameters":["tools"],"pricing":{"prompt":"0.000001","input_cache_write":"0.00000125"}},
		{"id":"qwen/b","supported_parameters":["tools"],"pricing":{"prompt":"0.000001"}}]}`)
	defer func() { http.DefaultTransport = old }()
	var c byokCatalog
	list, err := c.models("k")
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	if list[0].CacheWritePerM != 1.25 || list[1].CacheWritePerM != 0 {
		t.Fatalf("cache-write prices: %+v", list)
	}
}

// held is the catalogue in memory and never fetches: false before the first
// read, true while fresh, false once the TTL has passed — the cache-mode
// lookup (providers/prompt_cache.go) must not start a network call at the
// turn's start.
func TestTheCatalogueHeldNeverFetches(t *testing.T) {
	var c byokCatalog
	if _, ok := c.held(); ok {
		t.Fatal("nothing held before the first read")
	}
	c.list, c.at = []byokModel{{ID: "qwen/a"}}, time.Now()
	if list, ok := c.held(); !ok || len(list) != 1 {
		t.Fatalf("fresh catalogue must be held: %+v %v", list, ok)
	}
	c.at = time.Now().Add(-2 * byokCatalogTTL)
	if _, ok := c.held(); ok {
		t.Fatal("a stale catalogue is not a plain answer")
	}
}
