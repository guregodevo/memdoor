package queue

import (
	"fmt"
	"strconv"
	"strings"
)

// Lanes is every global lane, in the order their limits are read.
var Lanes = []Lane{LaneMain, LaneCron, LaneSubagent, LaneNested}

// LimitEnv names the variable that sets the lane's jobs at once:
// MEMDOOR_LANE_MAIN, MEMDOOR_LANE_CRON, MEMDOOR_LANE_SUBAGENT, MEMDOOR_LANE_NESTED.
func (l Lane) LimitEnv() string {
	return "MEMDOOR_LANE_" + strings.ToUpper(string(l))
}

// ParseLaneLimit reads a lane's jobs at once: a whole number above 0.
func ParseLaneLimit(lane Lane, value string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s=%q: want a whole number above 0", lane.LimitEnv(), value)
	}
	return n, nil
}

// ApplyLaneLimits sets each lane's jobs at once from its variable. An unset
// or empty variable keeps the lane's default. A value that is not a whole
// number above 0 is an error and no lane is changed.
func (qm *QueueManager) ApplyLaneLimits(getenv func(string) string) (map[Lane]int, error) {
	set := map[Lane]int{}
	for _, lane := range Lanes {
		value := getenv(lane.LimitEnv())
		if value == "" {
			continue
		}
		n, err := ParseLaneLimit(lane, value)
		if err != nil {
			return nil, err
		}
		set[lane] = n
	}
	for lane, n := range set {
		if err := qm.SetGlobalLaneMaxConcurrent(lane, n); err != nil {
			return nil, err
		}
	}
	return set, nil
}

// MaxConcurrent returns the lane's jobs at once, 0 for an unknown lane.
func (qm *QueueManager) MaxConcurrent(lane Lane) int {
	qm.mu.RLock()
	gl, ok := qm.globalLanes[lane]
	qm.mu.RUnlock()
	if !ok {
		return 0
	}
	gl.mu.Lock()
	defer gl.mu.Unlock()
	return gl.maxConcurrent
}
