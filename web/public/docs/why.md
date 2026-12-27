# Why Memdoor

Four priorities: token optimization, a single binary, a headless-first CLI,
durable workflows. Runs on your machine or over SSH on another, on your key.

## 1. Token optimization

The waste: a whole file when three functions mattered, every search hit
when two did, a whole log when ten lines answered. That text stays in the
conversation and is resent on later calls.

The fix: a decision model filters search hits, file sections and logs
against the task, and ends a stalled turn.
[Measured](/docs/what-is-memdoor): 74% fewer input tokens on a codebase
question, no saving on edits.

## 2. Single binary

No Docker, no Python. A small gateway in the background keeps conversations
and schedules. `memdoor --gateway ssh://you@box` puts it on another host,
where work continues when the laptop disconnects. See
[The gateway](/docs/gateway).

## 3. CLI, headless first

`memdoor run "<prompt>"` writes the answer to stdout and exits with a code
from its checks, for shell scripts, CI and cron. Start unattended, join later.
See [Headless, then attached](/docs/headless).

## 4. Durable workflows

Steps run as a graph. A step is done when its target check passes, whatever
the model says. A failed run resumes at the failed step. See
[Workflows](/docs/workflows).

## Next

- **[What is Memdoor](/docs/what-is-memdoor)** — the product and how it works.
- **[Getting started](/docs/getting-started)** — install to first turn.
- **[Your key and the models](/docs/your-key)** — provider accounts and prices.
