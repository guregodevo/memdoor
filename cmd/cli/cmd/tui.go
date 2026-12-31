package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"memdoor/cmd/tui/ui"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
)

// enableTmuxPassthrough turns on per-pane allow-passthrough so the TUI's OSC 8
// hyperlinks (wrapped in tmux DCS passthrough) actually reach the outer terminal
// and become clickable. Best-effort and no-op outside tmux.
func enableTmuxPassthrough() {
	if os.Getenv("TMUX") == "" {
		return
	}
	_ = exec.Command("tmux", "set", "-p", "allow-passthrough", "on").Run()
}

// The agent the TUI converses with, and the channel its conversation lives in.
// The companion is the product's grounded-memory front door; it loads its
// seeded tool palette + forced grounding + A2A when reached via the message path.
const (
	tuiAgent   = "companion"
	tuiChannel = "general"
)

// tuiOptions is how the TUI is launched. A fresh conversation leaves
// resumeChannel empty; `memdoor resume` names the channel to rejoin, which is
// the whole difference between the two.
type tuiOptions struct {
	resumeChannel   string
	resumeChannelID string
	resumeTitle     string
	workspace       string
	worktreePath    string
	// dir is the project directory: on this machine the window moves there;
	// on a gateway elsewhere it is that machine's directory (remote_fs.go).
	dir string
}

var tuiCmd = &cobra.Command{
	Use:   "tui",
	Short: "The window onto the gateway, in this directory (the bare `memdoor` opens it too)",
	RunE: func(cmd *cobra.Command, args []string) error {
		// --worktree: the session runs in its own git worktree (worktree.go),
		// and the window says where the work is when it closes.
		if cmd.Flags().Changed("worktree") {
			name, _ := cmd.Flags().GetString("worktree")
			// `--worktree fix-login` (a space, not "=") arrives as an argument:
			// a flag whose value is optional does not take the next word. Both
			// spellings mean the same thing to the person typing them.
			if name == "auto" && len(args) == 1 {
				name = args[0]
			}
			wt, err := startWorktree(name)
			if err != nil {
				return err
			}
			fmt.Printf("Working in worktree %s (branch %s)\n", wt.Path, wt.Branch)
			runErr := runTUI(tuiOptions{worktreePath: wt.Path})
			fmt.Println(wt.finish())
			return runErr
		}
		dir, _ := cmd.Flags().GetString("dir")
		if ch, _ := cmd.Flags().GetString("channel"); ch != "" {
			return runTUI(tuiOptions{resumeChannel: ch, dir: dir})
		}
		return runTUI(tuiOptions{dir: dir})
	},
}

