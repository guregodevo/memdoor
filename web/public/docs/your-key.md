# Your key and the models

One environment variable is the setup:

```bash
export OPENROUTER_API_KEY=sk-or-...    # or ANTHROPIC_API_KEY, OPENAI_API_KEY, GEMINI_API_KEY, DEEPSEEK_API_KEY, …
```

Or `memdoor connect`, which probes a key and keeps it. Put the key in the
shell profile or a `.envrc`. Any `memdoor` command starts the gateway.
`memdoor providers` lists providers, connected or not, and the one
answering. Turns go from your machine to the provider at list price. No
code passes through memdoor.ai. No seat, no account.

## The ladder

Each agent has a ladder of models, cheapest rung first. A conversation
starts on rung 1; the footer says so:

```
  ⎇ main  ·  z-ai/glm-5.3-flash  ·  rung 1/3 · first rung · held for this session
```

The coder's ladder today:

| Rung | Model |
|---|---|
| 1 | GLM 5.3 Flash |
| 2 | DeepSeek V4.1 Flash |
| 3 | GLM 5.3 |

Prices change daily and differ by host, so none is quoted here. `/model`
shows today's per host; `memdoor model search` prints the catalogue's. Most
turns finish on rung 1.

## Choosing a model yourself

```bash
memdoor model                        # each agent's ladder, first rung first
memdoor model search glm             # the catalogue: tool-capable models, newest first, real prices
memdoor model providers z-ai/glm-5.3 # who serves it: precision, context, uptime, price
```

In the terminal:

- `/model`: the model answering and its ladder
- `/model 3`: pin rung 3 (`rung 3/3 · pinned by you`). Kept in
  `~/.memdoor/model.json`; every new conversation starts on it
- `/model z-ai/glm-5.3 price`: pin a catalogue model, cheapest host first.
  Other orderings: `throughput`, `latency`, `default`
- `/model z-ai/glm-5.3 order baidu,morph`: your host order
- `/model auto`: back to the ladder; drops the kept pin
- `/model-search sonnet`: find a model to pin, with its price

Any tool-capable model a connected provider lists can be pinned. A pin by
id goes to the provider that lists it. Models that cannot call a tool are
left out: they cannot run an agent turn.

## What travels, and what does not

Every request: `data_collection: deny` and `require_parameters`. A host that
might train on your code or drops the tool schema does not serve you.
Exception: a `:free` model, pinned or the one an OpenRouter account with no
credit answers on. Free endpoints exist only on hosts that train, so the
request says `allow`; Memdoor says so at the pin or when the key is
connected. Keep private code off it. Hosts known to train on paid inputs
are excluded from the ladders.

Stays on your machine: files, sessions, memory, every command's output.
Leaves: the prompt and the excerpts a model needs. With the decision model
on, fewer excerpts.

## Prompt caching

Every call resends the conversation. Providers cache a repeated prompt and
bill the cached part at a lower price, often a tenth of the input price. The
cache matches from the first token, and the tools come first.

- **The same tools every turn.** A changed tool list loses the cache of the
  whole conversation.
- **Cache markers.** Some models cache only what the request marks. Memdoor
  marks the prompt on Anthropic. On OpenRouter, EUrouter and AI/ML API it
  marks a model whose listed cache-write price is above its input price.
  Claude is one. Other providers cache without markers.
- **The cost of a write.** On Claude a write costs 1.25x the input price. A
  prompt sent only once costs more with a marker than without.

Measured on 27 December 2026. Four-turn coding conversations, two for each
setup, one on Vercel. "Tools per turn" is the earlier default: a decision
model picked the tools each turn. The share is what the cache held on the
first call of turns 2 to 4.

| Provider | Model | Tools per turn | Same tools | Estimated cost |
|---|---|---|---|---|
| Anthropic | Claude Haiku 5.5 | 71% | 98% | −11% |
| EUrouter | Claude Haiku 5.5 | 56% | 98% | −28% |
| AI/ML API | Claude Haiku 5.5 | 56% | 98% | −19% |
| xAI | Grok 4.3 | 31% | 98% | −36% |
| Gemini | Gemini 3.5 Flash Lite | 26% | 77% | −27% |
| LLM Gateway | DeepSeek V4.1 Flash | 75% | 96% | −21% |
| DeepSeek | DeepSeek Flash | 70% | 91% | −15% |
| Groq | GPT OSS 120B | 64% | 96% | −5% |
| OpenAI | GPT-6 Luna | 54% | 98% | no change |
| packet.ai | DeepSeek V4.1 Flash | 76% | 99% | no listed price |
| Vercel AI Gateway | DeepSeek V4.1 Flash | 32% | 98% | not comparable: one conversation |
| Baseten | GLM 5.3 Flash | 46% | 96% | not comparable: rate limited |

On OpenRouter, three conversations for each setup. The share is over all
calls, the cost is what OpenRouter reported:

| Model | Tools per turn | Same tools | Cost |
|---|---|---|---|
| Claude Haiku 5.5 | 75–79% | 91–92% | $0.0237 to $0.0178 (−25%) |
| Qwen3.6 Plus | 81–86% | 93–94% | $0.0634 to $0.0469 (−26%) |

Limits of these figures:

- Estimated costs use list prices. They move with the number of calls the
  model makes.
- A cache can miss with nothing changed. A later run on Groq held 43%.
- A first turn sends more tools. On Claude it cost about 11% more, which a
  one-turn conversation does not earn back.
- The ChatGPT plan and Claude on Vercel were not measured.

Your own figures: `cached_tokens` beside `input_tokens` on each line of
`~/.memdoor/meter.jsonl`.

## What it saved you

```
memdoor savings          # this month, from your own turns
```

Counts judged reads and turns ended for want of progress, priced at the
cheapest model you ran: a floor. Ledger: `~/.memdoor/savings.jsonl`, append-only. `/usage` shows the
same in the terminal.

## The decision model

Judged reads and the stop come from a decision model
(Jev, by TypeSafe). Free, on your key. On with an OpenRouter key, or with a
decision key (`memdoor connect typesafe`, or `MEMDOOR_SYSTEMONE_API_KEY`)
next to any chat provider. With neither: nothing judged, every tool returns
its full output.

## Next

- **[Getting started](/docs/getting-started)** — install to first turn.
- **[The TUI](/docs/tui)** — the screens and the keys.
- **[How it works](/docs/how-it-works)** — where each part sits.
