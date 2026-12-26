# Memdoor Documentation

**Choose your path: Developer or AI Agent**

Memdoor is a terminal layer over the models you already pay for, with a
decision model in front of them to cut the bill: Jev judges what each tool
returns, which rung of the model ladder a conversation needs, and when a
turn has stopped making progress ([DECIDE.md](features/DECIDE.md),
[ADR-0015](adr/0015-decisions-through-jev-on-openrouter.md)). Chat goes
through a provider on the person's own key (OpenRouter, a vendor, a company
AI gateway, or one added with `memdoor connect`).
Pro is remote control and the hosted workflow state on memdoor.ai. The CLI and TUI are the product; the web UI is login/admin.
The coder uses the person's MCP servers ([MCP.md](features/MCP.md), 2026-10-01) and runs
on any provider's key — the company's gateway, Anthropic, OpenAI, Gemini, Groq, xAI, DeepSeek,
Baseten or OpenRouter ([PROVIDERS.md](features/PROVIDERS.md), 2026-10-02). The plan for the quarter is
[ROADMAP.md](ROADMAP.md).

---

## Get started

- **[Top-level README](../README.md)** — One-paragraph pitch + 60-second install
- **[GETTING_STARTED.md](../GETTING_STARTED.md)** — Zero-to-first-session walkthrough
- **[CLI Reference](reference/CLI.md)** — Every command, every flag

---

## For Contributors

**Want to CONTRIBUTE to Memdoor? Start here:**

- **[CONTRIBUTING.md](../CONTRIBUTING.md)** — What is welcome, the CLA, building and testing
- **[Pull request template](../.github/PULL_REQUEST_TEMPLATE.md)** — What every pull request carries: description, issue, type of change, test results, validation, checklist

### Developer Resources

- **[Architecture](reference/ARCHITECTURE.md)** — System design and DDD patterns
- **[Client API](developers/CLIENT_API.md)** — REST & WebSocket API reference
- **[Building Agents](developers/BUILDING_AGENTS.md)** — Create custom AI agents

### Architecture Deep Dives

