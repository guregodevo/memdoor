package ui

import (
	"memdoor/pkg/workflow"
	"os"
	"strings"
	"time"

	"memdoor/tools"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Model represents the TUI state
type Model struct {
	gatewayAddr   string
	token         string            // bearer token for the /ws handshake (empty = rely on loopback)
	ws            *WebSocketAdapter // Now using common client via adapter
	connected     bool
	everConnected bool   // distinguishes first connect from a RECONNECT after a drop
	refused       string // the gateway's reason for closing this window's socket; final
	sessionKey    string
	// The conversation lives in a workspace's channel. poster posts the
	// user's turn through POST /api/messages ("@agent …"), so the run loads
	// the agent's tools; the websocket only receives the run's streamed
	// events. Injected by cmd/cli (which owns the authed HTTP client). A nil
	// poster falls back to the raw ws chat (tests).
	workspace string
	channelID string
	poster    func(agent, workspace, text string) error
	fs        FS // what the window reads of the project; nil = this machine (sessiondir.go)
	// Network-effect ops (injected by cmd/cli, which owns the authed client).
	// Model ops (injected by cmd/cli).
	statusOp           func() Status                                       // footer status: where you are, what is thinking, what it costs
	turnEndedOp        func()                                              // told when a turn has ended, at the next status tick
	offerConnect       bool                                                // open /connect at the first status read with no model (PageConfig.OfferConnect)
	turnSinceTick      bool                                                // a turn started since the last status tick
	updateSaid         string                                              // the update notice already said in the conversation, once per version
	heldPrompt         string                                              // a prompt Enter refused behind the brain gate, back in the box once it lifts
	usage              func() (string, error)                              // /usage — what this workspace has used
	agents             func() (string, error)                              // /agents — the gateway's agents, fetched with the person's token
	remote             func(arg string) (string, error)                    // /remote — this conversation on another device
	share              func(arg string) (string, error)                    // /share, /unshare — a read-only link to this conversation
	history            PromptHistory                                       // the prompts sent from each directory (prompt_history.go)
	recalled           []string                                            // this directory's prompts, read when Up starts recalling
	recallAt           int                                                 // the recalled prompt in the box; notRecalling while typing
	recallDraft        string                                              // what was being typed when recalling started: Down returns to it
	fresh              func(agent string) error                            // /fresh, /clear — wipe the agent's memory of this conversation
	rewind             func(agent string, turns int) (RewoundFiles, error) // /rewind — drop the agent's last turns of this conversation
	conversations      func() ([]Conversation, error)                      // /resume — this project's other conversations
	conversation       func(arg string) (Conversation, error)              // /resume <n or id>
	compact            func(agent, focus string) (string, error)           // /compact [focus] — summarize the conversation now
	handoff            func(agent string) (string, error)                  // /handoff [request] — summarize, then start over from it
	sideAnswer         func(agent, question string) (string, error)        // /btw <question> — answered beside the turn, nothing saved
	searchOp           func(query string) (string, error)                  // /search <query> — past sessions (the session archive)
	route              func(arg string) (string, error)                    // /model — the ladder, a pin, or auto
	modelCatalog       func(q, provider string) ([]CatalogModel, error)    // /model-search — the catalogue (route_picker.go)
	modelProviders     func() ([]ProviderSummary, error)                   // a bare /model-search: providers and counts
	modelHosts         func(id string) ([]ModelHost, error)                // a model's hosts, to prefer or reorder
	modelLadder        func() ([]LadderChoice, error)                      // a bare /model: the ladder, as picker rows
	pinModel           func(id, sortBy, order string) (string, error)      // pin a model with the picker's preference
	effortOp           func(level string) (string, error)                  // ctrl+t: set the reasoning effort
	modeOp             func(mode string) (string, error)                   // Shift+Tab: flip the mode, auto | team
	routePicker        *routePicker                                        // the model / hosts picker, when open
	mcp                MCPOps                                              // /mcp — the person's MCP servers (mcp_panel.go)
	workflow           WorkflowOps                                         // /workflow — DAG runs on mario (workflow_panel.go)
	workflowPanel      *workflowPanelState                                 // the /workflow panel, when open
	workflowRunning    string                                              // this window's run while it runs or waits: Esc stops it
	workflowLast       map[string]WorkflowRun                              // the last state drawn per run; the clock redraws from it
	mcpPanel           *mcpPanelState                                      // the /mcp panel, when open
	filesPanel         *filesPanelState                                    // the /files panel (ctrl+f), when open
	turnGraph          *turnGraphState                                     // the turn as a DAG (ctrl+g, /graph), when open
	mcpPrompts         map[string]MCPPrompt                                // the servers' prompts, by /server:prompt
	mcpSeen            map[string]bool                                     // every MCP server name the panel has reported
	updateOp           func() (string, error)                              // /update — install the published build (update.go)
	resumeInto         string                                              // /resume chose this conversation: the window closes and reopens on it (resume.go)
	restartAfterUpdate bool                                                // the new binary is in place: re-exec into this conversation
	updating           bool                                                // /update is installing: the gateway it stops is restarting, not lost
	status             Status                                              // last status, rendered in the footer
	title              string                                              // what this conversation is about — the first thing you asked
	pickerStart        *int                                                // first model-picker option currently drawn
	newBelow           int                                                 // messages that arrived while scrolled up (jump-bar counter)
	// lastCounted is how many messages had been counted into newBelow, so a
	// streamed reply arriving in many chunks counts once per MESSAGE.
	// blocks memoises each message's rendered form so streaming does not
	// re-render the whole transcript per token. See render_cache.go.
	blocks blockCache
	// printedThrough is how many leading messages have been flushed to real
	// terminal scrollback (scrollback.go). Everything below it is frozen: the
	// viewport renders only messages[printedThrough:].
	printedThrough int
	lastCounted    int
	messages       []Message
	input          textarea.Model
	viewport       viewport.Model
	width          int
	height         int
	contextTokens  int
	// turnOutputTokens is what the model has written this turn: the sum of
	// its finished calls, each the provider's own count (the gateway's
	// "tokens" event). A call in progress adds nothing until it ends.
	turnOutputTokens int
	contextLimit     int
	contextParts     contextParts // /context: what the window holds
	contextPercent   float64
	ready            bool
	err              error
	program          *tea.Program
	// thinkSplit routes streamed <think> content to the thinking block rather
	// than the answer, tracking markers across chunk boundaries.
	thinkSplit thinkStreamSplitter
	// jsonFilter hides a tool call written as bare JSON while it streams; the
	// gateway parses it into a real frame, so showing the raw object too is
	// duplication the reader has to scroll past.
	jsonFilter jsonCallFilter
	// pendingCall names the tool whose call is currently being written but not
	// yet complete — the reason the transcript has stopped moving. Empty when
	// nothing is held; pendingCallUnnamed when a call is being written and its
	// name has not arrived yet.
	pendingCall string
	// pendingCallBytes is how much of that call has arrived so far. It grows
	// while the model works, which is what tells a streaming call from a stuck
	// one — the static label read identically for both ("it keeps saying
	// writing a bash tool call", 2026-08-31).
	pendingCallBytes  int
	isThinking        bool                         // Track if assistant is currently thinking
	turnRunning       bool                         // a turn was sent and has not ended (run complete, failure, esc)
	roundClosed       bool                         // the last round's text is complete; the next stream starts a paragraph
	interrupted       bool                         // Esc pressed: drop the in-flight run's remaining events
	queued            []string                     // turns typed while the agent was busy; sent batched when it's free (Claude-CLI style)
	thinkingStartTime time.Time                    // When thinking started
	lastEventAt       time.Time                    // Last run event received; drives the spinner watchdog (never hang forever)
	activeTools       map[string]time.Time         // Tool name -> start time (for running tools)
	activeToolInputs  map[string]string            // Tool name -> the running call's input: what the spinner says it works on (activity.go)
	activeSubagents   map[string]string            // Session ID -> task description
	subagentWork      map[string]subagentWorkState // Session ID -> what a SPAWNED run is doing (mirrored; see subagentWorkState)
	subagentTrail     map[string]*spawnTrail       // Session ID -> everything a spawned run has done, drawn under its Spawn frame
	compacting        bool                         // agent is trimming/summarizing its context window
	compactedTokens   [2]int                       // [before, after] from the last compaction
	activityStartTime time.Time                    // When current activity started (for duration)
	todos             []TodoItem                   // Current todo list
	slashCommands     []string                     // Available slash commands
	showAutocomplete  bool                         // Show autocomplete dropdown
	showFileMentions  bool                         // @file picker open (mentions.go)
	fileMatches       []string                     // files matching the @query
	fileIndex         int                          // highlighted row of the @file picker
	fileList          []string                     // files under the working directory, for @mentions
	fileListAt        time.Time                    // when fileList was read
	mentionStart      int                          // where the @ being completed sits in the input
	expandTools       bool                         // ctrl+o: show tool frames untruncated
	suggested         string                       // the next message the gateway suggests after the last turn (suggest.go)
	passedOver        map[string]bool              // hints offered and not taken: not offered again (suggest.go)
	editing           bool                         // the files panel's editor has the terminal
	autocompleteIndex int                          // Selected autocomplete index
	filteredCommands  []string                     // Filtered commands for autocomplete
	codeAgent         string                       // agent a coding turn is dispatched to (the coder)
	answeredBy        string                       // the model that answered the last turn, for the footer
	// lastTitle is the terminal title already set, so a tick that changes
	// nothing does not rewrite it (window_title.go).
	lastTitle string
	// blurred is true once the terminal reports the window lost focus, and
	// doneUnseen marks a turn that finished while nobody was looking — both
	// for the end-of-turn signal (window_title.go).
	blurred bool
	// focusReported is true once the terminal has reported focus either
	// way. Until then nothing says whether the person is looking (tmux with
	// focus-events off, a terminal without focus reporting), and the end of
	// a turn rings.
	focusReported bool
	doneUnseen    bool
	// lastStatus is the OSC 7501 state already sent and lastCmux the cmux
	// sidebar entry, so an unchanged state is not sent again; lastOutcome
	// (done, or the failed step) is what the tab shows once nothing runs
	// (window_status.go).
	lastStatus  string
	lastCmux    string
	lastOutcome windowStatus
	// spinFrame and spinning drive the running mark in the title (window_title.go).
	spinFrame int
	spinning  bool
	// plan is the account's plan as the window was opened — \"pro\", \"free\", or
	// \"\" when it could not be read — for the input's hint (suggest.go).
	plan            string
	decisionsWhy    string            // a provider refused the decision call: who and why
	decisionsOff    bool              // no decision model: the hint says how to connect one
	background      bool              // a page not showing (pages.go): nothing printed to scrollback
	page            int               // this page's index in the App (pages.go)
	screen          *screenRows       // which call a screen row belongs to (screen_rows.go); nil outside an App
	mouseOff        bool              // /mouse or MEMDOOR_MOUSE=off: no click, the wheel is the terminal's
	paged           bool              // the page runs inside an App: websocket messages are tagged
	pendingQuestion *pendingQuestion  // interactive ask_user_question awaiting the user's choice
	questionQueue   []pendingQuestion // workflow questions queued while a picker is open (workflow_question.go)
	connect         *connectFlow      // /connect in progress (connect_flow.go)
	connectOps      ConnectOps        // the one call /connect makes
}

// subagentWorkState is one spawned run's current activity: which agent, what
// tool it is inside (empty between calls), and how long that has been true.
//
// A spawned run emits on its OWN session and its own run id, and events are
// broadcast per session — so the screen that asked for the work saw nothing
// at all while it happened (live 2026-09-16: a long tool ran for minutes
// under a spinner still showing the parent's last act).
// The gateway mirrors the child's activity onto the requester's session
// (agent_runtime_progress.go); this is where the screen keeps it.
type subagentWorkState struct {
	agent   string
	tool    string
	seconds int
}

// pendingQuestion is an interactive ask_user_question the agent is blocked on.
type pendingQuestion struct {
	id       string
	question string
	options  []string
	index    int // highlighted option
	// local: the window's own question (/resume). The choice goes here and
	// not to the gateway; -1 is Esc, which closes it and chooses nothing. It
	// is handed the model of the keypress: Update works on a copy, so one
	// captured when the question was asked is no longer the window's.
	local func(m *Model, choice int) tea.Cmd
}

// questionMsg is delivered when the agent asks an interactive question.
type questionMsg struct {
	id       string
	question string
	options  []string
}

// FirstAgent is the agent of the page the TUI opens on (pages.go): the coder.
func FirstAgent() string { return "coder" }

// modeLabel is the header badge: the mode Shift+Tab flips, as the footer says
// it. It read "⏵⏵ auto" in team mode too, and with the footer scrolled off by
// a long graph (ctrl+o) it was the only mode on screen (2026-11-14). Team
// wears the footer's hue.
func (m Model) modeLabel() string {
	if m.status.Mode == "team" {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(colRead)).Render("⏵⏵ team")
	}
	return "⏵⏵ auto"
}

