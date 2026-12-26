---
name: graceful-shutdown
description: The gateway's stop order and the rules it keeps — what the phases are, which wait may not be unbounded, which step must come last, and how a shutdown bug shows up in gateway.log
user-invocable: true
disable-model-invocation: false
---

# Graceful shutdown (the gateway's stop order)

`gateway/server_lifecycle.go`, `Start`, one goroutine runs the phases on
`<-ctx.Done()`. `cmd/cli/cmd/gateway.go` cancels that ctx on SIGINT/SIGTERM.
The order is the playbook: a change that moves a step, adds a wait, or calls a
component after its owner is closed breaks the process at exit.

## The phases, in order

| Phase | Step | Why here |
|---|---|---|
| 1 | stop cron scheduler, stop channel adapters, `cancelAllWork()` | no new work; running turns and workflow runs are interrupted, not waited for |
| 2 | `notifyClientsShutdown()` | clients hear it before their sockets die |
| 3 | `drainQueuesWithTimeout(shutdownDrainTimeout)` | only the ones finishing their last write are left |
| 4 | stop A2A, `queueManager.StopWithin`, `agent.Close()`, subagent persist | each wait has a limit |
| 5 | `srv.Shutdown` (5s ctx, then `srv.Close`), `remoteRelay.Shutdown` | free the port |
| 6 | `logs.CloseGlobalLogger()` | flush the log buffer to sqlite |
| 7 | `repoFactory.Close()` | LAST: the logger writes through the database |

## The rules

- **A wait is never unbounded.** Every step has a limit (`shutdownDrainTimeout`
  5s, `srv.Shutdown` 5s) and a `hardStop` timer exits the process at
  `shutdownHardLimit` 20s. A turn or a stream that never returns must not hold
  the process, the port and the database for good (#224).
- **The logger closes before the database.** `logs.CloseGlobalLogger()` is
  phase 6, `repoFactory.Close()` phase 7. Closing the handle in phase 5 cuts
  off the very flush phase 6 exists to perform.
- **The logger is closed while work is still unwinding.** `cancelAllWork`
  interrupts turns and runs; their goroutines log their last line after phase
  6. `logs.New` therefore answers a *closed* logger with a detached stderr
  logger (`detachedLogger` over `consoleStorage`) instead of panicking. Panic
  stays for a logger that was never initialized — that is a startup ordering
  bug, not a shutdown.
- **`shutdownWG.Wait()` after `srv.Serve` returns.** `srv.Shutdown` unblocks
  `Serve` in the main goroutine; without the Wait, main returns and the
  process exits before phase 6 flushes (the comment at the top of the goroutine
  says this).
- **Interrupt, do not wait.** `cancelAllWork` (`gateway/server.go`) cancels
  every `runCancels` entry and every running workflow run; a run waiting at a
  gate is not in flight.

## A shutdown bug looks like this

`gateway.log` is the place to look (`./memdoor logs query --regex ...`,
`grep` the tail of `gateway.log` for the last `=== gateway start ===` block).

```
Shutting down...
panic: global logger not initialized - call InitGlobalLogger first
memdoor/gateway.(*AgentRuntime).emitContextUpdate(...)
memdoor/gateway.(*Server).triggerWorkflow.func1()
```

The "Shutting down..." line comes from the signal handler right before
`cancel()`, so a panic *after* it is a late caller hitting a closed owner —
phase 6 closed the logger, the interrupted goroutine logged anyway. A hang
after it is an unbounded wait (fix the limit, not the timeout value).

## Check it

```
go build ./...
go test ./gateway/ ./gateway/logs/ -count=1     # shutdown_cancel_test.go pins the interrupt rules
```

`gateway/shutdown_cancel_test.go` holds the rules that must not regress:
`cancelAllWork` interrupts turns and runs, and `workInFlight` counts a run's
own step once (a run at a gate is not in flight). Add a case there for a new
shutdown rule.
