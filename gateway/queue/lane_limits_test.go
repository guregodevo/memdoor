package queue

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func envOf(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestLaneLimitsDefaultWhenUnset(t *testing.T) {
	qm := NewQueueManager(nil, false)
	set, err := qm.ApplyLaneLimits(envOf(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(set) != 0 {
		t.Fatalf("set %v with no variable", set)
	}
	want := map[Lane]int{LaneMain: 4, LaneCron: 4, LaneSubagent: 8, LaneNested: 8}
	for lane, n := range want {
		if got := qm.MaxConcurrent(lane); got != n {
			t.Errorf("%s: %d at once, want %d", lane, got, n)
		}
	}
}

func TestLaneMainLimitFromEnv(t *testing.T) {
	qm := NewQueueManager(nil, false)
	if _, err := qm.ApplyLaneLimits(envOf(map[string]string{"MEMDOOR_LANE_MAIN": "128"})); err != nil {
		t.Fatal(err)
	}
	if got := qm.MaxConcurrent(LaneMain); got != 128 {
		t.Fatalf("main: %d at once, want 128", got)
	}
	if got := qm.MaxConcurrent(LaneCron); got != 4 {
		t.Fatalf("cron: %d at once, want 4", got)
	}
}

func TestLaneLimitRefusesWhatIsNotAWholeNumberAboveZero(t *testing.T) {
	for _, value := range []string{"0", "-3", "abc", "1.5", " ", "4x"} {
		qm := NewQueueManager(nil, false)
		_, err := qm.ApplyLaneLimits(envOf(map[string]string{"MEMDOOR_LANE_MAIN": value}))
		if err == nil {
			t.Errorf("MEMDOOR_LANE_MAIN=%q accepted", value)
			continue
		}
		if !strings.Contains(err.Error(), "MEMDOOR_LANE_MAIN") {
			t.Errorf("error does not name the variable: %v", err)
		}
	}
}

func TestLaneLimitsChangeNoLaneOnABadValue(t *testing.T) {
	qm := NewQueueManager(nil, false)
	_, err := qm.ApplyLaneLimits(envOf(map[string]string{"MEMDOOR_LANE_MAIN": "128", "MEMDOOR_LANE_NESTED": "none"}))
	if err == nil {
		t.Fatal("MEMDOOR_LANE_NESTED=none accepted")
	}
	if got := qm.MaxConcurrent(LaneMain); got != 4 {
		t.Fatalf("main: %d at once after a refused start, want 4", got)
	}
}

// peakInFlight enqueues jobs on LaneMain, one session each, and returns the
// most that ran at once. Each job holds its slot until hold returns.
func peakInFlight(t *testing.T, vars map[string]string, jobs int, hold func(inFlight int) bool) int {
	t.Helper()
	var (
		mu      sync.Mutex
		running int
		peak    int
		done    sync.WaitGroup
	)
	release := make(chan struct{})
	var once sync.Once
	executor := func(ctx context.Context, job *AgentJob) error {
		defer done.Done()
		mu.Lock()
		running++
		if running > peak {
			peak = running
		}
		full := hold(running)
		mu.Unlock()
		if full {
			once.Do(func() { close(release) })
		}
		<-release
		mu.Lock()
		running--
		mu.Unlock()
		return nil
	}
	qm := NewQueueManager(executor, false)
	if _, err := qm.ApplyLaneLimits(envOf(vars)); err != nil {
		t.Fatal(err)
	}
	qm.Start()
	defer qm.Stop()
	done.Add(jobs)
	for i := 0; i < jobs; i++ {
		if err := qm.EnqueueJob(&AgentJob{
			SessionKey:  fmt.Sprintf("session-%d", i),
			GlobalLane:  LaneMain,
			EnqueueTime: time.Now(),
			Context:     context.Background(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	time.AfterFunc(2*time.Second, func() { once.Do(func() { close(release) }) })
	done.Wait()
	mu.Lock()
	defer mu.Unlock()
	return peak
}

func TestLaneMainRunsTheSetNumberOfJobsAtOnce(t *testing.T) {
	const n = 150
	start := time.Now()
	peak := peakInFlight(t, map[string]string{"MEMDOOR_LANE_MAIN": fmt.Sprint(n)}, n, func(inFlight int) bool { return inFlight == n })
	if peak != n {
		t.Fatalf("%d jobs ran at once, want %d", peak, n)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("%d jobs took %s to be in flight together", n, took)
	}
}

func TestLaneMainRunsFourAtOnceByDefault(t *testing.T) {
	peak := peakInFlight(t, nil, 12, func(int) bool { return false })
	if peak != 4 {
		t.Fatalf("%d jobs ran at once, want 4", peak)
	}
}
