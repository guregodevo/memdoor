package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"memdoor/gateway/archive"
	"memdoor/pkg/llm"
	"memdoor/pkg/savings"
	sharedctx "memdoor/pkg/shared/context"
	"memdoor/tools"
)

// session_search: the agent's way back into what was said and done in past
// sessions (issue #475) — "how did we fix the flaky upload test last month?",
// "which command deployed the gateway?".
//
// It reads the archive (gateway/archive), which holds every turn a transcript
// wrote, including the ones the trim rule dropped from the live file. Local
// only, redacted at the write, and one project at a time unless the caller
// asks for more.
const sessionSearchToolName = "session_search"

// sessionSearchParams is the tool's input.
type sessionSearchParams struct {
	Query string `json:"query" doc:"What to look for, in your own words: a command, a file, an error, a decision."`
	// Project narrows to one working directory. Absent = this turn's project;
	// "*" = every project (only when the person asked across projects).
	Project   string `json:"project,omitempty" doc:"Working directory to search. Defaults to this turn's project; pass \"*\" for every project."`
	Since     string `json:"since,omitempty" doc:"Only records newer than this: 30d, 12h, 2026-11-01."`
	Role      string `json:"role,omitempty" doc:"Only one role: user, assistant, tool."`
	ToolsOnly bool   `json:"tools_only,omitempty" doc:"Only tool calls, with their command and exit status."`
	Limit     int    `json:"limit,omitempty" doc:"How many hits to return (default 8, max 25)."`
}

// turnSessionSearchTool is the session_search tool for THIS turn: it carries
// the project the turn runs in, which is what a search scopes to by default.
func (ar *AgentRuntime) turnSessionSearchTool(ctx context.Context) *tools.ToolDefinition {
	if !ar.paletteHas(ctx, sessionSearchToolName) {
		return nil
	}
	// The archive can be off for this machine or workspace: a tool that can
	// only answer "nothing" is worse than no tool.
	if !archiveSettingOn(ar.workspaceSetting) || sessionArchive() == nil {
		return nil
	}
	// The switch: on with a decision model unless turned off, off without one
	// unless turned on (settingSessionSearch).
	if !sessionSearchOn(ar.workspaceSetting) {
		return nil
	}
	workdir, _ := ctx.Value(sharedctx.WorkdirKey).(string)
	if workdir == "" {
		workdir = turnWorkdir(ctx)
	}
	def := toolsSessionSearchDefinition(workdir)
	return &def
}

func toolsSessionSearchDefinition(project string) tools.ToolDefinition {
	return tools.ToolDefinition{
		Name: sessionSearchToolName,
		Description: "Search what was said and done in past sessions of this project — every turn, tool call and its " +
			"output, including turns since trimmed from the live conversation. Use it when a turn needs something " +
			"from before: \"how did we fix the flaky upload test last month?\", \"which command deployed the gateway?\". " +
			"Hits come with the session, the time, and a short window of the turns around each. " +
			"Searches this project only unless `project` is \"*\". Local only; secrets were redacted on the way in.",
		InputSchema: llm.ToolInputSchemaParam{
			Type: "object",
			Properties: map[string]interface{}{
				"query": map[string]interface{}{"type": "string",
					"description": "What to look for: a command, a file, an error message, a decision."},
				"project": map[string]interface{}{"type": "string",
					"description": "Working directory to search; defaults to this project, \"*\" for every project."},
				"since": map[string]interface{}{"type": "string",
					"description": "Only records newer than this: 30d, 12h, 2026-11-01."},
				"role": map[string]interface{}{"type": "string",
					"enum":        []string{"user", "assistant", "tool"},
					"description": "Only one role."},
				"tools_only": map[string]interface{}{"type": "boolean",
					"description": "Only tool calls, with their command and exit status."},
				"limit": map[string]interface{}{"type": "integer",
					"description": "How many hits to return (default 8, max 25)."},
			},
			Required: []string{"query"},
		},
		Function: func(input json.RawMessage) (string, error) {
			return sessionSearch(input, project)
		},
	}
}

// sessionSearch runs one search and renders it for the model.
func sessionSearch(input json.RawMessage, project string) (string, error) {
	var params sessionSearchParams
	if err := json.Unmarshal(input, &params); err != nil {
		return "", fmt.Errorf("invalid input: %w", err)
	}
	params.Query = strings.TrimSpace(params.Query)
	if params.Query == "" {
		return "", fmt.Errorf("query is required: what should I look for in past sessions?")
	}
	q := archive.Query{
		Text:      params.Query,
		Project:   searchProject(params.Project, project),
		Role:      strings.TrimSpace(params.Role),
		ToolsOnly: params.ToolsOnly,
		Limit:     params.Limit,
	}
	if q.Limit <= 0 {
		q.Limit = archive.DefaultLimit
	}
	if q.Limit > 25 {
		q.Limit = 25
	}
	if s := strings.TrimSpace(params.Since); s != "" {
		since, err := parseSinceTime(s)
		if err != nil {
			return "", err
		}
		q.Since = since
	}
	store := sessionArchive()
	if store == nil {
		return "", fmt.Errorf("session search is not available: the archive is off or unreadable")
	}
	hits, err := store.Search(q)
	if err != nil {
		return "", fmt.Errorf("session search failed: %w", err)
	}
	// An archive with no record answers once and says so: "try fewer words"
	// had the coder search an empty archive four times (#479).
	if len(hits.Records) == 0 {
		if n, cerr := store.Count(); cerr == nil && n == 0 {
			return sessionArchiveEmpty, nil
		}
	}
	ps, note := judgeSessionHits(params.Query, hits)
	return renderJudgedHits(hits, ps, note), nil
}

