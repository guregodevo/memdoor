package gateway

import (
	"context"
	"testing"
)

// A stopping gateway interrupts the turns and runs in flight instead of
// waiting for them (#224).
func TestCancelAllWorkInterruptsTurnsAndRuns(t *testing.T) {
	s := &Server{}
	turn, cancelTurn := context.WithCancel(context.Background())
	s.registerRunCancel("w:c", cancelTurn)
	runCtx, cancelRun := context.WithCancel(context.Background())
	s.workflows().runs["r1"] = &workflowRun{state: "running", cancel: cancelRun}
	s.workflows().runs["r2"] = &workflowRun{state: "done", cancel: func() { t.Error("a finished run was cancelled") }}

	if n := s.cancelAllWork(); n != 2 {
		t.Fatalf("cancelled %d, want 2", n)
	}
	if turn.Err() == nil || runCtx.Err() == nil {
		t.Fatal("work in flight was not interrupted")
	}
}

// What the install warns about is what a stop interrupts. A workflow's own
// step is part of its run, and a run waiting at a gate is not in flight.
func TestWorkInFlightCountsTurnsAndRunsOnce(t *testing.T) {
	s := &Server{}
	if turns, runs := s.workInFlight(); turns != 0 || runs != 0 {
		t.Fatalf("idle gateway: %d turns, %d runs", turns, runs)
	}
	for _, key := range []string{"w:c", "w:d", workflowSessionPrefix + "release:2026-12-25:build"} {
		s.registerRunCancel(key, func() {})
	}
	for _, state := range []string{"running", "stopping", "waiting", "done", "failed", "stopped"} {
		s.workflows().runs[state] = &workflowRun{state: state}
	}
	if turns, runs := s.workInFlight(); turns != 2 || runs != 2 {
		t.Fatalf("got %d turns and %d runs, want 2 and 2", turns, runs)
	}
	s.clearRunCancel("w:c")
	if turns, _ := s.workInFlight(); turns != 1 {
		t.Fatalf("a finished turn is still counted: %d", turns)
	}
}
