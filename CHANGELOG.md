# Changelog

## Unreleased

### Changed

- With a decision model connected, a correction that holds for the project ("no, we keep one function per file here") is now saved to its `AGENTS.md` and shown in the window; set `decision_keep_rules` to `off` to turn this off.
- With a decision model connected, the empty input suggests your next message after a turn, written from that turn; `Tab` puts it in the input. It costs one short model call a turn; set `decision_suggestion` to `off` to turn this off.
- Every decision goes to the first connected provider that serves Jev, ahead of the chat provider's own decision model.
- A connected local runtime that serves a decision model judges every decision while it is up; when it is down, the next connected provider does.
- A scheduled check's answers start with `Cron` in the window, in place of the clock icon.

### Fixed

- A scheduled check runs as the agent that scheduled it, with its tools, and its answer wakes the conversation, on a workspace whose id is not its slug. It ran as the default agent there, with no shell.
- A check whose agent cannot be found stops and says so in the window, and an answer that could not wake the conversation says so too.

## v1.512.0-wiki — 2026-10-06

### Added

- A `sweep` workflow that reads this repository against what Memdoor is today, writes every finding with the stale sentence and its exact replacement to a sweep report, stops at a gate for you to approve, and then applies the must-fix items, building and testing before it commits.

### Fixed

- `memdoor logout` now tells you that remote control and the hosted workflow state are off here while workflows keep running in this project, instead of claiming workflows are off on this Mac.