// sessionArchiveEmpty is the tool's answer when nothing was ever archived.
const sessionArchiveEmpty = "The session archive holds no record yet: no earlier session was recorded on this host. " +
	"Another search will find nothing. Answer from this conversation and the project's files."

// sessionHitJudgeTimeout bounds the judging of one search's hits.
const sessionHitJudgeTimeout = 20 * time.Second

// judgeSessionHits passes a search's hits through the decision model, as a
// file read is (issue #479), and keeps the ones that hold what was asked for,
// best first. ps is nil when nothing was judged: one hit or none, no decision
// model, or the judge failed. On a failure note says why, in one line, and
// the hits stay as the archive ranked them (jread's rule).
func judgeSessionHits(query string, hits *archive.Hits) (ps []float64, note string) {
	// With no decision model the search is what it was: no note, no judging.
	if hits == nil || len(hits.Records) < 2 || !tools.DecisionModelAvailable() {
		return nil, ""
	}
	items := make([]string, len(hits.Records))
	raw := 0
	for i, rec := range hits.Records {
		items[i] = clipForSearch(archiveOneLine(rec), archive.HitTextMax)
		raw += hitBytes(rec)
	}
	ctx, cancel := context.WithTimeout(context.Background(), sessionHitJudgeTimeout)
	defer cancel()
	scores, err := tools.JudgeSessionHits(ctx, query, items)
	if err != nil {
		return nil, "unjudged (" + err.Error() + "): the hits are in the archive's own order"
	}
	order := make([]int, len(scores))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return scores[order[a]] > scores[order[b]] })
	all := len(hits.Records)
	var kept []archive.TurnRecord
	keptBytes := 0
	for _, i := range order {
		if scores[i] < tools.SessionHitKeep {
			break
		}
		kept = append(kept, hits.Records[i])
		ps = append(ps, scores[i])
		keptBytes += hitBytes(hits.Records[i])
	}
	hits.Records = kept
	if ps == nil {
		ps = []float64{}
	}
	savings.Record(savings.Entry{Kind: savings.KindJudgedRead, Tool: sessionSearchToolName, RawBytes: raw, KeptBytes: keptBytes})
	return ps, fmt.Sprintf("kept %d of %d hits (judged against the query)", len(kept), all)
}

// hitBytes is what one hit costs the model: its text and the turns around it.
func hitBytes(rec archive.TurnRecord) int {
	n := len(rec.Command) + min(len(rec.Text), archive.HitTextMax)
	for _, w := range rec.Window {
		n += min(len(archiveOneLine(w)), 240)
	}
	return n
}

// searchProject decides which project a search covers. Absent means the turn's
// own project (one project at a time is the rule); "*" means every project,
// which a person asks for and the model does not choose on its own.
func searchProject(asked, turnProject string) string {
	switch strings.TrimSpace(asked) {
	case "":
		return turnProject
	case "*", "all":
		return ""
	default:
		return strings.TrimSpace(asked)
	}
}

