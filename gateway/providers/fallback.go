package providers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"memdoor/pkg/attribution"
	"memdoor/pkg/llm"
)

// A PROVIDER THAT IS UNAVAILABLE FOR A WHILE SENDS THE CALL TO A SECOND ONE
// (2027-01-02, #580).
//
// A provider that serves a model from interruptible GPU boxes is paused with
// no notice, many times a day. gpudoor answers a call no box can take with
// 503, Retry-After and the reason: 60 s with no live box, the model's reload
// time (600 s) when a higher bid paused its box. Memdoor asked the same
// provider again twice, slept up to a minute each time, and failed the step.
//
// A provider may now name a second one (`"fallback": "provider:model"` in
// providers.json, or MEMDOOR_FALLBACK for the one the environment gives).
// On a 503 that names a Retry-After, before any reply has begun, the call
// goes to the second at once. The first is not asked again until its
// Retry-After has passed; the next call after that tries it, so work comes
// back by itself. The switch is said in the conversation: the two can
// differ, a pool on a 2-bit build where the API serves full precision.
//
// It is off unless a fallback is named: the prompt then leaves the first
// provider for the second.
//
// With no fallback, a Retry-After past maxWaitForProvider fails the step at
// once with the provider's reason, where it slept first.

// FallbackEnv names the second provider of the one the environment gives, as
// "provider:model".
const FallbackEnv = "MEMDOOR_FALLBACK"

// maxWaitForProvider is the longest Retry-After a call sleeps for.
const maxWaitForProvider = 30 * time.Second

// UnavailableError is a provider saying it cannot answer for a while.
type UnavailableError struct {
	Host   string
	Retry  time.Duration
	Reason string
}

func (e *UnavailableError) Error() string {
	why := ""
	if e.Reason != "" {
		why = ": " + e.Reason
	}
	return fmt.Sprintf("%s is unavailable for %s%s", e.Host, e.Retry.Round(time.Second), why)
}

type failFastKey struct{}

// failFast marks a call whose provider has a second one behind it: its 503
// is not slept on.
func failFast(ctx context.Context) context.Context {
	return context.WithValue(ctx, failFastKey{}, true)
}

// retryAfterExact is the Retry-After a refusal names, not capped; false
// when it names none.
func retryAfterExact(h http.Header) (time.Duration, bool) {
	v := strings.TrimSpace(h.Get("Retry-After"))
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.ParseFloat(v, 64); err == nil && secs >= 0 {
		return time.Duration(secs * float64(time.Second)), true
	}
	if at, err := http.ParseTime(v); err == nil {
		return max(0, time.Until(at)), true
	}
	return 0, false
}

// unavailableFor reads a 503 that names a Retry-After as the provider being
// unavailable, when the call is not to sleep on it: it has a second
// provider, or the wait is past maxWaitForProvider. body is the answer's
// body when it was read already, nil to read it here.
func unavailableFor(ctx context.Context, baseURL string, resp *http.Response, body []byte) (*UnavailableError, bool) {
	if resp.StatusCode != http.StatusServiceUnavailable {
		return nil, false
	}
	retry, named := retryAfterExact(resp.Header)
	if !named {
		return nil, false
	}
	if fast, _ := ctx.Value(failFastKey{}).(bool); !fast && retry <= maxWaitForProvider {
		return nil, false
	}
	if body == nil {
		body, _ = io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	}
	host := strings.TrimPrefix(attribution.Host(baseURL), "api.")
	if host == "" {
		host = "the model's provider"
	}
	return &UnavailableError{Host: host, Retry: retry, Reason: shortReason(refusalMessage(body))}, true
}

// unavailableUntil is when each provider with a fallback may be asked again.
var unavailableUntil = struct {
	sync.Mutex
	at  map[string]time.Time
	now func() time.Time
}{at: map[string]time.Time{}, now: time.Now}

// fallbackClient asks first, and second while first is unavailable.
type fallbackClient struct {
	id     string // the first provider's id
	first  LLMClient
	second func(ctx context.Context) LLMClient
	label  string // the second, as the person named it
}

func (c *fallbackClient) Messages() MessageService { return c }

func (c *fallbackClient) New(ctx context.Context, params llm.MessageNewParams) (*llm.Message, error) {
	unavailableUntil.Lock()
	until, away := unavailableUntil.at[c.id]
	now := unavailableUntil.now()
	if away && !now.Before(until) {
		delete(unavailableUntil.at, c.id)
		away = false
	}
	unavailableUntil.Unlock()
	if away {
		return c.second(ctx).Messages().New(ctx, params)
	}
	msg, err := c.first.Messages().New(failFast(ctx), params)
	var u *UnavailableError
	if err == nil || !errors.As(err, &u) {
		return msg, err
	}
	unavailableUntil.Lock()
	unavailableUntil.at[c.id] = unavailableUntil.now().Add(u.Retry)
	unavailableUntil.Unlock()
	llm.Notify(ctx, fmt.Sprintf("%s — answering on %s until then.", capitalise(u.Error()), c.label))
	return c.second(ctx).Messages().New(ctx, params)
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// withFallback wraps a provider's client with the second provider it names.
// The client as it is when it names none, names itself, or names a provider
// that is not connected.
func withFallback(p Provider, c LLMClient) LLMClient {
	want, model := SplitPin(p.Fallback)
	if want == "" || model == "" || want == p.ID {
		return c
	}
	if second, ok := FindProvider(want); !ok || !second.Connected() {
		return c
	}
	return &fallbackClient{id: p.ID, first: c, label: p.Fallback, second: func(ctx context.Context) LLMClient {
		second, _ := FindProvider(want)
		second.Fallback = "" // one fallback, not a chain
		return second.Client(ctx, model)
	}}
}
