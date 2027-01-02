package providers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"memdoor/internal/testenv"
	"memdoor/pkg/llm"
)

// a stand-in for a provider on the chat shape: it answers text, or what
// refuse writes when it returns true.
func chatProvider(t *testing.T, text string, calls *int32, refuse func(w http.ResponseWriter) bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		if refuse != nil && refuse(w) {
			return
		}
		sse(w, `{"choices":[{"index":0,"delta":{"content":"`+text+`"}}]}`, `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":1}}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// paused answers as gpudoor does for a box a higher bid paused.
func paused(retry string) func(http.ResponseWriter) bool {
	return func(w http.ResponseWriter) bool {
		w.Header().Set("Retry-After", retry)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"error":"box 7 is paused: a higher bid"}`))
		return true
	}
}

// twoProviders keeps a pool and an API in providers.json, the pool naming
// the API as its fallback when fallback is set, with no pause between
// retries and a clock the test moves.
func twoProviders(t *testing.T, pool, api *httptest.Server, fallback string) (now *time.Time) {
	t.Helper()
	testenv.Logger(t)
	testenv.SetHome(t, t.TempDir())
	t.Setenv(FallbackEnv, "")
	old := oaiRetryAfter
	oaiRetryAfter = []time.Duration{0, 0}
	at := time.Unix(1_800_000_000, 0)
	unavailableUntil.Lock()
	unavailableUntil.at, unavailableUntil.now = map[string]time.Time{}, func() time.Time { return at }
	unavailableUntil.Unlock()
	t.Cleanup(func() {
		oaiRetryAfter = old
		unavailableUntil.Lock()
		unavailableUntil.at, unavailableUntil.now = map[string]time.Time{}, time.Now
		unavailableUntil.Unlock()
	})
	for _, s := range []ProviderSpec{
		{ID: "pool", API: APIChat, Base: pool.URL + "/v1", Keyless: true, Fallback: fallback, Models: []Model{{ID: "DeepSeek-V4.1-Flash"}}},
		{ID: "api", API: APIChat, Base: api.URL + "/v1", Keyless: true, Models: []Model{{ID: "deepseek/deepseek-v4.1-flash"}}},
	} {
		if err := SaveProvider(s); err != nil {
			t.Fatal(err)
		}
	}
	return &at
}

func askPool(t *testing.T, notices *[]string) (string, error) {
	t.Helper()
	p, ok := FindProvider("pool")
	if !ok {
		t.Fatal("the pool is not a provider")
	}
	ctx := llm.WithNotice(context.Background(), func(s string) { *notices = append(*notices, s) })
	msg, err := p.Client(ctx, "DeepSeek-V4.1-Flash").Messages().New(ctx, llm.MessageNewParams{MaxTokens: 64,
		Messages: []llm.MessageParam{llm.NewUserMessage(llm.NewTextBlock("hi"))}})
	if err != nil || len(msg.Content) == 0 {
		return "", err
	}
	return msg.Content[0].Text, nil
}

// A PROVIDER THAT IS UNAVAILABLE FOR A WHILE SENDS THE CALL TO A SECOND ONE.
//
// The pool answers 503 with Retry-After 600, as gpudoor does for a paused
// box. The call is answered by the API at once and the switch is said. The
// next call inside the 600 s goes straight to the API: the pool is not
// asked. A call after it goes to the pool again, which answers.
func TestAnUnavailableProvidersCallGoesToItsFallback(t *testing.T) {
	var poolCalls, apiCalls int32
	up := false
	pool := chatProvider(t, "from the pool", &poolCalls, func(w http.ResponseWriter) bool { return !up && paused("600")(w) })
	api := chatProvider(t, "from the api", &apiCalls, nil)
	now := twoProviders(t, pool, api, "api:deepseek/deepseek-v4.1-flash")
	var notices []string

	start := time.Now()
	got, err := askPool(t, &notices)
	if err != nil || got != "from the api" || poolCalls != 1 || apiCalls != 1 {
		t.Fatalf("the first call: %q, %v; pool %d calls, api %d", got, err, poolCalls, apiCalls)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("the call waited %s for a provider that said 600 s", d)
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "unavailable for 10m0s") || !strings.Contains(notices[0], "box 7 is paused") || !strings.Contains(notices[0], "api:deepseek/deepseek-v4.1-flash") {
		t.Fatalf("the switch was said as %q", notices)
	}

	*now = now.Add(5 * time.Minute)
	if got, err := askPool(t, &notices); err != nil || got != "from the api" || poolCalls != 1 || apiCalls != 2 {
		t.Fatalf("inside the 600 s: %q, %v; pool %d calls, api %d", got, err, poolCalls, apiCalls)
	}
	if len(notices) != 1 {
		t.Fatalf("the switch was said again: %q", notices)
	}

	up = true
	*now = now.Add(6 * time.Minute)
	if got, err := askPool(t, &notices); err != nil || got != "from the pool" || poolCalls != 2 || apiCalls != 2 {
		t.Fatalf("after the 600 s: %q, %v; pool %d calls, api %d", got, err, poolCalls, apiCalls)
	}
}