func runTUI(opts tuiOptions) error {
	{
		_ = os.Setenv("MEMDOOR_GATEWAY", gatewayAddr)
		wsAddr := wsURLOf(gatewayAddr)

		// Authenticate like the CLI: NewClient loads the saved credentials
		// (~/.memdoor/credentials.json) and carries the Bearer token +
		// X-Forwarded-Workspace on every request.
		// A machine that never ran Memdoor is set up here, without a
		// question; a key the shell holds reaches a gateway that started
		// without it (tui_firstrun.go).
		// THE PROJECT'S DIRECTORY. On this machine the window works where it
		// was launched, or where --dir says. On a gateway elsewhere the
		// project is on that machine: --dir names it there, it is checked
		// there, and every read of it goes to the gateway (option 1,
		// 2026-10-23). Before this the window sent its laptop directory and
		// the gateway quietly worked in its scratch folder instead.
		if _, local := localGatewayPort(); !local {
			c := NewClient()
			abs, derr := remoteProjectDir(c, opts.dir)
			if derr != nil {
				return derr
			}
			ui.SetSessionDir(abs)
			ui.SetSessionPlace(sshDoorHostOrGateway(), remoteHome(c))
		} else if opts.dir != "" {
			if err := os.Chdir(expandHomeDir(opts.dir)); err != nil {
				return fmt.Errorf("--dir %s: %w", opts.dir, err)
			}
		}
		if err := firstRunReady(); err != nil {
			return err
		}
		c := NewClient()
		connectInWindow := offerFoundKeyBefore(c, true)

		// The conversation is scoped to the workspace, and the session key the
		// gateway builds carries it.
		ws := workspaceSlug
		if opts.workspace != "" {
			var werr error
			if ws, werr = resumeWorkspace(c, opts.workspace, opts.resumeChannelID); werr != nil {
				return werr
			}
		} else {
			ws = ownWorkspace(c, ws)
		}
		wsID := strings.TrimSpace(ws)
		if wsID == "" {
			return fmt.Errorf("no workspace resolved — `memdoor workspace use <slug>` pins this directory")
		}

		// Resolve the channel UUID. The /ws connection subscribes by workspace +
		// channel; the gateway builds the session key (no client-side
		// session-key construction — single source of truth in the domain model).
		// A fresh channel per launch keeps a small model clean (accumulated
		// history makes it mimic prior replies); it falls back to the shared
		// channel if creation isn't permitted. Resuming deliberately opts out:
		// the point is the history.
		channelName, channelID := tuiChannel, ""
		if opts.worktreePath != "" {
			// --worktree reopens the piece of work, so it continues the
			// conversation the worktree already had: the index records each
			// session's directory, and the process chdir'd into the worktree
			// before the turns were recorded. Only a session with turns
			// qualifies — a record named but never sent to has no history.
			for _, r := range sessionsFor(opts.worktreePath) {
				if r.Turns > 0 {
					opts.resumeChannel, opts.resumeChannelID, opts.resumeTitle =
						r.ChannelName, r.ChannelID, r.Title
					break
				}
			}
		}
		switch {
		case opts.resumeChannelID != "":
			// Resuming: the id was recorded when the conversation started.
			channelName, channelID = opts.resumeChannel, opts.resumeChannelID
		default:
			fresh := newConversationName("tui")
			if id, cerr := c.createChannel(fresh); cerr == nil && id != "" {
				// Carry the id the create returned. Looking it up again by name
				// does not work: /api/channels pages ORDER BY name, so a channel
				// named for today sorts past the end of the first page and reads
				// as missing.
				channelName, channelID = fresh, id
			}
		}
		if channelID == "" {
			var err error
			if channelID, err = c.resolveChannelID(channelName); err != nil {
				// The session, not the channel, is the usual reason both the
				// create and the lookup came back empty.
				if p := sessionProblem(); p != nil {
					return p
				}
				return fmt.Errorf("TUI needs the %q channel and a logged-in user "+
					"(try 'memdoor auth login-direct'): %w", channelName, err)
			}
		}

		// Post each turn through the platform message path (scoped to the
		// workspace) so the run loads the agent's seeded tools and A2A. The
		// websocket is kept only for receiving the run's streamed events.
		// Claude-CLI semantics: the coder works on the project the TUI was
		// LAUNCHED from — capture cwd once and send it with every turn.
		// The session's directory is READ PER TURN, not captured at launch:
		// /dir re-roots a running session (os.Chdir here, a directory on
		// the gateway's machine when it is elsewhere) so a user who launched
		// in the wrong folder points the agent elsewhere instead of
		// relaunching. ui.SessionDir is the one truth for both.
		curDir := ui.SessionDir
		// One page per agent (ui/pages.go): each page has its own channel
		// and its own poster bound to it. The first page is the coder's.
		posterFor := tuiPoster(c, wsID, curDir)
		enableTmuxPassthrough() // make OSC 8 links clickable inside tmux
		// Everything a page needs, at construction (tui_wiring.go): the ops
		// close over the authed client; the route and status ops over the
		// page's own channel and agent. The same wiring serves `memdoor
		// remote`, the phone door with no window.
		w := newTUIWiring(c, wsID, wsAddr, curDir, posterFor)
		if ui.RemoteDir() {
			w.fs = remoteFS{c}
		}
		pageConfig := w.pageConfig
		newPage := func(agent string, page int) (ui.Model, error) {
			fresh := newConversationName("tui-" + agent)
			id, cerr := c.createChannel(fresh)
			if cerr != nil || id == "" {
				return ui.Model{}, fmt.Errorf("no channel for the %s page: %v", agent, cerr)
			}
			return ui.NewPage(pageConfig(agent, id, fresh, page)), nil
		}

		first := pageConfig(ui.FirstAgent(), channelID, channelName, 0)
		first.OfferConnect = connectInWindow
		if opts.resumeChannelID != "" {
			// A resumed conversation should look like the one you left: its
			// title in the header and the last exchanges in view. The agent's
			// own memory lives server-side; this is the human's half of it.
			first.Resume = ui.Resume{Title: opts.resumeTitle, History: fetchTranscript(c, channelID, 30)}
		}
		model := ui.NewPage(first)
		app := ui.NewApp(model, newPage)
		// No altscreen: settled messages are printed to real terminal
		// scrollback (ui/scrollback.go), which tea.Println can only do
		// outside it. The mouse is captured, so that a click on a tool call
		// expands it (ui/call_click.go); the cost is that the wheel no longer
		// scrolls that scrollback and a selection needs Shift or Option.
		// MEMDOOR_MOUSE=off or /mouse gives both back.
		// Frames are written through the synchronized-output bracket so the
		// terminal applies each repaint atomically — see ui/sync_writer.go.
		// WithReportFocus: the window learns when it loses focus, so the end of a
		// turn rings only when nobody is looking (ui/window_title.go).
		if row, ok := ui.CursorRow(); ok && ui.MouseWanted() {
			app = app.StartingAt(row)
		}
		options := []tea.ProgramOption{tea.WithOutput(ui.NewSyncWriter(os.Stdout)), tea.WithReportFocus()}
		if ui.MouseWanted() {
			options = append(options, tea.WithMouseCellMotion())
		}
		p := tea.NewProgram(app, options...)
		// Goroutine: bubbletea's msgs channel is unbuffered with no reader until
		// Run() starts, so a direct p.Send here deadlocks before the first render.
		go p.Send(ui.SetProgramMsg{Program: p})

		// Nothing but the renderer writes to the terminal while it draws
		// (tui_stderr_darwin.go, issue #450).
		stderrBack := stderrOffTheScreen()
		final, err := p.Run()
		stderrBack()
		ui.CmuxClear() // no "Running" left beside the workspace after quitting mid-turn
		ui.ProgramStatusClear()
		if err != nil {
			if kept := windowStderrLog(); kept != "" {
				return fmt.Errorf("TUI error: %w (what it wrote to stderr is in %s)", err, kept)
			}
			return fmt.Errorf("TUI error: %w", err)
		}
		if a, ok := final.(ui.App); ok && a.RestartAfterUpdate() {
			// The new binary is in place: this process becomes it, back
			// in the same conversation (update.go).
			if err := reexecIntoConversation(); err != nil {
				fmt.Println("Updated. Start again with: memdoor resume --last")
			}
			return nil
		}
		if a, ok := final.(ui.App); ok && a.ResumeInto() != "" {
			// /resume chose another conversation (ui/resume.go): the one
			// left behind keeps its line, and the window opens on the other.
			fmt.Println(resumeLine(channelID))
			r, ferr := findSessionByID(loadSessionIndex(), a.ResumeInto())
			if ferr != nil {
				return ferr
			}
			return runTUI(resumeOptions(r))
		}
		// The way back in, printed where the eye lands after the window
		// closes (the maintainer, 2026-10-03: "when the user exits we should see the
		// resume command").
		fmt.Println(resumeLine(channelID))
		return nil
	}
}

