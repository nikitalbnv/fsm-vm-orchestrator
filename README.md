# VM Orchestrator Prototype

This repository contains a small Go VM orchestrator prototype built around `github.com/superfly/fsm`.

It is a public systems design exercise focused on durable orchestration stages, deterministic placement, conservative crash recovery, and testability without a real fleet.

## Goals

- Model VM lifecycle transitions as durable checkpoints, not only happy-path steps.
- Persist coarse orchestrator truth, in-flight operation truth, and provider truth separately.
- Make placement deterministic and auditable.
- Recover conservatively after crashes while still converging when durable provider truth exists.
- Keep the whole system testable with BoltDB and a fake provider model instead of a running fleet.

## Non-goals

- Real hypervisor or guest management.
- Distributed consensus across orchestrator replicas.
- Optimal scheduling across a large fleet.
- Full Fly Machines control-plane simulation.

## Architecture

- `VM` rows are coarse operator truth: `created`, `running`, `stopped`, `failed`, `in_doubt`, `terminated`.
- `Operation` rows are durable current in-flight records for `create`, `start`, `stop`, and `terminate`.
- Provider rows model external machine truth separately from orchestrator truth: `running`, `stopped`, `deleted`.
- FSMv2 owns resumable execution for `start`, `stop`, and `terminate`.
- Hosts are loaded from JSON, persisted in BoltDB, and used for deterministic placement decisions.

## Why Three Layers Of Truth

- `VM` answers: what should operators and the scheduler currently believe?
- `Operation` answers: what action is in flight and which durable checkpoint has it crossed?
- Provider state answers: what external side effect has been durably observed outside the coarse VM row?

This split matters for crash recovery. If the process dies after a remote stop or delete, recovery should not have to guess based only on a partially updated VM row.

## Data Layout

- BoltDB buckets: `hosts`, `vms`, `operations`, `provider_machines`, `active_ops`, `metadata`
- FSM state directory: `<data-dir>/fsm`
- Orchestrator DB: `<data-dir>/orchestrator.db`

## Resource Model

- CPU: integer vCPU units
- Memory: MiB
- Disk: GiB
- CPU overcommit is configurable and persisted globally.
- Memory and disk remain hard host constraints.
- Stopped VMs release CPU and memory but keep durable disk placement on `disk_host_id`.
- Restarting a stopped or failed VM must reuse its durable disk host.

## Placement Policy

Placement is deterministic best-fit packing.

Feasibility checks:
- host must be schedulable
- enough effective CPU (`host.cpu * cpu_overcommit_ratio`)
- enough memory
- enough disk

Tie-break order:
1. least leftover memory
2. least leftover CPU
3. least leftover disk
4. lowest host ID

Why this order:
- memory is usually the tightest non-overcommitted runtime constraint
- CPU is intentionally elastic because of overcommit
- disk matters, but only on first placement because later restarts are pinned
- final host-ID tie break keeps results stable and easy to reason about in tests

## Placement Walkthrough

If a `2 CPU / 2048 MiB / 20 GiB` VM can run on both `host-b` and `host-c`, and both leave the same memory and CPU slack, the scheduler chooses the one with less leftover disk. If all leftovers match, it chooses the lexicographically lower host ID. That keeps repeated scheduling decisions stable across runs and removes hidden randomness from crash recovery.

## Durable Workflow Checkpoints

- `start`: `scheduling` -> `reserve_and_boot` -> `booted` -> `commit_running`
- `stop`: `stopping` -> `stopped_remote` -> `commit_stopped`
- `terminate`: `cleanup_active` -> `stop_confirmed` -> `delete_confirmed` -> `commit_terminated`

The important rule: phases named after side effects mean the side effect has already been durably observed in provider state.

## Crash Matrix