// Message represents a chat message
type Message struct {
	Role       string // "user", "assistant", "tool_call", "tool_result"
	Content    string
	Turn       bool // a user message this window sent to the agent as a turn: what /rewind counts back over
	Timestamp  time.Time
	ToolID     string // tool_use id — identifies WHICH call this frame is
	ToolName   string // For tool execution messages
	ToolInput  string // Tool input parameters (JSON)
	ToolOutput string // Tool result/output
	ToolError  string // Tool error if any
	IsThinking bool   // For "thinking" state
	// Streaming is true while deltas are still arriving for this message.
	// A partially-received reply is rendered PLAIN: markdown re-wrapping
	// incomplete text on every delta is what shredded it on screen.
	Streaming bool
	// Streamed marks a tool that emitted live output deltas (bash, or any tool
	// registered as a streamingExecutor). It gates the Elapsed/Took counters, so
	// they show for streaming tools and not for instant ones. LiveOutput
	// accumulates the live tail WHILE it runs (cleared on completion, when the
	// final ToolOutput takes over); ToolTook is the wall time, set on completion.
	Streamed bool
	// Expanded is a frame a click opened: drawn whole, as ctrl+o draws every
	// frame, and out of the run that counted it (call_click.go).
	Expanded   bool
	LiveOutput string
	ToolTook   time.Duration
	// ToolDone is set when the result lands. The spinner used to mean "no
	// output and no error yet", so a tool that finished with nothing to say
	// — `touch a_file`, a write that answers "" — kept a spinner for the rest
	// of the session, frozen, reading as a tool that never came back.
	ToolDone bool
	// CronJob is the scheduled check a system note is about: the next answer
	// of that check takes the note's place (cronNote).
	CronJob string
}

