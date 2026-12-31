package ui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// /resume (#558): another conversation of this project, from inside the
// window. The list is the one `memdoor resume` prints (cmd/cli/cmd/resume.go,
// the local index); the picker is the question picker with a choice of the
// window's own. Choosing one closes this window's program and cmd/cli opens
// the window again on that conversation, as `memdoor resume <id>` does. The
// conversation left behind stays in the index.

// Conversation is one row of the list: the channel to reopen and the line
// that names it (when it was last used, its first prompt, its short id).
type Conversation struct {
	ID    string
	Label string
}

// resumeRows is how many conversations the picker offers. The number keys
// choose the first nine; the rest are reached with the arrows.
const resumeRows = 12

// conversationsMsg carries the list for the picker, or the one conversation
// a typed /resume <n or id> named.
type conversationsMsg struct {
	list  []Conversation
	named *Conversation
	err   error
}

func (m *Model) resumeCommand(args []string) tea.Cmd {
	if m.conversations == nil || m.conversation == nil {
		m.note("Resuming another conversation isn't available in this build.")
		return nil
	}
	if m.busy() || len(m.queued) > 0 {
		m.note("A turn is running: press Esc, then /resume.")
		return nil
	}
	if len(args) > 1 {
		m.note("/resume opens a picker; /resume <n or id> opens that conversation.")
		return nil
	}
	if len(args) == 1 {
		op, arg := m.conversation, args[0]
		return func() tea.Msg {
			c, err := op(arg)
			return conversationsMsg{named: &c, err: err}
		}
	}
	op := m.conversations
	return func() tea.Msg {
		list, err := op()
		return conversationsMsg{list: list, err: err}
	}
}

// resumeAnswered opens the picker on the list, or leaves for the conversation
// that was named.
func (m *Model) resumeAnswered(msg conversationsMsg) tea.Cmd {
	defer func() {
		m.viewport.SetContent(m.renderMessages())
		m.gotoBottom()
	}()
	if msg.err != nil {
		m.note("Not resumed: " + msg.err.Error())
		return nil
	}
	if msg.named != nil {
		return m.resumeConversation(*msg.named)
	}
	if len(msg.list) == 0 {
		m.note("No other conversation was started in this directory. `memdoor resume --all` lists every one.")
		return nil
	}
	list := msg.list
	if len(list) > resumeRows {
		list = list[:resumeRows]
	}
	labels := make([]string, len(list))
	for i, c := range list {
		labels[i] = c.Label
	}
	q := pendingQuestion{question: "Resume which conversation? (esc keeps this one)", options: labels}
	q.local = func(m *Model, choice int) tea.Cmd {
		if choice < 0 || choice >= len(list) {
			return nil
		}
		return m.resumeConversation(list[choice])
	}
	if m.pendingQuestion == nil {
		m.pendingQuestion = &q
	} else {
		m.questionQueue = append(m.questionQueue, q)
	}
	return nil
}

// resumeConversation closes this window's program for cmd/cli to reopen it
// on c.
func (m *Model) resumeConversation(c Conversation) tea.Cmd {
	if c.ID == "" {
		return nil
	}
	m.note("Opening " + c.Label + " …")
	m.resumeInto = c.ID
	return tea.Quit
}