| Workflow | Durable phase | External side effect crossed? | Recovery action |
| --- | --- | --- | --- |
| `start` | `scheduling` | no | fail operation; leave VM coarse state unchanged |
| `start` | `reserve_and_boot` | reservation only | preserve reservation; move to `in_doubt` if provider truth absent |
| `start` | `booted` | boot yes | if provider says `running`, commit `running`; otherwise `in_doubt` |
| `stop` | `stopping` | maybe no | fail operation; leave VM `running` |
| `stop` | `stopped_remote` | yes | if provider says `stopped`, commit `stopped`; otherwise `in_doubt` |
| `terminate` | `cleanup_active` | maybe stop only | fail operation; prefer `in_doubt` over lying |
| `terminate` | `stop_confirmed` | stop yes | still not deleted; recovery remains conservative |
| `terminate` | `delete_confirmed` | delete yes | if provider says `deleted`, commit `terminated`; otherwise `in_doubt` |

## Error Handling

Errors are treated as first-class durable outcomes.

- Placement rejection uses operation error code `no_fit`.
- Internal scheduler/store/config failures use `system_error`.
- Boot failures land the VM in coarse state `failed` and clear reservations.
- Recovery ambiguity uses coarse state `in_doubt` instead of inventing fake certainty.
- Same-kind command retries reuse the existing active operation.
- Conflicting active operations fail before a new workflow starts.

## Test Strategy

The repository is designed to be testable without a real fleet.

- scheduler tests validate placement rules in isolation
- workflow tests validate durable phase changes and resource accounting
- recovery tests validate orphaned-operation handling after restart
- provider tests validate external-truth persistence in BoltDB
- CLI tests cover the demo surface

The fake provider is intentionally durable. Recovery can ask it what happened after a crash without requiring network mocks or real hosts.

## Alternatives Considered

- All-FSM ownership for `create`: rejected because it added workflow ceremony without meaningful recovery value.
- Append-only operation log: rejected for this prototype because current-state operations were simpler for command idempotency and active-op exclusivity.
- Spread scheduling: rejected in favor of deterministic packing because the exercise emphasized explainable placement over utilization heuristics.
- Orchestrator-only recovery with no provider model: rejected because it could only choose between overconfidence and blanket `in_doubt`.

## CLI Usage

```bash
go run ./cmd/orchestrator -data-dir /tmp/orchestrator -hosts testdata/hosts.json host list
go run ./cmd/orchestrator -data-dir /tmp/orchestrator -hosts testdata/hosts.json vm create vm-1 2 2048 20
go run ./cmd/orchestrator -data-dir /tmp/orchestrator -hosts testdata/hosts.json vm start vm-1
go run ./cmd/orchestrator -data-dir /tmp/orchestrator -hosts testdata/hosts.json vm stop vm-1
go run ./cmd/orchestrator -data-dir /tmp/orchestrator -hosts testdata/hosts.json vm terminate vm-1
go run ./cmd/orchestrator -data-dir /tmp/orchestrator vm list
go run ./cmd/orchestrator -data-dir /tmp/orchestrator op list
```

## Demo Flow

```bash
go test ./...
go run ./cmd/orchestrator -data-dir /tmp/orchestrator -hosts testdata/hosts.json host list
go run ./cmd/orchestrator -data-dir /tmp/orchestrator -hosts testdata/hosts.json vm create vm-1 2 2048 20
go run ./cmd/orchestrator -data-dir /tmp/orchestrator -hosts testdata/hosts.json vm start vm-1
go run ./cmd/orchestrator -data-dir /tmp/orchestrator vm list
go run ./cmd/orchestrator -data-dir /tmp/orchestrator op list
go run ./cmd/orchestrator -data-dir /tmp/orchestrator vm stop vm-1
go run ./cmd/orchestrator -data-dir /tmp/orchestrator vm terminate vm-1
```

## Docs

- `docs/implementation.md` - deeper architecture notes
- `docs/code-map.md` - file-by-file navigation
- `docs/postmortem.md` - design postmortem and lessons learned
