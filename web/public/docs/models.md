# Models

No model to pick at the start. Each agent has a ladder, cheapest rung first.
The footer names the model that answered and why.

## Your company's key

A company that approves vendors (Claude Code on an Anthropic key, Codex on
an OpenAI one, Gemini): Memdoor runs on that key. Nothing else leaves the
machine: no OpenRouter, no memdoor.ai, no catalogue, no web search. The
data path is the one your security team reviewed for those tools.

```
export ANTHROPIC_API_KEY=…            # or OPENAI_API_KEY / GEMINI_API_KEY
export MEMDOOR_MODEL=claude-sonnet-5  # OpenAI and Gemini need the model named
cd your-project && memdoor
```

A company AI gateway, with provider integrations in its UI and a provider
slug per model: two variables and the slug.

```
export AI_GATEWAY_BASE_URL=https://ai-gateway.example.com/ai
export AI_GATEWAY_TOKEN=…             # or any *_AI_GATEWAY_TOKEN your preset sets
export MEMDOOR_MODEL=my-provider-slug
```

Request: `POST <base>/v1/responses` with `{"model": "<slug>", "input": …}`,
as the gateway's own curl example, nothing else. `AI_GATEWAY_API=chat` for
chat/completions. A proxy in front of a vendor: `ANTHROPIC_BASE_URL`,
`OPENAI_BASE_URL`, `GEMINI_BASE_URL`. Cost-attribution tags:
`MEMDOOR_VENDOR_HEADERS="X-Team: data; X-Email: you@corp.example"`, on every
request. The gateway's first log line names the key serving it; `/model`
shows that one model. Workflows run locally with no memdoor.ai call. The
decision model stays off without a decision key. Every host the binary can
name, and when: [docs/SECURITY.md](/docs/security).

## Connect a provider

`memdoor connect` picks one, probes the key and keeps it. `/model <id>` works
across every connected provider; two with the same id:
`/model groq:qwen/qwen3.8-27b`. Each provider, its key and its fast model:
[Providers](/docs/providers).

## A local LLM with memdoorllm

`memdoor connect local` finds a model server on this machine, or installs
[memdoorllm](https://github.com/guregodevo/memdoorllm) and the model that fits.
No key. The whole path: [Run Memdoor on an open-weight model](/docs/open-weight).

## The catalogue, at real prices

An OpenRouter key sees the catalogue, with the list price per million
tokens:

```
memdoor model                        # each agent's ladder, first rung first
memdoor model search glm             # tool-capable models matching "glm", newest first
memdoor model providers z-ai/glm-5.3 # its hosts: precision, context, uptime, price
```

Models that cannot call a tool are left out: they cannot run an agent turn.

![/model: each agent's ladder at real prices; pin a rung or any model](/demo-model-2026-12-27.cast#0:4.3)

## Pinning one

In the TUI:

| Type this | What happens |
|---|---|
| `/model` | The ladder, the current rung, and the reason |
| `/model 3` | Pin rung 3; the pin stays for every new conversation until `/model auto` |
| `/model z-ai/glm-5.3` | Pin that model, cheapest qualifying host first |
| `/model z-ai/glm-5.3 throughput` | Pin it, fastest host first (`latency`, `price`, `default`) |
| `/model z-ai/glm-5.3 order baidu,morph` | Your own host order |
| `/model auto` | Hand the choice back to the ladder, and drop the kept pin |
| `/model-search sonnet` | Search the catalogue from the chat, then pin from the result |

A pin changes nothing else: same session, history, memory, tools. Footer:
`pinned by you`. Kept in `~/.memdoor/model.json` on the gateway; every new
conversation starts on it. A conversation with its own pin keeps that.

## What each turn cost

```
memdoor meter          # every turn: model served, tokens, duration
```

Appended to `~/.memdoor/meter.jsonl`, never rewritten. Check it against
the provider's invoice.

## Next

- **[Your key and the models](/docs/your-key)** — the ladder and the policy behind it.
- **[The TUI](/docs/tui)** — the screens.
