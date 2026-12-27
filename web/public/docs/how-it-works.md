# How It Works

A small server on your machine, the gateway, that the terminal talks to.
It runs the agent, its tools, memory and sessions. Model calls go to your
provider on your key. Everything else stays local.

## The architecture

```
  the window · memdoor run · the editor (memdoor acp)
  CI · cron · --gateway ssh://you@box · --gateway <box> --dir
          │
          ▼
  gateway on your machine (or the box) ──► tools · sessions · git
          │
          ├─► decision model (Jev)  — what to read, when to stop
          │
          └─► your provider key ──► the model that writes code
```

Decision model key: a decision key (`memdoor connect typesafe`), else the
OpenRouter key you code with. On a vendor key, a company's AI gateway or a
ChatGPT plan alone: off until a decision key is set. No code passes through
memdoor.ai.

## What happens in a turn

1. **Toolbox.** Every turn sends the same tools. They open the prompt, so
   the provider's prompt cache holds from one turn to the next
   ([measured](/docs/your-key#prompt-caching)).
2. **Judged reads.** Search, file reads and log reads pass through the
   decision model, which scores each hit, section or line against the task
   and returns the ones that count, with a probability each. A file small
   enough that judging would keep nearly all of it comes back whole.
3. **Edit and run.** Patches apply with exact context lines. Build and tests
   run. Real output is read back.
4. **Stop.** After each step the decision model judges progress. No progress:
   the turn wraps up with what it has and says so. No call cap.
5. **Meter.** Model served, tokens in and out, duration, appended to
   `~/.memdoor/meter.jsonl`, never rewritten.

## The models

Each agent has a ladder, cheapest rung first. The footer names the model and
the rung. `/model` pins another. What each request says about your data:
[Your key and the models](/docs/your-key#what-travels-and-what-does-not).

## Sessions

Persist across restarts. Compact when they grow (`/compact`). A derailed
turn is undone with `memdoor sessions rewind`, an operator command left out
of `--help`.
