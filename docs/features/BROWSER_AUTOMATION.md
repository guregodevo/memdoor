# Browser automation

`memdoor chrome run` reads a script on stdin and runs it in one headless
Chrome session. Agents do the same through the `chrome` skill.

```bash
memdoor chrome run <<'EOF'
nav http://localhost:5173
wait 2
type input[type="email"] user@test.com
click button[type="submit"]
wait 3
console
snap /tmp/logged-in.png
EOF
```

## Commands

```
nav <url>              Navigate to URL (aliases: navigate, go)
wait <duration>        Wait (e.g., 1.5, 2s, 1500ms)
exec <script>          Execute JavaScript: an expression or a function (aliases: js, eval)
reload                 Reload page (alias: refresh)
snap <path>            Take screenshot (aliases: screenshot, screen)
snapshot               Take DOM snapshot (alias: dom)
click <selector>       Click element by CSS selector
type <selector> <text> Type text (React-compatible)
press <key>            Press key (Enter, Escape, Tab, etc.)
click-text <text>      Find and click element by text content
hover <selector>       Trigger mouseenter event on element
send                   Focus textarea and press Enter to send message
focus <selector>       Focus an element
console                Get console messages (alias: logs)
network                Get network requests (alias: requests)
```

`exec` runs a function in the page, the way chrome's `evaluate_script` wants
it. A bare expression (`exec document.body.innerText`) is wrapped as
`() => (…)`; a script the browser rejects as a syntax error (several
statements) is run again as `() => { … }`.

The browser is not a search engine: search engines answer a headless browser
with a bot challenge. Agents search with `web_search`
([WEB_SEARCH.md](WEB_SEARCH.md)).

## How it runs

The script goes through `chrome-devtools-mcp` (started with `npx`,
`tools/browser.go`). Each run has a profile of its own,
`/tmp/chrome-devtools-mcp-profile-<timestamp>`, so runs in parallel do not
share a login. `--timeout` is per command, 30 s by default.

## When it fails

| Seen | Do |
|---|---|
| A blank screenshot | `wait` after `nav` |
| Element not found | `snapshot` before the `click` or `type`, to read the page |
| A timeout | `console` and `network`, then a longer `--timeout` |
| Anything else | `memdoor logs query --regex "chrome_devtools\|browser" --since 5m` |

A password in a script comes from the environment: `type
input[type="password"] $PORTAL_PASSWORD`, with an unquoted `EOF`.
