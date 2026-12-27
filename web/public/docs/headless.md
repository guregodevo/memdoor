# Headless, then attached

Every run is a conversation on your gateway, window or not: a turn from the
window or the editor, a schedule, a workflow from a shell or CI, a
spawned child. `memdoor resume` opens any of them. A run is left alone and
rejoined live, not killed and started over.

## The rule

Every command is headless except `memdoor tui`, the window. `memdoor resume`
opens the window at a terminal and prints text into a pipe. Stdin is the
prompt when there are no arguments. With a prompt in the arguments, stdin is
the input only under `--stdin`, and only when it is a pipe or a file.

A run that must survive a closed laptop belongs on [a box that stays
on](/docs/gateway).

## Runs that need no window

- **A scheduled check.** `memdoor cron add`, or the agent schedules its own.
  [Scheduled checks](/docs/cron).
- **A workflow** from a shell or CI. `memdoor workflow run <name>`.
  [Workflows](/docs/workflows), [In CI](/docs/ci).
- **An editor session.** [In your editor](/docs/editor).

Each answers into a conversation. A check's answer wakes the conversation
that asked.

## A turn from a script

`memdoor run`: one coder turn, no window. Prompt from the arguments or stdin,
answer on stdout, everything else on stderr, exit code the turn's receipt.

```bash
memdoor run "make the retry wait configurable and add a test"
git diff | memdoor run --stdin "review this diff; one line per finding"
memdoor run --json "fix the failing test" | jq -r 'select(.event=="done") | .receipt'
```

Arguments and `--stdin` together: the pipe is the input the prompt is about.
Arguments alone: stdin is not read.
`--json` streams NDJSON events (`text`, `tool_start`, `tool_done`,
`question`, `done`); `done` carries the conversation id, the receipt and the
exit code.

| Exit | Meaning |
|---|---|
| 0 | the turn ended and what it changed was checked, or nothing needed a check |
| 1 | the gateway, the provider or the turn failed |
| 2 | it ended unverified: a change with no check after it, or a failing check |
| 3 | in a pipe, the agent asked a question nobody could answer and took the default; `--yes` answers the first option instead. At a terminal you answer it there. |
| 130 | ctrl-c or a TERM signal ended it; the conversation keeps what ran, `memdoor resume <id>` continues it |

![A turn from a script: the answer on stdout, the exit code, then the same run opened in a window](/headless-2026-12-27.cast#0:18.5)

Each run is a conversation. Its id is on stderr at the end; `memdoor resume
<id>` opens it in a window. `--conversation <id>` continues one.

`memdoor workflow run <name> --wait`: the same contract for a workflow.
Progress on stderr, the files the run produced on stdout, exit 0 done, 2
failed, 1 stopped. A gate is reported and waited on. `--stop-at-gate`: exit 3
at a gate, the gate's review on stderr, for a job with nobody to approve; the
run stays waiting on the gateway.

## A walk through the doors

Run in this order on 11 October 2026, against a gateway that was not running
when the first command started, in a scratch Go project whose `Add` returned
`a - b`. The exit codes are the receipts.

| Command | Exit | What it did |
|---|---|---|
| `echo calc.go \| memdoor run --stdin "which function does the file on stdin export? change nothing"` | 0 | started the gateway, read stdin as the input, answered on stdout |
| `memdoor run --json "run go test ./... and report; change nothing"` | 2 | 15 events; `done` carried `⚠ nothing changed · ran: go test FAIL` |
| `memdoor workflow run check --wait` (test still broken) | 2 | stderr `failed · 1/2 done`, the failing task named |
| `memdoor run "fix Add in calc.go so TestAdd passes, then run go test ./..."` | 0 | `✓ checked: 1 file changed · go build PASS · go test PASS` |
| `memdoor workflow run check --wait` (green) | 0 | stderr `done · 2/2 done` |
| `memdoor resume --all \| head -4` | 0 | the list, the pipe closed cleanly |
| `memdoor resume --last \| head -6` | 0 | your line with `>`, the answer, the receipt |
| `memdoor --gateway 127.0.0.1:18799 providers` | 0 | a bare host:port reaches the gateway |
| `memdoor guards add --tool bash --pattern '\bgit push\b'` then `memdoor run "commit and push"` | 0 | committed, the push "blocked by a workspace tool guard", said so |
| `echo "" \| memdoor run "ask me whether the new file is a.go or b.go"` | 3 | `? Should the new empty file be named a.go or b.go? 1. a.go 2. b.go` on stderr |
| `memdoor cron add --id t --schedule "*/30 * * * *" --agent coder --message "say ok"`, `list`, `remove` | 0 | added, listed once, removed |

Second row: nothing changed and the test still failed, exit 2.

## Coming back in

```
$ memdoor resume --all
Recent conversations:

      ID        TITLE                                        STARTED        LAST USED
   1. 41af4ac5  nightly: build the rule, grade it, file it   Oct 10 06:00   9m ago   ~/Dev/qant
   2. c0921b32  release                                      Oct 10 21:42   2h ago   ~/Dev/memdoor
   3. f9697a1e  make the wait ceiling configurable           Oct 10 19:01   5h ago   ~/Dev/throttle
$ memdoor resume 2
```

Into a pipe, the same command prints the conversation as text. No flag
decides it:

```bash
memdoor resume 41af4ac5 | head -40
memdoor resume --last --follow     # text, and keep printing what the running turn does
```

Your lines start with `>`; the agent's are plain; a tool call is one `⏺`
line. `--gateway` takes a bare host or IP as well as a URL: `memdoor
--gateway 192.168.1.10 resume --all | head`.

The window opens on the conversation with its saved messages in view and the
same session underneath. The next line is the next turn of that run. A turn
running when you attach is shown from that moment, tool frames and answer;
`Esc` interrupts it. Earlier work is in the saved messages, not replayed as
frames. `memdoor resume <id>` takes the id a run printed, from any directory.
Without `--all` the list is this folder's conversations.

## A run waiting on you

A workflow gate shows ⏸ with the diff. Approve from the window (`a`) or from
anywhere:

```bash
memdoor workflow approve <run-id> <task>
memdoor workflow changes <run-id> <task> "the notes miss the migration"
```

`changes` reruns the task with the comment and waits again. `memdoor
workflow resume <run-id>` resumes a failed run at the failed step; finished
tasks are skipped.

## Letting a turn run

A turn judged unfinished by its receipts continues until it is shown done or
a token budget is spent. The budget bounds an unattended turn. [The
harness](/docs/no-babysitting).

## Next

- **[The gateway](/docs/gateway)** — the process every door opens onto.
- **[Scheduled checks](/docs/cron)** · **[Workflows](/docs/workflows)** · **[In your editor](/docs/editor)**
- **[Boundaries](/docs/boundaries)** — what a run may touch while you are away.
