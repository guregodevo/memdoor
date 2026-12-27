# The TUI, screen by screen

Screens captured from running sessions at 96 columns, agent output included.

## The first screen

```
cd your-project && memdoor
```

```
 coder · v1.852.0 · pricing

  Ask for a change and it reads what it needs, patches, builds and runs the tests before
  it answers. @ mentions a file or folder · /model chooses which model answers · /remote
  opens this on your phone · /help for the rest.
────────────────────────────────────────────────────────────────────────────────────────────────
 >
────────────────────────────────────────────────────────────────────────────────────────────────
  7.3k/1032.2k · 1% ctx  ·  ⎇ main  ·  openrouter · z-ai/glm-5.3-flash  ·  rung 1/3 · first rung
  / commands · @ files · ctrl+f files · ctrl+g graph · ctrl+v image · alt+enter newline · ctrl+o
```

Header: the agent, the version that runs, the folder. Footer: the tokens in
the conversation against the model's window, the git branch, the provider and
the model that answered, its rung and the reason (`first rung · the default`,
or `pinned by you` after `/model 3`), the mode (`auto` or `team`, Shift+Tab
flips it: [team mode](/docs/team-mode)), the thinking effort (ctrl+t cycles
auto, low, medium, high), then the keys that apply. A narrow terminal cuts the
line at its edge.

![One sentence: two files read and changed, a test added, the tests run, the receipt line](/fix-and-test.cast)

## In its own worktree

```
memdoor tui --worktree fix-login
```

Works in `.memdoor/worktrees/fix-login` on branch `memdoor/fix-login`, cut
from HEAD; the checkout is untouched. On close the window says where the
work is and how to merge or discard it. A worktree with no change is
removed with its branch. A name reopens its worktree; no name derives one
from the time.

Tab title: `●` while a turn runs, `✓` when one finished unseen. Background
window: a terminal bell and a notification.

## A turn, frame by frame

Reads and searches fold into one line, and so does a finished command. An edit
shows its diff, with line numbers. The last line is the receipt: what changed
and what was run to check it.

```
> reject discounts above 100% with a ValueError, add a test, run the tests

⏺ Read 2 files, searched 1 pattern
⏺ Edit(pricing.py:5, test_pricing.py:16)
  ⎿ Update pricing.py  +6 −0
  ▏     @@
  ▏   4  def line_total(unit_price, quantity, discount_pct=0):
  ▏   5 +    if discount_pct > 100:
  ▏   6 +        raise ValueError("discount_pct must not exceed 100")
  ▏   7      total = unit_price * quantity
  ▏   8      return total - total * discount_pct / 100
  ▏     @@
  ▏  13      def test_discount(self):
  ▏  14          self.assertEqual(line_total(100, 1, 10), 90)
  ▏  15
  ▏  16 +    def test_discount_over_100_rejected(self):
  ▏  17 +        with self.assertRaises(ValueError):
  ▏  18 +            line_total(100, 1, 150)
  ▏  19 +
  … +2 lines (ctrl+o)
⏺ Ran 1 shell command

    line_total now raises ValueError for discounts above 100%, a test covering it was added,
    and all 4 tests pass.

    ✓ checked: 2 files changed · python3 -m unittest test_pricing -v PASS
```

The agent works in the launch directory: file tools inside it, commands
starting there. Not a sandbox: a shell command can reach other folders.

## The suggested next message

With a decision model connected, the empty input shows a likely next message
in grey after a turn. `Tab` puts it in the input, `Enter` sends it. Typing
hides it. A cheap model writes it from the turn. The decision model scores it,
and under 0.7 it is not shown. The workspace setting `decision_suggestion` set
to `off` turns this off.

![A failing test explained, the suggested "Fix it." taken with Tab and sent with Enter, the test passing](/suggest-next.cast)

## What it touched

`ctrl+f` (or `/files`): the project's files, the ones this conversation
touched first, newest first, each with what happened (`✎ calc.go  2 edits ·
1 read`); the rest of the tree behind the same filter. Type to filter.
`↑↓` moves. Enter previews. `ctrl+d`: the diff since the turn started (a
created file shows whole). `ctrl+e`: open in `$EDITOR` and return. Tab:
`@path` into the prompt. Esc closes.

## This turn as a graph

`ctrl+g` (or `/graph`): the turn so far as a graph. Layers: reads and
searches, the edits that depended on them, the runs and checks that
depended on the edits; each with state and time. A failing check is red
with its reason. Head line: counts of reads, edits, runs, and whether the
last run passed. `↑↓` move. `enter` on a file step opens it in the files
panel. `esc` closes.

## What a frame shows

A frame summarizes the result. `ctrl+o` shows the raw output underneath.

- A search (`grep`, `glob`, `locate`, `web_search`): hits grouped by file
  with counts, most hits first. A web search: its sources. Nothing found:
  "no hits".
- A spawned run (`Spawn(…)`): the child's steps as it takes them, newest
  last, and `✓ reported back` when its result wakes the conversation.
- A workflow call: the run's tasks with the panel's glyphs: `✓` done, `▶`
  running, `⏸` waiting for you, `✗` failed.
- A change: its diff. A command: its tail, streamed.

