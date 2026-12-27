# Memdoor docs

The open coding agent with Team Mode: cheap models, frontier results, on your
machine. Open source, Apache-2.0.

```
curl -fsSL https://memdoor.ai/install.sh | bash
export OPENROUTER_API_KEY=sk-or-...    # or any provider's key, or: memdoor connect
cd your-project && memdoor
```

## Start here

- **[What is Memdoor](/docs/what-is-memdoor)** — the short answer.
- **[Getting started](/docs/getting-started)** — install, key, first turn.
- **[Your key and the models](/docs/your-key)** — the ladder, pins, real prices.

## Open-weight models

- **[No key: run on an open-weight model](/docs/open-weight)** — memdoorllm on your machine, or Ollama, llama.cpp, vLLM, LM Studio; `memdoor connect local`; the window, the model, the team on your GPU.
- **[Team solve: the result](/docs/team-solve)** — five Qwen3.8-27B agents at 9.8 of 10 against Fable 5's 8.0, every run published.
- **[Team solve 35B: the result](/docs/team-solve-35b)** — a team of Qwen4-35B agents at 8 of 10, one answer at 6 of 10.

## Guides

- **[The TUI](/docs/tui)** — the screens, captured from a running session.
- **[In your editor](/docs/editor)** — the coder in VS Code, Zed or JetBrains (`memdoor acp`).
- **[Headless, then attached](/docs/headless)** — scheduled checks, workflows from CI, editor sessions: every run is a conversation you can come back into.
- **[In CI](/docs/ci)** — reviews, tests, failure explanations, issue triage and release notes with `guregodevo/memdoor-action`, on your key or on a model inside the runner.
- **[Boundaries](/docs/boundaries)** — what the agent may touch: writes in the project, `memdoor guards` rules, approval mode, gates.
- **[Models](/docs/models)** — picking and pinning a model.
- **[Agents and skills](/docs/agents-and-skills)** — who does the work, what tools they hold, how to extend them.

## Reference

- **[Slash commands](/docs/slash-commands)** — everything you can type in the TUI.
- **[Where your data goes](/docs/security)** — the hosts the binary can contact, and when; the decision model is a hosted model.
- **[CLI](/docs/cli)** — the commands, grouped by what you're doing.
- **[Configuration](/docs/configuration)** — environment variables, file locations, workspace resolution.

## Background

- **[How it works](/docs/how-it-works)** — the architecture, and where the decision model sits.
- **[Why](/docs/why)** — the argument, in full.

## Common questions

**Do you resell me tokens?** No. You hold the provider account and pay list
price.

**Does my code leave my machine?** The prompt and the excerpts a model reads
leave, to the provider you connected. Files, sessions and command output stay.
[Where your data goes](/docs/security) lists every host. Hosts of `:free`
models train on what they are sent.

**Is there a token or call limit?** No cap on tool calls. The decision model
ends a turn that has stopped making progress.
