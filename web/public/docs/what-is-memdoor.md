# What is Memdoor

The open coding agent with Team Mode: cheap models, frontier results, on your machine.
Five Qwen3.8-27B agents beat Fable 5 on LiveCodeBench Hard, every run published. Ollama, llama.cpp, or any key. One binary, no account.

`cd` into a project, run `memdoor`, type the task. It reads files, writes
patches, runs the build, fixes the errors.

- **Token optimization:** judged reads, a stop for stalled turns.
- **A single binary:** macOS, Linux, Windows, or a box over ssh.
- **A headless-first CLI:** prompt in, answer on stdout, exit code from the
  checks. [Every run is a conversation](/docs/headless) you can reopen.
- **[Workflows](/docs/workflows), the deterministic harness:** steps with
  output checks, approval gates, resume after failure.

A decision model sits in front of the chat model. It answers typed questions
(is this hit relevant, is the turn progressing) with a calibrated probability
in under half a second, and the harness acts on the answers.

## Team Mode

Shift+Tab flips the window from `auto` to `team`. In team, a turn is the
[team-solve](/docs/team-solve) workflow on this project and the model the
footer names: a single call first, then a team of fresh contexts when the
check fails, and the single call is kept when the team does no better.
[Team mode](/docs/team-mode) says how it works; [the result](/docs/team-solve)
has the runs.

## The three places it saves you money

- **Judged reads.** Search, file and log reads pass through the decision
  model. A judged search returns about a twelfth of grep's output (median
  over 59 searches), each hit with its probability.
- **The same tools every turn.** The tools open the prompt. Keeping them
  unchanged lets the provider's prompt cache hold across the conversation.
- **A stop instead of a cap.** No cap on tool calls. After each step the
  decision model judges progress; none, and the turn wraps up with what it
  has.

## What that measured

44 runs, 22 pairs: same tasks, same model, decisions off and on,
alternating, on the cheapest rung (10 October 2026). Three of four tasks
below. The fourth, a second code question (3 pairs, +10%), is in
[DECIDE.md](https://github.com/guregodevo/memdoor/blob/main/docs/features/DECIDE.md).

| The work | Without | With | Change |
|---|---|---|---|
| A question about this codebase (3 pairs) | 54,661 input tokens | 14,367 | **−74%** |
| An edit with a test, run green (3 pairs) | 64,274 input tokens | 69,746 | +9% |
| Ten one-file fixes, test green (10 pairs) | 37,374 input tokens | 41,621 | +11% |

22 of 22 passed under each condition: edits and fixes under `go test` on
their own copy, questions naming the right file. The saving is on reads
with something to judge; each mechanism errs toward sending too much.
Per-run variance on edits exceeds the effect, hence several pairs per row.

## Price

Free and open source (Apache-2.0), on [your key](/docs/your-key) at the
provider's list price. No code passes through memdoor.ai. Enterprise support:
hello@memdoor.ai.

## Next

- **[Getting started](/docs/getting-started)** — install to first turn.
- **[Your key and the models](/docs/your-key)** — the ladder, pins, prices.
- **[Why Memdoor](/docs/why)** — the argument in full.