## Slash commands

### Typing `/` lists everything

The dropdown opens on `/` and filters as you type. Skills, including ones
the agent wrote, appear under `/skill:`:

```
╭──────────────────────────────────────────────────────────────────────────────╮
│  /usage                                                                      │
│  /dir                                                                        │
│  /copy                                                                       │
│  /clear                                                                      │
│  /new                                                                        │
│  /exit                                                                       │
│  /skill:review                                                               │
│  up/down navigate • Enter/Tab select • Esc close                             │
╰──────────────────────────────────────────────────────────────────────────────╯
────────────────────────────────────────────────────────────────────────────────
 > /
```

In the coding agent the list carries `/model` and `/go`.

### `/usage` — what this month cost

```
> /usage

  This month (2026-09)

  Turns        184      Input tokens    4.1M      Decisions   612
  Models       z-ai/glm-5.3-flash (171)  ·  z-ai/glm-5.3 (13)
```

Memdoor's per-turn ledger; the provider's account is the authority on
cost. `memdoor meter` prints every line.

### `/model` — which model is answering, and pinning one

```
> /model

  coder   z-ai/glm-5.3-flash → deepseek/deepseek-v4.1-flash → z-ai/glm-5.3
          now: rung 1/3 · first rung · the default

  /model 2            pin a rung        /model auto          back to the ladder
  /model <vendor/name> [price|throughput|latency] [order a,b]
```

`/model-search glm`: the catalogue with prices per million tokens; pins
from the result. Picker: up/down moves, shift+up/down reorders hosts, `s`
cycles the sort:

```
╭──────────────────────────────────────────────────────────────────────────────╮
│  z-ai/glm-5.3 · hosts, cheapest first                                        │
│  🟢 Baidu            fp8   1310k ctx   99.9%   $ in / $ out                   │
│    Morph            fp8   1048k ctx   99.7%   $ in / $ out                   │
│  up/down navigate • shift+up/down reorder • s sort • Enter pin • Esc cancel   │
╰──────────────────────────────────────────────────────────────────────────────╯
```

Prices omitted from this capture; they change daily.

### `/context` — how full the window is

```
> /context

    Context Usage

    Tokens: 3.2k tokens / 28.7k tokens (11.2%)

     ████░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░

    Status: Healthy
    • No compaction needed yet
    • Local compaction will trigger at 60%
```

`/compact` reports the same budget from the compaction side.

### `/agents` — who's available

```
> /agents

    agent:coder
    Name: coder
    Tools: 17 configured

    agent:planner
    Name: planner
    Tools: 4 configured
```

### `/skill:<name>` — run a skill as the task

A skill is a markdown file on disk. `/skill:review some/file.go` makes it
the turn's task. A file dropped into `.agents/skills/` appears in the
dropdown at once.

### `/go`, `/fresh`, `/clear`, `/new`, `/exit`

`/go` (also `/run`, `/approve`): hands a produced plan to the coder.
`/clear`: the agent forgets this conversation; the messages stay for
`memdoor resume`. `/fresh`: `/clear`, then the last request again; for a
turn that read too much. `/new`: a fresh session. `/exit`: same as
`Ctrl+C`.

Full reference: [Slash commands](/docs/slash-commands).

## Reading long output

New output does not interrupt scrolling up. A bar shows what arrived;
`End` or a click on it returns to live:

```
 ↓ 2 new messages — End or click to jump to latest
```

Mouse wheel and `PgUp`/`PgDn` scroll; with the command list open, they
move the selection.

## If the gateway restarts

The TUI reconnects and sends what was typed meanwhile. A step mid-flight
may have finished during the gap; its events are not replayed. Check the
folder.

## If the gateway refuses the window

A gateway opens only your workspace. A window asking for another is
refused, once, with the reason and what to do; the TUI does not retry:

```
⚠ the gateway refused this window: not your workspace (yours is acme). Start memdoor again without -w or $MEMDOOR_WORKSPACE: it opens your own workspace. …
```

`memdoor auth whoami`: which account this machine is signed in as. `memdoor
auth login-direct --email <email> --password <pass>`: switch to another.

## From your phone

`/remote`: a link and a QR code. The page is this TUI, run by your
gateway, usable with this window closed. Free on your gateway.

See [Remote control](/docs/remote).

## Coming back to a conversation

Each launch is a fresh conversation. An earlier one, from the shell:

```
$ memdoor resume

      TITLE                                   STARTED        LAST USED
   1. make the throttle limit configurable    Sep 6 10:24    7m ago

$ memdoor resume --last
Resuming "make the throttle limit configurable" (7m ago, 4 turns)
```

Opens with that title and the last exchanges in view, on the same session.
No argument: list and ask. `resume 2`: the second row. Listed per folder;
`--all`: every one.

## Where to next

- **[Headless, then attached](/docs/headless)** — runs that need no window, and coming back into one.
- **[Boundaries](/docs/boundaries)** — what the agent may touch, as rules you can read.
- **[Features](/docs/features)** — the complete overview.
- **[Getting Started](/docs/getting-started)** — install, key, first turn.
- **[How It Works](/docs/how-it-works)** — the architecture underneath.
