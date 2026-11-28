package providers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"memdoor/internal/testenv"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"memdoor/pkg/llm"
)

func resetSticky(t *testing.T, eps []Endpoint) {
	t.Helper()
	sticky.Lock()
	sticky.hosts, sticky.slugs, sticky.fetched = map[string]stickyEntry{}, map[string]map[string]string{}, map[string]time.Time{}
	sticky.Unlock()
	old := fetchEndpoints
	fetchEndpoints = func(string, string) ([]Endpoint, error) { return eps, nil }
	t.Cleanup(func() { fetchEndpoints = old })
}

// The host that answered is asked first on the next request, by its slug,
// with fallback left on; a person's own order is never replaced.
func TestTheServingHostIsAskedFirstNextTime(t *testing.T) {
	testenv.Logger(t)
	resetSticky(t, []Endpoint{{ProviderName: "AtlasCloud", Tag: "atlas-cloud/fp8"}, {ProviderName: "Together", Tag: "together"}})
	var sent []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Provider map[string]any `json:"provider"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		sent = append(sent, body.Provider)
		sse(w, `{"provider":"AtlasCloud","choices":[{"index":0,"delta":{"content":"OK"}}]}`,
			`{"provider":"AtlasCloud","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1}}`)
	}))
	defer srv.Close()
	c := &oaiClient{apiKey: "k", baseURL: srv.URL, httpClient: srv.Client(), model: "deepseek/deepseek-v4.1-flash",
		provider: map[string]any{"sort": "price", "data_collection": "deny"}, attribute: true}
	ask := func() {
		if _, err := c.Messages().New(context.Background(), llm.MessageNewParams{MaxTokens: 8,
			Messages: []llm.MessageParam{llm.NewUserMessage(llm.NewTextBlock("hi"))}}); err != nil {
			t.Fatal(err)
		}
	}
	ask()
	deadline := time.Now().Add(2 * time.Second)
	for stickyHost("deepseek/deepseek-v4.1-flash") == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	ask()
	if _, ok := sent[0]["order"]; ok {
		t.Fatalf("first request already had an order: %v", sent[0])
	}
	if got := sent[1]["order"]; !reflect.DeepEqual(got, []any{"atlas-cloud"}) || sent[1]["allow_fallbacks"] != true || sent[1]["sort"] != "price" {
		t.Fatalf("second request provider = %v, want order [atlas-cloud] with fallbacks and price sort", sent[1])
	}
	own := map[string]any{"order": []string{"together"}}
	if got := withStickyHost(own, "deepseek/deepseek-v4.1-flash"); !reflect.DeepEqual(got["order"], []string{"together"}) {
		t.Fatalf("a person's order was replaced: %v", got)
	}
}

func TestAnUnknownHostOrAnOldPinIsNotUsed(t *testing.T) {
	testenv.Logger(t)
	resetSticky(t, []Endpoint{{ProviderName: "AtlasCloud", Tag: "atlas-cloud/fp8"}})
	noteServedHost("k", "m/x", "NotListed")
	if h := stickyHost("m/x"); h != "" {
		t.Fatalf("a host the listing does not name was pinned: %q", h)
	}
	noteServedHost("k", "m/x", "AtlasCloud")
	sticky.Lock()
	e := sticky.hosts["m/x"]
	e.at = time.Now().Add(-stickyHostFor - time.Minute)
	sticky.hosts["m/x"] = e
	sticky.Unlock()
	if h := stickyHost("m/x"); h != "" {
		t.Fatalf("an expired pin was used: %q", h)
	}
}

// One fallback answering is not a move: under parallel load it would re-pin
// every conversation at once and throw away all their prompt caches. Two
// answers in a row from the same other host do move the pin. A host that
// answers its own request leaves a half-built move untouched.
func TestASingleFallbackDoesNotMoveThePin(t *testing.T) {
	testenv.Logger(t)
	resetSticky(t, []Endpoint{{ProviderName: "AtlasCloud", Tag: "atlas-cloud/fp8"}, {ProviderName: "Together", Tag: "together"}})
	noteServedHost("k", "m/x", "AtlasCloud")
	if h := stickyHost("m/x"); h != "atlas-cloud" {
		t.Fatalf("pin = %q, want atlas-cloud", h)
	}
	noteServedHost("k", "m/x", "Together")
	if h := stickyHost("m/x"); h != "atlas-cloud" {
		t.Fatalf("one fallback moved the pin to %q", h)
	}
	noteServedHost("k", "m/x", "AtlasCloud")
	noteServedHost("k", "m/x", "Together")
	if h := stickyHost("m/x"); h != "atlas-cloud" {
		t.Fatalf("two fallbacks apart from each other moved the pin to %q", h)
	}
	noteServedHost("k", "m/x", "Together")
	if h := stickyHost("m/x"); h != "together" {
		t.Fatalf("two fallbacks in a row did not move the pin: %q", h)
	}
}

