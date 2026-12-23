package ui

import (
	"regexp"
	"strings"
)

// A suggestion in grey, and Tab puts it in the box.
//
// "Recommend texts in the input, Claude CLI style: if there is a suggestion
// we show it in grey; when the user presses Tab it just submits this text
// as the user's" (the maintainer, 2026-09-19). The empty box shows the next thing a
// person would most likely ask for, from what just happened. Tab puts it in
// the box, to send with Enter or to change first (#471: it used to send at
// once). Nothing is suggested while the person is typing or a turn is running,
// and a suggestion the person passed over is not made again in this window.

// busy reports whether a turn is running: the same signals the footer uses.
func (m Model) busy() bool {
	// turnRunning covers the gaps the other flags leave: between a tool's
	// end and the next round's first token, nothing is "thinking" and no
	// tool is active, and the suggestion appeared mid-turn with "tab sends
	// it" under a running job (the drone reel, 2026-09-19).
	return m.turnRunning || m.isThinking || m.pendingCall != "" || len(m.activeTools) > 0 || len(m.activeSubagents) > 0 || len(m.subagentWork) > 0
}

// working is busy, or this window's workflow run going on after its turn
// ended: a team-mode turn answers at once and the team works for minutes.
// The tab, cmux's Running and the end's ring follow it, so they say
// Running while the team runs (the maintainer, 2026-11-06: "in cmux i dont see
// running when runnning team mode"). busy stays the turn's: the hint and the
// keys that act on a turn read it.
func (m Model) working() bool {
	if m.busy() {
		return true
	}
	if id := m.workflowRunning; id != "" {
		r, ok := m.workflowLast[id]
		return !ok || r.State == "running" || r.State == "stopping"
	}
	return false
}

// suggestion is what Tab puts in the empty box, or "" when nothing is.
func (m Model) suggestion() string {
	_, send := m.hint()
	return send
}

// hint is the grey placeholder for the empty box and what Tab sends for it.
//
// A HINT IS THE NEXT THING, NOT A MENU (the maintainer, 2026-09-27: "contextual hint in
// the input. the next action. The hint for free user to upgrade. The hint for
// slash command that can be useful with jev"). One line, chosen from what just
// happened, and only while the box is empty and nothing is running:
//
//	after a turn that changed code   "Commit the change with a message that says why"   (Tab sends it)
//	after any turn, with a seat      "/usage — what the decision model kept …"           (Tab runs /usage)
//	after any turn, free             "Workflows run free here · …"                       (Tab does nothing)
//
// A pointer line is information, never a prompt: send is empty, so Tab can
// never hand a shell command to the model as a task. Nothing is
// shown before the first turn — the welcome line covers that — and nothing when
// the plan is unknown, because a nudge on a guess is a nag.
func (m Model) hint() (text, send string) {
	if strings.TrimSpace(m.input.Value()) != "" || m.busy() || m.pendingQuestion != nil {
		return "", ""
	}
	return m.offer()
}

// offer is the hint for the state the conversation is in, whatever is in the
// box: the first candidate the person has not passed over.
func (m Model) offer() (text, send string) {
	if _, gate := m.windowGate(); gate != "" {
		return "a approves " + gate + " · /w opens the run", "a"
	}
	changed, replied := m.sinceLastAsk()
	if !replied {
		return "", ""
	}
	const commit = "Commit the change with a message that says why."
	if changed && !m.passedOver[commit] {
		return commit, commit
	}
	if m.decisionsOff {
		// IF THERE IS NO JEV, SAY HOW TO GET ONE (the maintainer, 2026-10-03: "if
		// it's not we should have a hint for users to connect"). Decisions
		// need no OpenRouter account: a TypeSafe key works with any
		// provider. Information only: Tab sends nothing.
		const connect = "Decisions are off · memdoor connect typesafe turns them on with any provider (cheaper reads, a stop when stuck)"
		if m.passedOver[connect] {
			return "", ""
		}
		return connect, ""
	}
	// The decision model is on whatever the plan (2026-10-03): once the
	// status is known, /usage shows what it kept out of the bill.
	const usage = "/usage — what the decision model kept out of your bill this month"
	if m.plan != "" && !m.passedOver[usage] {
		return usage, "/usage"
	}
	return "", ""
}

// passOver records what the person did with the hint on screen when they sent
// sent: a hint they did not take is not offered again in this window, and
// neither is a pointer (/usage, connect) once it has been seen. The gate's
// hint is never dropped: an approval is waited on.
func (m *Model) passOver(sent string) {
	text, send := m.offer()
	if text == "" || send == "a" {
		return
	}
	if strings.TrimSpace(sent) == send && send != "/usage" {
		return // taken: a later change may be worth the same step
	}
	if m.passedOver == nil {
		m.passedOver = map[string]bool{}
	}
	m.passedOver[text] = true
}

// committed matches a shell command that records or publishes the change, so
// committing is no longer the next thing.
var committed = regexp.MustCompile(`\b(git\s+(-\S+\s+\S+\s+)*(commit|push)|gh\s+pr\s+create)\b`)

// sinceLastAsk reports whether the turn since the person last spoke changed
// code and left the change uncommitted, and whether it answered at all.
func (m Model) sinceLastAsk() (changed, replied bool) {
	start := -1
	for i := len(m.messages) - 1; i >= 0; i-- {
		if m.messages[i].Role == "user" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return false, false
	}
	for _, msg := range m.messages[start:] {
		switch msg.Role {
		case "tool_call":
			if msg.ToolName == "apply_patch" || msg.ToolName == "search_replace" || msg.ToolName == "write_file" {
				changed = true
			}
			// The turn committed, pushed or opened a pull request after
			// its edits: there is nothing left to suggest committing.
			if _, shell := viewFor(msg.ToolName).(commandView); shell && toolState(msg) == toolSucceeded &&
				committed.MatchString(stringField(msg.ToolInput, "command")) {
				changed = false
			}
		case "assistant":
			if strings.TrimSpace(msg.Content) != "" {
				replied = true
			}
		}
	}
	return changed, replied
}
