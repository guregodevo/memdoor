# MCP servers

The coder uses tools from MCP servers you connect: issue tracker, database,
docs, any service with an MCP server. Add one with `/mcp` in the TUI or
`memdoor mcp` in a shell.

![/mcp: a URL, a command line, a .mcp.json snippet, or the registry](/demo-mcp-2026-12-27.cast#0:7.4)

## Adding one

`/mcp` opens the panel; `a` (or `/mcp add`) opens one box. Paste:

- a URL, for an HTTP server: `https://mcp.linear.app/mcp`
- a command line, for a local server: `npx -y @modelcontextprotocol/server-github`
  (quotes respected; a leading `NAME=value` pair becomes part of its environment)
- a `.mcp.json` snippet, one server or several, as a README shows them

Or search the official MCP registry (`registry.modelcontextprotocol.io`,
public, no sign-in): `s` in the panel, `/mcp search <words>`, or
`memdoor mcp search <words>`. A result becomes the entry you would write:
a hosted server's URL, else `npx -y pkg@version`, `uvx pkg==version` or
`docker run -i --rm image`, with what it needs from you as `${VAR}` (a
required environment variable, a header such as `Bearer ${API_KEY}`).
Nothing secret is written; a missing value is named at connect. Only each
server's latest version is shown.

Transport follows from the paste. A name is suggested (`mcp.linear.app` →
`linear`, `@modelcontextprotocol/server-everything` → `everything`). Scope:
**this project** (`.mcp.json`, shared with the repo) or **every project**
(`~/.memdoor/mcp.json`). It connects at once and reports its tools, or the
failure and what to do. A server that asks for sign-in starts the sign-in.

A server that cannot run is not kept: the box reopens with your text and
the reason, so nothing is written that would fail for everyone who clones
the repository. One waiting for a variable (`${API_KEY}` unset) is saved,
and the panel names what to set.

## Signing in

An HTTP server that answers 401 needs sign-in, per the MCP authorization
spec: the challenge names the protected-resource metadata (RFC 9728), which
names the authorization server (RFC 8414 or OpenID; a server from before
RFC 9728 is its own). Memdoor registers as a public client (RFC 7591). You
approve in a browser with PKCE (S256) and the resource indicator (RFC 8707).

On screen: the browser opens, the link is in the transcript and on the
clipboard, a timer runs. The code returns to a listener on 127.0.0.1 (a
random port). Browser on another machine: paste the address it ends on.
Esc cancels.

Tokens: `~/.memdoor/mcp-tokens.json`, each encrypted with the master key
and keyed by server URL, so a committed `.mcp.json` carries no credential.
Refreshed five minutes before expiry. `/mcp logout <name>` forgets one. A
server whose config sends an `Authorization` header (an API key, `${VAR}`)
is not signed in to.

## The files

`.mcp.json` is Claude Code's format; an existing one works as is:

```json
{"mcpServers": {
  "linear": {"type": "http", "url": "https://mcp.linear.app/mcp"},
  "github": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-github"],
             "env": {"GITHUB_PERSONAL_ACCESS_TOKEN": "${GITHUB_TOKEN}"}}
}}
```

`${VAR}` and `${VAR:-default}` expand from the gateway's environment; a
missing one is named. A name in both files is the project's. Memdoor's
writes keep keys and fields it does not model. `"disabled": true` turns a
server off. The old HTTP+SSE transport (MCP 2024-11-05): a URL whose POST
is refused with 404 or 405 falls back to it; `"type": "sse"` goes straight
to it.

## Trust

A project's `.mcp.json` can start commands, and a repo may be freshly
cloned: its servers start only after your yes. At start the TUI opens the
panel on what the file would run; `y` (or `memdoor mcp trust`) allows it.
Trust covers the servers as they are: a changed command asks again; on or
off does not. Adding a server through Memdoor trusts the file only if it
was trusted or held nothing else.

## How the coder gets the tools

- The gateway runs the servers: started on a turn that needs them (an 8 s
  window; a slow one joins on a later turn), kept while used, closed after
  30 idle minutes, reconnected when their config changes, a failed one left
  alone for a minute.
- Tool names: `mcp__<server>__<tool>` (Claude Code's convention), within 64
  characters. Results come back as text: images described, resources
  inlined, 50,000 characters at most; an error result is an error.
- Resources: a server that offers them gives the coder
  `mcp__list_resources` and `mcp__read_resource` (Claude Code's two tools),
  not one tool per resource.
- An agent whose palette carries `mcp` gets them; the coder's does.
- Cost: every tool's schema travels on every request. The
  provider's prompt cache covers the repeats. With `decision_tool_routing`
  on, the decision model sends them only on the turns that need them.

## Prompts

A server's prompts are slash commands: `/<server>:<prompt>`, in the `/`
dropdown. Arguments in the declared order or as `name=value`; a missing
required one shows the usage. The filled prompt is sent as your message.

## Commands

| TUI | Shell | What it does |
|---|---|---|
| `/mcp` | `memdoor mcp` | every server and its state |
| `/mcp add <…>` | `memdoor mcp add <…> [--name n] [--everywhere]` | add, test, sign in if asked |
| `/mcp login <name>` | `memdoor mcp login <name>` | sign in |
| `/mcp logout <name>` | `memdoor mcp logout <name>` | forget the sign-in |
| `/mcp test <name>` | `memdoor mcp test <name>` | connect now, list the tools |
| `/mcp on\|off <name>` | `memdoor mcp on\|off <name>` | turn on or off |
| `/mcp remove <name>` | `memdoor mcp remove <name>` | delete it from its file |
| `/mcp trust` | `memdoor mcp trust` | let this project's servers start |
| `/mcp search <words>` | `memdoor mcp search <words>` | find servers in the MCP registry |
| (pick a result) | `memdoor mcp add --registry <name>` | add one from the registry |
| `/<server>:<prompt> [args]` | | run a server's prompt as your message |

Panel keys: ↑↓ move, enter signs in or tests, `a` add, `s` search the
registry, space on/off, `t` test, `o` sign out, `x` twice removes, `y`
trusts, esc closes.

## Not yet

Resource subscriptions and resource templates; prompt argument completion;
a tool list that changes while connected
(`notifications/tools/list_changed`) is picked up on the next connection.

→ **[Slash commands](/docs/slash-commands)**, **[The TUI](/docs/tui)**