- **[The gateway and its doors](architecture/GATEWAY_AND_DOORS.md)** — the process that owns the work; window, ssh, headless, phone, peers
- **[The turn loop](architecture/TURN_LOOP.md)** — one turn from message to answer: queue, toolbox, guards, approval, wake
- **[Model routing](architecture/MODEL_ROUTING.md)** — every request through a provider; pins, the decision model, windows as data
- **[Multi-agent architecture](architecture/MULTI_AGENT_ARCHITECTURE.md)** — agents, per-agent sessions, mentions, subagents, peers
- **[Execution Context](architecture/EXECUTION_CONTEXT.md)** — Session metadata flow
- **[Config System](architecture/CONFIG_SYSTEM_DESIGN.md)** — JSON5 + `$include` loader
- **[Agent Sandbox Security](architecture/AGENT_SANDBOX_SECURITY.md)** — Tool-level isolation
- **[Always-Valid Pattern](architecture/ALWAYS_VALID_PATTERN.md)** — Constructor factories that fail fast
- **[ADRs](adr/)** — [0015 decisions on the person's own key](adr/0015-decisions-through-jev-on-openrouter.md) · [0018 hue is what, luminance is how much](adr/0018-hue-is-what-luminance-is-how-much.md) · [0019 workflows run on mario](adr/0019-workflow-runs-on-mario.md) · [0020 every request through a provider](adr/0020-every-request-through-a-provider.md) · [0021 the gateway owns the work](adr/0021-the-gateway-owns-the-work-every-door-is-free.md) · [0022 a wake, not a heartbeat](adr/0022-a-wake-not-a-heartbeat.md) · [0023 peers](adr/0023-peers-a2a-across-gateways.md)

---

## For AI Agents

### Agent Resources

- **[Client API](developers/CLIENT_API.md)** — REST & WebSocket APIs
- **[Skills](reference/SKILLS.md)** — Skill resolution, editing, seeding, self-extension

---

## Reference Documentation

Complete technical reference (`docs/reference/`):

- **[CLI Reference](reference/CLI.md)** — All CLI commands and options
- **[Architecture](reference/ARCHITECTURE.md)** — System design, DDD, patterns
- **[Authorization](reference/AUTHORIZATION.md)** — Channel ACL, roles, permissions
- **[Logs](reference/LOGS.md)** — Structured logging and debugging
- **[Queue](reference/QUEUE.md)** — Message queuing and concurrency
- **[Skills](reference/SKILLS.md)** — Skill resolution, editing, seeding, self-extension
- **[Gateway reference](reference/gateway/README.md)** — configuration, the WebSocket protocol, agent execution, troubleshooting

---

## Features

Feature-focused walkthroughs (`docs/features/`):

- **[Authentication](features/authentication.md)**
- **[Browser Automation](features/BROWSER_AUTOMATION.md)** — `memdoor chrome run` DSL
- **[Channels & Threading](features/channels-and-threading.md)**
- **[Decisions](features/DECIDE.md)** — Jev through OpenRouter: jgrep / jread / jlogs, per-turn tool routing, the message gate
- **[Scheduled checks and cron jobs](features/cron-jobs.md)** — the coder's own `cron` tool, and `memdoor cron add`
- **[Workflows](features/WORKFLOWS.md)** — a DAG of agent tasks from a sentence, on mario (free; the hosted run state is Pro)
- **[MCP servers](features/MCP.md)** — `/mcp`: the person's servers, OAuth, the registry
- **[Providers](features/PROVIDERS.md)** — each provider with its own model list, `/connect`, the company gateway, attribution
- **[Hooks](features/HOOKS.md)** — Memdoor's own hooks beside `tool_guards`
- **[Remote control](features/REMOTE.md)** — the terminal on your phone, sealed end to end; `/share`
- **[Web search](features/WEB_SEARCH.md)** — OpenRouter's search tool on the person's key
- **[Hashline edits](features/HASHLINE.md)** — line-anchored edits as an alternative to the patch format
- **[Direct Messages (E2E)](features/DIRECT_MESSAGES_E2E.md)**
- **[Multi-Agent Collaboration](features/multi-agent-collaboration.md)** — `@mention`-based A2A
- **[Secrets](features/secrets.md)** — Credentials and SecretRef resolution
- **[Stdin Piping](features/stdin-piping.md)** — pipe logs/diffs into agents
- **[Thinking Mode](features/thinking-mode.md)**

---

## Roadmap & Strategy

- **[Roadmap](ROADMAP.md)** — the quarter plan; features are [issues](https://github.com/guregodevo/memdoor/issues) labelled `now` and `next`
- **[ADRs](adr/)** — the decisions still in force; the index is above

---

## Advanced / Internal

- **[Memory Tool](MEMORY_TOOL.md)**
- **[Secure Credentials](SECURE_CREDENTIALS.md)**

---

## Testing

- **`make test`** — the whole Go suite (`go test ./...`); `make test-verbose` for `-v`
- **`make check`** — `go vet`, then `go mod tidy`, failing on a change to `go.mod`/`go.sum`
- **`make check-fmt`** — `gofmt -l .` must print nothing (what CI runs)
- **`make scan`** — fails on a secret, a personal path or a private host; the pre-push hook runs it after `make hooks`
- **`make test-a2a`** — the agent-to-agent suite alone (`go test ./gateway/a2a -v`)
- **`make build`** — the binary; `make install` builds it the way `scripts/install.sh` does
- **CI** — [`.github/workflows/lint.yml`](../.github/workflows/lint.yml) (build web, `check-fmt`, `vet`, full suite + `make install`) on every push and pull request; [`e2e.yml`](../.github/workflows/e2e.yml) runs one real coder turn on Linux and Windows
- **By hand** — `make build`, then `./memdoor agent --message "test" --channel test2 --agent-id chief`; `./memdoor logs errors`; `./memdoor chrome run` after a UI change

---

## Need Help?

- **GitHub Issues** — [Report bugs](https://github.com/guregodevo/memdoor/issues)
- **Top-level README** — [`../README.md`](../README.md)

---