// toolSettled answers whether this frame is finished: its result landed, or it
// carries something to show (an interrupt settles a frame with an error, and a
// gateway too old to be matched by id still fills the output).
func (m Message) toolSettled() bool {
	return m.ToolDone || m.ToolOutput != "" || m.ToolError != ""
}

// loadSlashCommands loads the commands for THIS SESSION'S AGENT, plus custom
// ones found in .agents/commands/ (and the legacy .claude/commands/).
//
// The list follows the agent, not the window (ADR-0009): a command that
// means nothing to the session's agent is noise in front of the person. Same binary, same backend, same rule — what differs is who is
// answering (2026-09-05: "remove slash command we don't need anymore… or
// update them for this service").
func loadSlashCommands(agent string) []string {
	// One order, the table's (slash_help.go): /w first, since the team is
	// what the window is for (the maintainer, 2026-11-06: "order correctly
	// the slash command /w team-solve first on top"), /help last. The
	// dropdown and /help never disagree: TestDropdownFollowsTheHelpTable.
	commands := []string{
		"/w",             // the workflows: alone the panel, /w <name> <the task> runs one (/workflow still works)
		"/init",          // write the project's AGENTS.md
		"/model",         // which model answers this conversation; pin one
		"/model-search",  // find a model in the catalogue to pin
		"/connect",       // add a provider: the company gateway, Anthropic, OpenAI, Gemini, any endpoint
		"/usage",         // what this workspace has used this month
		"/files",         // the project's files, what this conversation touched first (ctrl+f)
		"/graph",         // this turn as a graph: reads, edits, runs and what each depended on (ctrl+g)
		"/mouse",         // the mouse off or on: a click on a tool call expands it
		"/mcp",           // the MCP servers the coder can use: add, sign in, state
		"/update",        // install the published build
		"/dir",           // re-root the session on another directory
		"/context",       // the window: system prompt, tools, conversation, when it compacts
		"/compact",       // summarize the conversation now
		"/handoff",       // summarize, then start over from the summary
		"/btw",           // a side question, answered while a turn runs, not kept in the conversation
		"/search",        // what was said and done in past sessions (the session archive)
		"/agents",        // the gateway's agents
		"/copy",          // copy the last interaction to the clipboard
		"/clear",         // wipe the agent's memory of this conversation
		"/fresh",         // a clean session: the agent forgets this conversation; with a request, sends it
		"/rewind",        // drop the last turn (or /rewind N) from what the agent remembers
		"/resume",        // another conversation of this project: a picker, or /resume <n or id>
		"/exit", "/quit", // the same door, both names people type
		"/help",
	}

	// Load custom commands — .agents/commands/ first, legacy .claude/commands/
	// second (deduplicated so a name present in both is offered once).
	seen := map[string]bool{}
	for _, dir := range []string{".agents/commands", ".claude/commands"} {
		if entries, err := os.ReadDir(dir); err == nil {
			for _, entry := range entries {
				if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
					// Extract command name (remove .md extension)
					cmdName := "/" + strings.TrimSuffix(entry.Name(), ".md")
					if !seen[cmdName] {
						seen[cmdName] = true
						commands = append(commands, cmdName)
					}
				}
			}
		}
	}

	// Skills are slash commands under the explicit "skill:" namespace (gateway
	// expands "/skill:name" — see gateway slash-skills). The prefix keeps them
	// from colliding with built-ins/custom commands and makes the dropdown
	// self-documenting; includes skills the coder wrote itself.
	wd := SessionDir()
	for _, name := range ListedSkills(tools.AvailableSkillNames(wd)) {
		commands = append(commands, "/skill:"+name)
	}
	// The project's workflows, the same way: "/w release" runs one — the
	// dropdown completes it (the maintainer, 2026-10-02: "this workflow slash
	// command should be autocomplete with existing workflows"). It was
	// "/workflow:release"; that still runs, unlisted (#130: "remove the : …
	// for backward compatibility").
	// team-solve goes on top: the team is what the window is for (the
	// maintainer, 2026-11-06: "order correctly the slash command /w team-solve
	// first on top"). The other runs follow the built-ins, or a dozen library
	// workflows would sit between / and /model.
	for _, name := range workflowNames(wd) {
		if name == "team-solve" {
			commands = append([]string{"/w team-solve"}, commands...)
		} else {
			commands = append(commands, "/w "+name)
		}
	}

	describeSlashCommands(commands, wd)
	return commands
}

// workflowNames lists the workflows a project declares: the directories
// under .memdoor/workflows/ that hold task YAML, sorted.
func workflowNames(dir string) []string { return workflow.Names(dir) }

// filterCommands filters slash commands based on input
func filterCommands(commands []string, input string) []string {
	if input == "/" {
		// Show all commands if just "/"
		return commands
	}

	var filtered []string
	lowerInput := strings.ToLower(input)
	for _, cmd := range commands {
		if strings.HasPrefix(strings.ToLower(cmd), lowerInput) {
			filtered = append(filtered, cmd)
		}
	}
	return filtered
}
