package gateway

// Plan mode, a turn that only read and proposed, was removed on 2026-12-31:
// every turn may write and run. A client that still asks for it is refused,
// since running its turn would change files it asked to have left alone. Any
// other permission_mode an older client sends is ignored.
const (
	removedPlanMode = "plan"
	planModeRemoved = "plan mode was removed: every turn may write and run. Send the message without permission_mode, or ask the agent in words to propose and change nothing."
)
