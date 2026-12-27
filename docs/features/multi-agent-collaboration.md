# Agents that mention each other

`@name` in a message hands the turn to that agent. Its answer is a threaded
reply.

```bash
memdoor agent --message "@coder Build the login page" --channel dev --agent-id chief
```

| Limit | |
|---|---|
| Depth | Two agents: a person asks one, it asks another. The second one's mentions are dropped (`maxMentionDepth` in `pkg/shared/execution_context.go`, not configurable) |
| A person's message | Starts from zero |

A subtask that must report back is a spawned run (`sessions_spawn`), whose
result wakes the conversation that asked. An agent on another gateway is a
[peer](PEERS.md).

What happened to a mention:

```bash
memdoor logs query --regex "A2A|mention_depth" --limit 20 --since 5m
```

See also: [channels and threads](channels-and-threading.md),
[building agents](../developers/BUILDING_AGENTS.md).
