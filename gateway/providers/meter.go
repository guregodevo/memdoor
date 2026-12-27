package providers

import (
	"context"
	"sync"
	"time"

	"memdoor/gateway/logs"
	"memdoor/pkg/metering"
	sharedctx "memdoor/pkg/shared/context"
)

// Meter — thin adapter over pkg/metering's ledger (the billing-terms
// domain). Kept so existing callers keep their names; the canonical types
// live in pkg/metering.
type MeterEntry = metering.Entry

// RecordMeter appends one turn to the ledger. Metering must never break a
// turn that already succeeded, so failures are swallowed after a log line.
func RecordMeter(e MeterEntry) {
	if e.TS.IsZero() {
		e.TS = time.Now()
	}
	l, err := metering.NewJSONLLedger("")
	if err != nil {
		return
	}
	if err := l.Append(e); err != nil {
		logs.New("Meter").Warn("meter append failed: " + err.Error())
	}
	meterObservers.Range(func(_, fn any) bool {
		fn.(func(MeterEntry))(e)
		return true
	})
}

// meterObservers are told of every ledger row as it is written: a workflow
// run sums its steps' tokens from them while it runs (the run panel shows
// each step's tokens live, #94), with no read of the whole ledger.
var (
	meterObservers  sync.Map // int → func(MeterEntry)
	meterObserverMu sync.Mutex
	meterObserverN  int
)

// OnMeter calls fn with each ledger row written from now on, until the
// returned func is called. fn runs on the caller's goroutine: keep it short.
func OnMeter(fn func(MeterEntry)) func() {
	meterObserverMu.Lock()
	meterObserverN++
	key := meterObserverN
	meterObserverMu.Unlock()
	meterObservers.Store(key, fn)
	return func() { meterObservers.Delete(key) }
}

// ReadMeter returns all ledger entries, oldest first.
func ReadMeter() ([]MeterEntry, error) {
	l, err := metering.NewJSONLLedger("")
	if err != nil {
		return nil, err
	}
	return l.All()
}

// callInfo is one answered request as every wire reports it: the info the
// post-call log line prints, plus what the meter ledger keys a row by.
type callInfo struct {
	llmRespInfo
	// Engine is the address the call went to, as the ledger groups requests
	// by (memdoor meter's ENGINE column).
	Engine  string
	CostUSD float64
	GenID   string
	// Started is when the request went out; the ledger row's duration is
	// measured from here.
	Started time.Time
}

// noteCall writes the one post-call log line and the one ledger row for an
// answered request. Every wire — the OpenAI-shaped chat client, Anthropic's
// Messages API, the Responses API — calls it, so `memdoor meter`'s cache and
// token figures do not depend on which shape a provider speaks.
func noteCall(ctx context.Context, c callInfo) {
	logLLMResponse(c.llmRespInfo)
	RecordMeter(MeterEntry{
		TS:           time.Now(),
		Engine:       c.Engine,
		Model:        c.Model,
		InputTokens:  c.InputTokens,
		CachedTokens: c.CacheHitTokens,
		OutputTokens: c.OutputTokens,
		DurationMS:   time.Since(c.Started).Milliseconds(),
		User:         ctxString(ctx, sharedctx.ActorIDKey),
		Agent:        ctxString(ctx, sharedctx.AgentIDKey),
		Session:      ctxString(ctx, sharedctx.SessionIDKey),
		CostUSD:      c.CostUSD,
		GenID:        c.GenID,
	})
}

// cacheSplit normalizes a provider's cache counters for the log line and the
// ledger: hit is what it served from its prefix cache, miss what it billed
// uncached. reported is false when the provider published no cache figure at
// all — nothing is derived then, since nothing published is not a miss. A
// provider that reports the hit count alone (OpenAI's nested cached_tokens,
// the Responses API's input_tokens_details) gets the miss from the total, so
// the log never reads "hit/0".
func cacheSplit(total, hit, miss int64, reported bool) (int64, int64) {
	if !reported {
		return hit, miss
	}
	if miss == 0 && total > hit {
		miss = total - hit
	}
	return hit, miss
}
