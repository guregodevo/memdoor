# Changelog

## Unreleased

### Added

- packet.ai (Token Factory) is a provider: `memdoor connect packet`, or `PACKET_AI_API_KEY`.
- A provider can name a second one that answers while it is unavailable: `"fallback": "provider:model"` in `~/.memdoor/providers.json`, or `MEMDOOR_FALLBACK`. On a `503` with `Retry-After` the call goes to the second at once, and back to the first when that time has passed. Off unless named.

### Changed

- `memdoor --help`, the first line of a window, `/help` and the `/` menu no longer mention remote control. `memdoor remote` and `/remote` work as before.
- `/help` and the `/` menu no longer list `/share` and `/unshare`: sharing on memdoor.ai is off.
- Every turn sends the same tools, so the provider's prompt cache holds from one turn to the next. The decision model no longer picks the tools per turn unless `decision_tool_routing` is set to `on`.
- On OpenRouter, EUrouter and AI/ML API, a model whose cache write is priced above its input is asked to cache the prompt: Claude, and some Qwen and OpenAI models today. A repeated prompt costs less; the first call costs up to 25% more.
- With a decision model connected, a correction that holds for the project ("no, we keep one function per file here") is now saved to its `AGENTS.md` and shown in the window; set `decision_keep_rules` to `off` to turn this off.
- With a decision model connected, the empty input suggests your next message after a turn, written from that turn; `Tab` puts it in the input. It costs one short model call a turn; set `decision_suggestion` to `off` to turn this off.
- Every decision goes to the first connected provider that serves Jev, ahead of the chat provider's own decision model.
- A connected local runtime that serves a decision model judges every decision while it is up; when it is down, the next connected provider does.
- A scheduled check's answers start with `Cron` in the window, in place of the clock icon.
- A scheduled check has one line in the window, with its run count: the next answer takes its place. A run with nothing to report reads "nothing to report yet".
- The agent can name a scheduled check, and the name heads its id (`pr-520-ci-4821`).
- A scheduled check that cannot do its task two runs in a row is stopped, and the conversation that scheduled it is told to do what is left.
- A turn that leaves a scheduled check running says so on its last line.

### Fixed

- A provider that answers `503` with a `Retry-After` of more than 30 s fails the step at once with its reason. The step slept up to a minute twice first.
- Windows, `memdoor run`, editor sessions and peer turns started in the same second each get their own conversation. All but one fell back to the shared `general` conversation, with the history of the launches that had before them.
- `/workflow` opens on the newest run, so an Enter there opens its graph and starts nothing. The list scrolls to fit the window, and a refresh keeps the selected row.
- A scheduled check runs as the agent that scheduled it, with its tools, and its answer wakes the conversation, on a workspace whose id is not its slug. It ran as the default agent there, with no shell.
- A check whose agent cannot be found stops and says so in the window, and an answer that could not wake the conversation says so too.
- A word such as `up`, `end` or `enter` that reaches the input in one burst (ssh, tmux, dictation) is typed, not taken for the key of that name.

## v1.512.0-wiki — 2026-10-06

### Added

- A `sweep` workflow that reads this repository against what Memdoor is today, writes every finding with the stale sentence and its exact replacement to a sweep report, stops at a gate for you to approve, and then applies the must-fix items, building and testing before it commits.

### Fixed

- `memdoor logout` now tells you that remote control and the hosted workflow state are off here while workflows keep running in this project, instead of claiming workflows are off on this Mac.