// A short Retry-After is not slept on either when a second provider stands
// behind: gpudoor's 60 s for a pool with no live box, or 5 s.
func TestAFallbackIsTakenWhateverTheWait(t *testing.T) {
	var poolCalls, apiCalls int32
	pool := chatProvider(t, "from the pool", &poolCalls, paused("5"))
	api := chatProvider(t, "from the api", &apiCalls, nil)
	twoProviders(t, pool, api, "api:deepseek/deepseek-v4.1-flash")
	var notices []string
	if got, err := askPool(t, &notices); err != nil || got != "from the api" || poolCalls != 1 {
		t.Fatalf("%q, %v; pool %d calls", got, err, poolCalls)
	}
}

// WITH NO FALLBACK A LONG WAIT FAILS THE STEP AT ONCE, WITH THE REASON.
//
// It slept up to a minute twice, then failed with the status alone. A wait
// the call can afford (under 30 s) is slept on and asked again, as before.
func TestWithNoFallbackALongWaitFailsAtOnce(t *testing.T) {
	var poolCalls, apiCalls int32
	pool := chatProvider(t, "from the pool", &poolCalls, paused("600"))
	api := chatProvider(t, "from the api", &apiCalls, nil)
	twoProviders(t, pool, api, "")
	var notices []string
	start := time.Now()
	_, err := askPool(t, &notices)
	var u *UnavailableError
	if !errors.As(err, &u) || u.Retry != 10*time.Minute || !strings.Contains(err.Error(), "box 7 is paused") {
		t.Fatalf("the step failed with %v", err)
	}
	if poolCalls != 1 || apiCalls != 0 || time.Since(start) > 5*time.Second {
		t.Fatalf("pool %d calls, api %d, in %s", poolCalls, apiCalls, time.Since(start))
	}
}

func TestWithNoFallbackAShortWaitIsAskedAgain(t *testing.T) {
	var poolCalls, apiCalls int32
	pool := chatProvider(t, "from the pool", &poolCalls, func(w http.ResponseWriter) bool {
		return atomic.LoadInt32(&poolCalls) == 1 && paused("0")(w)
	})
	api := chatProvider(t, "from the api", &apiCalls, nil)
	twoProviders(t, pool, api, "")
	var notices []string
	if got, err := askPool(t, &notices); err != nil || got != "from the pool" || poolCalls != 2 || apiCalls != 0 {
		t.Fatalf("%q, %v; pool %d calls, api %d", got, err, poolCalls, apiCalls)
	}
}

// A refusal that is not "unavailable for a while" stays the first
// provider's answer: a bad request is not sent to the second to try.
func TestARefusalThatIsNotUnavailableIsNotSentOn(t *testing.T) {
	var poolCalls, apiCalls int32
	pool := chatProvider(t, "from the pool", &poolCalls, func(w http.ResponseWriter) bool {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"no such model"}}`))
		return true
	})
	api := chatProvider(t, "from the api", &apiCalls, nil)
	twoProviders(t, pool, api, "api:deepseek/deepseek-v4.1-flash")
	var notices []string
	if _, err := askPool(t, &notices); err == nil || !strings.Contains(err.Error(), "no such model") || apiCalls != 0 {
		t.Fatalf("%v; api %d calls", err, apiCalls)
	}
}

// The fallback is off unless it is named, names another provider, and that
// provider is connected; a key pasted again keeps it; the environment names
// it for a provider the environment gives.
func TestAFallbackIsOffUnlessItNamesAConnectedProvider(t *testing.T) {
	var n int32
	pool, api := chatProvider(t, "a", &n, nil), chatProvider(t, "b", &n, nil)
	for fallback, on := range map[string]bool{
		"api:deepseek/deepseek-v4.1-flash": true,
		"":                                 false,
		"pool:DeepSeek-V4.1-Flash":         false, // itself
		"nobody:some-model":                false, // not a provider
		"api":                              false, // no model named
	} {
		twoProviders(t, pool, api, fallback)
		p, _ := FindProvider("pool")
		if _, wrapped := p.Client(context.Background(), "DeepSeek-V4.1-Flash").(*fallbackClient); wrapped != on {
			t.Errorf("fallback %q: wrapped %v, want %v", fallback, wrapped, on)
		}
	}
	twoProviders(t, pool, api, "api:deepseek/deepseek-v4.1-flash")
	if err := SaveProvider(ProviderSpec{ID: "pool", API: APIChat, Base: pool.URL + "/v1", Keyless: true}); err != nil {
		t.Fatal(err)
	}
	if p, _ := FindProvider("pool"); p.Fallback != "api:deepseek/deepseek-v4.1-flash" {
		t.Errorf("connected again, the pool's fallback is %q", p.Fallback)
	}
}
