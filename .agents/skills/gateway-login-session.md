---
name: gateway-login-session
description: When ssh dies with "No user exists for uid 501" and DNS, gh and the keychain fail together, the gateway has lost the macOS login session (memdoor#500) - check /api/status, restart the gateway, do not debug ssh keys
user-invocable: true
disable-model-invocation: false
metadata:
  openclaw:
    emoji: "\U0001F511"
    skillKey: gateway-login-session
    always: false
    os:
      - darwin
---

# A gateway that lost its macOS login session (memdoor#500)

A gateway started from a terminal window keeps that window's login session. When
the window (or the terminal app) goes away, the gateway keeps answering, and so do
its agents, but the user lookup, DNS, certificate checks and the keychain are
services reached through that session and fail together.

## Recognise it

The symptoms come at once and point in different directions:

| Check | What you see |
|---|---|
| `ssh -T git@github.com` | `No user exists for uid 501` (for every host, even `ssh root@127.0.0.1`) |
| `curl -s https://github.com` | `Could not resolve host` (while `dig github.com @<nameserver>` still answers) |
| `gh auth status` | TLS verify error, `x509: OSStatus -26276`, even with a fresh token |
| `git credential-osxkeychain get` | `failed to get: -50` |
| `python3 -c 'import pwd; pwd.getpwuid(501)'` | uid not found |

If **just one** of those fails, it is not this: a `uid 501` error alone with DNS
and `gh` fine is a broken shell, a DNS error alone is the network. It is this
when the uid lookup, DNS and TLS fail together in a shell whose terminal window
is healthy.

## Check the gateway

On this machine the gateway says it about itself (`gateway/login_session.go`):

```
curl -s http://127.0.0.1:8080/api/status
# {"status":"ok","pid":4242,"login_session_lost":true,...}

./memdoor gateway status        # prints the lost-session line and the pid
./memdoor doctor                # X login session: the gateway (pid N) lost the login session...
```

`login_session_lost` is read from `/usr/bin/id -un` in a child process (it prints
the uid number when the name cannot be answered, and exits 0); it needs no
network, so an offline laptop is not reported. macOS only.

## Fix it: restart the gateway from a live window

The last item of the issue is the health check: after the restart, from an agent
under the gateway, `ssh -T git@github.com` and `gh auth status` must work again.

```
./memdoor gateway status          # prints the line and the pid
kill <pid>                        # the port closes
./memdoor gateway                 # start it again from a window opened NOW (fresh session)

# installed service (launchd): the service restarts under launchd's own session
memdoor gateway install           # or, when already installed:
launchctl kickstart -k gui/$(id -u)/ai.memdoor.gateway
```

`memdoor gateway` is the foreground command (there is no `memdoor gateway start`);
`memdoor gateway install` writes the plist and starts it. A restart in place
(`restart_in_place` in `/api/status`, the gateway re-execs itself) keeps the session
it already has and does not fix it. The launchd plist runs the gateway under
launchd's own session - the durable fix - and passes `--env-file ~/.memdoor/env`
because launchd reads no `EnvironmentFile`.

## What not to do

- Do not debug ssh keys, re-add the key to GitHub, or run `gh auth login` again:
  a new terminal on the same machine works while the gateway's shell does not.
- Do not route around it (writing a branch or PR through the GitHub REST API) -
  see the memdoorllm git skill's note; the API-built commit loses the file mode.
- The gateway does not self-heal: tell the person which pid, and what to run.
