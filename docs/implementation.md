# Implementation Guide

This document explains how the VM orchestrator is structured after the rubric-alignment rewrite.

## Design Shape

The prototype now uses four cooperating pieces:

1. `VM` rows hold coarse orchestrator truth.
2. `Operation` rows hold the current in-flight action and its durable checkpoint.
3. Provider rows hold durable external machine truth.
4. FSMv2 runs hold transition ordering, resume behavior, and transition history.

That split is deliberate. Current truth, current work, external truth, and workflow execution are related, but they are not the same thing.

## Responsibility Matrix

| Layer | Owns | Does not own | Why |
| --- | --- | --- | --- |
| `VM` row | scheduler-visible state, operator-visible lifecycle, resource attachments | transition history, provider side effects | keeps coarse truth compact and readable |
| `Operation` row | active intent, current phase, selected host, error code, FSM run version | durable provider reality, append-only history | answers "what is happening now?" |
| Provider row | fake external machine state (`running`, `stopped`, `deleted`) | scheduling truth, active-op policy | gives recovery something external to reconcile against |
| FSM run | transition ordering, retries, resume, history | operator truth and placement accounting | keeps mechanics in FSM without making reads depend on FSM internals |

## Persistence Model

BoltDB stores domain state through `internal/store`.

- `hosts`: fleet model loaded from config
- `vms`: coarse VM state and reservation fields
- `operations`: current operation records
- `provider_machines`: durable fake provider truth
- `active_ops`: one active operation per VM index
- `metadata`: currently global CPU overcommit ratio

FSM state is stored separately under `<data-dir>/fsm`.

## Provider Model

`internal/provider` implements a durable fake provider backed by the same BoltDB instance. It is intentionally small:

- `EnsureRunning(vm)` records that external boot completed
- `Stop(vm)` records that external stop completed
- `Delete(vm)` records that external deletion completed
- `Status(vmID)` loads the last durable provider truth

This is the main addition from the postmortem rewrite. Without it, recovery either had to over-trust the VM row or collapse into broad `in_doubt` outcomes.

## Command Flow

`internal/orchestrator.Service` is the application entry point.

- `CreateVM` creates the VM row and a succeeded `create` operation transactionally.
- `StartVM`, `StopVM`, and `TerminateVM` validate coarse VM state before starting workflows.
- The service enforces one active operation per VM.
- Reissuing the same active operation returns it.
- Conflicting active operations are rejected.

## Placement and Accounting

Placement lives in `internal/scheduler`.

- CPU is the only overcommitted resource.
- Memory and disk are hard constraints.
- Ranking is deterministic best-fit by leftover memory, then CPU, then disk, then host ID.
- Schedule-and-reserve happens in one Bolt write transaction.

The correctness boundary is the transaction, not an in-memory calculation. That is what makes concurrent starts safe in this prototype.

## Workflow Details

### Create

`create` remains command-owned. It has little recovery value in this prototype because it creates only local durable state.

### Start

`start` uses these durable checkpoints:

- `scheduling`
- `reserve_and_boot`
- `booted`
- `commit_running`

Behavior worth calling out:

- placement rejection uses error code `no_fit`
- internal scheduler/store/config failures use `system_error`
- reservation is persisted before boot begins
- boot success is mirrored into provider state before the VM row reaches `running`
- boot failure clears the reservation and lands the VM in `failed`

### Stop

`stop` uses these durable checkpoints:

- `stopping`
- `stopped_remote`
- `commit_stopped`

The important improvement is `stopped_remote`. It means the external stop side effect has already been durably recorded in provider state. Recovery can therefore distinguish "stop never made it out" from "stop happened but final coarse commit did not."

### Terminate

`terminate` uses these durable checkpoints:

- `cleanup_active`
- `stop_confirmed`
- `delete_confirmed`
- `commit_terminated`

`stop_confirmed` matters when a running VM is being terminated: the shutdown side effect may be known even if deletion is not. `delete_confirmed` means provider state already says the machine is gone; after that point recovery can safely converge to coarse state `terminated`.

## Recovery Behavior

Startup recovery lives in `internal/recovery`.

The recovery pass:

1. loads active operations
2. asks FSMv2 for active runs
3. matches operations to exact persisted FSM run versions when possible
4. reconciles orphaned operations using both operation phase and provider truth

Examples:

- orphaned start at `booted` + provider `running` => commit `running`
- orphaned stop at `stopping` + no provider stop => fail operation, leave VM `running`
- orphaned stop at `stopped_remote` + provider `stopped` => commit `stopped`
- orphaned terminate at `delete_confirmed` + provider `deleted` => commit `terminated`
- ambiguous post-side-effect window with no confirming provider truth => `in_doubt`

## Testability

The tests are intentionally layered.

- pure scheduler/model tests for local rules
- workflow tests for durable phase transitions
- recovery tests for restart windows
- provider tests for external truth persistence
- CLI smoke tests for user-facing behavior

This lets the project exercise crash recovery logic without a fleet, sockets, or mocks pretending to be a hypervisor.

## Alternatives Considered

- **All workflow state inside FSM only:** rejected because scheduler/operator reads should not depend on introspecting FSM storage.
- **No provider truth:** rejected because crash recovery could not distinguish pre-side-effect from post-side-effect windows well enough.
- **More elaborate fleet simulation:** rejected because the challenge valued correctness and explanation more than infrastructure realism.
