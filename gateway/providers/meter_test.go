package providers

import (
	"context"
	"memdoor/internal/testenv"
	sharedctx "memdoor/pkg/shared/context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMeterSkipsTrailingGarbage(t *testing.T) {
	testenv.Logger(t)
	home := t.TempDir()
	testenv.SetHome(t, home)
	RecordMeter(MeterEntry{TS: time.Now(), Engine: "e1", InputTokens: 1, OutputTokens: 2})
	p := filepath.Join(home, ".memdoor", "meter.jsonl")
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"ts":"broken`)
	f.Close()
	entries, err := ReadMeter()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("half-written trailing line must not hide history: got %d entries", len(entries))
	}
}

// cacheSplit gives the miss from the total when a provider publishes the
// hit count alone (OpenAI's nested cached_tokens), and derives nothing when
// it publishes no cache figure at all: nothing published is not a miss.
func TestCacheSplitDerivesTheMissFromTheTotal(t *testing.T) {
	hit, miss := cacheSplit(1000, 800, 0, true)
	if hit != 800 || miss != 200 {
		t.Fatalf("hit/miss = %d/%d, want 800/200", hit, miss)
	}
	if hit, miss := cacheSplit(1000, 0, 0, false); hit != 0 || miss != 0 {
		t.Fatalf("no reported figure must derive nothing: %d/%d", hit, miss)
	}
	if hit, miss := cacheSplit(1000, 0, 0, true); hit != 0 || miss != 1000 {
		t.Fatalf("a reported total miss: %d/%d", hit, miss)
	}
	if hit, miss := cacheSplit(1000, 700, 150, true); hit != 700 || miss != 150 {
		t.Fatalf("a provider that reports both is left alone: %d/%d", hit, miss)
	}
}

// noteCall is the one writer every wire reports an answered request through:
// the post-call log line and the ledger row in the same breath, with the
// turn's actor, agent and session read off the context.
func TestNoteCallWritesTheLedgerRow(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	testenv.Logger(t)
	started := time.Now().Add(-250 * time.Millisecond)
	ctx := context.Background()
	ctx = context.WithValue(ctx, sharedctx.ActorIDKey, "human:p")
	ctx = context.WithValue(ctx, sharedctx.AgentIDKey, "coder")
	ctx = context.WithValue(ctx, sharedctx.SessionIDKey, "s-1")
	noteCall(ctx, callInfo{
		llmRespInfo: llmRespInfo{
			Caller: "agent", Agent: "coder", Model: "claude-sonnet-5",
			InputTokens: 1200, OutputTokens: 40, TotalTokens: 1240,
			CacheHitTokens: 900, CacheMissTokens: 300,
		},
		Engine: "https://api.anthropic.com", CostUSD: 0.01, GenID: "msg_1", Started: started,
	})
	entries, err := ReadMeter()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("one ledger row, got %d", len(entries))
	}
	e := entries[0]
	if e.Model != "claude-sonnet-5" || e.InputTokens != 1200 || e.CachedTokens != 900 || e.OutputTokens != 40 ||
		e.Engine != "https://api.anthropic.com" || e.User != "human:p" || e.Agent != "coder" || e.Session != "s-1" ||
		e.GenID != "msg_1" || e.CostUSD != 0.01 || e.DurationMS < 200 {
		t.Fatalf("ledger row: %+v", e)
	}
}
