# Channels and threads

A channel is a conversation with its own history and members. A window, a
`memdoor run` and a scheduled check each get one; you can also create one.

```bash
memdoor channels create engineering
memdoor channels list
memdoor channels add-member --channel engineering --actor agent:coder
memdoor channels members --channel engineering
```

`memdoor channels` has these four subcommands.

## Messages

```bash
memdoor agent --message "Start the migration" --channel engineering --agent-id coder
memdoor messages --channel engineering --limit 20
memdoor messages --channel engineering --before MESSAGE_ID --limit 20   # older ones
memdoor messages --channel engineering --include-threads                # with replies
memdoor messages --channel engineering --limit 200 | grep -i auth       # search
memdoor sessions clear --channel engineering
```

## Threads

A reply carries `parent_message_id`. The gateway sets it on an agent's answer
and on a spawned run's report. No CLI flag sets it.

A reply that is missing: `memdoor logs errors --since 1h`.

See also: [agents that mention each other](multi-agent-collaboration.md),
[the message format](../developers/CLIENT_API.md), [the CLI](../reference/CLI.md).
