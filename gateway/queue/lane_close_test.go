package queue

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A job enqueued after the session lane found its queue empty must be handed
// to a global lane. It used to be appended to a lane that still said active,
// so nothing ever drained it (gateway/queue/lanes.go, SessionLane.Dequeue).
func TestAJobEnqueuedAsTheLaneClosesIsNotLost(t *testing.T) {
	qm := NewQueueManager(func(ctx context.Context, job *AgentJob) error { return nil }, false)
	sl := qm.getOrCreateSessionLane("s")

	// A worker is draining the lane and has just found the queue empty: it
	// closes the lane (Dequeue sets active=false under its own lock).
	sl.mu.Lock()
	sl.active = true
	sl.mu.Unlock()
	if job := sl.Dequeue(); job != nil {
		t.Fatalf("the queue was not empty: %+v", job)
	}

	// The job arrives: the lane is closed, so it must be enqueued again.
	if err := qm.EnqueueJob(&AgentJob{SessionKey: "s", GlobalLane: LaneMain, Context: context.Background()}); err != nil {
		t.Fatal(err)
	}
	if qm.getGlobalLane(LaneMain).IsEmpty() {
		t.Fatal("the job sits in a session lane no global lane will drain — it is lost")
	}
}

// Many enqueuers at once: every job enqueued runs, and none is lost.
func TestEveryEnqueuedJobRunsOnceUnderContention(t *testing.T) {
	var ran atomic.Int64
	qm := NewQueueManager(func(ctx context.Context, job *AgentJob) error {
		ran.Add(1)
		return nil
	}, false)
	qm.Start()
	defer qm.Stop()

	const enqueuers, per = 8, 200
	var wg sync.WaitGroup
	for e := 0; e < enqueuers; e++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < per; i++ {
				_ = qm.EnqueueJob(&AgentJob{SessionKey: "s", GlobalLane: LaneMain, Context: context.Background()})
			}
		}()
	}
	wg.Wait()
	want := int64(enqueuers * per)
	deadline := time.Now().Add(5 * time.Second)
	for ran.Load() < want && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := ran.Load(); got != want {
		t.Fatalf("ran %d of %d jobs — %d lost", got, want, want-got)
	}
}
