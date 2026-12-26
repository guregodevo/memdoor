package context

// ContextKey is a type for context keys used across the application
// This shared definition prevents type mismatches when passing values through context
type ContextKey string

const (
	// ActorIDKey is the context key for the authenticated actor ID
	ActorIDKey ContextKey = "actor_id"

	// AgentIDKey names the agent a turn runs as (the buddy's id or name), so
	// a metered turn can be attributed to who asked and who answered.
	AgentIDKey ContextKey = "agent_id"

	// SessionIDKey is the session a turn belongs to.
	SessionIDKey ContextKey = "turn_session_id"

	// TierKey is the rung of the agent's model ladder the turn runs on (an
	// int; 0 or absent = the cheap default). Read from the session's
	// "route_tier" metadata.
	TierKey ContextKey = "route_tier"

	// ModelKey (string) is a model the person pinned by id for the
	// conversation, off the agent's ladder, served exactly.
	ModelKey ContextKey = "route_model"

	// SortKey and OrderKey (strings) are the person's host preference for a
	// model pinned by id: a sort (price | throughput | latency | default) and
	// their own host order (providers/byok.go).
	SortKey  ContextKey = "route_sort"
	OrderKey ContextKey = "route_order"

	// EffortKey (string) is the turn's reasoning effort: low | medium | high,
	// sent as reasoning.effort to a model that takes it.
	EffortKey ContextKey = "route_effort"

	// EffortNamedKey (bool) records that the PERSON or the STEP named the
	// effort itself (ctrl+t, `thinking high` on a task's model line) rather
	// than the turn picking it for itself (the decision model's pick, or the
	// default). A local runtime is sent the named effort and nothing for a
	// picked one (providers/reasoning.go).
	EffortNamedKey ContextKey = "route_effort_named"

	// AttendedKey (bool): a window started the workflow run, so a person can
	// answer a step's question. Absent or false, the run is unattended and a
	// question gives up after five minutes.
	AttendedKey ContextKey = "run_attended"

	// WorkspaceIDKey is the context key for the authenticated user's workspace ID
	WorkspaceIDKey ContextKey = "workspace_id"

	// SandboxContextKey is the context key for the sandbox execution context
	SandboxContextKey ContextKey = "sandbox_context"

	// IsBuddyChatKey marks the request as a buddy-driven chat (vs.
	// a config-file agent). Used to pick the lean chat prompt mode.
	// Replaces the old BuddyProviderKey signal — provider/model are
	// no longer per-buddy, they're workspace-wide via byok, but we
	// still need a flag to distinguish buddy vs. config-agent runs.
	IsBuddyChatKey ContextKey = "is_buddy_chat"

	// BuddyLearningKey is the context key for the per-agent learning enabled flag
	BuddyLearningKey ContextKey = "buddy_learning_enabled"

	// BuddyToolsKey is the context key for the per-agent tool list
	BuddyToolsKey ContextKey = "buddy_tools"

	// BuddyTemperatureKey is the context key for the per-agent sampling
	// temperature. The buddy row stores it (pkg/domain.Buddy.Temperature);
	// the agent runtime reads it here to pass through to the LLM provider.
	// Zero means "use provider default", same as llm.ChatRequest.
	BuddyTemperatureKey ContextKey = "buddy_temperature"

	// PermissionModeKey carries the user's current interaction mode for the turn:
	// "default", "acceptEdits", or "plan" (Claude-style, cycled with Shift+Tab).
	// The agent runtime gates tool execution on it — plan mode is read-only, so
	// the single coding agent researches and calls exit_plan_mode instead of
	// mutating; acceptEdits/default allow edits. Empty means "default".
	PermissionModeKey ContextKey = "permission_mode"

	// WorkdirKey carries the client's working directory for the turn — the
	// directory the TUI was LAUNCHED from (Claude-CLI semantics: cd into your
	// project, run memdoor tui, the coder works on THAT project). The coder's
	// file/bash/locate/verify confinement roots here; empty falls back to
	// ~/memdoor-coder.
	WorkdirKey ContextKey = "workdir"

	// AskedByPeerKey marks a turn another gateway asked for through a peer
	// mention (@<peer>:<agent>, experimental 2026-10-24). The reply is posted
	// in the asker's thread, so a @name in it is the asker's to resolve: the
	// reply wakes nobody on this gateway.
	AskedByPeerKey ContextKey = "asked_by_peer"

	// FromPersonKey (bool) marks a turn whose message a person of this
	// gateway wrote. A workflow step, a scheduled check, a wake, an agent's
	// mention and a peer's ask do not carry it.
	FromPersonKey ContextKey = "from_person"

	// SuggestNextKey (bool) marks a turn asked for by a client that shows a
	// suggestion for the person's next message: a window, not a script.
	SuggestNextKey ContextKey = "suggest_next"
)