// parseSinceTime reads "30d", "12h", "45m", or a date (2026-11-01).
func parseSinceTime(s string) (time.Time, error) {
	if d, ok := parseDaysDuration(s); ok {
		return time.Now().Add(-d), nil
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("since must be a duration like 30d, 12h or a date like 2026-11-01: %q", s)
}

// parseDaysDuration reads a Go duration plus the day unit (time.ParseDuration
// has no "d").
func parseDaysDuration(s string) (time.Duration, bool) {
	if strings.HasSuffix(s, "d") {
		var days float64
		if _, err := fmt.Sscanf(strings.TrimSuffix(s, "d"), "%g", &days); err == nil && days > 0 {
			return time.Duration(days*24) * time.Hour, true
		}
		return 0, false
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, false
	}
	return d, true
}

// renderHits is one search's hits as the model (and the window) reads them:
// each hit with its session, time, role and command, then a clipped window of
// the turns around it. Bounded on purpose — a search that costs more tokens
// than the turn it saves is not worth running.
func renderHits(hits *archive.Hits) string { return renderJudgedHits(hits, nil, "") }

// renderJudgedHits is renderHits with the judge's verdict: ps holds each kept
// hit's probability (nil when unjudged) and note the one line that says what
// the judge did.
func renderJudgedHits(hits *archive.Hits, ps []float64, note string) string {
	if hits != nil && ps != nil && len(hits.Records) == 0 {
		return "session_search: " + note + ". None of the matching records holds what was asked for (all below 0.5). " +
			"Try other words, or since:\"90d\"."
	}
	if hits == nil || len(hits.Records) == 0 {
		msg := "No matching turns in past sessions"
		if hits != nil && hits.Project != "" {
			msg += " for " + hits.Project
		}
		msg += ". "
		if hits != nil && hits.TrimmedBefore > 0 {
			msg += fmt.Sprintf("Records before %s were evicted at the archive's size cap. ",
				time.Unix(hits.TrimmedBefore, 0).Format("2006-01-02 15:04"))
		}
		msg += "Try fewer words, or since:\"90d\"."
		return msg
	}
	var b strings.Builder
	scope := "every project"
	if hits.Project != "" {
		scope = hits.Project
	}
	fmt.Fprintf(&b, "%d hit(s) in %s", len(hits.Records), scope)
	if !hits.FTS5 {
		b.WriteString(" (ranked by substring match: SQLite here has no FTS5)")
	}
	b.WriteString(":\n")
	if note != "" {
		b.WriteString("(" + note + ")\n")
	}
	if hits.TrimmedBefore > 0 {
		fmt.Fprintf(&b, "(records before %s were evicted at the archive's size cap)\n",
			time.Unix(hits.TrimmedBefore, 0).Format("2006-01-02 15:04"))
	}
	for i, rec := range hits.Records {
		fmt.Fprintf(&b, "\n%d. %s · %s · %s", i+1, time.Unix(rec.Time, 0).Format("2006-01-02 15:04"), rec.Role, rec.Session)
		if rec.Tool != "" {
			fmt.Fprintf(&b, " · %s", rec.Tool)
		}
		if rec.ExitStatus >= 0 {
			fmt.Fprintf(&b, " · exit %d", rec.ExitStatus)
		}
		if i < len(ps) {
			fmt.Fprintf(&b, " · p=%.2f", ps[i])
		}
		b.WriteString("\n")
		if rec.Command != "" {
			fmt.Fprintf(&b, "   command: %s\n", clipForSearch(rec.Command, 300))
		}
		fmt.Fprintf(&b, "   %s\n", clipForSearch(rec.Text, archive.HitTextMax))
		if len(rec.Window) > 0 {
			b.WriteString("   around it:\n")
			for _, w := range rec.Window {
				fmt.Fprintf(&b, "   - %s: %s\n", w.Role, clipForSearch(archiveOneLine(w), 240))
			}
		}
	}
	return b.String()
}

// archiveOneLine is a record's text on one line, with the command first when
// it has one.
func archiveOneLine(rec archive.TurnRecord) string {
	s := rec.Text
	if rec.Command != "" {
		s = "$ " + rec.Command
		if strings.TrimSpace(rec.Text) != "" {
			s += " → " + rec.Text
		}
	}
	return strings.Join(strings.Fields(s), " ")
}

// clipForSearch bounds one field of a hit.
func clipForSearch(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	// On a rune boundary: this is rendered into the model's context, and a
	// torn rune costs tokens and reads as mojibake.
	head := utf8ClipHead(s, max)
	return head + fmt.Sprintf(" … (%d more bytes)", len(s)-len(head))
}

// settingSessionSearch is the switch for the agent's session_search tool: "on"
// or "off". Unset, the tool is on when a decision model is available and off
// when none is.
//
// The value gate of issue #475 ("off by default until it is measured no worse
// on pass rate") was measured on 2026-12-24 (issue #479): on recall tasks,
// with Jev judging, search passed 8 of 8 against 5 of 8 without it, on 39
// model calls against 105; the control tasks were the same. That run had a
// decision model, which is also what keeps the tool off the turns that do not
// need it (tool_routing.go, the recall family). With no decision model there
// is no router: the tool would ride on every turn's schema, unmeasured, so it
// stays off there until asked for. `memdoor sessions search` (a person
// asking) is never gated.
const settingSessionSearch = "session_search"

// sessionSearchOn reports whether the agent's session_search tool is
// submitted: the variable, else the workspace setting, else whether a
// decision model is available.
func sessionSearchOn(read func(key string) string) bool {
	if v := os.Getenv("MEMDOOR_SESSION_SEARCH"); v != "" {
		return searchSwitchOn(v)
	}
	if read != nil {
		if v := strings.TrimSpace(read(settingSessionSearch)); v != "" {
			return searchSwitchOn(v)
		}
	}
	return tools.DecisionModelAvailable()
}

func searchSwitchOn(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "1", "true", "yes":
		return true
	}
	return false
}