// floorServer answers 404 "No endpoints found … quantization" to a request
// that carries the precision floor and a one-word reply to one that does
// not; it records the provider block of each request.
func floorServer(t *testing.T) (*httptest.Server, *[]map[string]any) {
	t.Helper()
	var seen []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Provider map[string]any `json:"provider"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		seen = append(seen, body.Provider)
		if _, floor := body.Provider["quantizations"]; floor {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"No endpoints found for the request with quantization: int8,fp8,fp16,bf16,fp32,unknown","code":404}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, ev := range []string{
			`{"choices":[{"index":0,"delta":{"role":"assistant","content":"ok"}}]}`,
			`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":1,"total_tokens":11}}`,
		} {
			_, _ = io.WriteString(w, "data: "+ev+"\n\n")
		}
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

func forgetFloorless(t *testing.T) {
	t.Helper()
	reset := func() {
		floorless.Lock()
		floorless.at = map[string]time.Time{}
		floorless.Unlock()
	}
	reset()
	t.Cleanup(reset)
}

func askOnce(t *testing.T, url, model string) error {
	t.Helper()
	re := RemoteEngine{Endpoint: url + "/api/v1/chat/completions", APIKey: "sk-mine", Byok: true}
	c := newDirectOpenRouterClient(context.Background(), &re, model)
	_, err := c.Messages().New(context.Background(), llm.MessageNewParams{
		MaxTokens: 16,
		Messages:  []llm.MessageParam{llm.NewUserMessage(llm.NewTextBlock("say ok"))},
	})
	return err
}

// Every host of Inkling 2 Mini is 4-bit: the floor refused it outright. The
// listing confirms it, the request goes once more without the floor, and the
// next request does not meet the refusal again (#422).
func TestAModelWithNoHostAtTheFloorIsServedAsItsHostsOfferIt(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	forgetFloorless(t)
	listings := 0
	old := fetchEndpoints
	fetchEndpoints = func(string, string) ([]Endpoint, error) {
		listings++
		return []Endpoint{{ProviderName: "Darkbloom", Tag: "darkbloom/nvfp4", Quantization: "nvfp4"}, {ProviderName: "PrimeIntellect", Tag: "primeintellect/fp4", Quantization: "fp4"}}, nil
	}
	t.Cleanup(func() { fetchEndpoints = old })
	srv, seen := floorServer(t)
	const model = "thinkingmachines/inkling-2-mini"

	if err := askOnce(t, srv.URL, model); err != nil {
		t.Fatalf("a model with only 4-bit hosts must answer: %v", err)
	}
	if len(*seen) != 2 {
		t.Fatalf("one refusal, then one request without the floor; got %d requests", len(*seen))
	}
	if _, floor := (*seen)[0]["quantizations"]; !floor {
		t.Error("the first request must carry the floor: the default does not change")
	}
	second := (*seen)[1]
	if _, floor := second["quantizations"]; floor {
		t.Error("the second request must leave the floor out")
	}
	if second["data_collection"] != "deny" || second["require_parameters"] != true {
		t.Errorf("only the floor is dropped, the rest of the policy stays: %v", second)
	}

	if err := askOnce(t, srv.URL, model); err != nil {
		t.Fatal(err)
	}
	if len(*seen) != 3 || listings != 1 {
		t.Errorf("the answer is remembered: the next request goes once and lists nothing; requests=%d listings=%d", len(*seen), listings)
	}
}

// A model with one host at the floor keeps it: the refusal stands.
func TestAModelWithAHostAtTheFloorKeepsIt(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	for name, eps := range map[string][]Endpoint{
		"one fp8 host":             {{ProviderName: "Relace", Quantization: "fp4"}, {ProviderName: "Baidu", Quantization: "fp8"}},
		"a host that does not say": {{ProviderName: "Relace", Quantization: "fp4"}, {ProviderName: "Alibaba", Quantization: "unknown"}},
		"an empty precision":       {{ProviderName: "Relace", Quantization: "fp4"}, {ProviderName: "River", Quantization: ""}},
		"an empty listing":         {},
	} {
		t.Run(name, func(t *testing.T) {
			forgetFloorless(t)
			old := fetchEndpoints
			fetchEndpoints = func(string, string) ([]Endpoint, error) { return eps, nil }
			t.Cleanup(func() { fetchEndpoints = old })
			srv, seen := floorServer(t)
			err := askOnce(t, srv.URL, "deepseek/deepseek-v4.1-flash")
			if err == nil {
				t.Fatal("the floor must hold: the refusal is the answer")
			}
			if len(*seen) != 1 {
				t.Errorf("no second request without the floor; got %d", len(*seen))
			}
			if servedBelowFloorOnly("deepseek/deepseek-v4.1-flash") {
				t.Error("nothing is remembered for a model that keeps the floor")
			}
		})
	}
}

// A listing that does not answer keeps the floor.
func TestAFailedListingKeepsTheFloor(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	forgetFloorless(t)
	old := fetchEndpoints
	fetchEndpoints = func(string, string) ([]Endpoint, error) { return nil, errors.New("the host listing did not answer") }
	t.Cleanup(func() { fetchEndpoints = old })
	srv, seen := floorServer(t)
	if err := askOnce(t, srv.URL, "thinkingmachines/inkling-2-mini"); err == nil {
		t.Fatal("with no listing the floor must hold")
	}
	if len(*seen) != 1 {
		t.Errorf("no second request; got %d", len(*seen))
	}
}