// fetchTranscript loads the tail of a channel's conversation so a resumed
// session opens where it left off rather than on a blank screen. Best effort:
// a conversation whose history cannot be read still resumes, just empty.
func fetchTranscript(c *Client, channelID string, limit int) []ui.Message {
	var raw json.RawMessage
	if err := c.GetJSON(fmt.Sprintf("/api/channels/%s/messages?limit=%d", channelID, limit), &raw); err != nil {
		return nil
	}
	return parseTranscript(raw)
}

// parseTranscript turns a channel's message payload into transcript lines.
// Split out from the fetch so the SHAPE can be tested: a mismatch between what
// the gateway sends and what this reads is silent — encoding/json leaves
// unmatched fields zero, and the transcript just comes back empty.
func parseTranscript(raw []byte) []ui.Message {
	var result struct {
		Messages []struct {
			AuthorID string `json:"author_id"`
			Content  struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil
	}
	var out []ui.Message
	for _, m := range result.Messages {
		text := strings.TrimSpace(m.Content.Text)
		if text == "" {
			continue
		}
		role := "assistant"
		if strings.HasPrefix(m.AuthorID, "human:") {
			role = "user"
			// Turns are posted as "@agent <text>" — show what was typed.
			if strings.HasPrefix(text, "@") {
				if i := strings.Index(text, " "); i > 0 {
					text = text[i+1:]
				}
			}
		}
		out = append(out, ui.Message{Role: role, Content: text, Timestamp: time.Now()})
	}
	return out
}

// firstLine is the conversation's title: the first line of the first thing
// asked, trimmed to something that fits a list.
func firstLine(text string) string {
	t := strings.TrimSpace(strings.SplitN(text, "\n", 2)[0])
	if len([]rune(t)) > 72 {
		t = string([]rune(t)[:71]) + "…"
	}
	return t
}

func init() {
	tuiCmd.Flags().String("channel", "", "Rejoin an existing channel instead of starting a fresh conversation")
	tuiCmd.Flags().String("worktree", "", "Work in a git worktree of this repository (optionally named); your checkout is left alone. Untracked paths it needs to build (listed in .worktreeinclude) are linked in")
	tuiCmd.Flags().Lookup("worktree").NoOptDefVal = "auto"
	rootCmd.AddCommand(tuiCmd)
	// Suppress errors + usage when the TUI exits cleanly.
	tuiCmd.SilenceErrors = true
	tuiCmd.SilenceUsage = true
}

// windowPlan is the account's plan for the input's hint: "free" on a machine
// that is not signed in — the person an upgrade line is for — the service's
// answer when it is, and "" when the service does not answer within a moment.
// Read once when the window opens, never per tick: a hint is not worth a
// network call every few seconds.
func windowPlan() string {
	if brokerToken() == "" {
		return "free"
	}
	ch := make(chan string, 1)
	go func() {
		st := currentAccountStatus()
		p := strings.ToLower(strings.TrimSpace(st.Plan))
		if p == "" && st.SignedIn && st.Note == "" {
			p = "free"
		}
		ch <- p
	}()
	select {
	case p := <-ch:
		return p
	case <-time.After(3 * time.Second):
		return ""
	}
}
