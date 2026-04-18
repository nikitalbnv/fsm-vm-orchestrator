# Implementation Guide

This document explains how the VM orchestrator is structured today and how the main pieces fit together.

## Design shape

The prototype uses three layers of state:

1. `VM` rows hold coarse current truth: `created`, `running`, `stopped`, `failed`, `in_doubt`, `terminated`.
2. `Operation` rows hold the current in-flight action for a VM: `create`, `start`, `stop`, `terminate`.
3. FSMv2 runs hold transition-by-transition execution state and retry/resume behavior for `start`, `stop`, and `terminate`.

That split keeps operator-facing state simple while still giving each lifecycle action an explicit workflow.

## Responsibility matrix

| Layer | Owns | Does not own | Why |
| --- | --- | --- | --- |
| `VM` row | coarse current truth, durable resource attachment, scheduler-visible state | transition history, retries, detailed per-step execution | keeps operator reads and scheduler reads small and stable |
| `Operation` row | current in-flight action, current phase, selected host, failure context, exact FSM run version | append-only history, final operator truth independent of VM row | gives one durable place to answer "what is happening right now?" |
| FSMv2 run | transition ordering, retries, resume, transition history | coarse resource truth, active-op exclusivity policy | lets workflow mechanics stay in FSM without making scheduler truth depend on FSM internals |

This separation is deliberate. One of the main design goals in this challenge is avoiding overlap between current truth, current work, and execution history.

## Persistence model

Domain state is stored in BoltDB through `internal/store`.

- `hosts` bucket: persisted fleet hosts loaded from config
- `vms` bucket: coarse VM state and reservation fields
- `operations` bucket: current operation records
- `active_ops` bucket: one active operation per VM index
- `metadata` bucket: currently stores global CPU overcommit ratio

FSM state is stored separately under the configured FSM directory. The CLI places it under `<data-dir>/fsm`, while the domain BoltDB lives at `<data-dir>/orchestrator.db`.

## Command flow

`internal/orchestrator.Service` is the main application entry point.

- `CreateVM` creates the VM row and a succeeded `create` operation transactionally.
- `StartVM`, `StopVM`, and `TerminateVM` first validate coarse VM state.
- The service enforces one active operation per VM.
- Reissuing the same operation returns the existing active operation.
- Conflicting active operations are rejected before a new FSM run starts.

`create` is intentionally different from the other commands. Earlier iterations treated it as FSM-backed too, but that created architectural overlap without buying much for this prototype because create has no meaningful external side effect to recover. The current shape keeps `create` simple and keeps FSM complexity focused on the lifecycle actions that actually need it.

## Placement and accounting

Placement lives in `internal/scheduler` and is intentionally deterministic.

- CPU is the only overcommitted resource.
- Memory and disk are hard feasibility constraints.
- Ranking is best-fit by leftover memory, then CPU, then disk, then host ID.
- The store owns the schedule-and-reserve path in one Bolt write transaction.

That last point is important: scheduling is not "calculate in memory, then persist later." The correctness boundary is the store transaction. That is what makes concurrent starts against one BoltDB safe.

Current accounting behavior is important to understand:

- The VM row always keeps its requested disk size until terminate.
- Once a VM has been placed, `disk_host_id` keeps the durable host that owns its disk.
- CPU and memory are only charged while the VM has an active reservation.
- Host disk usage is charged to `disk_host_id` even while the VM is stopped.
- A stopped VM therefore releases CPU and memory but still consumes disk on its prior host.

## Workflow details

The workflow engine is implemented in `internal/workflow`.

### Create

`create` is intentionally command-owned now. The service writes the VM row and a succeeded `create` operation in one transaction, instead of trying to make FSMv2 own a low-value create path.

### Start

The start workflow carries the most orchestration logic:

- `scheduling`
- `reserve_and_boot`
- `commit_running`
- `cleanup_failed_start`
- `complete`

Important semantics:

- no-fit fails only the operation, not the VM coarse state
- host choice, feasibility, and reservation commit happen in one durable store transaction before boot starts
- boot failure clears reservation and marks the VM `failed`

The start workflow is where most of the orchestrator's correctness lives. It is the workflow that changes scheduler-visible reservations, so its durable milestones are intentionally narrow and explicit.

### Stop

The stop workflow is simpler:

- `stopping`
- `commit_stopped`
- `complete`

If stop fails, the operation fails but the VM remains `running`.

### Terminate

Terminate performs final cleanup and ends the VM lifecycle:

- `cleanup_active`
- `commit_terminated`
- `complete`

If the VM is active, terminate performs stop-like cleanup before clearing assignment and reservation fields and marking the VM `terminated`.

## Recovery behavior

Startup recovery lives in `internal/recovery` and runs when workflow-enabled services start.

The recovery pass:

1. loads active operation rows
2. asks FSMv2 for active runs for each VM id
3. matches operations to exact persisted FSM run versions when available, and backfills the version if a single unambiguous active run exists
4. conservatively fails orphaned operations

Special handling exists for orphaned side-effecting operations:

- orphaned `start`, `stop`, or `terminate` work that may have crossed an external side-effect boundary moves the VM into coarse state `in_doubt`
- reconciliation preserves reservation and assignment state in ambiguous cases instead of freeing capacity blindly

This avoids lying about scheduler accounting or VM truth after crash windows that cannot be resolved locally.

## Recovery examples

### Start crash after reservation commit

If `start` reserved capacity durably and then the process died before the VM row reached `running`, the orchestrator cannot safely claim either "start definitely failed" or "start definitely succeeded." The VM therefore moves to `in_doubt` and keeps its reservation/accounting visible.

### Stop crash after guest shutdown attempt

If `stop` may already have crossed the external shutdown boundary but the final coarse commit did not persist, the system again cannot prove truth. Recovery fails the orphaned operation and moves the VM to `in_doubt` instead of leaving a misleading `running` state.

### Stale FSM run vs current operation

Recovery does not trust action name alone. The `Operation` row stores the exact FSM run version, and recovery matches that durable identity. This prevents an old `start` run from accidentally making a newer orphaned `start` operation look healthy.

## CLI shape

The CLI in `cmd/orchestrator` is thin.

- parses shared flags (`-data-dir`, optional `-hosts`)
- opens the store and workflow-enabled service
- optionally imports host config on each run
- executes one command and prints tab-separated human-readable output

The CLI is mainly for demonstration; the tests are still the most precise executable spec.

## Where to read next

- `README.md` for usage and high-level behavior
- `docs/code-map.md` for file-by-file navigation
- `docs/plans/2026-03-25-vm-orchestrator-plan.md` for the original implementation plan
